// SPDX-FileCopyrightText: 2026 Michael Resch
// SPDX-License-Identifier: EUPL-1.2

package axis

import (
	"context"
	"fmt"
	"net"
	"net/http/httptest"
	"testing"
)

// dualFake starts two fake cameras on the same port: one on IPv4 loopback, one on IPv6
// loopback. They answer with different serial numbers, so a test can see which one was used.
func dualFake(t *testing.T, ipv6TLS bool) (port int, closeIPv6 func()) {
	t.Helper()
	l4, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port = l4.Addr().(*net.TCPAddr).Port
	l6, err := net.Listen("tcp6", fmt.Sprintf("[::1]:%d", port))
	if err != nil {
		l4.Close()
		t.Skipf("no IPv6 loopback: %v", err)
	}
	f4, f6 := newFake(), newFake()
	f4.serial, f6.serial = "ACCC8E000004", "ACCC8E000006"

	srv4 := httptest.NewUnstartedServer(f4)
	srv4.Listener.Close()
	srv4.Listener = l4
	srv4.Start()
	t.Cleanup(srv4.Close)

	srv6 := httptest.NewUnstartedServer(f6)
	srv6.Listener.Close()
	srv6.Listener = l6
	if ipv6TLS {
		srv6.StartTLS() // self-signed, like the cameras
	} else {
		srv6.Start()
	}
	t.Cleanup(srv6.Close)
	return port, srv6.Close
}

// A device with both addresses is reached via IPv6; when IPv6 stops answering, the same
// client falls back to IPv4.
func TestClientPrefersIPv6(t *testing.T) {
	ctx := context.Background()
	port, closeIPv6 := dualFake(t, false)
	c := NewClient("127.0.0.1", port, "", "")
	c.Prefer("::1", "127.0.0.1")

	info, err := c.BasicInfo(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if info.Serial != "ACCC8E000006" {
		t.Errorf("serial = %q, expected the IPv6 camera", info.Serial)
	}
	if got := c.dialTargets(); len(got) != 2 || got[0] != "::1" {
		t.Errorf("dialTargets after IPv6 = %v", got)
	}
	// the live view shows the address family that is actually used
	if got := c.RemoteHost(); got != "::1" {
		t.Errorf("RemoteHost = %q, expected %q", got, "::1")
	}

	closeIPv6()
	c.hc.CloseIdleConnections() // don't reuse a pooled connection the closed server owned
	info, err = c.BasicInfo(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if info.Serial != "ACCC8E000004" {
		t.Errorf("serial = %q, expected the IPv4 camera", info.Serial)
	}
	if got := c.RemoteHost(); got != "127.0.0.1" {
		t.Errorf("RemoteHost = %q, expected %q", got, "127.0.0.1")
	}
}

// The HTTPS probe uses the same IPv6-first dialing.
func TestProbeHTTPSPrefersIPv6(t *testing.T) {
	port, _ := dualFake(t, true) // HTTPS on ::1, HTTP on 127.0.0.1
	resetScheme(t, port)
	c := NewClient("127.0.0.1", 1, "", "") // HTTP port points nowhere
	c.Prefer("::1", "127.0.0.1")
	if !c.Secure(context.Background()) {
		t.Error("HTTPS via IPv6 not detected")
	}
}

func TestEndpoints(t *testing.T) {
	// no IPv6 known: nothing to prefer
	if got := (Device{IP: "10.0.0.5"}).Endpoints(); got != nil {
		t.Errorf("IPv4 only: %v", got)
	}
	// the device is reached via IPv6 anyway
	if got := (Device{IP: "2001:db8::5", IPv6: []string{"2001:db8::5"}}).Endpoints(); got != nil {
		t.Errorf("IPv6 only: %v", got)
	}
	// hostname: the IPv6 address first, then the resolved IPv4, then the hostname
	d := Device{IP: "cam.local", ResolvedIPv4: "10.0.0.5", IPv6: []string{"2001:db8::5"}}
	got := d.Endpoints()
	want := []string{"2001:db8::5", "10.0.0.5", "cam.local"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Fatalf("hostname: %v, expected %v", got, want)
	}
	// link-local IPv6 needs the zone for dialing
	d = Device{IP: "10.0.0.5", Iface: "eth0", IPv6: []string{"fe80::1"}}
	if got := d.Endpoints(); len(got) != 2 || got[0] != "fe80::1%eth0" || got[1] != "10.0.0.5" {
		t.Errorf("link-local: %v", got)
	}
}

// A single link-local address (no IPv4) is dialed with its zone, as before.
func TestClientLinkLocalZone(t *testing.T) {
	c := NewClient("fe80::1%eth0", 80, "", "")
	if c.urlHost() != "fe80::1" {
		t.Errorf("urlHost = %q", c.urlHost())
	}
	if got := c.dialTargets(); len(got) != 1 || got[0] != "fe80::1%eth0" {
		t.Errorf("dialTargets = %v", got)
	}
}
