// SPDX-FileCopyrightText: 2026 Michael Resch
// SPDX-License-Identifier: EUPL-1.2

package main

import (
	"fmt"
	"strings"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"ip-tool-for-axis/internal/axis"
)

// Help window (main menu › Help, F1): topics in a searchable sidebar, every function in a
// sentence or two. An in-app window instead of Mallard pages in Yelp: no help viewer to
// install (also in the Flatpak), standard widgets, the same text path as the UI (ADR 0016).
// Keep it in step with the menus, the action bar and the columns.

type helpItem struct{ term, text string }

type helpTopic struct {
	id, group, title, icon, intro string
	items                         []helpItem
}

// matches reports whether the topic contains the search text (title, terms or texts).
func (t helpTopic) matches(query string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return true
	}
	texts := []string{t.title, t.intro}
	for _, it := range t.items {
		texts = append(texts, it.term, it.text)
	}
	for _, s := range texts {
		if strings.Contains(strings.ToLower(s), q) {
			return true
		}
	}
	return false
}

var helpGroups = []string{"Introduction", "Topics", "More"}

func helpTopics() []helpTopic {
	return []helpTopic{
		{id: "welcome", group: "Introduction", title: "Welcome", icon: "camera-web-symbolic",
			intro: fmt.Sprintf("%s finds Axis network cameras on the local network and does their "+
				"basic configuration. Cameras are found via Bonjour (mDNS) and SSDP, and the list "+
				"keeps itself up to date: every device is pinged every %d seconds and queried "+
				"every %d seconds.", appName, int(axis.PingInterval.Seconds()),
				int(axis.CheckInterval.Seconds()))},
		{id: "start", group: "Introduction", title: "First steps", icon: "media-playback-start-symbolic", items: []helpItem{
			{"1. Find cameras", "Start the app: cameras on the local network appear by themselves " +
				"within a few seconds. Cameras in another subnet or behind a router can be added " +
				"with the + button (Add cameras manually)."},
			{"2. Set the password", "A camera in factory state shows “No password set”. Click " +
				"the status to create the administrator and set power line frequency, mounting " +
				"position and IPv6."},
			{"3. Log in", "For a configured camera, click “Not logged in” and enter its " +
				"credentials. Actions that need a login also ask for it by themselves."},
			{"4. Configure", "Select a camera and use the buttons below the list: network, date & " +
				"time, firmware. Several cameras at once: Configure multiple."},
		}},

		{id: "list", group: "Topics", title: "Device list", icon: "view-list-symbolic", items: []helpItem{
			{"Sorting, filtering, columns", "Click a column header to sort. The filter field in " +
				"the header bar narrows the list (Ctrl+F). Right-click a column header to show " +
				"or hide the Interface column. Select several devices with Ctrl-click or " +
				"Shift-click."},
			{"Hostname, IPv4 and IPv6 address", "Links: a click opens the web interface via " +
				"that address. Link-local IPv6 addresses (fe80::…) open through a local port " +
				"because browsers cannot open them directly. An IPv4 address in a different " +
				"subnet opens the connection hint instead. A dimmed fe80::… address is one " +
				"the camera reports after login while " +
				"it is reached through a router: link-local addresses are not routed, so it is " +
				"shown for information only. Links can also be focused with Tab and opened with " +
				"Enter or Space; the row context menu is available with Menu or Shift+F10."},
			{"Firmware", "An arrow and a version number mean axis.com offers newer firmware for " +
				"this model."},
			{"Ping", "Response time of the ping every 2 seconds; “no reply” means the device " +
				"did not answer. The symbol at the right edge shows the route: a fork means the " +
				"camera is reached via a router (another subnet), an orange triangle means it is " +
				"in a subnet this computer has no address in."},
			{"Connection", "Lock: green = HTTPS with a certificate that is valid for the host " +
				"name, grey = HTTPS with a certificate that is not (e.g. self-signed; still " +
				"encrypted), red = unencrypted HTTP."},
			{"Double-click and context menu", "A double-click on a row (or Enter) opens the " +
				"network settings. Right-click a row to copy the hostname, IP addresses or " +
				"web URLs, open the web interface via IPv6, or remove a manually added camera."},
		}},
		{id: "status", group: "Topics", title: "Status", icon: "dialog-information-symbolic", items: []helpItem{
			{"Status", "Logged in, Not logged in, No password set (factory state), Wrong " +
				"password, Offline, Different subnet, Hostname not resolved, No VAPIX response " +
				"or No HTTPS. A status in link color can be clicked: it opens the login, the " +
				"initial password or the command for a different subnet. “M” marks manually " +
				"added cameras."},
			{"No VAPIX response", "The device answers, but not with the Axis interfaces " +
				"the app uses: it is not an Axis device, something sits in front of it, or its " +
				"firmware is too old. Firmware without the newer JSON interfaces (for example " +
				"5.x) shows “Not logged in” instead and is read via param.cgi after login. " +
				"Hover over the status for details."},
			{"Different subnet", subnetHelpText},
			{"Wrong password", "The user name or password was rejected, or the user is not an " +
				"administrator. Click the status to log in again."},
		}},
		{id: "actions", group: "Topics", title: "Device actions", icon: "emblem-system-symbolic", items: []helpItem{
			{"Open website", "Opens the camera's web interface in the default browser."},
			{"Identify", "Makes the camera's LED flash, to find it on site. The dialog lets " +
				"you stop it early on supported firmware."},
			{"Log in", "Click “Not logged in” to enter user name and password. Credentials are " +
				"kept in memory only while the app runs. Buttons with a lock need a login and " +
				"ask for it by themselves."},
			{"Set password / Change password", "In factory state: creates the first " +
				"administrator and sets power line frequency, mounting position and IPv6. " +
				"Otherwise: changes the password of an existing user."},
			{"Network", "IPv4 via DHCP or static, subnet mask, gateway, DNS servers, host name " +
				"and IPv6."},
			{"Date & time", "Time zone and NTP servers (or via DHCP); without NTP the clock can " +
				"be set from this computer."},
			{"Restart / Reset", "Both ask first. A reset can keep the network settings; " +
				"otherwise the camera uses DHCP, or 192.168.0.90 without a DHCP server."},
		}},
		{id: "live", group: "Topics", title: "Live view", icon: "camera-video-symbolic", items: []helpItem{
			{"Live view", "Shows the live image; it tries anonymous access first and asks for a " +
				"login only if the camera requires it. PTZ and zoom cameras: click to center the " +
				"image there, double-click to zoom in, right-click to zoom out. Focus, presets " +
				"and lens calibration are in the sidebar."},
		}},
		{id: "firmware", group: "Topics", title: "Firmware", icon: "software-update-available-symbolic", items: []helpItem{
			{"Firmware", "Compares the firmware of the selected devices with axis.com and " +
				"updates them, with a download from axis.com (requires signing in to My Axis) or " +
				"a local file. Optionally resets the settings afterwards. A green check mark " +
				"means the device answers again with the new firmware; after a factory reset " +
				"the app does not wait for it."},
			{"AXIS OS 12 and 13", "When a chosen version moves a device to AXIS OS 12 or 13, " +
				"or skips an LTS version Axis requires on the way, “Before updating” lists " +
				"Axis's cautions (apps, removed protocols, HTTPS only) with a link to the " +
				"details on help.axis.com. Check them before starting the update."},
		}},
		{id: "batch", group: "Topics", title: "Configure multiple", icon: "view-list-bullet-symbolic", items: []helpItem{
			{"Configure multiple", "For two or more selected devices: initial password, power " +
				"line frequency and mounting position, network (DHCP or sequential static " +
				"addresses, also from a CSV file), host names from a pattern, time zone and NTP. " +
				"The plan is shown for checking before anything changes."},
		}},
		{id: "menu", group: "Topics", title: "Main menu", icon: "open-menu-symbolic", items: []helpItem{
			{"Search again (F5)", "Clears the list and searches again (also the button at the " +
				"top left)."},
			{"Manual cameras", "Adds cameras the search does not find, e.g. in another subnet: " +
				"IP addresses, host names, http(s) URLs, ranges (192.168.0.10-20), CIDR prefixes " +
				"(192.168.0.0/24) or wildcards (192.168.0.*). They are monitored like found " +
				"cameras and kept for the next start (also the + button)."},
			{"Export device list", "Saves the list as CSV or JSON."},
			{"Forget stored credentials", "Removes all logins entered since the app started."},
		}},

		{id: "settings", group: "More", title: "Settings", icon: "preferences-system-symbolic", items: []helpItem{
			{"Use HTTPS only", "Never falls back to unencrypted HTTP; devices without HTTPS show " +
				"“No HTTPS”."},
			{"Update checks", "Check axis.com for newer firmware and GitHub for a new version of " +
				"the app. Only the model or the app version is sent; nothing is installed " +
				"automatically."},
		}},
		{id: "keys", group: "More", title: "Keyboard shortcuts", icon: "input-keyboard-symbolic", items: []helpItem{
			{"F5 or Ctrl+R", "Search again"},
			{"Ctrl+F", "Filter the list"},
			{"Enter or double-click", "Network settings of the selected device"},
			{"F1", "Help"},
			{"Ctrl+?", "Keyboard shortcuts"},
			{"Ctrl+Q", "Quit"},
		}},
		{id: "cli", group: "More", title: "Command line", icon: "utilities-terminal-symbolic", items: []helpItem{
			{"ip-tool-for-axis-cli", "The same functions in a terminal: list, info, init, net, " +
				"time, identify, restart, reset, batch, firmware, ptz. “ip-tool-for-axis-cli " +
				"help” lists all options."},
		}},
		{id: "trouble", group: "More", title: "Troubleshooting", icon: "dialog-question-symbolic", items: []helpItem{
			{"No cameras found", "Bonjour/mDNS needs the Avahi daemon; a firewall must let the " +
				"mDNS and SSDP replies through. Cameras behind a router are not found by the " +
				"search – add them manually."},
			{"Different subnet", subnetHelpText},
		}},
	}
}

const subnetHelpText = "The camera is on this network but has an address in another subnet, " +
	"e.g. 192.168.0.90 in factory state. Click the status: the app shows a command that gives " +
	"this computer a temporary second address in that subnet."

// showHelp opens the help window (one per app window) at the topic id ("" = keep the
// current one, initially Welcome).
func (w *window) showHelp(id string) {
	if w.help == nil {
		w.help = newHelpWindow(w)
	}
	if id != "" {
		w.help.show(id)
	}
	w.help.win.Present()
}

type helpWindow struct {
	win     *adw.Window
	search  *gtk.SearchEntry
	list    *gtk.ListBox
	content *adw.NavigationPage
	scroll  *gtk.ScrolledWindow // detail pane; render replaces its child
	split   *adw.NavigationSplitView
	topics  []helpTopic
	current string
	rows    map[string]*gtk.ListBoxRow
}

func newHelpWindow(w *window) *helpWindow {
	h := &helpWindow{win: adw.NewWindow(), topics: helpTopics(), rows: map[string]*gtk.ListBoxRow{}}
	h.win.SetTitle(appName + " Help")
	h.win.SetTransientFor(&w.Window)
	h.win.SetHideOnClose(true)
	h.win.SetDefaultSize(920, 660)

	// sidebar: search and the topics, grouped
	h.search = gtk.NewSearchEntry()
	h.search.SetPlaceholderText("Search Help")
	h.search.SetMarginStart(12)
	h.search.SetMarginEnd(12)
	h.search.SetMarginBottom(6)
	h.search.ConnectSearchChanged(h.fill)
	h.list = gtk.NewListBox()
	h.list.AddCSSClass("navigation-sidebar")
	h.list.ConnectRowSelected(func(row *gtk.ListBoxRow) {
		if row == nil {
			return
		}
		// the signal hands over a new wrapper: identify the row by its name, not the pointer
		if id := row.Name(); id != "" {
			h.render(id)
			h.split.SetShowContent(true)
		}
	})
	sideScroll := gtk.NewScrolledWindow()
	sideScroll.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	sideScroll.SetVExpand(true)
	sideScroll.SetChild(h.list)
	sideBox := gtk.NewBox(gtk.OrientationVertical, 0)
	sideBox.Append(h.search)
	sideBox.Append(sideScroll)
	sideView := adw.NewToolbarView()
	sideView.AddTopBar(adw.NewHeaderBar())
	sideView.SetContent(sideBox)
	sidebar := adw.NewNavigationPage(sideView, "Help")

	h.scroll = gtk.NewScrolledWindow()
	h.scroll.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	h.scroll.SetVExpand(true)
	contentView := adw.NewToolbarView()
	contentView.AddTopBar(adw.NewHeaderBar())
	contentView.SetContent(h.scroll)
	h.content = adw.NewNavigationPage(contentView, "Help")
	h.split = adw.NewNavigationSplitView()
	h.split.SetMinSidebarWidth(200)
	h.split.SetSidebar(sidebar)
	h.split.SetContent(h.content)
	h.win.SetContent(h.split)

	// Escape closes, Ctrl+F searches
	keys := gtk.NewShortcutController()
	keys.SetScope(gtk.ShortcutScopeManaged)
	keys.AddShortcut(gtk.NewShortcut(gtk.NewShortcutTriggerParseString("Escape"),
		gtk.NewCallbackAction(func(gtk.Widgetter, *glib.Variant) bool { h.win.Close(); return true })))
	keys.AddShortcut(gtk.NewShortcut(gtk.NewShortcutTriggerParseString("<Control>f"),
		gtk.NewCallbackAction(func(gtk.Widgetter, *glib.Variant) bool { h.search.GrabFocus(); return true })))
	h.win.AddController(keys)

	h.current = "welcome"
	h.fill()
	return h
}

// fill rebuilds the sidebar for the search text and keeps a visible topic selected.
func (h *helpWindow) fill() {
	q := h.search.Text()
	h.list.RemoveAll()
	clear(h.rows)
	first := ""
	for _, g := range helpGroups {
		header := false
		for _, t := range h.topics {
			if t.group != g || !t.matches(q) {
				continue
			}
			if !header {
				l := gtk.NewLabel(g)
				l.AddCSSClass("heading")
				l.AddCSSClass("dim-label")
				l.SetXAlign(0)
				l.SetMarginTop(10)
				l.SetMarginStart(6)
				hr := gtk.NewListBoxRow()
				hr.SetChild(l)
				hr.SetActivatable(false)
				hr.SetSelectable(false)
				h.list.Append(hr)
				header = true
			}
			box := gtk.NewBox(gtk.OrientationHorizontal, 10)
			box.Append(gtk.NewImageFromIconName(t.icon))
			box.Append(gtk.NewLabel(t.title))
			row := gtk.NewListBoxRow()
			row.SetName(t.id)
			row.SetChild(box)
			h.list.Append(row)
			h.rows[t.id] = row
			if first == "" {
				first = t.id
			}
		}
	}
	id := h.current
	if h.rows[id] == nil {
		id = first
	}
	if id != "" {
		h.list.SelectRow(h.rows[id])
	}
}

// show selects the topic id; the search is cleared if it hides the topic.
func (h *helpWindow) show(id string) {
	if h.rows[id] == nil {
		h.current = id
		h.search.SetText("") // fill() selects h.current
		return
	}
	h.list.SelectRow(h.rows[id])
}

// render shows the topic id in the content pane.
func (h *helpWindow) render(id string) {
	var t *helpTopic
	for i := range h.topics {
		if h.topics[i].id == id {
			t = &h.topics[i]
		}
	}
	if t == nil {
		return
	}
	h.current = id
	box := gtk.NewBox(gtk.OrientationVertical, 18)
	for _, f := range []func(int){box.SetMarginTop, box.SetMarginBottom, box.SetMarginStart, box.SetMarginEnd} {
		f(28)
	}
	title := gtk.NewBox(gtk.OrientationHorizontal, 12)
	icon := gtk.NewImageFromIconName(t.icon)
	icon.SetPixelSize(32)
	icon.AddCSSClass("accent")
	title.Append(icon)
	tl := gtk.NewLabel(t.title)
	tl.AddCSSClass("help-title")
	tl.SetXAlign(0)
	tl.SetWrap(true)
	title.Append(tl)
	box.Append(title)
	text := func(s string, class string) *gtk.Label {
		l := gtk.NewLabel(s)
		l.SetXAlign(0)
		l.SetWrap(true)
		l.SetSelectable(true)
		if class != "" {
			l.AddCSSClass(class)
		}
		return l
	}
	if t.intro != "" {
		box.Append(text(t.intro, "title-4"))
	}
	for _, it := range t.items {
		item := gtk.NewBox(gtk.OrientationVertical, 4)
		item.Append(text(it.term, "heading"))
		item.Append(text(it.text, ""))
		box.Append(item)
	}
	clamp := adw.NewClamp()
	clamp.SetMaximumSize(760)
	clamp.SetTighteningThreshold(760)
	clamp.SetHAlign(gtk.AlignStart)
	clamp.SetChild(box)
	h.scroll.SetChild(clamp) // a new child also scrolls back to the top
	h.content.SetTitle(t.title)
}
