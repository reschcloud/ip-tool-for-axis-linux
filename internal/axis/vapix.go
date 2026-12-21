// SPDX-FileCopyrightText: 2026 Michael Resch
// SPDX-License-Identifier: EUPL-1.2

package axis

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ErrAuth: credentials missing, wrong or without admin rights.
var ErrAuth = errors.New("wrong user name or password")

// ErrHasUser: initial password impossible, the device already has a user.
var ErrHasUser = errors.New("device already has a user – the password can only be changed when logged in (web interface)")

// ErrSetupUnknown: the factory state could not be determined.
var ErrSetupUnknown = errors.New("factory state cannot be determined")

// ErrNoUser: login impossible because the device is still in factory state (is also ErrAuth).
var ErrNoUser error = noUserError{}

type noUserError struct{}

func (noUserError) Error() string {
	return "device has no user yet – set a password first"
}
func (noUserError) Is(target error) bool { return target == ErrAuth }

// ErrNotSupported: the device doesn't know the (new) API.
var ErrNotSupported = errors.New("not supported by the firmware")

// ErrNoHTTPS: "HTTPS only" is enabled, but the device doesn't speak HTTPS.
var ErrNoHTTPS = errors.New("device is not reachable via HTTPS (setting \"HTTPS only\")")

// ---------------------------------------------------------------- HTTPS detection

// httpsPort is the port HTTPS is expected on (overridable in tests).
var httpsPort = 443

var (
	httpsOnly   atomic.Bool
	schemeMu    sync.Mutex
	schemeCache = map[string]schemeEntry{}
)

type schemeEntry struct {
	https bool
	at    time.Time
}

const schemeTTL = CheckInterval // like the background check

// SetHTTPSOnly: true = never fall back to unencrypted HTTP.
func SetHTTPSOnly(on bool) {
	httpsOnly.Store(on)
}

// HTTPSOnly returns the current setting.
func HTTPSOnly() bool { return httpsOnly.Load() }

// Self-signed camera certificates are accepted (not verified): the connection is
// encrypted but not protected against an active attacker.
func tlsConfig() *tls.Config {
	return &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}
}

// ProbeHTTPS checks via TLS handshake whether host speaks HTTPS. The result is cached briefly.
func ProbeHTTPS(ctx context.Context, host string) bool {
	d := &net.Dialer{Timeout: 3 * time.Second}
	return probeHTTPS(ctx, host, func(ctx context.Context, addr string) (net.Conn, error) {
		return d.DialContext(ctx, "tcp", addr)
	})
}

// probeHTTPS performs the TLS probe with a dial function (the client uses its IPv6-first
// dialing) and caches the result per address.
func probeHTTPS(ctx context.Context, host string, dial func(context.Context, string) (net.Conn, error)) bool {
	schemeMu.Lock()
	e, ok := schemeCache[host]
	schemeMu.Unlock()
	if ok && time.Since(e.at) < schemeTTL {
		return e.https
	}
	conn, err := dial(ctx, net.JoinHostPort(host, strconv.Itoa(httpsPort)))
	if err == nil {
		tc := tls.Client(conn, tlsConfig())
		err = tc.HandshakeContext(ctx)
		tc.Close()
	} else if ctx.Err() != nil {
		return false // cancelled – don't remember anything
	}
	if ctx.Err() != nil {
		return false // cancelled during the handshake
	}
	schemeMu.Lock()
	for k, e := range schemeCache {
		if time.Since(e.at) >= schemeTTL {
			delete(schemeCache, k)
		}
	}
	if len(schemeCache) >= 256 {
		var oldest string
		var oldestAt time.Time
		for k, e := range schemeCache {
			if oldest == "" || e.at.Before(oldestAt) {
				oldest, oldestAt = k, e.at
			}
		}
		delete(schemeCache, oldest)
	}
	schemeCache[host] = schemeEntry{https: err == nil, at: time.Now()}
	schemeMu.Unlock()
	return err == nil
}

// ---------------------------------------------------------------- Client

// Client speaks VAPIX with a single device – via HTTPS if the device offers it,
// otherwise (except with "HTTPS only") via HTTP.
type Client struct {
	host       string
	port       int // HTTP port
	user, pass string
	hc         *http.Client
	dialer     *net.Dialer

	scheme     string   // "" = detect, "http"/"https" = fixed by a manual URL
	httpsPort  int      // HTTPS port from a manual URL (0 = default)
	candidates []string // addresses to try, in order of preference (IPv6 first)
	picked     string   // candidate that answered last
	mu         sync.Mutex
	base       string // determined on the first call
	secure     bool
	chal       *challenge
}

// candidateTimeout: how long a preferred address (IPv6) may take before the next one is
// tried. TCP connect on a local network is a matter of milliseconds.
const candidateTimeout = 2 * time.Second

// NewClient creates a client. port is the HTTP port (0 = 80).
// user may be empty (open endpoints only).
func NewClient(host string, port int, user, pass string) *Client {
	if port == 0 {
		port = 80
	}
	c := &Client{
		host: host, port: port,
		user: user, pass: pass,
		dialer: &net.Dialer{Timeout: 8 * time.Second},
	}
	// Link-local IPv6 addresses need the zone for dialing, but URLs can't carry it
	// ("http://[fe80::1%eth0]/" is invalid): dial the zoned address instead.
	if a, err := netip.ParseAddr(host); err == nil && a.Zone() != "" {
		c.candidates = []string{host}
	}
	c.hc = &http.Client{
		Timeout: 8 * time.Second,
		Transport: &http.Transport{
			Proxy:               nil, // cameras are local, never via a proxy
			TLSClientConfig:     tlsConfig(),
			DialContext:         c.dial,
			IdleConnTimeout:     30 * time.Second,
			MaxIdleConns:        4,
			MaxIdleConnsPerHost: 2,
		},
	}
	return c
}

// CloseIdleConnections releases idle keep-alive connections held by this client.
func (c *Client) CloseIdleConnections() { c.hc.CloseIdleConnections() }

// Prefer sets the addresses to try for this device, in order of preference (IPv6 first).
// host stays the identity used in URLs; the address that answered last is tried first.
func (c *Client) Prefer(hosts ...string) {
	if len(hosts) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.candidates = nil
	seen := map[string]bool{}
	for _, h := range hosts {
		if h == "" || seen[h] {
			continue
		}
		seen[h] = true
		c.candidates = append(c.candidates, h)
	}
}

// dialTargets returns the addresses to dial, the one that worked last first. nil means
// "dial the address from the URL as it is" (hostname or a single address).
func (c *Client) dialTargets() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.candidates) == 0 {
		return nil
	}
	out := make([]string, 0, len(c.candidates))
	if c.picked != "" {
		out = append(out, c.picked)
	}
	for _, h := range c.candidates {
		if h != c.picked {
			out = append(out, h)
		}
	}
	return out
}

// dial connects to the device itself – not to a redirect target – and tries the preferred
// address first: IPv6 when the device has one, otherwise IPv4. A candidate that doesn't
// answer within candidateTimeout is skipped, so a broken IPv6 setup doesn't stall VAPIX.
func (c *Client) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	targets := c.dialTargets()
	if len(targets) == 0 {
		return c.dialer.DialContext(ctx, network, addr)
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if host != c.urlHost() && !slices.Contains(targets, host) {
		// Redirect to another host (e.g. a login page): dial it unchanged.
		return c.dialer.DialContext(ctx, network, addr)
	}
	var lastErr error
	for i, cand := range targets {
		attempt, cancel := ctx, context.CancelFunc(nil)
		if i < len(targets)-1 {
			attempt, cancel = context.WithTimeout(ctx, candidateTimeout)
		}
		conn, err := c.dialer.DialContext(attempt, network, net.JoinHostPort(cand, port))
		if cancel != nil {
			cancel()
		}
		if err == nil {
			c.mu.Lock()
			c.picked = cand
			c.mu.Unlock()
			return conn, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err() // the caller's deadline, not the candidate's
		}
		lastErr = err
	}
	return nil, lastErr
}

// urlHost is the host without an IPv6 zone: URLs can't contain it.
func (c *Client) urlHost() string {
	if a, err := netip.ParseAddr(c.host); err == nil && a.Zone() != "" {
		return a.WithZone("").String()
	}
	return c.host
}

// RemoteHost returns the address that answered last – the IPv6 address when the device is
// reached via IPv6. Empty while a device with several addresses has not answered yet, so
// callers don't claim a family that isn't confirmed.
func (c *Client) RemoteHost() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.picked != "" {
		return c.picked
	}
	if len(c.candidates) > 1 {
		return ""
	}
	return c.host
}

// probeHTTPS reports whether the device speaks HTTPS, using the IPv6-first dialing.
func (c *Client) probeHTTPS(ctx context.Context) bool {
	return probeHTTPS(ctx, c.urlHost(), func(ctx context.Context, addr string) (net.Conn, error) {
		return c.dial(ctx, "tcp", addr)
	})
}

// baseURL chooses the protocol on the first call. A manual URL's scheme and HTTPS
// port take precedence; otherwise HTTPS is detected.
func (c *Client) baseURL(ctx context.Context) (string, error) {
	c.mu.Lock()
	base := c.base
	c.mu.Unlock()
	if base != "" {
		return base, nil
	}
	host := c.urlHost()
	var secure bool
	switch c.scheme {
	case "https":
		secure = true
		port := c.httpsPort
		if port == 0 {
			port = httpsPort
		}
		base = "https://" + net.JoinHostPort(host, strconv.Itoa(port))
	case "http":
		if HTTPSOnly() {
			return "", ErrNoHTTPS
		}
		base = "http://" + net.JoinHostPort(host, strconv.Itoa(c.port))
	default:
		secure = c.probeHTTPS(ctx)
		switch {
		case secure:
			base = "https://" + net.JoinHostPort(host, strconv.Itoa(httpsPort))
		case HTTPSOnly():
			return "", ErrNoHTTPS
		default:
			base = "http://" + net.JoinHostPort(host, strconv.Itoa(c.port))
		}
	}
	c.mu.Lock()
	c.base, c.secure = base, secure
	c.mu.Unlock()
	return base, nil
}

// Secure reports whether the client talks to the device encrypted (HTTPS).
func (c *Client) Secure(ctx context.Context) bool {
	_, err := c.baseURL(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	return err == nil && c.secure
}

func (c *Client) do(ctx context.Context, method, path string, body []byte, ctype string, auth bool) (int, []byte, error) {
	resp, err := c.send(ctx, c.hc, method, path, body, ctype, auth)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return 0, nil, err
	}
	return resp.StatusCode, data, statusError(resp.StatusCode, path)
}

// statusError maps HTTP status codes to the package errors.
func statusError(code int, path string) error {
	switch code {
	case http.StatusUnauthorized:
		return ErrAuth
	case http.StatusForbidden:
		return fmt.Errorf("%w (no admin rights)", ErrAuth)
	case http.StatusNotFound:
		return ErrNotSupported
	}
	if code >= 400 {
		return fmt.Errorf("HTTP %d from %s", code, path)
	}
	return nil
}

// send performs the request incl. digest/basic authentication and returns the response
// with an unread body (the caller closes it). The status code is not checked.
func (c *Client) send(ctx context.Context, hc *http.Client, method, path string, body []byte, ctype string, auth bool) (*http.Response, error) {
	return c.sendBody(ctx, hc, method, path, func() (io.Reader, int64, error) {
		return bytes.NewReader(body), int64(len(body)), nil
	}, ctype, auth)
}

// sendBody is send with a body that is opened anew for every attempt (digest auth may
// need a second request) – for large uploads that should not be held in memory.
func (c *Client) sendBody(ctx context.Context, hc *http.Client, method, path string,
	body func() (io.Reader, int64, error), ctype string, auth bool) (*http.Response, error) {
	base, err := c.baseURL(ctx)
	if err != nil {
		return nil, err
	}
	send := func(authz string) (*http.Response, error) {
		r, n, err := body()
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, method, base+path, r)
		if err != nil {
			return nil, err
		}
		req.ContentLength = n
		if n == 0 {
			req.Body = http.NoBody
		}
		if ctype != "" {
			req.Header.Set("Content-Type", ctype)
		}
		if authz == "basic" {
			req.SetBasicAuth(c.user, c.pass)
		} else if authz != "" {
			req.Header.Set("Authorization", authz)
		}
		return hc.Do(req)
	}
	authFor := func(ch *challenge) string {
		if ch == nil {
			return ""
		}
		if ch.scheme == "basic" {
			return "basic"
		}
		return ch.authorization(method, path, c.user, c.pass)
	}

	var authz string
	if auth && c.user != "" {
		c.mu.Lock()
		authz = authFor(c.chal)
		c.mu.Unlock()
	}
	resp, err := send(authz)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized && auth && c.user != "" {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		ch := parseChallenges(resp.Header.Values("WWW-Authenticate"))
		if ch == nil {
			return nil, ErrAuth
		}
		c.mu.Lock()
		c.chal = ch
		authz = authFor(ch)
		c.mu.Unlock()
		if resp, err = send(authz); err != nil {
			return nil, err
		}
	}
	return resp, nil
}

// APIError is an error reported by a JSON API in its "error" object.
type APIError struct {
	Method  string `json:"-"`
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *APIError) Error() string {
	return fmt.Sprintf("%s: %s (Code %d)", e.Method, e.Message, e.Code)
}

func (c *Client) jsonCall(ctx context.Context, cgi, method string, params any, auth bool, out any) error {
	return c.jsonCallVersion(ctx, cgi, "1.0", method, params, auth, out)
}

func (c *Client) jsonCallVersion(ctx context.Context, cgi, version, method string, params any, auth bool, out any) error {
	// "context" is optional according to VAPIX, but some firmware (e.g. P3225-VE Mk II)
	// rejects systemready.cgi without it with "Invalid POST data".
	req := map[string]any{"apiVersion": version, "context": "ip-tool-for-axis", "method": method}
	if params != nil {
		req["params"] = params
	}
	body, _ := json.Marshal(req)
	_, data, err := c.do(ctx, http.MethodPost, "/axis-cgi/"+cgi, body, "application/json", auth)
	if err != nil {
		return err
	}
	var resp struct {
		Data  json.RawMessage `json:"data"`
		Error *APIError       `json:"error"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return fmt.Errorf("%s: invalid response: %w", method, err)
	}
	if resp.Error != nil {
		resp.Error.Method = method
		return resp.Error
	}
	if out != nil && len(resp.Data) > 0 {
		return json.Unmarshal(resp.Data, out)
	}
	return nil
}

// ---------------------------------------------------------------- Info

// BasicInfo reads model, serial number and firmware. Without credentials only the
// unrestricted properties are queried; newer firmware locks them once a user has been
// created – then they are read with login (via param.cgi if necessary).
func (c *Client) BasicInfo(ctx context.Context) (Device, error) {
	var out struct {
		PropertyList map[string]string `json:"propertyList"`
	}
	err := c.jsonCall(ctx, "basicdeviceinfo.cgi", "getAllUnrestrictedProperties", nil, false, &out)
	if errors.Is(err, ErrAuth) && c.user != "" {
		err = c.jsonCall(ctx, "basicdeviceinfo.cgi", "getAllProperties", nil, true, &out)
	}
	if errors.Is(err, ErrNotSupported) {
		// Firmware before basicdeviceinfo.cgi (5.x–8.x): param.cgi. Without a login it
		// usually answers 401, which still proves a VAPIX device that needs a login.
		return c.basicInfoLegacy(ctx)
	}
	if err != nil {
		return Device{}, err
	}
	p := out.PropertyList
	model := p["ProdFullName"]
	if model == "" {
		model = p["ProdNbr"]
	}
	return Device{Model: model, Firmware: p["Version"], Serial: NormMAC(p["SerialNumber"]), Online: true}, nil
}

func (c *Client) basicInfoLegacy(ctx context.Context) (Device, error) {
	p, err := c.params(ctx, "Brand,Properties.Firmware,Properties.System")
	if err != nil {
		return Device{}, err
	}
	model := p["Brand.ProdFullName"]
	if model == "" {
		model = p["Brand.ProdNbr"]
	}
	return Device{Model: model, Firmware: p["Properties.Firmware.Version"],
		Serial: NormMAC(p["Properties.System.SerialNumber"]), Online: true}, nil
}

// params reads param.cgi groups and returns keys without the "root." prefix.
func (c *Client) params(ctx context.Context, groups string) (map[string]string, error) {
	_, data, err := c.do(ctx, http.MethodGet, "/axis-cgi/param.cgi?action=list&group="+url.QueryEscape(groups), nil, "", true)
	if err != nil {
		return nil, err
	}
	p := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			p[strings.TrimPrefix(k, "root.")] = v
		}
	}
	return p, nil
}

// NeedsInitialUser: is the device in factory state (no user created yet)?
func (c *Client) NeedsInitialUser(ctx context.Context) (bool, error) {
	// systemready.cgi reports the factory state explicitly ("needsetup") and needs no
	// login. Important: AXIS OS 11 answers pwdgrp.cgi with 401 even in factory state.
	var ready struct {
		NeedSetup string `json:"needsetup"`
	}
	err := c.jsonCall(ctx, "systemready.cgi", "systemready", map[string]any{"timeout": 5}, false, &ready)
	if err == nil && (ready.NeedSetup == "yes" || ready.NeedSetup == "no") {
		return ready.NeedSetup == "yes", nil
	}
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	// Older firmware: heuristic as in the AXIS IP Utility. Only an anonymous answer is
	// conclusive – newer firmware returns 401 in factory state too, so "unknown".
	code, _, err := c.do(ctx, http.MethodGet, "/axis-cgi/pwdgrp.cgi?action=get", nil, "", false)
	if errors.Is(err, ErrAuth) {
		return false, ErrSetupUnknown
	}
	if err != nil {
		return false, err
	}
	return code == http.StatusOK, nil
}

// CheckLogin verifies the credentials (administrator). pwdgrp.cgi always requires an
// admin login – unlike param.cgi/basicdeviceinfo.cgi, which may answer anonymous access
// even with a wrong password.
func (c *Client) CheckLogin(ctx context.Context) error {
	if c.user == "" {
		return ErrAuth
	}
	code, _, err := c.do(ctx, http.MethodGet, "/axis-cgi/pwdgrp.cgi?action=get", nil, "", true)
	if errors.Is(err, ErrNotSupported) {
		code, _, err = c.do(ctx, http.MethodGet, "/axis-cgi/param.cgi?action=list&group=Brand", nil, "", true)
	}
	c.mu.Lock()
	asked := c.chal != nil
	c.mu.Unlock()
	if err == nil && !asked && code == http.StatusOK {
		// answered without login → factory state, credentials cannot be verified
		return ErrNoUser
	}
	if errors.Is(err, ErrAuth) {
		// rejected – because of the password or the factory state?
		anon := NewClient(c.host, c.port, "", "")
		defer anon.CloseIdleConnections()
		anon.scheme, anon.httpsPort = c.scheme, c.httpsPort
		if needs, e := anon.NeedsInitialUser(ctx); e == nil && needs {
			return ErrNoUser
		}
	}
	return err
}

// ---------------------------------------------------------------- Users

// CreateInitialUser creates the first administrator (factory state).
func (c *Client) CreateInitialUser(ctx context.Context, user, pass string) error {
	grp := "users"
	if user == "root" {
		grp = "root"
	}
	form := url.Values{"action": {"add"}, "user": {user}, "pwd": {pass}, "grp": {grp},
		"sgrp": {"admin:operator:viewer:ptz"}}
	_, data, err := c.do(ctx, http.MethodPost, "/axis-cgi/pwdgrp.cgi", []byte(form.Encode()),
		"application/x-www-form-urlencoded", false)
	if errors.Is(err, ErrAuth) {
		return ErrHasUser
	}
	if err != nil {
		return err
	}
	if !strings.Contains(strings.ToLower(string(data)), "error") {
		return nil
	}
	// older firmware: root already exists without password -> update
	form = url.Values{"action": {"update"}, "user": {user}, "pwd": {pass}}
	_, data, err = c.do(ctx, http.MethodPost, "/axis-cgi/pwdgrp.cgi", []byte(form.Encode()),
		"application/x-www-form-urlencoded", false)
	if err != nil {
		return err
	}
	if strings.Contains(strings.ToLower(string(data)), "error") {
		return errors.New(strings.TrimSpace(string(data)))
	}
	return nil
}

// ChangePassword sets a new password for user. The client must be logged in as an
// administrator; the user may be the logged-in one or another account.
func (c *Client) ChangePassword(ctx context.Context, user, pass string) error {
	form := url.Values{"action": {"update"}, "user": {user}, "pwd": {pass}}
	_, data, err := c.do(ctx, http.MethodPost, "/axis-cgi/pwdgrp.cgi", []byte(form.Encode()),
		"application/x-www-form-urlencoded", true)
	if err != nil {
		return err
	}
	if strings.Contains(strings.ToLower(string(data)), "error") {
		return errors.New(strings.TrimSpace(string(data)))
	}
	return nil
}

// ---------------------------------------------------------------- Network

// ErrNetworkInterfaceAmbiguous is returned when a camera has several network interfaces
// and the caller did not select one with GetNetworkInterface.
var ErrNetworkInterfaceAmbiguous = errors.New("device has multiple network interfaces")

// NetworkConfig is the simplified IPv4/hostname/DNS configuration.
type NetworkConfig struct {
	DHCP              bool
	Address           string
	Prefix            int
	Gateway           string
	Hostname          string
	HostnameFromDHCP  bool
	DNSFromDHCP       bool
	DNS               []string
	DeviceName        string
	NetworkInterfaces []string // read only: all interfaces the device reports
	IPv6              *bool    // IPv6 enabled; nil = firmware doesn't offer the setting
	IPv6Addresses     []string // read only: IPv6 addresses the device reports for itself (without zone)
	Legacy            bool     // device only knows param.cgi
}

func validDeviceIPv4(a netip.Addr) bool {
	return a.IsValid() && a.Is4() && !a.IsUnspecified() && !a.IsLoopback() && !a.IsMulticast()
}

// Validate checks the input and normalizes it.
func (n *NetworkConfig) Validate() error {
	n.Address = strings.TrimSpace(n.Address)
	n.Gateway = strings.TrimSpace(n.Gateway)
	n.Hostname = strings.TrimSpace(n.Hostname)
	if !n.DHCP {
		a, err := netip.ParseAddr(n.Address)
		if err != nil || !validDeviceIPv4(a) {
			return fmt.Errorf("invalid IP address %q", n.Address)
		}
		if n.Prefix < 1 || n.Prefix > 32 {
			return fmt.Errorf("invalid prefix /%d", n.Prefix)
		}
		pfx := netip.PrefixFrom(a, n.Prefix).Masked()
		if isNetOrBroadcast(a, pfx) {
			return errors.New("IP address is the network or broadcast address")
		}
		if n.Gateway != "" {
			g, err := netip.ParseAddr(n.Gateway)
			if err != nil || !validDeviceIPv4(g) {
				return fmt.Errorf("invalid gateway %q", n.Gateway)
			}
			if g == a {
				return errors.New("gateway must differ from the camera address")
			}
			if isNetOrBroadcast(g, pfx) {
				return errors.New("gateway is the network or broadcast address")
			}
			if !pfx.Contains(g) {
				return errors.New("gateway is not in the subnet")
			}
		}
	}
	if !n.HostnameFromDHCP {
		if err := checkHostname(n.Hostname); err != nil {
			return err
		}
	}
	for i, d := range n.DNS {
		d = strings.TrimSpace(d)
		n.DNS[i] = d
		if d == "" {
			return errors.New("empty DNS server address")
		}
		a, err := netip.ParseAddr(d)
		if err != nil || !a.Is4() || a.IsUnspecified() || a.IsMulticast() {
			return fmt.Errorf("invalid DNS server %q", d)
		}
	}
	return nil
}

// checkHostname explains what is wrong with a static hostname. Axis cameras take a single
// name without a domain; the domain comes from DHCP or the DNS search list.
func checkHostname(h string) error {
	switch {
	case h == "":
		return errors.New("enter a hostname")
	case strings.Contains(h, "."):
		short, _, _ := strings.Cut(h, ".")
		return fmt.Errorf("enter the hostname without the domain, e.g. %q – the camera only takes a single name", short)
	case len(h) > 63:
		return errors.New("the hostname is too long (max. 63 characters)")
	case strings.ContainsAny(h, " /:@"):
		return fmt.Errorf("hostname %q contains characters that are not allowed – use letters, digits and \"-\"", h)
	}
	return nil
}

// ParsePrefix accepts "24", "/24" or "255.255.255.0".
func ParsePrefix(s string) (int, error) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "/")
	if n, err := strconv.Atoi(s); err == nil && n >= 0 && n <= 32 {
		return n, nil
	}
	a, err := netip.ParseAddr(s)
	if err != nil || !a.Is4() {
		return 0, fmt.Errorf("invalid subnet mask %q", s)
	}
	b := a.As4()
	m := net.IPv4Mask(b[0], b[1], b[2], b[3])
	ones, bits := m.Size()
	if bits == 0 {
		return 0, fmt.Errorf("invalid subnet mask %q", s)
	}
	return ones, nil
}

// PrefixToMask converts 24 to "255.255.255.0".
func PrefixToMask(p int) string {
	m := net.CIDRMask(p, 32)
	return net.IP(m).String()
}

// networkDeviceInfo is one entry of getNetworkInfo. It is kept separate so interface
// matching and configuration parsing share the same structure.
type networkDeviceInfo struct {
	Name string `json:"name"`
	IPv4 struct {
		ConfigurationMode           string `json:"configurationMode"`
		StaticDefaultRouter         string `json:"staticDefaultRouter"`
		DefaultRouter               string `json:"defaultRouter"`
		StaticAddressConfigurations []struct {
			Address      string `json:"address"`
			PrefixLength int    `json:"prefixLength"`
		} `json:"staticAddressConfigurations"`
		Addresses []struct {
			Address      string `json:"address"`
			PrefixLength int    `json:"prefixLength"`
		} `json:"addresses"`
	} `json:"IPv4"`
	IPv6 struct {
		Addresses []struct {
			Address string `json:"address"`
		} `json:"addresses"`
	} `json:"IPv6"`
}

// networkInfo is the subset of getNetworkInfo we need for interface selection.
type networkInfo struct {
	System struct {
		Hostname struct {
			UseDhcpHostname bool   `json:"useDhcpHostname"`
			StaticHostname  string `json:"staticHostname"`
			Hostname        string `json:"hostname"`
		} `json:"hostname"`
		Resolver struct {
			UseDhcpResolverInfo bool     `json:"useDhcpResolverInfo"`
			StaticNameServers   []string `json:"staticNameServers"`
			NameServers         []string `json:"nameServers"`
		} `json:"resolver"`
	} `json:"system"`
	Devices []networkDeviceInfo `json:"devices"`
}

func (c *Client) fetchNetworkInfo(ctx context.Context) (networkInfo, error) {
	var d networkInfo
	err := c.jsonCall(ctx, "network_settings.cgi", "getNetworkInfo", nil, true, &d)
	return d, err
}

func (c *Client) targetAddresses() []string {
	out := []string{}
	for _, a := range []string{c.RemoteHost(), c.host} {
		if a != "" {
			if ip, err := netip.ParseAddr(a); err == nil {
				a = ip.WithZone("").String()
			}
			if !slices.Contains(out, a) {
				out = append(out, a)
			}
		}
	}
	return out
}

func networkDeviceMatches(dev networkDeviceInfo, targets []string) bool {
	for _, a := range dev.IPv4.Addresses {
		if slices.Contains(targets, a.Address) {
			return true
		}
	}
	for _, a := range dev.IPv4.StaticAddressConfigurations {
		if slices.Contains(targets, a.Address) {
			return true
		}
	}
	return false
}

func (c *Client) GetNetwork(ctx context.Context) (NetworkConfig, error) {
	return c.GetNetworkInterface(ctx, "")
}

// GetNetworkInterface reads the configuration of one interface. With an empty name the
// interface used to reach the camera is selected; several equally matching interfaces
// are reported as ErrNetworkInterfaceAmbiguous together with NetworkInterfaces.
func (c *Client) GetNetworkInterface(ctx context.Context, name string) (NetworkConfig, error) {
	d, err := c.fetchNetworkInfo(ctx)
	if errors.Is(err, ErrNotSupported) {
		if name != "" && name != "eth0" {
			return NetworkConfig{}, fmt.Errorf("network interface %q not found", name)
		}
		return c.getNetworkLegacy(ctx)
	}
	if err != nil {
		return NetworkConfig{}, err
	}
	names := make([]string, 0, len(d.Devices))
	for _, dev := range d.Devices {
		if dev.Name != "" {
			names = append(names, dev.Name)
		}
	}
	selected := -1
	if name != "" {
		for i, dev := range d.Devices {
			if dev.Name == name {
				selected = i
				break
			}
		}
		if selected < 0 {
			return NetworkConfig{}, fmt.Errorf("network interface %q not found", name)
		}
	} else if len(d.Devices) > 0 {
		targets := c.targetAddresses()
		for i, dev := range d.Devices {
			if networkDeviceMatches(dev, targets) {
				selected = i
				break
			}
		}
		if selected < 0 {
			if len(d.Devices) > 1 {
				return NetworkConfig{NetworkInterfaces: names},
					fmt.Errorf("%w: choose one of %s", ErrNetworkInterfaceAmbiguous, strings.Join(names, ", "))
			}
			selected = 0
		}
	}
	cfg := NetworkConfig{DHCP: true, Prefix: 24, DeviceName: "eth0", NetworkInterfaces: names}
	if selected >= 0 && selected < len(d.Devices) {
		dev := d.Devices[selected]
		v4 := dev.IPv4
		if dev.Name != "" {
			cfg.DeviceName = dev.Name
		}
		cfg.DHCP = v4.ConfigurationMode != "static"
		if !cfg.DHCP && len(v4.StaticAddressConfigurations) > 0 {
			cfg.Address = v4.StaticAddressConfigurations[0].Address
			cfg.Prefix = v4.StaticAddressConfigurations[0].PrefixLength
		} else {
			for _, a := range v4.Addresses {
				if !strings.HasPrefix(a.Address, "169.254.") {
					cfg.Address, cfg.Prefix = a.Address, a.PrefixLength
					break
				}
			}
		}
		cfg.Gateway = v4.StaticDefaultRouter
		if cfg.Gateway == "" {
			cfg.Gateway = v4.DefaultRouter
		}
		for _, a := range dev.IPv6.Addresses {
			s, _, _ := strings.Cut(a.Address, "/")
			if ip, err := netip.ParseAddr(s); err == nil && ip.Is6() && !ip.Is4In6() && !ip.IsLoopback() {
				cfg.IPv6Addresses = append(cfg.IPv6Addresses, ip.WithZone("").String())
			}
		}
	}
	h := d.System.Hostname
	cfg.HostnameFromDHCP = h.UseDhcpHostname
	cfg.Hostname = h.StaticHostname
	if cfg.Hostname == "" {
		cfg.Hostname = h.Hostname
	}
	r := d.System.Resolver
	cfg.DNSFromDHCP = r.UseDhcpResolverInfo
	cfg.DNS = r.StaticNameServers
	if len(cfg.DNS) == 0 {
		cfg.DNS = r.NameServers
	}
	cfg.IPv6 = c.ipv6Enabled(ctx)
	return cfg, nil
}

// SetNetwork writes the configuration. The IP is set last because the device may no
// longer answer at the old address afterwards.
func (c *Client) SetNetwork(ctx context.Context, cfg NetworkConfig) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	if cfg.Legacy {
		return c.setNetworkLegacy(ctx, cfg)
	}
	if err := c.setHostname(ctx, cfg); err != nil {
		return fmt.Errorf("hostname: %w", err)
	}
	res := map[string]any{"useDhcpResolverInfo": cfg.DNSFromDHCP}
	if !cfg.DNSFromDHCP {
		res["staticNameServers"] = nonNil(cfg.DNS)
	}
	if err := c.jsonCall(ctx, "network_settings.cgi", "setResolverConfiguration", res, true, nil); err != nil {
		return fmt.Errorf("DNS settings: %w", err)
	}
	// Before the IPv4 address: the connection may not survive the change.
	if cfg.IPv6 != nil {
		if err := c.setIPv6(ctx, *cfg.IPv6); err != nil {
			return fmt.Errorf("IPv6 setting: %w", err)
		}
	}
	deviceName := cfg.DeviceName
	if deviceName == "" {
		deviceName = "eth0"
	}
	p := map[string]any{"deviceName": deviceName, "configurationMode": "dhcp"}
	if !cfg.DHCP {
		p["configurationMode"] = "static"
		p["staticDefaultRouter"] = cfg.Gateway
		p["staticAddressConfigurations"] = []map[string]any{{"address": cfg.Address, "prefixLength": cfg.Prefix}}
	}
	if err := ignoreDisconnect(c.jsonCall(ctx, "network_settings.cgi", "setIPv4AddressConfiguration", p, true, nil)); err != nil {
		return fmt.Errorf("IPv4 address: %w", err)
	}
	return nil
}

// setHostname sets the hostname and checks whether the device applied it. Some AXIS OS 9
// versions don't know setHostnameConfiguration or don't apply it – then param.cgi is tried.
func (c *Client) setHostname(ctx context.Context, cfg NetworkConfig) error {
	err := c.jsonCall(ctx, "network_settings.cgi", "setHostnameConfiguration", map[string]any{
		"useDhcpHostname": cfg.HostnameFromDHCP, "staticHostname": cfg.Hostname}, true, nil)
	if err == nil && c.checkHostnameApplied(ctx, cfg) == nil {
		return nil
	}
	if errors.Is(err, ErrAuth) {
		return err
	}
	if perr := c.setHostnameParam(ctx, cfg); perr != nil {
		if err != nil {
			return fmt.Errorf("hostname: %w", err)
		}
		return fmt.Errorf("hostname: %w", perr)
	}
	return c.checkHostnameApplied(ctx, cfg)
}

// checkHostnameApplied reads the hostname back (unreadable = treat as applied) and says what
// the camera kept when it differs.
func (c *Client) checkHostnameApplied(ctx context.Context, cfg NetworkConfig) error {
	if cfg.HostnameFromDHCP {
		return nil
	}
	got, err := c.GetNetwork(ctx)
	if err != nil || strings.EqualFold(got.Hostname, cfg.Hostname) {
		return nil
	}
	if got.Hostname == "" {
		return fmt.Errorf("the camera did not accept the hostname %q", cfg.Hostname)
	}
	return fmt.Errorf("the camera did not accept the hostname %q and kept %q", cfg.Hostname, got.Hostname)
}

func (c *Client) setHostnameParam(ctx context.Context, cfg NetworkConfig) error {
	q := url.Values{
		"action":           {"update"},
		"Network.HostName": {cfg.Hostname},
		"Network.VolatileHostName.ObtainFromDHCP": {yesNo(cfg.HostnameFromDHCP)},
	}
	_, data, err := c.do(ctx, http.MethodGet, "/axis-cgi/param.cgi?"+q.Encode(), nil, "", true)
	if err != nil {
		return err
	}
	if strings.Contains(strings.ToLower(string(data)), "error") {
		return errors.New(strings.TrimSpace(string(data)))
	}
	return nil
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// ipv6Enabled reads the IPv6 switch from the Network.IPv6 group (nil = not available).
func (c *Client) ipv6Enabled(ctx context.Context) *bool {
	p, err := c.params(ctx, "Network.IPv6")
	if err != nil {
		return nil
	}
	key := ipv6EnableParam(p)
	if key == "" {
		return nil
	}
	on := strings.EqualFold(p[key], "yes") || strings.EqualFold(p[key], "true") || p[key] == "1"
	return &on
}

// setIPv6 switches IPv6 on or off. The parameter name differs between firmware versions
// (see ipv6EnableParam); devices without it report ErrNotSupported.
func (c *Client) setIPv6(ctx context.Context, on bool) error {
	p, err := c.params(ctx, "Network.IPv6")
	if err != nil {
		return err
	}
	key := ipv6EnableParam(p)
	if key == "" {
		return fmt.Errorf("%w: this firmware cannot switch IPv6", ErrNotSupported)
	}
	q := url.Values{"action": {"update"}, key: {yesNo(on)}}
	_, data, err := c.do(ctx, http.MethodGet, "/axis-cgi/param.cgi?"+q.Encode(), nil, "", true)
	if !on {
		err = ignoreDisconnect(err) // disabling IPv6 can cut the connection
	}
	if err != nil {
		return err
	}
	if strings.Contains(strings.ToLower(string(data)), "error") {
		return errors.New(strings.TrimSpace(string(data)))
	}
	return nil
}

func (c *Client) getNetworkLegacy(ctx context.Context) (NetworkConfig, error) {
	_, data, err := c.do(ctx, http.MethodGet, "/axis-cgi/param.cgi?action=list&group=Network", nil, "", true)
	if err != nil {
		return NetworkConfig{}, err
	}
	p := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			p[strings.TrimPrefix(k, "root.Network.")] = v
		}
	}
	cfg := NetworkConfig{Legacy: true, DeviceName: "eth0"}
	cfg.DHCP = p["BootProto"] != "none"
	cfg.Address = p["IPAddress"]
	cfg.Prefix, _ = ParsePrefix(p["SubnetMask"])
	cfg.Gateway = p["DefaultRouter"]
	cfg.Hostname = p["HostName"]
	cfg.HostnameFromDHCP = p["VolatileHostName.ObtainFromDHCP"] != "no"
	cfg.DNSFromDHCP = p["Resolver.ObtainFromDHCP"] != "no"
	for _, k := range []string{"Resolver.NameServer1", "Resolver.NameServer2"} {
		if p[k] != "" {
			cfg.DNS = append(cfg.DNS, p[k])
		}
	}
	cfg.IPv6 = c.ipv6Enabled(ctx)
	return cfg, nil
}

func (c *Client) setNetworkLegacy(ctx context.Context, cfg NetworkConfig) error {
	// hostname first and separately so it can be verified before the IP changes
	if err := c.setHostnameParam(ctx, cfg); err != nil {
		return fmt.Errorf("hostname: %w", err)
	}
	if err := c.checkHostnameApplied(ctx, cfg); err != nil {
		return err
	}
	if cfg.IPv6 != nil {
		if err := c.setIPv6(ctx, *cfg.IPv6); err != nil {
			return err
		}
	}
	q := url.Values{
		"action":                          {"update"},
		"Network.Resolver.ObtainFromDHCP": {yesNo(cfg.DNSFromDHCP)},
		"Network.BootProto":               {map[bool]string{true: "dhcp", false: "none"}[cfg.DHCP]},
	}
	for i, k := range []string{"Network.Resolver.NameServer1", "Network.Resolver.NameServer2"} {
		v := ""
		if i < len(cfg.DNS) {
			v = cfg.DNS[i]
		}
		q.Set(k, v)
	}
	if !cfg.DHCP {
		q.Set("Network.IPAddress", cfg.Address)
		q.Set("Network.SubnetMask", PrefixToMask(cfg.Prefix))
		q.Set("Network.DefaultRouter", cfg.Gateway)
	}
	_, data, err := c.do(ctx, http.MethodGet, "/axis-cgi/param.cgi?"+q.Encode(), nil, "", true)
	if err = ignoreDisconnect(err); err != nil {
		return err
	}
	if strings.Contains(strings.ToLower(string(data)), "error") {
		return errors.New(strings.TrimSpace(string(data)))
	}
	return nil
}

// ---------------------------------------------------------------- Time

// SetTime sets the time zone (IANA, e.g. "Europe/Vienna") and/or the current time.
func (c *Client) SetTime(ctx context.Context, tz string, syncNow bool) error {
	if tz != "" {
		if err := c.jsonCall(ctx, "time.cgi", "setTimeZone", map[string]string{"timeZone": tz}, true, nil); err != nil {
			return err
		}
	}
	if !syncNow {
		return nil
	}
	now := time.Now().UTC()
	err := c.jsonCall(ctx, "time.cgi", "setDateTime",
		map[string]string{"dateTime": now.Format("2006-01-02T15:04:05Z")}, true, nil)
	if errors.Is(err, ErrNotSupported) { // older firmware
		q := fmt.Sprintf("/axis-cgi/date.cgi?action=set&year=%d&month=%d&day=%d&hour=%d&minute=%d&second=%d",
			now.Year(), now.Month(), now.Day(), now.Hour(), now.Minute(), now.Second())
		_, _, err = c.do(ctx, http.MethodGet, q, nil, "", true)
	}
	return err
}

// ---------------------------------------------------------------- NTP

// NTPConfig describes the NTP client settings.
type NTPConfig struct {
	Enabled  bool
	FromDHCP bool     // obtain servers via DHCP
	Servers  []string // static servers
	Active   []string // servers currently in use (read only)
	Synced   *bool    // nil = unknown
	Legacy   bool     // device only knows param.cgi
}

// GetNTP reads the NTP configuration.
func (c *Client) GetNTP(ctx context.Context) (NTPConfig, error) {
	type client struct {
		Enabled       *bool    `json:"enabled"`
		ServersSource string   `json:"serversSource"`
		StaticServers []string `json:"staticServers"`
		Servers       []string `json:"servers"`
		Synced        *bool    `json:"synced"`
	}
	var d struct {
		client
		Client *client `json:"client"`
	}
	err := c.jsonCall(ctx, "ntp.cgi", "getNTPInfo", nil, true, &d)
	if errors.Is(err, ErrNotSupported) {
		return c.getNTPLegacy(ctx)
	}
	if err != nil {
		return NTPConfig{}, err
	}
	cl := d.client
	if d.Client != nil {
		cl = *d.Client
	}
	cfg := NTPConfig{
		Enabled:  cl.Enabled == nil || *cl.Enabled,
		FromDHCP: strings.EqualFold(cl.ServersSource, "DHCP"),
		Servers:  cl.StaticServers,
		Active:   cl.Servers,
		Synced:   cl.Synced,
	}
	if cfg.Synced == nil {
		cfg.Synced = d.Synced
	}
	return cfg, nil
}

// SetNTP writes the NTP configuration.
func (c *Client) SetNTP(ctx context.Context, cfg NTPConfig) error {
	for _, s := range cfg.Servers {
		if strings.ContainsAny(s, " ,;/") || s == "" {
			return fmt.Errorf("invalid NTP server %q", s)
		}
	}
	if cfg.Enabled && !cfg.FromDHCP && len(cfg.Servers) == 0 {
		return errors.New("specify at least one NTP server or choose \"via DHCP\"")
	}
	if cfg.Legacy {
		return c.setNTPLegacy(ctx, cfg)
	}
	p := map[string]any{"enabled": cfg.Enabled, "serversSource": "static", "staticServers": nonNil(cfg.Servers)}
	if cfg.FromDHCP {
		p["serversSource"] = "DHCP"
	}
	err := c.jsonCall(ctx, "ntp.cgi", "setNTPClientConfiguration", p, true, nil)
	if errors.Is(err, ErrNotSupported) {
		return c.setNTPLegacy(ctx, cfg)
	}
	return err
}

func (c *Client) getNTPLegacy(ctx context.Context) (NTPConfig, error) {
	p, err := c.params(ctx, "Time")
	if err != nil {
		return NTPConfig{}, err
	}
	cfg := NTPConfig{Legacy: true}
	cfg.Enabled = strings.EqualFold(p["Time.SyncSource"], "NTP")
	cfg.FromDHCP = p["Time.ObtainFromDHCP"] == "yes"
	for _, s := range strings.FieldsFunc(p["Time.NTP.Server"], func(r rune) bool { return r == ',' || r == ' ' }) {
		cfg.Servers = append(cfg.Servers, s)
	}
	return cfg, nil
}

func (c *Client) setNTPLegacy(ctx context.Context, cfg NTPConfig) error {
	src := "None"
	if cfg.Enabled {
		src = "NTP"
	}
	q := url.Values{
		"action":              {"update"},
		"Time.SyncSource":     {src},
		"Time.ObtainFromDHCP": {map[bool]string{true: "yes", false: "no"}[cfg.FromDHCP]},
	}
	if len(cfg.Servers) > 0 {
		q.Set("Time.NTP.Server", cfg.Servers[0]) // old firmware only knows one server
	}
	_, data, err := c.do(ctx, http.MethodGet, "/axis-cgi/param.cgi?"+q.Encode(), nil, "", true)
	if err != nil {
		return err
	}
	if strings.Contains(strings.ToLower(string(data)), "error") {
		return errors.New(strings.TrimSpace(string(data)))
	}
	return nil
}

// ---------------------------------------------------------------- Preview

// Snapshot fetches a JPEG still image. width > 0 requests a matching resolution;
// if the device rejects it, the default resolution is used.
func (c *Client) Snapshot(ctx context.Context, width int) ([]byte, error) {
	path := "/axis-cgi/jpg/image.cgi"
	if width > 0 {
		if _, data, err := c.do(ctx, http.MethodGet, fmt.Sprintf("%s?resolution=%dx%d", path, width, width*9/16), nil, "", true); err == nil && isJPEG(data) {
			return data, nil
		} else if errors.Is(err, ErrAuth) {
			return nil, err
		}
	}
	_, data, err := c.do(ctx, http.MethodGet, path, nil, "", true)
	if err != nil {
		return nil, err
	}
	if !isJPEG(data) {
		return nil, errors.New("device returned no image (camera disabled or no video channel?)")
	}
	return data, nil
}

func isJPEG(b []byte) bool { return len(b) > 3 && b[0] == 0xFF && b[1] == 0xD8 }

// ---------------------------------------------------------------- Misc

// Restart reboots the device.
func (c *Client) Restart(ctx context.Context) error {
	_, _, err := c.do(ctx, http.MethodGet, "/axis-cgi/restart.cgi", nil, "", true)
	return ignoreDisconnect(err)
}

// FactoryReset resets the device to factory defaults (users, passwords and all settings)
// and reboots it. keepNetwork keeps the IP settings (factorydefault.cgi); otherwise
// everything is reset (hardfactorydefault.cgi) – the device then obtains an address via
// DHCP or uses 192.168.0.90.
func (c *Client) FactoryReset(ctx context.Context, keepNetwork bool) error {
	path := "/axis-cgi/hardfactorydefault.cgi"
	if keepNetwork {
		path = "/axis-cgi/factorydefault.cgi"
	}
	_, _, err := c.do(ctx, http.MethodGet, path, nil, "", true)
	return ignoreDisconnect(err)
}

func ignoreDisconnect(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	// A read timeout after sending the request is expected when the device reboots
	// before answering. A dial/write error means the request may never have arrived.
	var op *net.OpError
	if errors.As(err, &op) {
		if op.Op == "read" {
			return nil
		}
		return err
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return nil // the server closed the connection while sending the reply
	}
	return err
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
