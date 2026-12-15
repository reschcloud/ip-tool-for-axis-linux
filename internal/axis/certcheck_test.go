// SPDX-FileCopyrightText: 2026 Michael Resch
// SPDX-License-Identifier: EUPL-1.2

package axis

import (
	"context"
	"crypto/x509"
	"errors"
	"net"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestWebLink(t *testing.T) {
	yes, no := true, false
	d := Device{IP: "192.168.1.20", Hostname: "axis-accc8e000001", HTTPS: &yes,
		IPv6: []string{"fe80::2c4:ccff:fe00:1"}, Iface: "eth0", Serial: "ACCC8E000001"}
	for _, tc := range []struct {
		via      WebVia
		url      string
		copyOnly bool
	}{
		{ViaHostname, "https://axis-accc8e000001.local/", false},
		{ViaIPv4, "https://192.168.1.20/", false},
		{ViaIPv6, "https://[fe80::2c4:ccff:fe00:1%25eth0]/", true},
	} {
		if url, cp := d.WebLink(tc.via); url != tc.url || cp != tc.copyOnly {
			t.Errorf("WebLink(%d) = %q, %v; want %q, %v", tc.via, url, cp, tc.url, tc.copyOnly)
		}
	}

	g := Device{IP: "2001:db8::5", Port: 8080, HTTPS: &no, IPv6: []string{"2001:db8::5"}}
	if url, cp := g.WebLink(ViaIPv6); url != "http://[2001:db8::5]:8080/" || cp {
		t.Errorf("global IPv6 = %q, %v", url, cp)
	}
	if url, _ := g.WebLink(ViaHostname); url != "" {
		t.Errorf("no host name: %q", url)
	}

	// a host name entered manually is used as is, one with a dot too
	if h := (Device{IP: "cam.example.com", Hostname: "axis-accc8e000001"}).WebHostname(); h != "cam.example.com" {
		t.Errorf("manual host name: %q", h)
	}
	if h := (Device{IP: "192.168.1.20", Hostname: "cam.example.com"}).WebHostname(); h != "cam.example.com" {
		t.Errorf("host name with domain: %q", h)
	}
	// a manual URL's scheme and port win
	m := Device{IP: "192.168.1.20", Scheme: "https", HTTPSPort: 8443, Hostname: "cam"}
	if url, _ := m.WebLink(ViaHostname); url != "https://cam.local:8443/" {
		t.Errorf("manual URL: %q", url)
	}
}

func TestCertificateValid(t *testing.T) {
	srv := httptest.NewTLSServer(&fakeCamera{})
	t.Cleanup(srv.Close)
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "https://"))
	p, _ := strconv.Atoi(port)
	t.Cleanup(func() {
		certMu.Lock()
		certCache = map[string]certEntry{}
		certRoots = nil
		certMu.Unlock()
	})
	ctx := context.Background()

	// self-signed: not trusted by the system
	if v, k := CertificateValid(ctx, "127.0.0.1", p, "example.com"); v || !k {
		t.Fatalf("self-signed = %v, %v", v, k)
	}
	// trusted (like a company CA in the system store), but only for its name
	certMu.Lock()
	certCache = map[string]certEntry{}
	certRoots = x509.NewCertPool()
	certRoots.AddCert(srv.Certificate())
	certMu.Unlock()
	if v, _ := CertificateValid(ctx, "127.0.0.1", p, "example.com"); !v {
		t.Fatal("trusted certificate for its name not valid")
	}
	if v, _ := CertificateValid(ctx, "127.0.0.1", p, "camera.example.org"); v {
		t.Fatal("certificate valid for a foreign name")
	}
	// nothing listening: unknown
	if _, k := CertificateValid(ctx, "127.0.0.1", closedPort(t), "example.com"); k {
		t.Fatal("closed port reported as known")
	}
}

// The fake camera's self-signed certificate on a device addressed by name: HTTPS, grey lock.
func TestEnrichCertValid(t *testing.T) {
	srv := httptest.NewTLSServer(&fakeCamera{users: map[string]string{"root": "pass"}})
	t.Cleanup(srv.Close)
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "https://"))
	p, _ := strconv.Atoi(port)
	resetScheme(t, p)

	for _, tc := range []struct{ ip, host string }{{"localhost", ""}, {"127.0.0.1", ""}} {
		got := make(chan Device, 1)
		d := &discoverer{ctx: context.Background(), found: func(dev Device) { got <- dev }}
		d.enrich(Device{IP: tc.ip, Port: closedPort(t), Source: SourceManual})
		dev := <-got
		if dev.HTTPS == nil || !*dev.HTTPS {
			t.Fatalf("%s: HTTPS = %v", tc.ip, dev.HTTPS)
		}
		if dev.CertValid == nil || *dev.CertValid {
			t.Fatalf("%s: CertValid = %v, want false", tc.ip, dev.CertValid)
		}
	}
}

func TestRepeatWarn(t *testing.T) {
	var got []string
	r := &repeatWarn{warn: func(err error) { got = append(got, err.Error()) }}
	a, b := errors.New("a"), errors.New("b")
	for _, err := range []error{a, a, a, b, b, nil, b, a} {
		r.report(err)
	}
	if strings.Join(got, ",") != "a,b,b,a" {
		t.Fatalf("warnings = %v", got)
	}
}

func closedPort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := l.Addr().(*net.TCPAddr).Port
	l.Close()
	return p
}
