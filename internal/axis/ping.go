// SPDX-FileCopyrightText: 2026 Michael Resch
// SPDX-License-Identifier: EUPL-1.2

package axis

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"
)

// Ping sends an ICMP echo to addr (IPv4, IPv6, link-local with zone "fe80::1%eth0") and
// returns the round-trip time. Uses unprivileged ICMP sockets (net.ipv4.ping_group_range,
// also applies to IPv6); the kernel assigns the identifier and delivers only matching replies.
// If the kernel refuses them (the user's group is outside ping_group_range, the default on
// Ubuntu/Mint), the system ping binary is used instead: it has CAP_NET_RAW there.
func Ping(addr string, timeout time.Duration) (time.Duration, error) {
	a, err := netip.ParseAddr(addr)
	if err != nil {
		return 0, err
	}
	if icmpDenied.Load() {
		return systemPing(a, timeout)
	}
	rtt, err := socketPing(a, timeout)
	if denied(err) {
		icmpDenied.Store(true)
		return systemPing(a, timeout)
	}
	return rtt, err
}

// icmpDenied: unprivileged ICMP sockets were refused once; use the system ping from then on.
var icmpDenied atomic.Bool

func denied(err error) bool {
	return errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM)
}

func socketPing(a netip.Addr, timeout time.Duration) (time.Duration, error) {
	family, proto, reqType, replyType := syscall.AF_INET, syscall.IPPROTO_ICMP, byte(8), byte(0)
	if a.Is6() && !a.Is4In6() {
		family, proto, reqType, replyType = syscall.AF_INET6, syscall.IPPROTO_ICMPV6, 128, 129
	}
	fd, err := syscall.Socket(family, syscall.SOCK_DGRAM|syscall.SOCK_CLOEXEC, proto)
	if err != nil {
		return 0, err
	}
	f := os.NewFile(uintptr(fd), "icmp")
	pc, err := net.FilePacketConn(f) // duplicates fd
	f.Close()
	if err != nil {
		return 0, err
	}
	defer pc.Close()

	seq := uint16(pingSeq.Add(1))
	msg := []byte{reqType, 0, 0, 0, 0, 0, byte(seq >> 8), byte(seq), 'a', 'x', 'i', 's'}
	dst := &net.UDPAddr{IP: a.AsSlice(), Zone: a.Zone()}
	start := time.Now()
	pc.SetDeadline(start.Add(timeout))
	if _, err := pc.WriteTo(msg, dst); err != nil {
		return 0, err
	}
	buf := make([]byte, 1500)
	for {
		n, _, err := pc.ReadFrom(buf)
		if err != nil {
			return 0, err
		}
		if n >= 8 && buf[0] == replyType && uint16(buf[6])<<8|uint16(buf[7]) == seq {
			return time.Since(start), nil
		}
	}
}

var pingSeq atomic.Uint32

// errNoReply is the timeout error of systemPing.
type errNoReply struct{}

func (errNoReply) Error() string   { return "no ping reply" }
func (errNoReply) Timeout() bool   { return true }
func (errNoReply) Temporary() bool { return true }

var pingTimeRe = regexp.MustCompile(`time[=<]([0-9.]+) ?ms`)

// systemPing runs "ping -c 1" (iputils or busybox) and parses the round-trip time.
func systemPing(a netip.Addr, timeout time.Duration) (time.Duration, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	args := []string{"-n", "-c", "1", "-W", "1"} // the context enforces the real timeout
	if a.Is6() && !a.Is4In6() {
		args = append(args, "-6")
	} else {
		args = append(args, "-4")
	}
	cmd := exec.CommandContext(ctx, "ping", append(args, a.String())...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	cmd.WaitDelay = 100 * time.Millisecond
	start := time.Now()
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return 0, errNoReply{}
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() == 1 { // iputils/busybox: no reply
		return 0, errNoReply{}
	}
	if err != nil {
		return 0, err
	}
	if m := pingTimeRe.FindSubmatch(out); m != nil {
		if ms, perr := strconv.ParseFloat(string(m[1]), 64); perr == nil {
			return time.Duration(ms * float64(time.Millisecond)), nil
		}
	}
	return time.Since(start), nil
}

// IsTimeout: err means "no reply" (and not, say, "ping not permitted").
func IsTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}
