// SPDX-FileCopyrightText: 2026 Michael Resch
// SPDX-License-Identifier: EUPL-1.2

// ip-tool-for-axis – GNOME app for finding Axis devices and doing their basic configuration,
// modeled on the AXIS IP Utility.
package main

import (
	"os"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"ip-tool-for-axis/internal/appupdate"
	"ip-tool-for-axis/internal/axis"
)

const (
	appID   = "io.github.reschcloud.iptoolforaxis"
	appName = "IP Tool for AXIS (Linux)"
)

// version is set at build time (-ldflags "-X main.version=…", see Makefile).
var version = "dev"

func main() {
	axis.UserAgent = "ip-tool-for-axis/" + version
	appupdate.UserAgent = "ip-tool-for-axis/" + version
	if s, err := loadSettings(); err == nil {
		axis.SetHTTPSOnly(s.HTTPSOnly)
	}
	flags := gio.ApplicationFlagsNone
	shot := os.Getenv("IP_TOOL_FOR_AXIS_SCREENSHOT")
	if shot != "" {
		flags = gio.ApplicationNonUnique // separate instance even if the app is already running
	}
	glib.SetApplicationName(appName)
	app := adw.NewApplication(appID, flags)

	about := gio.NewSimpleAction("about", nil)
	about.ConnectActivate(func(_ *glibVariant) { showAbout(app) })
	app.AddAction(about)

	quit := gio.NewSimpleAction("quit", nil)
	quit.ConnectActivate(func(_ *glibVariant) { app.Quit() })
	app.AddAction(quit)
	app.SetAccelsForAction("app.quit", []string{"<Control>q"})
	app.SetAccelsForAction("win.rescan", []string{"F5", "<Control>r"})
	app.SetAccelsForAction("win.search", []string{"<Control>f"})
	app.SetAccelsForAction("win.help", []string{"F1"})
	app.SetAccelsForAction("win.shortcuts", []string{"<Control>question"})

	app.ConnectActivate(func() {
		if w := app.ActiveWindow(); w != nil {
			w.Present()
			return
		}
		w := newWindow(app)
		w.SetIconName(appID)
		w.Present()
		if shot != "" {
			w.SetDefaultSize(1400, 800)
			w.screenshotAndQuit(shot, 12) // see screenshot.go
		}
	})
	os.Exit(app.Run(os.Args))
}

func showAbout(app *adw.Application) {
	d := adw.NewAboutDialog()
	d.SetApplicationName(appName)
	d.SetApplicationIcon(appID)
	d.SetVersion(version)
	d.SetComments("Find Axis devices on the network and do their basic configuration – " +
		"inspired by the AXIS IP Utility.\n\nNot an official product of Axis Communications AB.")
	// Gtk.License has no EUPL value (GTK 4.14), so show the official EUPL notice as custom text.
	d.SetLicenseType(gtk.LicenseCustom)
	d.SetLicense("Licensed under the EUPL, Version 1.2 or – as soon as they will be approved by the " +
		"European Commission – subsequent versions of the EUPL (the \"Licence\").\n\n" +
		"You may obtain a copy of the Licence at:\n" +
		"https://joinup.ec.europa.eu/collection/eupl/eupl-text-eupl-12\n\n" +
		"Unless required by applicable law or agreed to in writing, software distributed under the " +
		"Licence is distributed on an \"AS IS\" basis, without warranties or conditions of any kind, " +
		"either express or implied.\n\n" +
		"See the Licence for the specific language governing permissions and limitations under the Licence.")
	d.Present(app.ActiveWindow())
}
