// SPDX-FileCopyrightText: 2026 Michael Resch
// SPDX-License-Identifier: EUPL-1.2

package axis

import (
	"fmt"
	"net"
	"net/netip"
	"slices"
)

// localPrefixes returns the prefixes of all active interfaces for one address family
// (v4 = IPv4, otherwise IPv6). ok is false when no interface has such an address.
func localPrefixes(v4 bool) (out []netip.Prefix, ok bool) {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil, false
	}
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, ad := range addrs {
			n, isNet := ad.(*net.IPNet)
			if !isNet {
				continue
			}
			b, valid := netip.AddrFromSlice(n.IP)
			if !valid {
				continue
			}
			b = b.Unmap()
			if b.Is4() != v4 {
				continue
			}
			ones, bits := n.Mask.Size()
			if bits == 0 {
				continue
			}
			ok = true
			out = append(out, netip.PrefixFrom(b, ones).Masked())
		}
	}
	return out, ok
}

// IsRemoteIP reports whether ip is outside the directly attached networks, i.e. traffic
// has to pass a router. known is false if the address or the local networks cannot be
// determined (e.g. a hostname that has not been resolved yet).
func IsRemoteIP(ip string) (remote, known bool) {
	a, err := netip.ParseAddr(ip)
	if err != nil || !a.IsValid() {
		return false, false
	}
	a = a.Unmap()
	if a.IsLoopback() || a.IsLinkLocalUnicast() {
		return false, true
	}
	prefixes, ok := localPrefixes(a.Is4())
	if !ok {
		return false, false
	}
	for _, p := range prefixes {
		if p.Contains(a) {
			return false, true
		}
	}
	return true, true
}

// ForeignIPv4 reports whether ip is outside every directly attached IPv4 network, i.e. the
// device sits on the same link but unicast traffic would leave through the router.
// known is false if the address or the local networks cannot be determined.
//
// Unlike IsRemoteIP, link-local addresses count as foreign when this computer has no
// 169.254.0.0/16 address of its own: that is exactly the case where a secondary address
// in the device's subnet helps.
func ForeignIPv4(ip string) (foreign, known bool) {
	a, err := netip.ParseAddr(ip)
	if err != nil || !a.IsValid() {
		return false, false
	}
	a = a.Unmap()
	if !a.Is4() {
		return false, false
	}
	prefixes, ok := localPrefixes(true)
	if !ok {
		return false, false
	}
	for _, p := range prefixes {
		if p.Contains(a) {
			return false, true
		}
	}
	return true, true
}

// NoRouteHint describes how to reach a device that is on the local link but in a subnet
// this computer has no address in: a temporary secondary address in that subnet.
type NoRouteHint struct {
	IP      string       // device address
	Subnet  netip.Prefix // assumed subnet of the device (/24, /16 for link-local)
	Address netip.Addr   // suggested secondary address
	Iface   string       // interface to add it to ("" = unknown)
	Command string       // shell command that adds the address ("" = interface unknown)
	Undo    string       // shell command that removes it again
}

// ReachHint returns the hint for a device address outside every local network. ok is false
// for local addresses, for non-IPv4 addresses and when the classification is impossible.
// iface should be the interface the device was discovered on ("" = determine it). used
// lists addresses that must not be suggested (e.g. other cameras in that subnet).
//
// The hint is never applied automatically: configuring an address needs CAP_NET_ADMIN,
// which neither a normal desktop application nor a Flatpak has (see ADR 0010).
func ReachHint(ip, iface string, used []string) (h NoRouteHint, ok bool) {
	a, err := netip.ParseAddr(ip)
	if err != nil || !a.IsValid() {
		return NoRouteHint{}, false
	}
	a = a.Unmap()
	if !a.Is4() {
		return NoRouteHint{}, false
	}
	if foreign, known := ForeignIPv4(a.String()); !known || !foreign {
		return NoRouteHint{}, false
	}
	avoid := slices.Clone(used)
	if prefixes, ok := localPrefixes(true); ok { // never suggest a local address
		for _, p := range prefixes {
			avoid = append(avoid, p.Addr().String())
		}
	}
	h.IP = a.String()
	// The device's netmask is unknown. A /24 containing the camera is always enough for
	// on-link reachability; 169.254.0.0/16 is link-local by definition, so use /16 there.
	bits := 24
	if a.IsLinkLocalUnicast() {
		bits = 16
	}
	h.Subnet = netip.PrefixFrom(a, bits).Masked()
	var found bool
	h.Address, found = aliasAddress(h.Subnet, a, avoid)
	if !found {
		return NoRouteHint{}, false
	}
	h.Iface = iface
	if h.Iface == "" {
		h.Iface = IfaceForIP(a.String())
	}
	if h.Iface != "" {
		h.Command = fmt.Sprintf("sudo ip addr add %s dev %s", h.CIDR(), h.Iface)
		h.Undo = fmt.Sprintf("sudo ip addr del %s dev %s", h.CIDR(), h.Iface)
	}
	return h, true
}

// CIDR is the suggested secondary address with its prefix length ("192.168.1.250/24").
func (h NoRouteHint) CIDR() string { return fmt.Sprintf("%s/%d", h.Address, h.Subnet.Bits()) }

// aliasAddress picks an unused-looking host address in prefix (highest usable first).
func aliasAddress(prefix netip.Prefix, device netip.Addr, avoid []string) (netip.Addr, bool) {
	b := prefix.Addr().As4()
	for o := 250; o >= 200; o-- {
		b[3] = byte(o)
		cand := netip.AddrFrom4(b)
		if cand == device || slices.Contains(avoid, cand.String()) {
			continue
		}
		return cand, true
	}
	return netip.Addr{}, false
}
