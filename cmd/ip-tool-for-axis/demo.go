// SPDX-FileCopyrightText: 2026 Michael Resch
// SPDX-License-Identifier: EUPL-1.2

package main

import (
	"context"
	"os"
	"time"

	"ip-tool-for-axis/internal/axis"
)

// Demo mode (developer feature, IP_TOOL_FOR_AXIS_DEMO=1): the list shows made-up cameras
// instead of discovering real ones, so screenshots contain no real host names, serial numbers
// or addresses. Nothing is sent to the network and no settings are written.

func demoMode() bool { return os.Getenv("IP_TOOL_FOR_AXIS_DEMO") != "" }

// demoManual is the manual entry the demo shows with the "M" badge.
const demoManual = "cam-gate.example.com"

func demoDevices() []axis.Device {
	now := time.Now()
	seen := now.Add(24 * time.Hour) // never expires while the demo runs
	yes, no := true, false
	ms := func(f float64) time.Duration { return time.Duration(f * float64(time.Millisecond)) }
	base := func(d axis.Device) axis.Device {
		d.Online, d.Enriched, d.Pingable = true, true, true
		d.LastSeen, d.PingAt = seen, now
		d.RemoteIPv4Known = true
		if d.NeedsSetup == nil {
			d.NeedsSetup = &no
		}
		d.Locked = &no
		return d
	}
	return []axis.Device{
		base(axis.Device{Serial: "ACCC8E000001", IP: "192.168.1.21", Hostname: "axis-accc8e000001",
			Model: "AXIS P3265-LVE Dome Camera", Firmware: "11.11.73", Iface: "eth0",
			IPv6: []string{"fe80::aecc:8eff:fe00:1"}, RemoteIPv6Known: true,
			Ping: ms(0.4), PingAddr: "192.168.1.21", HTTPS: &yes, CertValid: &no,
			Unlocked: true, Source: axis.SourceMDNS}),
		base(axis.Device{Serial: "ACCC8E000002", IP: "192.168.1.22", Hostname: "axis-accc8e000002",
			Model: "AXIS Q6135-LE PTZ Camera", Firmware: "12.2.62", Iface: "eth0",
			IPv6: []string{"fe80::aecc:8eff:fe00:2"}, RemoteIPv6Known: true,
			Ping: ms(0.6), PingAddr: "192.168.1.22", HTTPS: &yes, CertValid: &no,
			Source: axis.SourceMDNS}),
		base(axis.Device{Serial: "B8A44F000003", IP: "192.168.1.23", Hostname: "axis-b8a44f000003",
			Model: "AXIS M3086-V Dome Camera", Firmware: "12.2.62", Iface: "eth0",
			IPv6: []string{"fe80::baa4:4fff:fe00:3"}, RemoteIPv6Known: true,
			Ping: ms(0.5), PingAddr: "192.168.1.23", HTTPS: &yes, CertValid: &no,
			NeedsSetup: &yes, Source: axis.SourceMDNS}),
		base(axis.Device{Serial: "ACCC8E000004", IP: demoManual, Hostname: demoManual,
			ResolvedIPv4: "10.20.0.15", Model: "AXIS Q1656-LE Box Camera", Firmware: "12.2.62",
			Iface: "eth0", IPv6: []string{"2001:db8:20::15"}, RemoteIPv4: true,
			RemoteIPv6: true, RemoteIPv6Known: true, Ping: ms(12.3), PingAddr: "10.20.0.15",
			HTTPS: &yes, CertValid: &yes, Unlocked: true, Source: axis.SourceManual}),
		{Serial: "E82725000005", IP: "192.168.0.90", Hostname: "axis-e82725000005",
			Model: "AXIS P1468-LE Bullet Camera", Iface: "eth0", Online: true, Enriched: true,
			LastSeen: seen, NoRouteIPv4: true, NoRouteIPv4Known: true, Source: axis.SourceMDNS},
	}
}

// loadDemo fills the list with the demo cameras.
func (w *window) loadDemo() {
	w.manual = []string{demoManual}
	fwHints["AXIS P3265-LVE Dome Camera|11.11.73"] = "11.11.135"
	for _, d := range demoDevices() {
		w.onDevice(context.Background(), d)
	}
}
