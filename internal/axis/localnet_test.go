// SPDX-FileCopyrightText: 2026 Michael Resch
// SPDX-License-Identifier: EUPL-1.2

package axis

import (
	"net"
	"net/netip"
	"testing"
)

func TestIsRemoteIP(t *testing.T) {
	if remote, known := IsRemoteIP("127.0.0.1"); !known || remote {
		t.Fatalf("loopback: remote=%v known=%v", remote, known)
	}
	if remote, known := IsRemoteIP("fe80::1%eth0"); !known || remote {
		t.Fatalf("link-local: remote=%v known=%v", remote, known)
	}
	if _, known := IsRemoteIP("not-an-ip"); known {
		t.Fatal("hostname reported as known")
	}
	// an address of a local interface must be local
	ifs, err := net.Interfaces()
	if err == nil {
		for _, ifc := range ifs {
			addrs, _ := ifc.Addrs()
			for _, ad := range addrs {
				if n, ok := ad.(*net.IPNet); ok {
					if remote, known := IsRemoteIP(n.IP.String()); !known || remote {
						t.Fatalf("local interface address %s: remote=%v known=%v", n.IP, remote, known)
					}
					break
				}
			}
		}
	}
	// TEST-NET-3 is not attached to a local interface
	if remote, known := IsRemoteIP("203.0.113.1"); !known || !remote {
		t.Fatalf("TEST-NET: remote=%v known=%v", remote, known)
	}
}

func TestForeignIPv4(t *testing.T) {
	if foreign, known := ForeignIPv4("203.0.113.1"); !known || !foreign {
		t.Fatalf("TEST-NET: foreign=%v known=%v", foreign, known)
	}
	if foreign, known := ForeignIPv4("127.0.0.1"); !known || foreign {
		t.Fatalf("loopback: foreign=%v known=%v", foreign, known)
	}
	if _, known := ForeignIPv4("fe80::1"); known {
		t.Fatal("IPv6 reported as known")
	}
	if _, known := ForeignIPv4("example.local"); known {
		t.Fatal("hostname reported as known")
	}
	// an address of a local interface must not count as foreign
	for _, p := range localIPv4Prefixes(t) {
		if foreign, known := ForeignIPv4(p.Addr().String()); !known || foreign {
			t.Fatalf("local address %s: foreign=%v known=%v", p.Addr(), foreign, known)
		}
	}
}

// localIPv4Prefixes returns the IPv4 prefixes of the test machine (skips if there are none).
func localIPv4Prefixes(t *testing.T) []netip.Prefix {
	t.Helper()
	prefixes, ok := localPrefixes(true)
	if !ok {
		t.Skip("no IPv4 address on this machine")
	}
	return prefixes
}

func TestReachHint(t *testing.T) {
	h, ok := ReachHint("192.0.2.40", "test0", nil)
	if !ok {
		t.Fatal("no hint for a foreign address")
	}
	if got, want := h.Subnet.String(), "192.0.2.0/24"; got != want {
		t.Errorf("Subnet = %q, expected %q", got, want)
	}
	if got, want := h.Address.String(), "192.0.2.250"; got != want {
		t.Errorf("Address = %q, expected %q", got, want)
	}
	if got, want := h.Command, "sudo ip addr add 192.0.2.250/24 dev test0"; got != want {
		t.Errorf("Command = %q, expected %q", got, want)
	}
	if got, want := h.Undo, "sudo ip addr del 192.0.2.250/24 dev test0"; got != want {
		t.Errorf("Undo = %q, expected %q", got, want)
	}
}

func TestReachHintAvoidsUsedAddresses(t *testing.T) {
	h, ok := ReachHint("192.0.2.40", "test0", []string{"192.0.2.250", "192.0.2.249"})
	if !ok {
		t.Fatal("no hint for a foreign address")
	}
	if got, want := h.Address.String(), "192.0.2.248"; got != want {
		t.Errorf("Address = %q, expected %q (250 and 249 are in use)", got, want)
	}
	// the camera's own address is never suggested
	h, ok = ReachHint("192.0.2.250", "test0", nil)
	if !ok {
		t.Fatal("no hint for a foreign address")
	}
	if h.Address.String() == "192.0.2.250" {
		t.Error("the device's own address was suggested")
	}
}

func TestReachHintLocalAddress(t *testing.T) {
	for _, p := range localIPv4Prefixes(t) {
		if _, ok := ReachHint(p.Addr().String(), "", nil); ok {
			t.Fatalf("hint for local address %s", p.Addr())
		}
	}
	if _, ok := ReachHint("fe80::1", "test0", nil); ok {
		t.Error("hint for an IPv6 address")
	}
	if _, ok := ReachHint("", "test0", nil); ok {
		t.Error("hint for an empty address")
	}
}

func TestReachHintWithoutInterface(t *testing.T) {
	// Without a hint the interface comes from the route lookup.
	h, ok := ReachHint("198.51.100.7", "", nil)
	if !ok {
		t.Fatal("no hint for a foreign address")
	}
	if h.Iface == "" {
		t.Skip("no outgoing interface on this machine")
	}
	if h.Command == "" {
		t.Error("command missing although an interface was found")
	}
}

func TestNoRoute(t *testing.T) {
	foreign := Device{IP: "192.0.2.40", Source: SourceMDNS}
	if flag, known := noRoute(foreign, false); !known || !flag {
		t.Fatalf("discovered but unanswered: flag=%v known=%v", flag, known)
	}
	// an answer proves the classification wrong (e.g. routed after all)
	if flag, known := noRoute(foreign, true); !known || flag {
		t.Fatalf("reachable: flag=%v known=%v", flag, known)
	}
	// manual entries may be routed: never claim "different subnet"
	manual := foreign
	manual.Source = SourceManual
	if flag, known := noRoute(manual, false); known || flag {
		t.Fatalf("manual device: flag=%v known=%v", flag, known)
	}
	// a discovered device in a local network is not a subnet problem
	for _, p := range localIPv4Prefixes(t) {
		local := Device{IP: p.Addr().String(), Source: SourceSSDP}
		if flag, known := noRoute(local, false); !known || flag {
			t.Fatalf("local address %s: flag=%v known=%v", p.Addr(), flag, known)
		}
	}
}

func TestReachHintLinkLocal(t *testing.T) {
	// 169.254.0.0/16 is link-local by definition: one address covers all such cameras.
	h, ok := ReachHint("169.254.66.206", "test0", nil)
	if !ok {
		t.Fatal("no hint for a link-local address")
	}
	if got, want := h.Subnet.String(), "169.254.0.0/16"; got != want {
		t.Errorf("Subnet = %q, expected %q", got, want)
	}
	if got, want := h.CIDR(), h.Address.String()+"/16"; got != want {
		t.Errorf("CIDR = %q, expected %q", got, want)
	}
	if got, want := h.Command, "sudo ip addr add "+h.CIDR()+" dev test0"; got != want {
		t.Errorf("Command = %q, expected %q", got, want)
	}
}
