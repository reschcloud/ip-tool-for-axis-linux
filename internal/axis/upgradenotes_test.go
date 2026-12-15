// SPDX-FileCopyrightText: 2026 Michael Resch
// SPDX-License-Identifier: EUPL-1.2

package axis

import (
	"strings"
	"testing"
)

func TestUpgradeNotes(t *testing.T) {
	v := func(s string) FWVersion { x, _ := ParseFWVersion(s); return x }
	titles := func(ns []UpgradeNote) string {
		var s []string
		for _, n := range ns {
			s = append(s, n.Title)
		}
		return strings.Join(s, " | ")
	}
	tests := []struct {
		cur, target string
		want        []string // substrings of the titles, in order
	}{
		{"11.11.150", "11.11.160", nil},
		{"12.5.56", "12.11.70", nil},
		{"11.11.150", "12.11.70", []string{"AXIS OS 12"}},
		{"11.2.10", "12.6.85", []string{"LTS 2024 (11.11)", "AXIS OS 12"}},
		{"10.12.200", "12.6.85", []string{"LTS 2024 (11.11)", "AXIS OS 12"}},
		{"12.11.70", "13.1.20", []string{"AXIS OS 13"}},
		{"12.8.10", "13.1.20", []string{"LTS 2026 (12.11)", "AXIS OS 13"}},
		{"11.11.150", "13.1.20", []string{"LTS 2026 (12.11)", "AXIS OS 12", "AXIS OS 13"}},
		{"9.80.49", "10.12.200", nil},
		{"12.11.70", "12.11.60", nil},
	}
	for _, tt := range tests {
		got := UpgradeNotes(v(tt.cur), v(tt.target))
		if len(got) != len(tt.want) {
			t.Errorf("%s → %s: %q", tt.cur, tt.target, titles(got))
			continue
		}
		for i, w := range tt.want {
			if !strings.Contains(got[i].Title, w) || !strings.HasPrefix(got[i].URL, AxisOSNotesURL) {
				t.Errorf("%s → %s: note %d = %q, want %q", tt.cur, tt.target, i, got[i].Title, w)
			}
		}
	}
	if UpgradeNotes(nil, v("12.1.1")) != nil {
		t.Error("unknown current version must not warn")
	}
}
