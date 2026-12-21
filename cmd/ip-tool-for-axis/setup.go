// SPDX-FileCopyrightText: 2026 Michael Resch
// SPDX-License-Identifier: EUPL-1.2

package main

import (
	"slices"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"

	"ip-tool-for-axis/internal/axis"
)

// Commissioning: power line frequency, mounting position and IPv6 (like the setup wizard of
// the web interface). The last choice is remembered in the settings.

var (
	freqValues  = []int{50, 60, 0}
	mountValues = []string{axis.MountCeiling, axis.MountWall, axis.MountDesk, ""}
)

// setupRows returns the selection rows, preset with the last choice.
func setupRows() (freq, mount *adw.ComboRow, ipv6 *adw.SwitchRow) {
	cur := savedSetup()
	freq = comboRow("Power line frequency", "50 Hz", "60 Hz", "don't change")
	freq.SetSubtitle("Prevents flicker under artificial light")
	freq.SetSelected(uint(max(0, slices.Index(freqValues, cur.PowerFrequency))))
	mount = comboRow("Mounting position", "Ceiling", "Wall", "Desk", "don't change")
	mount.SetSelected(uint(max(0, slices.Index(mountValues, cur.Mount))))
	ipv6 = adw.NewSwitchRow()
	ipv6.SetTitle("Enable IPv6")
	ipv6.SetSubtitle("Reach the camera via IPv6 (recommended)")
	ipv6.SetActive(cur.IPv6 == nil || *cur.IPv6)
	return freq, mount, ipv6
}

// readSetup reads the selection and remembers it for next time.
func readSetup(freq, mount *adw.ComboRow, ipv6 *adw.SwitchRow) (axis.InitialSetup, error) {
	v6 := ipv6.Active()
	s := axis.InitialSetup{PowerFrequency: freqValues[freq.Selected()], Mount: mountValues[mount.Selected()],
		IPv6: &v6}
	err := updateSettings(func(st *settings) { st.PowerFrequency, st.Mount, st.IPv6 = &s.PowerFrequency, &s.Mount, &v6 })
	return s, err
}

func savedSetup() axis.InitialSetup {
	on := true // IPv6 is enabled unless the user turned it off
	s := axis.InitialSetup{PowerFrequency: 50, Mount: axis.MountCeiling, IPv6: &on}
	if st, err := loadSettings(); err == nil {
		if st.PowerFrequency != nil && slices.Contains(freqValues, *st.PowerFrequency) {
			s.PowerFrequency = *st.PowerFrequency
		}
		if st.Mount != nil && slices.Contains(mountValues, *st.Mount) {
			s.Mount = *st.Mount
		}
		if st.IPv6 != nil {
			s.IPv6 = st.IPv6
		}
	}
	return s
}
