// SPDX-FileCopyrightText: 2026 Michael Resch
// SPDX-License-Identifier: EUPL-1.2

package axis

import "fmt"

// AxisOSNotesURL is Axis's page on breaking changes and upgrade paths of AXIS OS.
const AxisOSNotesURL = "https://help.axis.com/en-us/axis-os"

// UpgradeNote is a caution from Axis that applies to an upgrade (summary of
// help.axis.com/en-us/axis-os; the linked page is authoritative).
type UpgradeNote struct {
	Title string
	Text  string
	URL   string
}

// majorNotes: breaking changes of AXIS OS major versions, by major version.
var majorNotes = map[int]UpgradeNote{
	12: {
		Title: "Upgrade to AXIS OS 12 – check before updating",
		Text: "ACAP apps that need root no longer run (some need a newer version first), " +
			"TLS 1.0/1.1 and SMB 1/2 are removed, there is no default IP address any more and " +
			"UPnP discovery is off from 12.1. Check the apps and the video management software first.",
		URL: AxisOSNotesURL + "#changes-in-axis-os-12",
	},
	13: {
		Title: "Upgrade to AXIS OS 13 – check before updating",
		Text: "Only signed ACAP apps run: reinstall apps on AXIS OS 12.8 or later first, otherwise " +
			"the device rolls back. HTTPS only by default, UPnP is removed and older VAPIX " +
			"parameters are gone. AXIS OS 13 changes the time ABI on 32-bit devices.",
		URL: AxisOSNotesURL + "#changes-in-axis-os-13",
	},
}

// UpgradeNotes returns Axis's cautions for an upgrade from cur to target: the breaking
// changes of every AXIS OS major version from 12 on that the upgrade enters, and the LTS
// version to install first when the upgrade would skip it (AXIS OS 12.6.85 and later
// refuse such upgrades unless combined with a factory default). Empty if none applies or
// a version is unknown.
func UpgradeNotes(cur, target FWVersion) []UpgradeNote {
	if len(cur) == 0 || len(target) == 0 || target.Compare(cur) <= 0 {
		return nil
	}
	var out []UpgradeNote
	if step := ltsStep(cur, target); step != nil {
		out = append(out, UpgradeNote{
			Title: fmt.Sprintf("Install %s first", step.TrackName()),
			Text: fmt.Sprintf("Axis requires every LTS version on the way: update to the latest "+
				"%d.%d version before AXIS OS %d. Newer devices refuse to skip it.",
				step[0], step[1], target.part(0)),
			URL: AxisOSNotesURL + "#upgrade-path",
		})
	}
	for m := max(cur.part(0)+1, 12); m <= target.part(0); m++ {
		if n, ok := majorNotes[m]; ok {
			out = append(out, n)
		}
	}
	return out
}

// ltsStep returns the LTS track (major.minor) the upgrade skips, nil if it skips none.
// Only from AXIS OS 12 on, where Axis enforces the path.
func ltsStep(cur, target FWVersion) FWVersion {
	for m := max(cur.part(0), 11); m < target.part(0); m++ {
		for t := range ltsTracks {
			if t[0] != m || m+1 < 12 {
				continue
			}
			if (FWVersion{cur.part(0), cur.part(1)}).Compare(FWVersion{t[0], t[1]}) < 0 {
				return FWVersion{t[0], t[1]}
			}
		}
	}
	return nil
}
