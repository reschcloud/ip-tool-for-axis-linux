// SPDX-FileCopyrightText: 2026 Michael Resch
// SPDX-License-Identifier: EUPL-1.2

package axis

import (
	"errors"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestMergeReplacesDNSResults(t *testing.T) {
	d := Device{IP: "cam.local"}
	d.Merge(Device{IP: "cam.local", ResolveKnown: true, ResolvedIPv4: "10.0.0.5",
		IPv6: []string{"2001:db8::5"}, Iface: "eth0"})
	d.Merge(Device{IP: "cam.local", ResolveKnown: true, ResolveFailed: true})
	if d.ResolvedIPv4 != "" || len(d.IPv6) != 0 || d.Iface != "" {
		t.Fatalf("stale DNS result kept: %+v", d)
	}
	d.Merge(Device{IP: "cam.local", ResolveKnown: true, ResolvedIPv4: "10.0.0.6",
		IPv6: []string{"2001:db8::6"}, Iface: "eth1"})
	if d.ResolvedIPv4 != "10.0.0.6" || len(d.IPv6) != 1 || d.IPv6[0] != "2001:db8::6" || d.Iface != "eth1" {
		t.Fatalf("DNS result not replaced: %+v", d)
	}
}

func TestNetworkValidationRejectsUnsafeAddresses(t *testing.T) {
	bad := []NetworkConfig{
		{Address: "192.168.1.255", Prefix: 24, HostnameFromDHCP: true},
		{Address: "192.168.1.0", Prefix: 24, HostnameFromDHCP: true},
		{Address: "192.168.1.10", Prefix: 24, Gateway: "192.168.1.10", HostnameFromDHCP: true},
		{Address: "192.168.1.10", Prefix: 24, Gateway: "192.168.1.255", HostnameFromDHCP: true},
		{DHCP: true, HostnameFromDHCP: true, DNS: []string{"not-an-ip"}},
		{DHCP: true, HostnameFromDHCP: true, DNS: []string{"224.0.0.1"}},
	}
	for _, c := range bad {
		if err := c.Validate(); err == nil {
			t.Errorf("accepted unsafe config: %+v", c)
		}
	}
	ok := NetworkConfig{Address: "192.168.1.10", Prefix: 24, Gateway: "192.168.1.1",
		HostnameFromDHCP: true, DNS: []string{"192.168.1.1"}}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestBatchUsesResolvedIPv4(t *testing.T) {
	devs := []Device{dev("ACCC8E000001", "169.254.0.1"), dev("ACCC8E000002", "169.254.0.2")}
	other := Device{Serial: "B8A44F000009", IP: "camera.local", ResolvedIPv4: "10.0.0.11", Online: true}
	s := BatchSettings{SetNetwork: true, StartIP: "10.0.0.10", Prefix: 24}
	as, err := PlanBatch(devs, s, append(devs, other))
	if err != nil {
		t.Fatal(err)
	}
	if as[0].IP != "10.0.0.10" || as[1].IP != "10.0.0.12" {
		t.Fatalf("resolved IPv4 conflict not respected: %+v", as)
	}
}

func TestValidateBatchSettingsBeforeRun(t *testing.T) {
	bad := BatchSettings{SetNetwork: true, StartIP: "10.0.0.10", Prefix: 24, Gateway: "10.0.0.255"}
	if err := ValidateBatchSettings(bad); err == nil {
		t.Fatal("invalid batch gateway accepted")
	}
	d := dev("ACCC8E000001", "10.0.0.10")
	as := []Assignment{{Device: d, IP: "10.0.0.10"}}
	res := RunBatch(t.Context(), as, bad, func(BatchEvent) {})
	if len(res) != 1 || res[0].Err == nil || !strings.Contains(res[0].Err.Error(), "gateway") {
		t.Fatalf("RunBatch did not report validation error: %+v", res)
	}
}

func TestIgnoreDisconnectWriteError(t *testing.T) {
	err := ignoreDisconnect(&net.OpError{Op: "write", Err: errors.New("reset")})
	if err == nil {
		t.Fatal("write error treated as success")
	}
}

func TestDiscoveryTrackRekeysSerial(t *testing.T) {
	d := &discoverer{targets: map[string]*target{}}
	d.track(Device{IP: "10.0.0.5", Port: 80, Online: true})
	d.track(Device{Serial: "ACCC8E000001", IP: "10.0.0.5", Port: 80, Online: true, Hostname: "cam-1"})
	if _, ok := d.targets["10.0.0.5"]; ok {
		t.Fatal("address key not removed after serial discovery")
	}
	tg := d.targets["ACCC8E000001"]
	if tg == nil || tg.serial != "ACCC8E000001" || tg.hostname != "cam-1" {
		t.Fatalf("target = %+v", tg)
	}
}

func TestReadMJPEGRejectsOverlongHeader(t *testing.T) {
	body := "--bound\r\n" + strings.Repeat("x", maxStreamLine+1) + "\r\n\r\n"
	err := readMJPEG(t.Context(), "multipart/x-mixed-replace; boundary=bound", strings.NewReader(body), func([]byte) {})
	if err == nil || !strings.Contains(err.Error(), "line too large") {
		t.Fatalf("overlong header accepted: %v", err)
	}
}

func TestForwarderCloseReleasesActiveConnection(t *testing.T) {
	srv, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip(err)
	}
	defer srv.Close()
	go func() {
		c, err := srv.Accept()
		if err == nil {
			defer c.Close()
			buf := make([]byte, 1)
			c.Read(buf) // wait until the forwarded client is closed
		}
	}()
	_, port, _ := net.SplitHostPort(srv.Addr().String())
	p, _ := strconv.Atoi(port)
	f := NewForwarder()
	local, err := f.Local("127.0.0.1", p)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.Dial("tcp", local)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	buf := make([]byte, 1)
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := conn.Read(buf); err == nil {
		t.Fatal("active forwarded connection survived Close")
	}
	conn.Close()
	if _, err := f.Local("127.0.0.1", p); err == nil {
		t.Fatal("closed forwarder accepted a new target")
	}
}
