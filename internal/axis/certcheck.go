// SPDX-FileCopyrightText: 2026 Michael Resch
// SPDX-License-Identifier: EUPL-1.2

package axis

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The certificate check is for display only (ADR 0015): it tells whether a device's HTTPS
// certificate is trusted by the system and valid for its host name. Connections themselves
// keep accepting any certificate (ADR 0005, tlsConfig).

const certTTL = time.Minute

var (
	certMu    sync.Mutex
	certCache = map[string]certEntry{}
	// certRoots are the trusted roots; nil = the system trust store (tests replace it).
	certRoots *x509.CertPool
)

type certEntry struct {
	valid bool
	at    time.Time
}

// CertificateValid connects to addr:port with name as SNI and verifies the certificate chain
// against the system roots and name. known is false if no TLS handshake was possible (the
// result is then not cached). Results are cached per address, port and name for a minute.
func CertificateValid(ctx context.Context, addr string, port int, name string) (valid, known bool) {
	if addr == "" || name == "" {
		return false, false
	}
	key := addr + "|" + strconv.Itoa(port) + "|" + strings.ToLower(name)
	certMu.Lock()
	e, ok := certCache[key]
	certMu.Unlock()
	if ok && time.Since(e.at) < certTTL {
		return e.valid, true
	}
	d := &tls.Dialer{NetDialer: &net.Dialer{Timeout: 3 * time.Second},
		Config: &tls.Config{ServerName: name, InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(addr, strconv.Itoa(port)))
	if err != nil {
		return false, false
	}
	certs := conn.(*tls.Conn).ConnectionState().PeerCertificates
	conn.Close()
	if len(certs) == 0 {
		return false, false
	}
	inter := x509.NewCertPool()
	for _, c := range certs[1:] {
		inter.AddCert(c)
	}
	_, err = certs[0].Verify(x509.VerifyOptions{DNSName: name, Intermediates: inter, Roots: certRoots})
	valid = err == nil
	certMu.Lock()
	certCache[key] = certEntry{valid: valid, at: time.Now()}
	certMu.Unlock()
	return valid, true
}
