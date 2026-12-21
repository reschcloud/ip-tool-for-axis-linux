// SPDX-FileCopyrightText: 2026 Michael Resch
// SPDX-License-Identifier: EUPL-1.2

package axis

import (
	"errors"
	"io"
	"net"
	"strconv"
	"sync"
	"time"
)

// Browsers (Firefox, Chrome) can't open a link-local URL with zone
// ("http://[fe80::1%25eth0]/"). The app therefore forwards a local TCP port via the
// correct interface to the device and opens http(s)://127.0.0.1:<port>/.

// Forwarder keeps one local port open per target until Close is called.
type Forwarder struct {
	mu     sync.Mutex
	ls     map[string]net.Listener // target ("[fe80::1%eth0]:443") → local listener
	conns  map[net.Conn]struct{}   // active forwarded connections
	closed bool
}

// NewForwarder creates an empty forwarder.
func NewForwarder() *Forwarder {
	return &Forwarder{ls: map[string]net.Listener{}, conns: map[net.Conn]struct{}{}}
}

// Local returns the local address ("127.0.0.1:41234") for host (IPv6 with zone) and port.
func (f *Forwarder) Local(host string, port int) (string, error) {
	target := net.JoinHostPort(host, strconv.Itoa(port))
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return "", errors.New("forwarder is closed")
	}
	if l, ok := f.ls[target]; ok {
		return l.Addr().String(), nil
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	f.ls[target] = l
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return // closed
			}
			go f.pipe(c, target)
		}
	}()
	return l.Addr().String(), nil
}

// Close stops all forwardings and active connections.
func (f *Forwarder) Close() {
	f.mu.Lock()
	f.closed = true
	for t, l := range f.ls {
		l.Close()
		delete(f.ls, t)
	}
	for c := range f.conns {
		c.Close()
		delete(f.conns, c)
	}
	f.mu.Unlock()
}

func (f *Forwarder) track(c net.Conn) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return false
	}
	f.conns[c] = struct{}{}
	return true
}

func (f *Forwarder) untrack(c net.Conn) {
	f.mu.Lock()
	delete(f.conns, c)
	f.mu.Unlock()
}

const forwardHalfCloseGrace = 10 * time.Second

func (f *Forwarder) pipe(c net.Conn, target string) {
	if !f.track(c) {
		c.Close()
		return
	}
	defer func() {
		f.untrack(c)
		c.Close()
	}()
	r, err := net.DialTimeout("tcp", target, 10*time.Second)
	if err != nil {
		return
	}
	if !f.track(r) {
		r.Close()
		return
	}
	defer func() {
		f.untrack(r)
		r.Close()
	}()
	done := make(chan struct{}, 2)
	cp := func(dst, src net.Conn) {
		io.Copy(dst, src)
		if tc, ok := dst.(*net.TCPConn); ok {
			tc.CloseWrite()
		}
		done <- struct{}{}
	}
	go cp(r, c)
	go cp(c, r)
	<-done
	select {
	case <-done:
	case <-time.After(forwardHalfCloseGrace):
		// A half-open peer must not keep both sockets and goroutines forever.
		c.Close()
		r.Close()
	}
}
