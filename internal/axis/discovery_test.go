// SPDX-FileCopyrightText: 2026 Michael Resch
// SPDX-License-Identifier: EUPL-1.2

package axis

import (
	"context"
	"net/netip"
	"slices"
	"syscall"
	"testing"
	"time"
)

// Hostnames are resolved in the background for ping, IPv4/IPv6 display and interface.
func TestResolveForPing(t *testing.T) {
	d := &discoverer{ctx: context.Background(), targets: map[string]*target{
		"localhost": {ip: "localhost"},
	}}
	d.resolve("localhost", "localhost")
	tg := d.targets["localhost"]
	if tg.resolving {
		t.Fatal("resolve flag still set")
	}
	if tg.resolvedAt.IsZero() {
		t.Fatal("lookup did not finish")
	}
	if tg.resolvedIPv4 == "" {
		t.Skip("localhost does not resolve in this environment")
	}
	if _, err := netip.ParseAddr(tg.resolvedIPv4); err != nil {
		t.Fatalf("resolvedIPv4 = %q", tg.resolvedIPv4)
	}
	if !slices.Contains(tg.pingIPs, tg.resolvedIPv4) || tg.pingIPs[0] != tg.resolvedIPv4 {
		t.Fatalf("pingIPs = %v, IPv4 = %q", tg.pingIPs, tg.resolvedIPv4)
	}
	if tg.iface == "" {
		t.Fatal("interface not determined")
	}
	if time.Since(tg.resolvedAt) > time.Minute {
		t.Fatal("resolvedAt is not current")
	}
}

type testTimeout struct{}

func (testTimeout) Error() string   { return "timeout" }
func (testTimeout) Timeout() bool   { return true }
func (testTimeout) Temporary() bool { return true }

// IPv4 is tried first; on timeout the next candidate (IPv6) is used.
func TestPingFallback(t *testing.T) {
	old := pingFn
	t.Cleanup(func() { pingFn = old })

	tests := []struct {
		name    string
		cands   []string
		ok      map[string]bool // addresses that reply
		used    string
		noReply bool
		err     bool
	}{
		{"v4 replies", []string{"10.0.0.1", "2001:db8::1"}, map[string]bool{"10.0.0.1": true},
			"10.0.0.1", false, false},
		{"v4 timeout, v6 replies", []string{"10.0.0.1", "2001:db8::1"}, map[string]bool{"2001:db8::1": true},
			"2001:db8::1", false, false},
		{"all timeout", []string{"10.0.0.1", "2001:db8::1"}, nil,
			"10.0.0.1, 2001:db8::1", true, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pingFn = func(addr string, _ time.Duration) (time.Duration, error) {
				if tt.ok[addr] {
					return 5 * time.Millisecond, nil
				}
				return 0, testTimeout{}
			}
			_, used, noReply, err := pingAny(tt.cands, 100*time.Millisecond)
			if used != tt.used || noReply != tt.noReply || (err != nil) != tt.err {
				t.Fatalf("used=%q noReply=%v err=%v", used, noReply, err)
			}
		})
	}
}

// If ping is not permitted at all, the resolved addresses of a hostname are still reported
// (they used to travel only with a ping result, so manual cameras showed no address).
func TestMonitorReportsAddressesWithoutPing(t *testing.T) {
	old := pingFn
	t.Cleanup(func() { pingFn = old })
	pingFn = func(string, time.Duration) (time.Duration, error) { return 0, syscall.EACCES }

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := make(chan Device, 4)
	d := &discoverer{ctx: ctx, found: func(dev Device) { got <- dev },
		enriched:  map[string]time.Time{"cam.example:80": time.Now()}, // no VAPIX query
		enriching: map[string]bool{},
		targets: map[string]*target{"cam.example": {ip: "cam.example", online: true,
			pingIPs: []string{"192.0.2.10"}, resolvedIPv4: "192.0.2.10", iface: "eth0",
			resolvedAt: time.Now()}}}
	warned := make(chan error, 1)
	go d.monitor(func(err error) { warned <- err })

	select {
	case dev := <-got:
		if dev.ResolvedIPv4 != "192.0.2.10" || dev.Iface != "eth0" {
			t.Fatalf("addresses missing: %+v", dev)
		}
		if !dev.PingAt.IsZero() || dev.Online {
			t.Fatalf("no ping result expected: PingAt=%v Online=%v", dev.PingAt, dev.Online)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no update without ping")
	}
	select {
	case <-warned:
	case <-time.After(time.Second):
		t.Fatal("no warning about the missing ping")
	}
}
