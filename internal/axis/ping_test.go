// SPDX-FileCopyrightText: 2026 Michael Resch
// SPDX-License-Identifier: EUPL-1.2

package axis

import (
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Without unprivileged ICMP sockets (Ubuntu/Mint default), the system ping is used: its
// round-trip time is parsed, exit status 1 and a hang count as "no reply".
func TestSystemPing(t *testing.T) {
	dir := t.TempDir()
	script := `#!/bin/sh
for a; do last=$a; done
case $last in
192.0.2.1) echo "64 bytes from 192.0.2.1: icmp_seq=1 ttl=64 time=1.25 ms"; exit 0 ;;
192.0.2.2) exit 1 ;;
192.0.2.3) exec sleep 5 ;;
2001:db8::1) case " $* " in *" -6 "*) echo "time=3 ms"; exit 0 ;; esac; exit 2 ;;
*) echo "ping: unknown host" >&2; exit 2 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "ping"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	rtt, err := systemPing(netip.MustParseAddr("192.0.2.1"), time.Second)
	if err != nil || rtt != 1250*time.Microsecond {
		t.Fatalf("reply: rtt=%v err=%v", rtt, err)
	}
	if rtt, err := systemPing(netip.MustParseAddr("2001:db8::1"), time.Second); err != nil || rtt != 3*time.Millisecond {
		t.Fatalf("IPv6: rtt=%v err=%v", rtt, err)
	}
	if _, err := systemPing(netip.MustParseAddr("192.0.2.2"), time.Second); !IsTimeout(err) {
		t.Fatalf("exit 1: want timeout, got %v", err)
	}
	start := time.Now()
	if _, err := systemPing(netip.MustParseAddr("192.0.2.3"), 200*time.Millisecond); !IsTimeout(err) {
		t.Fatalf("hang: want timeout, got %v", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("hang not cut off by the timeout: %v", d)
	}
	if _, err := systemPing(netip.MustParseAddr("192.0.2.9"), time.Second); err == nil || IsTimeout(err) {
		t.Fatalf("exit 2: want a non-timeout error, got %v", err)
	}
}
