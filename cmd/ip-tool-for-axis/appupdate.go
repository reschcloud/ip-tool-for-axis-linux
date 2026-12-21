// SPDX-FileCopyrightText: 2026 Michael Resch
// SPDX-License-Identifier: EUPL-1.2

package main

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"ip-tool-for-axis/internal/appupdate"
)

// updateCommand is the exact update command of this app type (STANDARD.md, section 4).
const updateCommand = "curl -fsSL https://github.com/reschcloud/ip-tool-for-axis-linux/" +
	"releases/latest/download/install.sh | sh"

func (w *window) appUpdateButton() *gtk.Button {
	button := gtk.NewButton()
	button.AddCSSClass("flat")
	box := gtk.NewBox(gtk.OrientationHorizontal, 6)
	box.Append(gtk.NewImageFromIconName("software-update-available-symbolic"))
	box.Append(gtk.NewLabel("Update available"))
	button.SetChild(box)
	button.SetVisible(false)
	button.ConnectClicked(func() { w.showUpdateDialog() })
	w.updateButton = button
	return button
}

// setUpdateAvailable shows the hint for tag; an empty tag hides it.
func (w *window) setUpdateAvailable(tag string) {
	w.updateTag = tag
	if tag == "" {
		w.updateButton.SetVisible(false)
		return
	}
	w.updateButton.SetTooltipText("Version " + strings.TrimPrefix(tag, "v") + " is available")
	w.updateButton.SetVisible(true)
}

// showStoredUpdate shows the hint for the release found last, unless the check is off or the
// user dismissed exactly this version.
func (w *window) showStoredUpdate() {
	s, err := loadSettings()
	if err != nil || s.NoUpdateCheck || s.UpdateTag == "" || s.UpdateTag == s.DismissedUpdate {
		w.setUpdateAvailable("")
		return
	}
	w.setUpdateAvailable(s.UpdateTag)
}

// checkAppUpdate asks GitHub for a newer release. It runs at most once every 24 hours
// (appupdate.Due) and never on unversioned development builds. force ignores the interval and
// the off setting and reports the result.
func (w *window) checkAppUpdate(force bool) {
	s, err := loadSettings()
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return
	}
	if !appupdate.IsRelease(version) {
		if force {
			w.toast("Version " + version + " is a development build; only releases check for updates")
		}
		return
	}
	if !force {
		if s.NoUpdateCheck {
			return
		}
		if s.UpdateTag != "" && s.UpdateTag != s.DismissedUpdate {
			w.setUpdateAvailable(s.UpdateTag)
			return
		}
		last, _ := time.Parse(time.RFC3339, s.UpdateCheckedAt)
		if !appupdate.Due(last, time.Now()) {
			return
		}
	}
	if w.updateRunning {
		return
	}
	w.updateRunning = true
	if w.updateCancel != nil {
		w.updateCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	w.updateCancel = cancel
	go func() {
		tag, err := appupdate.Check(ctx, version)
		ui(func() {
			w.updateRunning = false
			if ctx.Err() != nil {
				return // window closed while checking
			}
			if err != nil {
				if force {
					w.toast("Update check failed: " + err.Error())
				}
				return // offline or API error: silent, retried on the next start
			}
			if err := updateSettings(func(s *settings) {
				s.UpdateCheckedAt = time.Now().Format(time.RFC3339)
				s.UpdateTag = tag
			}); err != nil {
				w.toast("Setting not saved: " + err.Error())
			}
			if tag == "" {
				w.setUpdateAvailable("")
				if force {
					dlg := adw.NewAlertDialog("You’re up to date", "This is the latest version ("+version+").")
					dlg.AddResponse("close", "Close")
					dlg.SetCloseResponse("close")
					dlg.Present(w)
				}
				return
			}
			if force {
				w.setUpdateAvailable(tag)
				w.showUpdateDialog()
				return
			}
			w.showStoredUpdate()
		})
	}()
}

// showUpdateDialog offers the new release, its notes and the exact update command, and lets the
// user dismiss exactly this version.
func (w *window) showUpdateDialog() {
	tag := w.updateTag
	if tag == "" {
		return
	}
	v := strings.TrimPrefix(tag, "v")
	body := appName + " " + v + " is available. The app does not update itself.\n\n" +
		"Update with:\n" + updateCommand + "\n\n" +
		"Installed from a package? Install the new package the same way as the first time.\n\n" +
		"Release notes: " + appupdate.ReleaseURL(tag)
	dlg := adw.NewAlertDialog("Version "+v+" is available", body)
	dlg.AddResponse("close", "Close")
	dlg.AddResponse("dismiss", "Ignore this version")
	dlg.AddResponse("notes", "Release notes")
	dlg.SetResponseAppearance("notes", adw.ResponseSuggested)
	dlg.SetCloseResponse("close")
	dlg.ConnectResponse(func(resp string) {
		switch resp {
		case "notes":
			gtk.NewURILauncher(appupdate.ReleaseURL(tag)).Launch(context.Background(), &w.Window, nil)
		case "dismiss":
			if err := updateSettings(func(s *settings) { s.DismissedUpdate = tag }); err != nil {
				w.toast("Setting not saved: " + err.Error())
			}
			w.setUpdateAvailable("")
		}
	})
	dlg.Present(&w.Window)
}
