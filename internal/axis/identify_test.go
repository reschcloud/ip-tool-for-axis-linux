// SPDX-FileCopyrightText: 2026 Michael Resch
// SPDX-License-Identifier: EUPL-1.2

package axis

import (
	"context"
	"errors"
	"net/url"
	"testing"
	"time"
)

func TestIdentifyFindMyDevice(t *testing.T) {
	ctx := context.Background()
	f, host, port := startFake(t)
	f.users["root"] = "geheim123"
	f.findMyDevice = true
	c := NewClient(host, port, "root", "geheim123")
	if err := c.Identify(ctx, 2*time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := c.StopIdentify(ctx); err != nil {
		t.Fatal(err)
	}
	if len(f.findCalls) != 2 || f.findCalls[0]["method"] != "find" || f.findCalls[1]["method"] != "stop" {
		t.Fatalf("calls = %v", f.findCalls)
	}
	// capped to the API limit of 3600 s
	if p := f.findCalls[0]["params"].(map[string]any); p["duration"] != float64(3600) {
		t.Fatalf("duration = %v", p["duration"])
	}
	if len(f.ledQueries) != 0 {
		t.Fatalf("LED fallback used: %v", f.ledQueries)
	}
	if err := NewClient(host, port, "root", "wrong").Identify(ctx, time.Second); !errors.Is(err, ErrAuth) {
		t.Fatalf("wrong password = %v", err)
	}
}

func TestIdentifyLEDFallback(t *testing.T) {
	ctx := context.Background()
	f, host, port := startFake(t)
	f.users["root"] = "geheim123"
	c := NewClient(host, port, "root", "geheim123")
	if err := c.Identify(ctx, IdentifyDuration); err != nil {
		t.Fatal(err)
	}
	if len(f.ledQueries) != 1 {
		t.Fatalf("LED queries = %v", f.ledQueries)
	}
	q, _ := url.ParseQuery(f.ledQueries[0])
	if q.Get("name") != "statusled" || q.Get("color") != "GREEN" || q.Get("duration") != "30" {
		t.Fatalf("query = %v", q)
	}
	if err := c.StopIdentify(ctx); !errors.Is(err, ErrNotSupported) {
		t.Fatalf("StopIdentify = %v", err)
	}
}

func TestPickLED(t *testing.T) {
	for _, tc := range []struct{ in, name, color string }{
		{`<Led><LedName>tallyled</LedName><ColorName>RED</ColorName></Led>`, "tallyled", "RED"},
		{`<Led LedName="frontled"><Color ColorName="AMBER"/></Led><Led LedName="StatusLED"><Color ColorName="GREEN"/></Led>`,
			"StatusLED", "GREEN"},
		{`<Led><LedName>nocolor</LedName></Led>`, "", ""},
		{`garbage`, "", ""},
	} {
		if n, c := pickLED(tc.in); n != tc.name || c != tc.color {
			t.Errorf("pickLED(%q) = %q, %q", tc.in, n, c)
		}
	}
}
