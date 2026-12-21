// SPDX-FileCopyrightText: 2026 Michael Resch
// SPDX-License-Identifier: EUPL-1.2

// Package axis contains the GUI-independent logic: discovery, VAPIX client and data model.
package axis

import (
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Device.Source values.
const (
	SourceMDNS   = "mDNS"
	SourceSSDP   = "SSDP"
	SourceVAPIX  = "VAPIX"
	SourceManual = "Manual" // added by the user instead of discovered
)

// Device describes a discovered Axis device. Empty fields mean "unknown".
type Device struct {
	Serial           string // serial number = MAC without separators, upper case
	IP               string // address or resolved/entered hostname
	Port             int
	Scheme           string   // manual URL: "http" or "https" ("" = detect)
	HTTPSPort        int      // HTTPS port from a manual URL (0 = 443)
	ResolvedIPv4     string   // IPv4 address behind a hostname (IP stays the hostname)
	IPv6             []string // all known IPv6 addresses (without zone); display: PreferredIPv6
	IPv6Other        []string // updates only: IPv6 addresses from mDNS/manual
	IPv6DNS          []string // updates only: complete DNS result for a resolved hostname
	IPv6Neighbor     []string // updates only: last complete neighbor-table list
	IPv6Reported     []string // IPv6 addresses the device reports itself (login); display only, never dialed
	IPv6ReportedSet  bool     // updates only: IPv6Reported is the complete current list
	Iface            string   // network interface the device was discovered on
	Name             string
	Hostname         string // from mDNS (without ".local") or – if HostnameSet – read/set on the device
	HostnameSet      bool   // hostname comes from the device configuration (takes precedence over mDNS)
	Model            string
	Firmware         string
	NeedsSetup       *bool // nil = unknown
	Locked           *bool // device info readable only when logged in; nil = unknown
	Unlocked         bool  // valid credentials known (until AuthFailed)
	AuthFailed       bool  // the credentials used last were rejected (until Unlocked)
	Enriched         bool  // state/protocol query has finished (even if unsuccessful)
	HTTPS            *bool // device speaks HTTPS; nil = unknown
	CertValid        *bool // HTTPS certificate is trusted and valid for WebHostname (display only); nil = unknown
	Online           bool
	Gone             bool          // updates only: device has signed off (mDNS) → offline
	LastSeen         time.Time     // last reply from the device (ping, HTTP, mDNS, SSDP)
	Ping             time.Duration // round-trip time of the last ping, < 0 = no reply
	PingAt           time.Time     // time of the last ping (zero = never)
	Pingable         bool          // has replied to a ping at least once
	PingAddr         string        // address used for the last ping (all tried addresses without reply)
	IPv6Full         bool          // updates only: IPv6 is the complete current list
	Source           string        // "mDNS", "SSDP", "VAPIX"
	ResolveFailed    bool          // hostname could not be resolved
	ResolveKnown     bool          // ResolveFailed was determined
	RemoteIPv4       bool          // IPv4 address is outside the directly attached networks
	RemoteIPv4Known  bool          // RemoteIPv4 was determined
	RemoteIPv6       bool          // preferred IPv6 address is outside the directly attached networks
	RemoteIPv6Known  bool          // RemoteIPv6 was determined
	NoRouteIPv4      bool          // IPv4 is outside every local network and the device did not answer
	NoRouteIPv4Known bool          // NoRouteIPv4 was determined
}

// MaxAge: without any sign of life a device is considered offline after this time
// (Registry.Expire). Devices that don't answer pings only respond to the background check –
// maxAgeNoPing applies to them, otherwise they would briefly be "offline" between two checks.
const (
	MaxAge       = 10 * time.Second
	MaxAgeNoPing = 2*CheckInterval + 5*time.Second
	maxAgeNoPing = MaxAgeNoPing // kept for internal uses/tests
)

// Key identifies a device across discovery runs.
func (d Device) Key() string {
	if d.Serial != "" {
		return d.Serial
	}
	if d.IP == "" {
		return ""
	}
	if d.Port != 0 && d.Port != 80 {
		return net.JoinHostPort(d.IP, strconv.Itoa(d.Port))
	}
	return d.IP
}

// IPv4 returns the IPv4 address, or "" for IPv6-only devices and unresolved hostnames.
func (d Device) IPv4() string {
	if d.ResolvedIPv4 != "" {
		return d.ResolvedIPv4
	}
	a, err := netip.ParseAddr(d.IP)
	if err != nil || (a.Is6() && !a.Is4In6()) {
		return ""
	}
	return d.IP
}

// AddrFamily returns "IPv4", "IPv6" or "" for an address.
func AddrFamily(addr string) string {
	a, err := netip.ParseAddr(addr)
	switch {
	case err != nil:
		return ""
	case a.Is4() || a.Is4In6():
		return "IPv4"
	default:
		return "IPv6"
	}
}

// Endpoint identifies the address of a device (IP:port), empty if unknown.
func (d Device) Endpoint() string {
	if d.IP == "" {
		return ""
	}
	p := d.Port
	if p == 0 {
		p = 80
	}
	return net.JoinHostPort(d.IP, strconv.Itoa(p))
}

// Merge takes over all known fields from u.
func (d *Device) Merge(u Device) {
	set := func(dst *string, v string) {
		if v != "" {
			*dst = v
		}
	}
	set(&d.Serial, u.Serial)
	// A link-local address doesn't replace a routable one: mDNS often reports both.
	if u.IP != "" && !(IsAnyLinkLocal(u.IP) && d.IP != "" && !IsAnyLinkLocal(d.IP)) {
		if u.IP != d.IP {
			// Address changed (DHCP, mDNS, manual): drop metadata of the old address.
			d.ResolvedIPv4, d.Iface, d.PingAddr = "", "", ""
			d.RemoteIPv4, d.RemoteIPv4Known = false, false
			d.RemoteIPv6, d.RemoteIPv6Known = false, false
			d.NoRouteIPv4, d.NoRouteIPv4Known = false, false
			d.ResolveFailed, d.ResolveKnown = false, false
			d.IPv6 = nil
			d.IPv6Other, d.IPv6DNS, d.IPv6Neighbor = nil, nil, nil
			if a, err := netip.ParseAddr(u.IP); err == nil && a.Is6() && !a.Is4In6() && !u.IPv6Full {
				d.IPv6Other = []string{a.WithZone("").String()}
			}
		}
		d.IP = u.IP
		if u.Port != 0 {
			d.Port = u.Port
		}
	}
	set(&d.Scheme, u.Scheme)
	if u.HTTPSPort != 0 {
		d.HTTPSPort = u.HTTPSPort
	}
	// Address resolution is a complete result: an empty answer removes stale DNS
	// addresses instead of leaving old values in the list forever.
	oldDNS := d.IPv6DNS
	if u.ResolveKnown {
		d.ResolvedIPv4 = u.ResolvedIPv4
		d.IPv6DNS = slices.Clone(u.IPv6)
		d.Iface = u.Iface
		if u.ResolvedIPv4 == "" && len(u.IPv6) == 0 {
			d.PingAddr = ""
		}
	} else {
		set(&d.ResolvedIPv4, u.ResolvedIPv4)
	}
	// State information only applies to the address it was determined for.
	sameAddr := u.IP == "" || u.IP == d.IP
	set(&d.Name, u.Name)
	set(&d.Iface, u.Iface)
	// IPv6 addresses come from mDNS/manual (incremental), DNS (complete results),
	// and the neighbor table (complete list). The neighbor list must not remove
	// mDNS/DNS addresses.
	for _, a := range d.IPv6 {
		if !slices.Contains(d.IPv6Other, a) && !slices.Contains(oldDNS, a) &&
			!slices.Contains(d.IPv6DNS, a) && !slices.Contains(d.IPv6Neighbor, a) {
			d.IPv6Other = append(d.IPv6Other, a)
		}
	}
	if u.IPv6Full {
		d.IPv6Neighbor = slices.Clone(u.IPv6)
	} else if !u.ResolveKnown {
		for _, a := range u.IPv6 {
			if !slices.Contains(d.IPv6Other, a) {
				d.IPv6Other = append(d.IPv6Other, a)
			}
		}
	}
	d.IPv6 = mergeIPv6(d.IPv6Other, d.IPv6DNS, d.IPv6Neighbor)
	if u.IPv6ReportedSet {
		d.IPv6Reported = slices.Clone(u.IPv6Reported)
	}
	if u.LastSeen.After(d.LastSeen) {
		d.LastSeen = u.LastSeen
	}
	// With older firmware mDNS announces "axis-<serial>" regardless of the configured
	// hostname – the one from the configuration therefore takes precedence.
	if u.Hostname != "" && (u.HostnameSet || !d.HostnameSet) {
		d.Hostname = u.Hostname
	}
	d.HostnameSet = d.HostnameSet || u.HostnameSet
	set(&d.Model, u.Model)
	set(&d.Firmware, u.Firmware)
	if u.NeedsSetup != nil && sameAddr {
		d.NeedsSetup = u.NeedsSetup
		if *u.NeedsSetup { // factory state: no users, so no valid login either
			d.Unlocked, d.AuthFailed = false, false
		}
	}
	if u.Locked != nil && sameAddr {
		d.Locked = u.Locked
	}
	if u.HTTPS != nil && sameAddr {
		d.HTTPS = u.HTTPS
	}
	if u.CertValid != nil && sameAddr {
		d.CertValid = u.CertValid
	}
	if !u.PingAt.IsZero() && u.PingAt.After(d.PingAt) && sameAddr {
		d.Ping, d.PingAt = u.Ping, u.PingAt
		d.Pingable = d.Pingable || u.Ping >= 0
		set(&d.PingAddr, u.PingAddr)
	}
	d.Enriched = d.Enriched || u.Enriched
	if u.ResolveKnown {
		d.ResolveFailed, d.ResolveKnown = u.ResolveFailed, true
	}
	if u.RemoteIPv4Known {
		d.RemoteIPv4, d.RemoteIPv4Known = u.RemoteIPv4, true
	}
	if u.RemoteIPv6Known {
		d.RemoteIPv6, d.RemoteIPv6Known = u.RemoteIPv6, true
	}
	if u.NoRouteIPv4Known {
		d.NoRouteIPv4, d.NoRouteIPv4Known = u.NoRouteIPv4, true
	}
	switch {
	case u.Unlocked:
		d.Unlocked, d.AuthFailed = true, false
		no := false // valid login → a user exists
		d.NeedsSetup = &no
	case u.AuthFailed:
		d.Unlocked, d.AuthFailed = false, true
	}
	// Online is only ever set, never cleared by missing information: devices go offline
	// by signing off (Gone) or by missing signs of life (Registry.Expire).
	switch {
	case u.Gone:
		d.Online = false
	case u.Online:
		d.Online = true
	}
}

// mergeIPv6 builds the union of address lists, preserving order.
func mergeIPv6(lists ...[]string) []string {
	var out []string
	for _, l := range lists {
		for _, a := range l {
			if !slices.Contains(out, a) {
				out = append(out, a)
			}
		}
	}
	return out
}

// PingText: "0.4 ms", "no reply" or "" (not pinged yet).
func (d Device) PingText() string {
	switch {
	case d.PingAt.IsZero():
		return ""
	case d.Ping < 0:
		return "no reply"
	case d.Ping < 10*time.Millisecond:
		return fmt.Sprintf("%.1f ms", float64(d.Ping)/float64(time.Millisecond))
	default:
		return fmt.Sprintf("%d ms", d.Ping.Milliseconds())
	}
}

// Status values (also compared against in the GUI).
const (
	StatusOffline     = "Offline"
	StatusNoHTTPS     = "No HTTPS"
	StatusNoPassword  = "No password set"
	StatusAuthFailed  = "Wrong password"
	StatusLinkLocal   = "Link-local address"
	StatusLoggedIn    = "Logged in"
	StatusNotLoggedIn = "Not logged in"
	StatusUnresolved  = "Hostname not resolved"
	StatusNoVAPIX     = "No VAPIX response"
	StatusNoRoute     = "Different subnet"
)

// Status returns a short, human-readable state.
func (d Device) Status() string {
	switch {
	case d.NoRouteIPv4 && !d.Pingable:
		// Discovered via multicast, but unreachable: the address is not in any local
		// network. A ping would prove otherwise (stale classification).
		return StatusNoRoute
	case !d.Online:
		return StatusOffline
	case d.ResolveKnown && d.ResolveFailed:
		return StatusUnresolved
	case d.Enriched && d.NeedsSetup == nil && d.Locked == nil && !d.Unlocked && !d.AuthFailed:
		return StatusNoVAPIX
	case HTTPSOnly() && d.HTTPS != nil && !*d.HTTPS:
		return StatusNoHTTPS
	case d.NeedsSetup != nil && *d.NeedsSetup:
		return StatusNoPassword
	case d.AuthFailed:
		return StatusAuthFailed
	case d.Unlocked:
		return StatusLoggedIn
	case IsAnyLinkLocal(d.IP):
		return StatusLinkLocal
	default:
		return StatusNotLoggedIn
	}
}

// Connection returns "HTTPS", "HTTP" or "" (unknown).
func (d Device) Connection() string {
	switch {
	case d.HTTPS == nil:
		return ""
	case *d.HTTPS:
		return "HTTPS"
	}
	return "HTTP"
}

// WebURL is the address of the web interface.
func (d Device) WebURL() string { return d.webURLFor(d.IP) }

// webURLFor is the address of the web interface via host: scheme and port as for WebURL
// (a manual URL's scheme/port win, HTTPS if the device offers it). An IPv6 zone is
// percent-encoded ("[fe80::1%25eth0]").
func (d Device) webURLFor(host string) string {
	scheme, port := "http", d.Port
	switch {
	case d.Scheme == "https":
		scheme, port = "https", d.securePort()
	case d.Scheme == "http":
		// explicitly given by the user, keep HTTP even if HTTPS is available
	case d.HTTPS != nil && *d.HTTPS:
		scheme, port = "https", httpsPort
	}
	if port == 0 {
		if scheme == "https" {
			port = 443
		} else {
			port = 80
		}
	}
	h := host
	if strings.Contains(h, ":") {
		h = "[" + strings.Replace(h, "%", "%25", 1) + "]"
	}
	if (scheme == "http" && port == 80) || (scheme == "https" && port == 443) {
		return scheme + "://" + h + "/"
	}
	return scheme + "://" + h + ":" + strconv.Itoa(port) + "/"
}

// WebHostname is the name the device is reached by: a host name entered manually as is, an
// mDNS host name (stored without domain) with ".local", a name with a dot as is. "" if the
// device has no host name. It is also the name the certificate check verifies.
func (d Device) WebHostname() string {
	if d.IP != "" {
		if _, err := netip.ParseAddr(d.IP); err != nil {
			return d.IP // added manually by name
		}
	}
	h := strings.TrimSuffix(d.Hostname, ".")
	switch {
	case h == "":
		return ""
	case strings.Contains(h, "."):
		return h
	}
	return h + ".local"
}

// WebVia names the address a web interface link uses.
type WebVia int

const (
	ViaHostname WebVia = iota
	ViaIPv4
	ViaIPv6
)

// WebLink returns the URL of the web interface via exactly one address of the device.
// Link-local IPv6 requires local forwarding to launch a browser, but the original URL
// can still be copied. url is "" if the device has no such address.
func (d Device) WebLink(via WebVia) (url string, needsForwarding bool) {
	var host string
	switch via {
	case ViaHostname:
		host = d.WebHostname()
	case ViaIPv4:
		host = d.IPv4()
	case ViaIPv6:
		host = d.IPv6Endpoint()
	}
	if host == "" {
		return "", false
	}
	return d.webURLFor(host), IsIPv6LinkLocal(host)
}

// securePort is the HTTPS port: from a manual URL or the global default.
func (d Device) securePort() int {
	if d.HTTPSPort != 0 {
		return d.HTTPSPort
	}
	return httpsPort
}

// Client returns a VAPIX client for the device. It tries the device's IPv6 address first
// and falls back to IPv4 when IPv6 doesn't answer.
func (d Device) Client(user, pass string) *Client {
	c := NewClient(d.IP, d.Port, user, pass)
	c.scheme, c.httpsPort = d.Scheme, d.HTTPSPort
	c.Prefer(d.Endpoints()...)
	return c
}

// Endpoints lists the addresses to try for VAPIX, in order of preference: the IPv6 address
// first (link-local with its zone), then IPv4. Empty when the device has no IPv6 address or
// is IPv6-only – then the dialer resolves the host by itself.
func (d Device) Endpoints() []string {
	if d.IP == "" {
		return nil
	}
	if a, err := netip.ParseAddr(d.IP); err == nil && a.Unmap().Is6() {
		return nil // the device is reached via IPv6 anyway
	}
	v6 := d.IPv6Endpoint()
	if v6 == "" {
		return nil
	}
	out := []string{v6}
	if v4 := d.IPv4(); v4 != "" {
		out = append(out, v4)
	}
	if !slices.Contains(out, d.IP) {
		out = append(out, d.IP) // hostname: last chance with a fresh DNS lookup
	}
	return out
}

// PreferredIPv6 is the IPv6 address to display (see PickIPv6).
func (d Device) PreferredIPv6() string { return PickIPv6(d.IPv6, d.Serial) }

// UnusableLinkLocal returns the link-local IPv6 address the device reports for itself when
// this computer reaches the device only through a router and knows no other IPv6 address:
// link-local addresses are not routed, so it is shown for information only.
func (d Device) UnusableLinkLocal() string {
	if d.PreferredIPv6() != "" || !d.RemoteIPv4Known || !d.RemoteIPv4 {
		return ""
	}
	for _, a := range d.IPv6Reported {
		if IsIPv6LinkLocal(a) {
			return a
		}
	}
	return ""
}

// IPv6Endpoint: target for connections via IPv6, with zone for link-local ("fe80::…%eth0").
func (d Device) IPv6Endpoint() string {
	a := d.PreferredIPv6()
	if a != "" && IsIPv6LinkLocal(a) && d.Iface != "" {
		return a + "%" + d.Iface
	}
	return a
}

// WebTargetIPv6 returns scheme, host (with zone for link-local) and port of the web
// interface via IPv6 – protocol as determined via IPv4 or from a manual URL.
// host == "" without a known IPv6 address.
func (d Device) WebTargetIPv6() (scheme, host string, port int) {
	host = d.IPv6Endpoint()
	switch {
	case d.Scheme == "https":
		return "https", host, d.securePort()
	case d.Scheme == "http":
		port = d.Port
		if port == 0 {
			port = 80
		}
		return "http", host, port
	case d.HTTPS != nil && *d.HTTPS:
		return "https", host, httpsPort
	}
	port = d.Port
	if port == 0 {
		port = 80
	}
	return "http", host, port
}

// IsLocked: the device requires a login we don't know yet.
func (d Device) IsLocked() bool { return d.Locked != nil && *d.Locked && !d.Unlocked }

// CanCreateUser reports whether the first administrator can be created: the device is in
// factory state or its state is unknown. A configured device (also a locked one) needs a
// login instead; the API cannot change an existing password.
//
// An explicit answer of the device wins: in factory state the first user can be created even
// when the device info is locked (AXIS OS 11/12, and a P3225-VE Mk II with 9.80 does the same).
func (d Device) CanCreateUser() bool {
	if d.NeedsSetup != nil {
		return *d.NeedsSetup
	}
	if d.IsLocked() || d.Unlocked || d.AuthFailed {
		return false
	}
	return true
}

// IsLinkLocal: address from 169.254.0.0/16.
func IsLinkLocal(ip string) bool { return strings.HasPrefix(ip, "169.254.") }

// IsAnyLinkLocal: IPv4 169.254.0.0/16 or IPv6 fe80::/10.
func IsAnyLinkLocal(ip string) bool { return IsLinkLocal(ip) || IsIPv6LinkLocal(ip) }

var macRe = regexp.MustCompile(`(?i)([0-9a-f]{2}[:-]?){5}[0-9a-f]{2}`)

// NormMAC finds a MAC address in s and returns it as 12 upper-case hex characters.
func NormMAC(s string) string {
	m := macRe.FindString(s)
	if m == "" {
		return ""
	}
	m = strings.NewReplacer(":", "", "-", "").Replace(m)
	return strings.ToUpper(m)
}

// IsAxisOUI checks whether the MAC belongs to an Axis vendor prefix.
func IsAxisOUI(mac string) bool {
	if len(mac) < 6 {
		return false
	}
	switch mac[:6] {
	case "00408C", "ACCC8E", "B8A44F", "E82725":
		return true
	}
	return false
}

// ParseMAC accepts a serial number (ACCC8E123456) or MAC (ac:cc:8e:12:34:56).
func ParseMAC(s string) (net.HardwareAddr, error) {
	n := NormMAC(s)
	if len(n) != 12 {
		return nil, fmt.Errorf("invalid serial number/MAC %q", strings.TrimSpace(s))
	}
	return net.ParseMAC(n[0:2] + ":" + n[2:4] + ":" + n[4:6] + ":" + n[6:8] + ":" + n[8:10] + ":" + n[10:12])
}

// IPLess sorts IPv4 addresses numerically.
func IPLess(a, b string) bool {
	pa, pb := net.ParseIP(a).To4(), net.ParseIP(b).To4()
	if pa == nil || pb == nil {
		return a < b
	}
	return string(pa) < string(pb)
}
