// SPDX-FileCopyrightText: 2026 Michael Resch
// SPDX-License-Identifier: EUPL-1.2

package appupdate

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCheck(t *testing.T) {
	UserAgent = "ip-tool-for-axis/1.2.3"
	for _, tt := range []struct {
		name, installed, body, want string
		status                      int
		wantErr                     bool
	}{
		{name: "newer numerically", installed: "0.9.2", body: `{"tag_name":"v0.10.0"}`, want: "v0.10.0"},
		{name: "newer than snapshot", installed: "0.9.2.5.gabcdef", body: `{"tag_name":"v0.9.3"}`},
		{name: "same version", installed: "0.10.0", body: `{"tag_name":"v0.10.0"}`},
		{name: "same base as snapshot", installed: "0.10.0.5.gabcdef", body: `{"tag_name":"v0.10.0"}`},
		{name: "older release", installed: "0.10.0", body: `{"tag_name":"v0.9.2"}`},
		{name: "draft", installed: "0.9.2", body: `{"tag_name":"v0.10.0","draft":true}`},
		{name: "prerelease", installed: "0.9.2", body: `{"tag_name":"v0.10.0","prerelease":true}`},
		{name: "invalid tag", installed: "0.9.2", body: `{"tag_name":"v0.10.0/other"}`},
		{name: "invalid JSON", installed: "0.9.2", body: `{`, wantErr: true},
		{name: "no stable release", installed: "0.9.2", status: http.StatusNotFound},
		{name: "API failure", installed: "0.9.2", status: http.StatusForbidden, wantErr: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/releases/latest" {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
				}
				// The check sends nothing except the standard headers and app/version.
				if got := r.Header.Get("User-Agent"); got != UserAgent {
					t.Errorf("User-Agent = %q, want %q", got, UserAgent)
				}
				if tt.status != 0 {
					w.WriteHeader(tt.status)
				}
				fmt.Fprint(w, tt.body)
			}))
			defer srv.Close()
			got, err := check(context.Background(), srv.Client(), srv.URL+"/releases/latest", tt.installed)
			if got != tt.want || (err != nil) != tt.wantErr {
				t.Fatalf("check() = %q, %v; want %q, error: %t", got, err, tt.want, tt.wantErr)
			}
		})
	}
}

func TestCheckUnversionedBuildSkipsRequest(t *testing.T) {
	for _, installed := range []string{"dev", "0.9.2.5.gabcdef"} {
		if IsRelease(installed) {
			t.Fatalf("%q reported as release", installed)
		}
		got, err := check(context.Background(), nil, ":invalid URL", installed)
		if got != "" || err != nil {
			t.Fatalf("check(%q) = %q, %v; want no update and no error", installed, got, err)
		}
	}
	if !IsRelease("1.2.3") {
		t.Fatal("1.2.3 not reported as release")
	}
}

func TestDue(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	for _, tt := range []struct {
		name string
		last time.Time
		want bool
	}{
		{name: "never checked", want: true},
		{name: "23 hours ago", last: now.Add(-23 * time.Hour)},
		{name: "exactly 24 hours ago", last: now.Add(-24 * time.Hour), want: true},
		{name: "two days ago", last: now.Add(-48 * time.Hour), want: true},
		{name: "clock went backwards", last: now.Add(2 * time.Hour)},
	} {
		if got := Due(tt.last, now); got != tt.want {
			t.Errorf("%s: Due(%v) = %t, want %t", tt.name, tt.last, got, tt.want)
		}
	}
}
