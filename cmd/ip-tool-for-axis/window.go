// SPDX-FileCopyrightText: 2026 Michael Resch
// SPDX-License-Identifier: EUPL-1.2

package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/cairo"
	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"ip-tool-for-axis/internal/axis"
)

type glibVariant = glib.Variant

// ui runs f on the GTK main thread.
func ui(f func()) { glib.IdleAdd(func() { f() }) }

// scanState coalesces discovery results per device key and schedules at most one
// pending idle callback at a time, so a large monitored network cannot pile up
// thousands of GTK updates when the main loop is briefly busy.
type scanState struct {
	ctx       context.Context
	w         *window
	mu        sync.Mutex
	pending   map[string]axis.Device
	scheduled bool
}

func (s *scanState) add(d axis.Device) {
	if d.Key() == "" {
		return
	}
	s.mu.Lock()
	if s.ctx.Err() != nil {
		s.mu.Unlock()
		return
	}
	if s.pending == nil {
		s.pending = map[string]axis.Device{}
	}
	s.pending[d.Key()] = d
	if s.scheduled {
		s.mu.Unlock()
		return
	}
	s.scheduled = true
	s.mu.Unlock()
	ui(s.flush)
}

func (s *scanState) flush() {
	s.mu.Lock()
	if s.ctx.Err() != nil {
		s.pending = nil
		s.scheduled = false
		s.mu.Unlock()
		return
	}
	batch := s.pending
	s.pending = map[string]axis.Device{}
	s.scheduled = false
	s.mu.Unlock()
	for _, d := range batch {
		s.w.onDevice(s.ctx, d)
	}
}

type column struct {
	title string
	// width is the fixed width in pixels; 0 = flexible: the column shares the window width
	// that is left over, but not below min. The table never scrolls horizontally.
	width, min int
	text       func(*axis.Device) string
	less       func(a, b *axis.Device) bool
}

// column indices
const (
	modelColumn = iota
	serialColumn
	hostColumn
	ipColumn
	ipv6Column
	ifaceColumn
	firmwareColumn
	pingColumn
	connColumn
	statusColumn
)

var columns = []column{
	modelColumn:    {"Model", 0, 50, func(d *axis.Device) string { return d.Model }, nil},
	serialColumn:   {"Serial number", 125, 0, func(d *axis.Device) string { return d.Serial }, nil},
	hostColumn:     {"Hostname", 0, 80, func(d *axis.Device) string { return d.Hostname }, nil},
	ipColumn:       {"IPv4 address", 140, 0, func(d *axis.Device) string { return d.IPv4() }, func(a, b *axis.Device) bool { return axis.IPLess(a.IPv4(), b.IPv4()) }},
	ipv6Column:     {"IPv6 address", 0, 80, ipv6Text, nil},
	ifaceColumn:    {"Interface", 90, 0, func(d *axis.Device) string { return d.Iface }, nil},
	firmwareColumn: {"Firmware", 165, 0, firmwareText, nil},
	pingColumn:     {"Ping", 105, 0, func(d *axis.Device) string { return d.PingText() }, nil},
	connColumn:     {"Connection", 105, 0, func(d *axis.Device) string { return d.Connection() }, nil},
	statusColumn:   {"Status", 0, 130, func(d *axis.Device) string { return d.Status() }, nil},
}

// ipv6Text: the usable IPv6 address, otherwise a link-local address the camera reports
// that cannot be used through a router (shown dimmed, see renderLink).
func ipv6Text(d *axis.Device) string {
	if a := d.PreferredIPv6(); a != "" {
		return a
	}
	return d.UnusableLinkLocal()
}

// Route symbols in the ping cell.
const (
	routeLocal   = ""
	routeRouter  = "router"  // reached through a router (another subnet)
	routeNoRoute = "noroute" // on this link, but in a subnet this computer has no address in
)

// routeOf classifies the route to the device. A device in a foreign subnet on the same link
// is not routed at all – it is unreachable.
func routeOf(d *axis.Device) string {
	if d.Status() == axis.StatusNoRoute {
		return routeNoRoute
	}
	if (d.RemoteIPv4Known && d.RemoteIPv4) || (d.RemoteIPv6Known && d.RemoteIPv6) {
		return routeRouter
	}
	return routeLocal
}

// localOrRouter describes a single address's route.
func localOrRouter(remote, noRoute bool) string {
	switch {
	case noRoute:
		return "not reachable – different subnet"
	case remote:
		return "via router"
	}
	return "local network"
}

type window struct {
	*adw.ApplicationWindow
	app *adw.Application

	reg            *axis.Registry // use in the GTK thread only
	creds          map[string][2]string
	fwd            *axis.Forwarder      // local forwardings to link-local IPv6 addresses
	manual         []string             // manually added camera addresses (IPv4/IPv6)
	disc           *axis.Discovery      // running discovery (for manual additions)
	infoAt         map[string]time.Time // last query with login (refreshInfo)
	lastUser       string               // user name entered last (preset)
	lastForAll     bool                 // "for all others too" chosen last
	cells          map[string][]*cell   // bound cells per device, for live updates
	manualSpecs    map[string]string    // cache of manual matches per device state ("M" badge)
	manualIndex    map[string]string    // precomputed address/hostname → manual spec (background)
	manualIndexGen int
	scanAt         time.Time // start of the current discovery run
	emptyPage      *adw.StatusPage
	countLabel     *gtk.Label
	columns        []*gtk.ColumnViewColumn
	ifaceColumn    *gtk.ColumnViewColumn
	showIface      bool
	compact        bool
	compactInit    bool
	infoToken      map[string]uint64
	infoSeq        uint64
	fwCheck        bool               // compare firmware with axis.com (list hint)
	updateButton   *gtk.Button        // "Update available" hint in the header bar
	updateTag      string             // newer release currently shown
	updateRunning  bool               // app update check in flight
	updateCancel   context.CancelFunc // stops the running update check
	help           *helpWindow        // help window, created on first use

	keys       *gtk.StringList
	filter     *gtk.CustomFilter
	selection  *gtk.MultiSelection
	stack      *gtk.Stack
	search     *gtk.SearchEntry
	toasts     *adw.ToastOverlay
	buttons    map[string]*gtk.Button
	contents   map[string]*adw.ButtonContent
	locks      map[string]*gtk.Image
	moreButton *gtk.Button
	morePop    *gtk.Popover

	cancelScan  context.CancelFunc
	tickHandle  glib.SourceHandle
	infoPending map[string]bool         // running login checks (status column shows a spinner)
	infoRunning map[string]bool         // running refreshInfo queries (silent ones too)
	loginOpen   map[string]bool         // a login dialog is already open for this device
	live        *gtk.Box                // "Discovery running" indicator in the header bar
	spin        map[string]*gtk.Spinner // spinner of the status cell per device
	parts       map[uintptr]*cell       // cell root widget → its parts
}

func newWindow(app *adw.Application) *window {
	installStyles()
	s, _ := loadSettings()
	w := &window{
		ApplicationWindow: adw.NewApplicationWindow(&app.Application),
		app:               app,
		reg:               axis.NewRegistry(),
		creds:             map[string][2]string{},
		manual:            s.Manual,
		cells:             map[string][]*cell{},
		manualSpecs:       map[string]string{},
		manualIndex:       map[string]string{},
		infoToken:         map[string]uint64{},
		showIface:         s.ShowInterface,
		buttons:           map[string]*gtk.Button{},
		contents:          map[string]*adw.ButtonContent{},
		locks:             map[string]*gtk.Image{},
		infoPending:       map[string]bool{},
		infoRunning:       map[string]bool{},
		loginOpen:         map[string]bool{},
		spin:              map[string]*gtk.Spinner{},
		parts:             map[uintptr]*cell{},
		fwd:               axis.NewForwarder(),
		fwCheck:           firmwareCheckEnabled(),
		infoAt:            map[string]time.Time{},
	}
	w.SetTitle(appName)
	w.SetDefaultSize(1400, 640)
	w.tickHandle = glib.TimeoutAdd(1000, func() bool { w.tick(); return true })
	w.build()
	w.ConnectCloseRequest(func() bool {
		if w.tickHandle != 0 {
			glib.SourceRemove(w.tickHandle)
			w.tickHandle = 0
		}
		if w.cancelScan != nil {
			w.cancelScan()
		}
		if w.updateCancel != nil {
			w.updateCancel()
		}
		w.fwd.Close()
		return false
	})
	if demoMode() {
		w.fwCheck = false // demo: no network access
	} else {
		w.checkAppUpdate(false)
	}
	w.rescan()
	return w
}

// ---------------------------------------------------------------- Layout

func (w *window) build() {
	tv := adw.NewToolbarView()
	hb := adw.NewHeaderBar()

	refresh := gtk.NewButtonFromIconName("view-refresh-symbolic")
	refresh.SetTooltipText("Search again (F5)")
	refresh.SetActionName("win.rescan")
	hb.PackStart(refresh)

	add := gtk.NewButtonFromIconName("list-add-symbolic")
	add.SetTooltipText("Add cameras manually")
	add.ConnectClicked(func() { w.onAddManual() })
	hb.PackStart(add)

	w.countLabel = gtk.NewLabel("")
	w.countLabel.AddCSSClass("dim-label")
	hb.PackStart(w.countLabel)

	// indicator: discovery keeps running in the background
	live := gtk.NewBox(gtk.OrientationHorizontal, 6)
	liveSpin := gtk.NewSpinner()
	liveSpin.Start()
	liveLabel := gtk.NewLabel("Discovery running")
	liveLabel.AddCSSClass("dim-label")
	live.Append(liveSpin)
	live.Append(liveLabel)
	w.live = live
	w.updateLive()
	hb.PackStart(live)

	w.search = gtk.NewSearchEntry()
	w.search.SetPlaceholderText("Filter by model, serial number, hostname, IP …")
	w.search.SetHExpand(true)
	w.search.SetMaxWidthChars(48)
	w.search.ConnectSearchChanged(func() {
		w.filter.Changed(gtk.FilterChangeDifferent)
		w.updateActions()
	})
	clamp := adw.NewClamp()
	clamp.SetMaximumSize(480)
	clamp.SetChild(w.search)
	hb.SetTitleWidget(clamp)

	menu := gio.NewMenu()
	menu.Append("Use HTTPS only", "win.https-only")
	menu.Append("Check axis.com for firmware updates", "win.fw-check")
	menu.Append("Check GitHub for app updates", "win.app-update-check")
	menu.Append("Check for updates now", "win.update-now")
	menu.Append("Manual cameras", "win.manual")
	menu.Append("Export device list …", "win.export")
	menu.Append("Forget stored credentials", "win.forget")
	about := gio.NewMenu()
	about.Append("Keyboard shortcuts", "win.shortcuts")
	about.Append("Help", "win.help")
	about.Append("About "+appName, "app.about")
	menu.AppendSection("", about)
	mb := gtk.NewMenuButton()
	mb.SetIconName("open-menu-symbolic")
	mb.SetMenuModel(menu)
	mb.SetPrimary(true)
	hb.PackEnd(mb)
	hb.PackEnd(w.appUpdateButton())
	tv.AddTopBar(hb)

	// table
	w.keys = gtk.NewStringList(nil)
	w.filter = gtk.NewCustomFilter(w.matches)
	filtered := gtk.NewFilterListModel(w.keys, &w.filter.Filter)
	cv := gtk.NewColumnView(nil)
	cv.SetShowColumnSeparators(true)
	cv.SetReorderable(true)
	cv.AddCSSClass("data-table")
	sorted := gtk.NewSortListModel(filtered, cv.Sorter())
	w.selection = gtk.NewMultiSelection(sorted)
	w.selection.ConnectSelectionChanged(func(_, _ uint) { w.updateActions() })
	cv.SetModel(w.selection)
	cv.ConnectActivate(func(pos uint) {
		w.selection.SelectItem(pos, true)
		if w.subnetGuard() {
			return
		}
		w.onNetwork()
	})

	// Right-click on a column header: show or hide the optional columns.
	s, _ := loadSettings()
	headerMenu := gio.NewMenu()
	headerMenu.Append("Interface column", "win.show-interface")
	var ipCol, ifaceCol *gtk.ColumnViewColumn
	w.columns = make([]*gtk.ColumnViewColumn, len(columns))
	for i, c := range columns {
		col := w.makeColumn(i, c)
		col.SetHeaderMenu(headerMenu)
		cv.AppendColumn(col)
		w.columns[i] = col
		switch i {
		case ipColumn:
			ipCol = col
		case ifaceColumn:
			ifaceCol = col
			w.ifaceColumn = col
		}
	}
	cv.SortByColumn(ipCol, gtk.SortAscending)
	ifaceCol.SetVisible(s.ShowInterface)
	showIface := gio.NewSimpleActionStateful("show-interface", nil, glib.NewVariantBoolean(s.ShowInterface))
	showIface.ConnectActivate(func(*glib.Variant) {
		on := !ifaceCol.Visible()
		w.showIface = on
		w.compactInit = false
		w.updateResponsive()
		showIface.SetState(glib.NewVariantBoolean(on))
		if err := updateSettings(func(s *settings) { s.ShowInterface = on }); err != nil {
			w.toast("Setting not saved: " + err.Error())
		}
	})
	w.AddAction(showIface)

	// Columns share the window width: no horizontal scrolling.
	scroller := gtk.NewScrolledWindow()
	scroller.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	scroller.SetVExpand(true)
	scroller.SetChild(cv)

	empty := adw.NewStatusPage()
	empty.SetIconName("camera-web-symbolic")
	empty.SetTitle("Searching for Axis devices …")
	empty.SetDescription("Devices on the local network are found via Bonjour/mDNS and SSDP.")
	retry := gtk.NewButtonWithLabel("Search again")
	retry.AddCSSClass("suggested-action")
	retry.ConnectClicked(func() { w.rescan() })
	addManual := gtk.NewButtonWithLabel("Add cameras manually")
	addManual.ConnectClicked(func() { w.onAddManual() })
	emptyActions := gtk.NewBox(gtk.OrientationHorizontal, 6)
	emptyActions.SetHAlign(gtk.AlignCenter)
	emptyActions.Append(retry)
	emptyActions.Append(addManual)
	empty.SetChild(emptyActions)
	w.emptyPage = empty

	noMatches := adw.NewStatusPage()
	noMatches.SetIconName("edit-find-symbolic")
	noMatches.SetTitle("No devices match the filter")
	noMatches.SetDescription("Change the search text or clear the filter to see all devices.")
	clearFilter := gtk.NewButtonWithLabel("Clear filter")
	clearFilter.AddCSSClass("suggested-action")
	clearFilter.ConnectClicked(func() { w.search.SetText("") })
	noMatches.SetChild(clearFilter)

	w.stack = gtk.NewStack()
	w.stack.AddNamed(empty, "empty")
	w.stack.AddNamed(noMatches, "nofilter")
	w.stack.AddNamed(scroller, "list")

	// action bar
	bar := gtk.NewActionBar()
	type btn struct {
		key, label, icon string
		end              bool
	}
	for _, b := range []btn{
		{"browser", "Open website", "web-browser-symbolic", false},
		{"preview", "Live view", "camera-video-symbolic", false},
		{"identify", "Identify", "find-location-symbolic", false},
		{"password", "Set password", "dialog-password-symbolic", false},
		{"network", "Network", "network-wired-symbolic", false},
		{"time", "Date & time", "preferences-system-time-symbolic", false},
		{"restart", "Restart", "system-reboot-symbolic", true},
		{"reset", "Reset", "edit-undo-symbolic", true},
		{"firmware", "Firmware", "software-update-available-symbolic", true},
		{"batch", "Configure multiple", "view-list-bullet-symbolic", true},
	} {
		content := adw.NewButtonContent()
		content.SetLabel(b.label)
		content.SetIconName(b.icon)
		lock := gtk.NewImageFromIconName("system-lock-screen-symbolic")
		lock.SetPixelSize(14)
		lock.SetVAlign(gtk.AlignCenter)
		lock.SetVisible(false)
		box := gtk.NewBox(gtk.OrientationHorizontal, 6)
		box.Append(content)
		box.Append(lock)
		button := gtk.NewButton()
		button.SetChild(box)
		button.AddCSSClass("action-button")
		key := b.key
		button.ConnectClicked(func() { w.onActionButton(key) })
		if b.end {
			bar.PackEnd(button)
		} else {
			bar.PackStart(button)
		}
		w.buttons[key] = button
		w.contents[key] = content
		w.locks[key] = lock
	}
	w.buttons["restart"].AddCSSClass("destructive-action")
	w.buttons["reset"].AddCSSClass("destructive-action")
	w.buttons["reset"].SetTooltipText("Reset to factory defaults")
	w.setupMoreActions(bar)

	tv.SetContent(w.stack)
	tv.AddBottomBar(bar)
	w.toasts = adw.NewToastOverlay()
	w.toasts.SetChild(tv)
	w.SetContent(w.toasts)

	for name, cb := range map[string]func(){
		"rescan":    w.rescan,
		"search":    func() { w.search.GrabFocus() },
		"manual":    w.onAddManual,
		"forget":    w.forgetCredentials,
		"export":    w.onExport,
		"help":      func() { w.showHelp("") },
		"shortcuts": func() { w.showHelp("keys") },
	} {
		a := gio.NewSimpleAction(name, nil)
		cb := cb
		a.ConnectActivate(func(*glib.Variant) { cb() })
		w.AddAction(a)
	}
	httpsOnly := gio.NewSimpleActionStateful("https-only", nil, glib.NewVariantBoolean(axis.HTTPSOnly()))
	httpsOnly.ConnectActivate(func(*glib.Variant) {
		on := !axis.HTTPSOnly()
		axis.SetHTTPSOnly(on)
		httpsOnly.SetState(glib.NewVariantBoolean(on))
		if err := updateSettings(func(s *settings) { s.HTTPSOnly = on }); err != nil {
			w.toast("Setting not saved: " + err.Error())
		}
		w.rescan()
	})
	w.AddAction(httpsOnly)
	fwCheck := gio.NewSimpleActionStateful("fw-check", nil, glib.NewVariantBoolean(w.fwCheck))
	fwCheck.ConnectActivate(func(*glib.Variant) {
		w.fwCheck = !w.fwCheck
		fwCheck.SetState(glib.NewVariantBoolean(w.fwCheck))
		off := !w.fwCheck
		if err := updateSettings(func(s *settings) { s.NoFirmwareCheck = off }); err != nil {
			w.toast("Setting not saved: " + err.Error())
		}
		if off {
			clear(fwHints)
		}
		for _, d := range w.reg.All() {
			w.checkFirmware(d.Key())
			w.rerender(d.Key())
		}
	})
	w.AddAction(fwCheck)
	appCheck := gio.NewSimpleActionStateful("app-update-check", nil,
		glib.NewVariantBoolean(appUpdateCheckEnabled()))
	appCheck.ConnectActivate(func(*glib.Variant) {
		off := appUpdateCheckEnabled() // the state after this activation
		if err := updateSettings(func(s *settings) { s.NoUpdateCheck = off }); err != nil {
			w.toast("Setting not saved: " + err.Error())
		}
		appCheck.SetState(glib.NewVariantBoolean(!off))
		if off {
			w.setUpdateAvailable("")
		} else {
			w.checkAppUpdate(true)
		}
	})
	w.AddAction(appCheck)
	updateNow := gio.NewSimpleAction("update-now", nil)
	updateNow.ConnectActivate(func(*glib.Variant) { w.checkAppUpdate(true) })
	w.AddAction(updateNow)
	w.NotifyProperty("default-width", func() { w.updateResponsive() })
	w.updateActions()
	w.updateResponsive()
}

// onActionButton runs an action-bar action for the device selected when it was clicked.
// The target key is captured before a possible login dialog, so changing the selection
// while the dialog is open cannot redirect the action to another camera.
func (w *window) onActionButton(key string) {
	if key == "batch" {
		w.onBatch()
		return
	}
	if w.subnetGuard() {
		return
	}
	d := w.selected()
	if d == nil {
		return
	}
	actionKey := d.Key()
	run := func(target *axis.Device) {
		if target == nil {
			target = w.reg.Get(actionKey)
		}
		if target == nil {
			return
		}
		w.runAction(key, target)
	}
	if !actionWithoutLogin(key) && requiresLogin(d) {
		w.unlockThen(d, run)
		return
	}
	run(d)
}

func (w *window) runAction(key string, d *axis.Device) {
	switch key {
	case "browser":
		w.onBrowserFor(d)
	case "preview":
		w.onPreviewFor(d)
	case "identify":
		w.onIdentifyFor(d)
	case "password":
		w.onPasswordFor(d)
	case "network":
		w.onNetworkFor(d)
	case "time":
		w.onTimeFor(d)
	case "restart":
		w.onRestartFor(d)
	case "reset":
		w.onResetFor(d)
	case "firmware":
		w.onFirmwareFor(d)
	}
}

// setupMoreActions puts less frequently used actions into a compact menu button for
// narrow windows. The buttons stay in the action bar during normal operation.
func (w *window) setupMoreActions(bar *gtk.ActionBar) {
	w.moreButton = gtk.NewButtonFromIconName("open-menu-symbolic")
	w.moreButton.SetTooltipText("More actions")
	w.moreButton.SetVisible(false)
	w.morePop = gtk.NewPopover()
	box := gtk.NewBox(gtk.OrientationVertical, 0)
	for _, item := range []struct{ key, label string }{
		{"identify", "Identify"}, {"password", "Set password"}, {"network", "Network"},
		{"time", "Date & time"}, {"restart", "Restart"}, {"reset", "Reset"},
		{"firmware", "Firmware"}, {"batch", "Configure multiple"},
	} {
		key, label := item.key, item.label
		b := gtk.NewButtonWithLabel(label)
		b.AddCSSClass("flat")
		b.SetHAlign(gtk.AlignFill)
		b.ConnectClicked(func() {
			w.morePop.Popdown()
			w.onActionButton(key)
		})
		box.Append(b)
	}
	w.morePop.SetChild(box)
	w.morePop.SetParent(w.moreButton)
	w.moreButton.ConnectClicked(func() { w.morePop.Popup() })
	bar.PackEnd(w.moreButton)
}

// updateResponsive hides secondary columns and moves less important actions into the
// overflow menu when the window gets narrow.
func (w *window) updateResponsive() {
	width := w.Width()
	if width <= 0 {
		width = 1400
	}
	compact := width < 1000
	w.compact, w.compactInit = compact, true
	for _, idx := range []int{serialColumn, firmwareColumn, connColumn, ipv6Column, ifaceColumn} {
		if w.columns == nil || idx >= len(w.columns) || w.columns[idx] == nil {
			continue
		}
		on := !compact
		if idx == ifaceColumn {
			on = !compact && w.showIface
		}
		w.columns[idx].SetVisible(on)
	}
	selectedCount := w.selectionCount()
	secondary := []string{"preview", "identify", "password", "network", "time", "restart", "reset", "firmware", "batch"}
	for _, key := range secondary {
		if b := w.buttons[key]; b != nil {
			b.SetVisible(!compact && actionVisibleFor(key, selectedCount))
		}
	}
	if b := w.buttons["browser"]; b != nil {
		b.SetVisible(actionVisibleFor("browser", selectedCount))
	}
	if w.moreButton != nil {
		w.moreButton.SetVisible(compact)
	}
}

// selectionCount avoids querying the list model while the timer updates visibility.
// GtkListModel.Item is transfer-full and must not be called several times per second.
func (w *window) selectionCount() int {
	if w.selection == nil {
		return 0
	}
	return int(w.selection.Selection().Size())
}

// actionVisible keeps the multi-selection rules for the batch button even in compact mode.
func actionVisibleFor(key string, selected int) bool {
	if key == "batch" {
		return selected >= 2
	}
	return selected < 2
}

// listCell covers GtkListItem and GtkColumnViewCell.
type listCell interface {
	Item() *coreglib.Object
	Child() gtk.Widgetter
	SetChild(gtk.Widgetter)
}

// cell holds the widgets of one table cell. Every cell has a label; some columns add more.
type cell struct {
	root     *gtk.Box
	l        *gtk.Label
	sp       *gtk.Spinner     // status: a query or login check is running
	badge    *gtk.Label       // status: "M" for manually added cameras
	route    *gtk.Box         // ping: route symbol (holds branch or warn)
	fork     *gtk.DrawingArea // ping: reached through a router
	warn     *gtk.Image       // ping: different subnet
	icon     *gtk.Image       // connection: lock
	cleanups []func()         // controllers/signal handlers released at teardown
}

func (ce *cell) addCleanup(f func()) { ce.cleanups = append(ce.cleanups, f) }

func (ce *cell) release() {
	for i := len(ce.cleanups) - 1; i >= 0; i-- {
		ce.cleanups[i]()
	}
	ce.cleanups = nil
}

func (w *window) makeColumn(idx int, c column) *gtk.ColumnViewColumn {
	f := gtk.NewSignalListItemFactory()
	f.ConnectSetup(func(obj *coreglib.Object) {
		ce := &cell{root: gtk.NewBox(gtk.OrientationHorizontal, 6), l: gtk.NewLabel("")}
		l := ce.l
		l.SetXAlign(0)
		l.SetEllipsize(pango.EllipsizeEnd)
		switch idx {
		case serialColumn:
			l.AddCSSClass("monospace")
		case hostColumn, ipColumn, ipv6Column:
			// Links to the web interface. Only the text is clickable: the label doesn't fill
			// the cell, so a click next to it selects the row as usual.
			l.AddCSSClass("monospace")
			if idx != hostColumn {
				l.SetEllipsize(pango.EllipsizeMiddle) // addresses: keep both ends
			}
			l.SetHAlign(gtk.AlignStart)
			l.SetFocusable(true)
			l.SetFocusOnClick(true)
			click := gtk.NewGestureClick()
			click.SetButton(1)
			press := click.ConnectPressed(func(n int, _, _ float64) {
				if n >= 2 && ce.l.HasCSSClass("link-cell") {
					// second click of a double-click: the browser is already open, and
					// the row must not open the network settings on top of it
					click.SetState(gtk.EventSequenceClaimed)
				}
			})
			release := click.ConnectReleased(func(n int, _, _ float64) {
				if n == 1 {
					w.onLink(idx, ce)
				}
			})
			l.AddController(click)
			ce.addCleanup(func() {
				coreglib.InternObject(click).HandlerDisconnect(press)
				coreglib.InternObject(click).HandlerDisconnect(release)
				l.RemoveController(click)
			})
			key := gtk.NewEventControllerKey()
			keyPressed := key.ConnectKeyPressed(func(keyval, _ uint, _ gdk.ModifierType) bool {
				if keyval == gdk.KEY_Return || keyval == gdk.KEY_KP_Enter || keyval == gdk.KEY_space {
					w.onLink(idx, ce)
					return true
				}
				return false
			})
			l.AddController(key)
			ce.addCleanup(func() {
				coreglib.InternObject(key).HandlerDisconnect(keyPressed)
				l.RemoveController(key)
			})
		case statusColumn:
			click := gtk.NewGestureClick()
			release := click.ConnectReleased(func(n int, _, _ float64) {
				if n == 1 {
					w.onStatusClicked(ce)
				}
			})
			l.AddController(click)
			ce.addCleanup(func() {
				coreglib.InternObject(click).HandlerDisconnect(release)
				l.RemoveController(click)
			})
			l.SetFocusable(true)
			l.SetFocusOnClick(true)
			key := gtk.NewEventControllerKey()
			keyPressed := key.ConnectKeyPressed(func(keyval, _ uint, _ gdk.ModifierType) bool {
				if keyval == gdk.KEY_Return || keyval == gdk.KEY_KP_Enter || keyval == gdk.KEY_space {
					w.onStatusClicked(ce)
					return true
				}
				return false
			})
			l.AddController(key)
			ce.addCleanup(func() {
				coreglib.InternObject(key).HandlerDisconnect(keyPressed)
				l.RemoveController(key)
			})
			l.SetHAlign(gtk.AlignStart)
			l.SetHExpand(true)
			ce.sp = gtk.NewSpinner()
			ce.sp.SetVisible(false)
			ce.badge = gtk.NewLabel("M")
			ce.badge.AddCSSClass("manual-badge")
			ce.badge.SetVAlign(gtk.AlignCenter)
			ce.badge.SetVisible(false)
		case pingColumn:
			l.SetHExpand(true)
			ce.fork = newForkSymbol()
			ce.warn = gtk.NewImageFromIconName("dialog-warning-symbolic")
			ce.warn.AddCSSClass("warning")
			ce.route = gtk.NewBox(gtk.OrientationHorizontal, 0)
			ce.route.SetVAlign(gtk.AlignCenter)
			ce.route.Append(ce.fork)
			ce.route.Append(ce.warn)
			ce.route.SetVisible(false)
		case connColumn:
			ce.icon = gtk.NewImage()
			ce.icon.SetVisible(false)
			ce.root.Append(ce.icon)
		}
		if ce.sp != nil {
			ce.root.Append(ce.sp)
		}
		ce.root.Append(l)
		if ce.badge != nil {
			ce.root.Append(ce.badge)
		}
		if ce.route != nil {
			ce.root.Append(ce.route)
		}
		if c.min > 0 {
			ce.root.SetSizeRequest(c.min, -1)
		}
		// right-click on a row: context menu
		menu := gtk.NewGestureClick()
		menu.SetButton(3)
		menuPressed := menu.ConnectPressed(func(_ int, x, y float64) {
			if key := w.keyOfCell(idx, ce); key != "" {
				w.onRowMenu(key, ce.root, x, y)
			}
		})
		ce.root.AddController(menu)
		ce.addCleanup(func() {
			coreglib.InternObject(menu).HandlerDisconnect(menuPressed)
			ce.root.RemoveController(menu)
		})
		rowKey := gtk.NewEventControllerKey()
		rowKey.SetPropagationPhase(gtk.PhaseCapture)
		rowPressed := rowKey.ConnectKeyPressed(func(keyval, _ uint, state gdk.ModifierType) bool {
			if keyval == gdk.KEY_Menu || (keyval == gdk.KEY_F10 && state&gdk.ShiftMask != 0) {
				if key := w.keyOfCell(idx, ce); key != "" {
					w.onRowMenu(key, ce.root, 0, 0)
					return true
				}
			}
			return false
		})
		ce.root.AddController(rowKey)
		ce.addCleanup(func() {
			coreglib.InternObject(rowKey).HandlerDisconnect(rowPressed)
			ce.root.RemoveController(rowKey)
		})
		w.parts[coreglib.InternObject(ce.root).Native()] = ce
		obj.Cast().(listCell).SetChild(ce.root)
	})
	cellOf := func(lc listCell) *cell {
		return w.parts[coreglib.InternObject(lc.Child()).Native()]
	}
	f.ConnectBind(func(obj *coreglib.Object) {
		lc := obj.Cast().(listCell)
		key := lc.Item().Cast().(*gtk.StringObject).String()
		ce := cellOf(lc)
		if ce == nil {
			return
		}
		if ce.sp != nil {
			w.spin[key] = ce.sp
		}
		cells := w.cells[key]
		if len(cells) < len(columns) {
			cells = make([]*cell, len(columns))
			w.cells[key] = cells
		}
		cells[idx] = ce
		if d := w.reg.Get(key); d != nil {
			w.render(key, ce, idx, d)
		}
	})
	f.ConnectUnbind(func(obj *coreglib.Object) {
		lc := obj.Cast().(listCell)
		key := lc.Item().Cast().(*gtk.StringObject).String()
		ce := cellOf(lc)
		if cells := w.cells[key]; cells != nil && cells[idx] == ce {
			cells[idx] = nil
		}
		if ce != nil && ce.sp != nil && w.spin[key] == ce.sp {
			ce.sp.Stop()
			delete(w.spin, key)
		}
	})
	f.ConnectTeardown(func(obj *coreglib.Object) {
		if c := obj.Cast().(listCell).Child(); c != nil {
			ptr := coreglib.InternObject(c).Native()
			if ce := w.parts[ptr]; ce != nil {
				ce.release()
				delete(w.parts, ptr)
			}
		}
	})
	col := gtk.NewColumnViewColumn(c.title, &f.ListItemFactory)
	if c.width > 0 {
		col.SetFixedWidth(c.width)
	} else {
		col.SetExpand(true)
	}
	col.SetResizable(true)
	less := c.less
	if less == nil {
		less = func(a, b *axis.Device) bool {
			return strings.ToLower(c.text(a)) < strings.ToLower(c.text(b))
		}
	}
	sorter := gtk.NewCustomSorter(func(a, b unsafe.Pointer) int {
		da, db := w.reg.Get(keyOf(a)), w.reg.Get(keyOf(b))
		switch {
		case da == nil || db == nil:
			return 0
		case less(da, db):
			return -1
		case less(db, da):
			return 1
		}
		return 0
	})
	col.SetSorter(&sorter.Sorter)
	return col
}

// newForkSymbol draws the "reached through a router" symbol: a path that forks, in the
// current foreground color (Adwaita has no such icon).
func newForkSymbol() *gtk.DrawingArea {
	a := gtk.NewDrawingArea()
	a.SetContentWidth(16)
	a.SetContentHeight(16)
	a.SetDrawFunc(func(a *gtk.DrawingArea, cr *cairo.Context, width, height int) {
		c := a.Color()
		cr.SetSourceRGBA(float64(c.Red()), float64(c.Green()), float64(c.Blue()), float64(c.Alpha()))
		cr.SetLineWidth(1.5)
		cr.SetLineCap(cairo.LineCapRound)
		cr.SetLineJoin(cairo.LineJoinRound)
		x0, y0 := float64(width-16)/2, float64(height-16)/2
		path := func(pts ...float64) {
			cr.MoveTo(x0+pts[0], y0+pts[1])
			for i := 2; i+1 < len(pts); i += 2 {
				cr.LineTo(x0+pts[i], y0+pts[i+1])
			}
			cr.Stroke()
		}
		path(5, 14.5, 5, 2)            // trunk
		path(2.5, 4.5, 5, 2, 7.5, 4.5) // its arrow head
		path(5, 10, 11, 6, 11, 2)      // branch
		path(8.5, 4.5, 11, 2, 13.5, 4.5)
	})
	return a
}

func keyOf(p unsafe.Pointer) string {
	return coreglib.Take(p).Cast().(*gtk.StringObject).String()
}

// keyOfCell returns the device key the cell ce of column idx is bound to.
func (w *window) keyOfCell(idx int, ce *cell) string {
	for key, cells := range w.cells {
		if cells[idx] == ce {
			return key
		}
	}
	return ""
}

// busy: a query is running for the device whose result may change the status.
func (w *window) busy(key string, d *axis.Device) bool {
	return d.Online && (!d.Enriched || w.infoPending[key])
}

// rerender updates all visible cells of the device.
func (w *window) rerender(key string) {
	dev := w.reg.Get(key)
	if dev == nil {
		return
	}
	for i, ce := range w.cells[key] {
		if ce != nil {
			w.render(key, ce, i, dev)
		}
	}
}

// setTip changes a tooltip only when its text changes. Cells are rendered again on every
// ping (2 s); setting the tooltip each time – worse, clearing it first – makes an open
// tooltip close and reopen.
func setTip(w interface {
	TooltipText() string
	SetTooltipText(string)
}, text string) {
	if w.TooltipText() != text {
		w.SetTooltipText(text)
	}
}

// setLink gives a label the look of a link (link color, underline on hover, pointer).
func setLink(l *gtk.Label, on bool) {
	if on {
		l.AddCSSClass("link-cell")
		l.SetCursorFromName("pointer")
	} else {
		l.RemoveCSSClass("link-cell")
		l.SetCursor(nil)
	}
}

// linkVia maps a link column to the address it opens.
func linkVia(idx int) axis.WebVia {
	switch idx {
	case ipColumn:
		return axis.ViaIPv4
	case ipv6Column:
		return axis.ViaIPv6
	}
	return axis.ViaHostname
}

func (w *window) render(key string, ce *cell, idx int, d *axis.Device) {
	l := ce.l
	l.SetText(columns[idx].text(d))
	switch idx {
	case hostColumn, ipColumn, ipv6Column:
		w.renderLink(ce, idx, d)
	case pingColumn:
		w.renderPing(ce, d)
	case connColumn:
		renderConnection(ce, d)
	case statusColumn:
		w.renderStatus(key, ce, d)
	}
}

// renderLink: host name and addresses open the web interface via exactly that address.
func (w *window) renderLink(ce *cell, idx int, d *axis.Device) {
	l := ce.l
	url, forwarding := d.WebLink(linkVia(idx))
	link := l.Text() != "" && url != ""
	setLink(l, link)
	l.RemoveCSSClass("dim-label")
	tip := ""
	switch {
	case !link:
	case idx == ipColumn && d.Status() == axis.StatusNoRoute:
		tip = "Click for a command that makes this address reachable"
	case forwarding:
		tip = "Open the web interface through a local forwarding port"
	default:
		tip = "Open the web interface via this address"
	}
	if link {
		tip += "\nRight-click for copy options"
	}
	if idx == ipv6Column {
		switch {
		case d.UnusableLinkLocal() != "":
			l.AddCSSClass("dim-label")
			tip = "Link-local address reported by the camera. It only works within the " +
				"camera's own network segment – this computer reaches the camera through a " +
				"router, so it cannot use this address."
		case d.PreferredIPv6() == "":
			tip = "No IPv6 address known"
		case len(d.IPv6) > 1:
			tip = "All IPv6 addresses:\n" + strings.Join(d.IPv6, "\n") + "\n\n" + tip
		}
	}
	setTip(l, tip)
}

// onLink opens the web interface via the address in the clicked cell.
func (w *window) onLink(idx int, ce *cell) {
	if !ce.l.HasCSSClass("link-cell") {
		return
	}
	d := w.reg.Get(w.keyOfCell(idx, ce))
	if d == nil {
		return
	}
	if idx == ipColumn && d.Status() == axis.StatusNoRoute {
		w.subnetHelp(d)
		return
	}
	url, forwarding := d.WebLink(linkVia(idx))
	switch {
	case url == "":
	case forwarding:
		w.openIPv6(d)
	default:
		w.launchWeb(url)
	}
}

// renderPing: round-trip time on the left, the route symbol on the right.
func (w *window) renderPing(ce *cell, d *axis.Device) {
	l := ce.l
	l.RemoveCSSClass("warning")
	pingTip := ""
	if !d.PingAt.IsZero() {
		tip := "Last ping: " + d.PingAt.Format("15:04:05") + " (every 2 s)"
		switch {
		case d.Ping < 0 && d.PingAddr != "":
			tip += "\nNo reply from " + d.PingAddr
		case d.Ping < 0:
			tip += "\nNo reply"
		case d.PingAddr != "":
			tip += "\nvia " + d.PingAddr
			if f := axis.AddrFamily(d.PingAddr); f != "" {
				tip += " (" + f + ")"
			}
		}
		pingTip = tip
		if d.Ping < 0 {
			l.AddCSSClass("warning")
		}
	}
	setTip(l, pingTip)
	route := routeOf(d)
	ce.route.SetVisible(route != routeLocal)
	ce.fork.SetVisible(route == routeRouter)
	ce.warn.SetVisible(route == routeNoRoute)
	if route == routeLocal {
		setTip(ce.route, "")
		return
	}
	var parts []string
	if d.RemoteIPv4Known {
		parts = append(parts, "IPv4: "+localOrRouter(d.RemoteIPv4, route == routeNoRoute))
	}
	if d.RemoteIPv6Known {
		parts = append(parts, "IPv6: "+localOrRouter(d.RemoteIPv6, false))
	}
	tip := ""
	if len(parts) > 0 {
		tip = "Route – " + strings.Join(parts, ", ") + "\n\n"
	}
	if route == routeNoRoute {
		tip += "The camera is on this network, but its address is in a subnet this computer " +
			"has no address in.\nClick the status for a command that makes it reachable."
	} else {
		tip += "The camera is in another subnet than this computer and is reached through a " +
			"router (gateway)."
	}
	setTip(ce.route, tip)
}

// renderConnection: green lock = HTTPS with a certificate valid for the host name, grey
// lock = HTTPS otherwise, red open lock = HTTP (ADR 0015; display only).
func renderConnection(ce *cell, d *axis.Device) {
	for _, c := range []string{"success", "error", "dim-label"} {
		ce.icon.RemoveCSSClass(c)
	}
	tip := ""
	ce.icon.SetVisible(d.Connection() != "")
	switch d.Connection() {
	case "HTTPS":
		ce.icon.SetFromIconName("channel-secure-symbolic")
		switch {
		case d.CertValid == nil:
			ce.icon.AddCSSClass("dim-label")
			tip = "Encrypted – certificate status not checked yet"
		case *d.CertValid:
			ce.icon.AddCSSClass("success")
			tip = "Encrypted – the certificate is valid for " + d.WebHostname()
		default:
			ce.icon.AddCSSClass("dim-label")
			tip = "Encrypted – the certificate is not valid for the host name " +
				"(e.g. self-signed) and is not checked"
		}
	case "HTTP":
		ce.icon.SetFromIconName("channel-insecure-symbolic")
		ce.icon.AddCSSClass("error")
		if d.Scheme == "http" {
			tip = "Unencrypted – explicitly selected in the manual URL"
		} else {
			tip = "Unencrypted – the device does not offer HTTPS"
		}
	}
	setTip(ce.root, tip)
}

// manualSpec returns the manual entry d belongs to ("" = discovered). The expansion of
// large ranges happens once in the background; rendering a ping must never parse ranges
// on the GTK thread.
func (w *window) manualSpec(d *axis.Device) string {
	if len(w.manual) == 0 {
		return ""
	}
	k := d.Key() + "|" + d.IP + "|" + d.ResolvedIPv4 + "|" + d.Hostname
	if spec, ok := w.manualSpecs[k]; ok {
		return spec
	}
	spec := ""
	if w.manualIndex != nil {
		for _, candidate := range []string{d.IP, d.ResolvedIPv4, d.Hostname} {
			if candidate == "" {
				continue
			}
			if s, ok := w.manualIndex[strings.ToLower(candidate)]; ok {
				spec = s
				break
			}
		}
	}
	if len(w.manualSpecs) > 2048 {
		clear(w.manualSpecs)
	}
	w.manualSpecs[k] = spec
	return spec
}

// rebuildManualIndex expands manual entries in a worker goroutine and publishes a
// read-only address/hostname index on the GTK thread.
func (w *window) rebuildManualIndex() {
	w.manualIndexGen++
	gen := w.manualIndexGen
	w.manualIndex = map[string]string{}
	specs := slices.Clone(w.manual)
	go func() {
		idx := map[string]string{}
		for _, spec := range specs {
			entries, err := axis.ParseManual(spec)
			if err != nil {
				continue
			}
			for _, e := range entries {
				for _, dev := range e.Devices {
					for _, candidate := range []string{dev.IP, dev.ResolvedIPv4, dev.Hostname} {
						if candidate != "" {
							idx[strings.ToLower(candidate)] = spec
						}
					}
				}
			}
		}
		ui(func() {
			if w.manualIndexGen != gen {
				return
			}
			w.manualIndex = idx
			w.manualSpecs = map[string]string{}
			for _, d := range w.reg.All() {
				w.rerender(d.Key())
			}
		})
	}()
}

func (w *window) renderStatus(key string, ce *cell, d *axis.Device) {
	l := ce.l
	for _, c := range []string{"success", "warning", "error", "dim-label"} {
		l.RemoveCSSClass(c)
	}
	setLink(l, false)
	tip := "" // set once at the end: clearing it first closes an open tooltip on every ping
	if spec := w.manualSpec(d); spec != "" {
		ce.badge.SetVisible(true)
		setTip(ce.badge, "Added manually: "+spec)
		ce.badge.UpdateProperty([]gtk.AccessibleProperty{gtk.AccessiblePropertyLabel},
			[]coreglib.Value{*coreglib.NewValue("Added manually: " + spec)})
	} else {
		ce.badge.SetVisible(false)
	}
	busy := w.busy(key, d)
	if sp := w.spin[key]; sp != nil {
		sp.SetVisible(busy)
		if busy {
			sp.Start()
		} else {
			sp.Stop()
		}
	}
	// Clickable statuses look like links; color otherwise marks glyphs, not text.
	switch {
	case busy:
		l.AddCSSClass("dim-label")
		if w.infoPending[key] {
			l.SetText("Checking login …")
		} else {
			l.SetText("Querying …")
		}
	case d.Status() == axis.StatusNoRoute:
		setLink(l, true)
		l.SetText("⚠ " + axis.StatusNoRoute)
		tip = "The camera is on this network, but its address is in a subnet this " +
			"computer has no address in.\nClick for a command that makes it reachable."
	case !d.Online:
		l.AddCSSClass("dim-label")
	case d.Status() == axis.StatusUnresolved:
		l.AddCSSClass("warning")
		l.SetText("⚠ " + axis.StatusUnresolved)
		tip = "The hostname could not be resolved. Check DNS or enter an IP address."
	case d.Status() == axis.StatusNoVAPIX:
		l.AddCSSClass("warning")
		l.SetText("⚠ " + axis.StatusNoVAPIX)
		tip = "The device answers, but none of the Axis VAPIX interfaces this app " +
			"uses (basicdeviceinfo.cgi, systemready.cgi, param.cgi, pwdgrp.cgi).\n\n" +
			"Possible causes: not an Axis device, a web server or proxy in front of it, or " +
			"very old firmware (5.x and older) that the app cannot query. Opening the web " +
			"interface shows which one it is; update very old firmware with the AXIS Device " +
			"Manager or the camera's web interface."
	case d.AuthFailed:
		setLink(l, true)
		l.SetText("🔑 " + axis.StatusAuthFailed)
		tip = "User name or password rejected (or no admin rights) – click to log in again"
	case d.Status() == axis.StatusLoggedIn:
		l.AddCSSClass("success")
		l.SetText("✓ " + axis.StatusLoggedIn)
		tip = "Credentials verified"
	case d.Status() == axis.StatusNotLoggedIn:
		setLink(l, true)
		l.SetText("🔑 " + axis.StatusNotLoggedIn)
		tip = "Device is set up, password not entered yet – click to log in"
		if d.IsLocked() {
			tip += "\nThe device only shows firmware and exact model after login."
		}
	case d.NeedsSetup != nil && *d.NeedsSetup:
		setLink(l, true)
		tip = "Click to create the first administrator"
	default:
		l.AddCSSClass("warning")
	}
	setTip(l, tip)
}

// onStatusClicked: a click on "Not logged in"/"Wrong password" logs in, on
// "No password set" sets up.
func (w *window) onStatusClicked(ce *cell) {
	key := w.keyOfCell(statusColumn, ce)
	d := w.reg.Get(key)
	switch {
	case d == nil:
	case d.Status() == axis.StatusNoRoute:
		w.subnetHelp(d)
	case !d.Online:
	case d.AuthFailed || d.Status() == axis.StatusNotLoggedIn:
		w.unlock(d)
	case d.NeedsSetup != nil && *d.NeedsSetup:
		w.selectKey(key)
		w.passwordAction(d)
	}
}

// selectKey selects the device key in the table.
func (w *window) selectKey(key string) {
	for i := uint(0); i < w.selection.NItems(); i++ {
		if w.selection.Item(i).Cast().(*gtk.StringObject).String() == key {
			w.selection.SelectItem(i, true)
			return
		}
	}
}

// unlock asks for credentials and reads the locked device info with them.
func (w *window) unlock(d *axis.Device) { w.unlockThen(d, nil) }

// unlockThen logs in and, after success, runs after (e.g. the action the user
// originally clicked). The action receives the device it was started for, not whichever
// row happens to be selected when the asynchronous login finishes.
func (w *window) unlockThen(d *axis.Device, after func(*axis.Device)) {
	key := d.Key()
	w.selectKey(key)
	if d.CanCreateUser() {
		// Factory state: there is no user to log in as – create one instead. Never call
		// withLogin here: it would come back to passwordAction (endless recursion).
		w.passwordAction(d)
		return
	}
	withLogin(w, d, "Log in", func(ctx context.Context, c *axis.Client) (axis.Device, error) {
		return loginInfo(ctx, c)
	}, func(info axis.Device) {
		dev := w.reg.Get(key)
		if dev != nil {
			w.onDevice(context.Background(), asUpdate(info, dev))
			dev = w.reg.Get(key)
			if dev == nil && info.Serial != "" {
				dev = w.reg.Get(info.Serial)
			}
		}
		if after != nil && dev != nil {
			after(dev)
		}
	})
}

// subnetGuard shows the foreign-subnet hint instead of an action that cannot work.
// It reports true if the hint was shown.
func (w *window) subnetGuard() bool {
	if d := w.selected(); d != nil && d.Status() == axis.StatusNoRoute {
		w.subnetHelp(d)
		return true
	}
	return false
}

func (w *window) matches(obj *coreglib.Object) bool {
	d := w.reg.Get(obj.Cast().(*gtk.StringObject).String())
	return deviceMatches(d, w.search.Text())
}

// deviceMatches is the filter predicate (also used to count matches).
func deviceMatches(d *axis.Device, query string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return true
	}
	if d == nil {
		return false
	}
	route := ""
	if d.RemoteIPv4Known || d.RemoteIPv6Known {
		route = "local"
		if routeOf(d) != routeLocal {
			route = "remote"
		}
	}
	for _, s := range []string{d.Model, d.Serial, d.Hostname, d.IP, d.IPv4(), ipv6Text(d),
		d.Iface, d.Firmware, d.Name, d.Status(), d.Connection(), route} {
		if strings.Contains(strings.ToLower(s), q) {
			return true
		}
	}
	return false
}

func (w *window) toast(msg string) {
	t := adw.NewToast(tr(msg))
	t.SetTimeout(5)
	w.toasts.AddToast(t)
}

// forgetCredentials clears the stored logins and resets the visible login state.
func (w *window) forgetCredentials() {
	w.creds = map[string][2]string{}
	w.infoAt = map[string]time.Time{}
	w.infoPending = map[string]bool{}
	w.infoRunning = map[string]bool{}
	w.infoToken = map[string]uint64{}
	w.reg.ClearAuth()
	for _, d := range w.reg.All() {
		w.rerender(d.Key())
	}
	w.updateActions()
}

// selected returns the selected device if exactly one is selected.
func (w *window) selected() *axis.Device {
	if devs := w.selectedDevices(); len(devs) == 1 {
		return devs[0]
	}
	return nil
}

// selectedDevices returns all selected devices in display order.
func (w *window) selectedDevices() []*axis.Device {
	set := w.selection.Selection()
	var out []*axis.Device
	for i := uint64(0); i < set.Size(); i++ {
		obj := w.selection.Item(set.Nth(uint(i)))
		if obj == nil {
			continue
		}
		if d := w.reg.Get(obj.Cast().(*gtk.StringObject).String()); d != nil {
			out = append(out, d)
		}
	}
	return out
}

func (w *window) updateActions() {
	sel := w.selectedDevices()
	usable := len(sel) == 1 && sel[0].Online && sel[0].IP != ""
	online := 0
	for _, d := range sel {
		if d.Online && d.IP != "" {
			online++
		}
	}
	locked := len(sel) == 1 && requiresLogin(sel[0])
	for k, b := range w.buttons {
		if img := w.locks[k]; img != nil {
			img.SetVisible(locked && !actionWithoutLogin(k))
		}
		if k == "batch" {
			b.SetSensitive(online >= 2)
			b.SetVisible(len(sel) >= 2)
			continue
		}
		tip := "" // set once: clearing it first closes an open tooltip
		if k == "firmware" {
			b.SetSensitive(online >= 1)
			tip = "Compare with axis.com and update the firmware"
		} else if k == "password" {
			b.SetSensitive(usable)
			b.SetVisible(len(sel) < 2)
			switch {
			case len(sel) == 1 && sel[0].Unlocked:
				w.contents[k].SetLabel("Change password")
				tip = "Change the password of a user"
			case len(sel) == 1 && !sel[0].CanCreateUser():
				w.contents[k].SetLabel("Change password")
				tip = "Log in first – then the password can be changed"
			default:
				w.contents[k].SetLabel("Set password")
				tip = "Create the first administrator (factory state)"
			}
		} else {
			b.SetSensitive(usable)
			b.SetVisible(len(sel) < 2)
			switch k {
			case "reset":
				tip = "Reset to factory defaults"
			case "preview":
				tip = "Tries anonymous access; asks for login only if the camera requires it"
			case "browser":
				tip = "Opens the web interface – log in there if required"
			case "identify":
				tip = fmt.Sprintf("Flashes the status LED for %d s (some models also play a sound)",
					int(axis.IdentifyDuration/time.Second))
			}
		}
		if locked && !actionWithoutLogin(k) {
			if k == "password" {
				tip = "Log in required – then the password can be changed"
			} else {
				tip = "Log in required – click to log in"
			}
		}
		setTip(b, tip)
	}
	n := w.keys.NItems()
	shown := uint(0)
	for _, d := range w.reg.All() {
		if deviceMatches(d, w.search.Text()) {
			shown++
		}
	}
	if w.countLabel != nil {
		switch {
		case n == 0:
			w.countLabel.SetText("")
		case shown == n:
			w.countLabel.SetText(nfmt(int(n), "1 device", "%d devices"))
		default:
			w.countLabel.SetText(fmt.Sprintf("%d of %s", shown, nfmt(int(n), "1 device", "%d devices")))
		}
	}
	w.updateEmptyState()
	switch {
	case n == 0:
		w.stack.SetVisibleChildName("empty")
	case shown == 0:
		w.stack.SetVisibleChildName("nofilter")
	default:
		w.stack.SetVisibleChildName("list")
	}
	w.updateResponsive()
}

func (w *window) updateEmptyState() {
	if w.emptyPage == nil || w.keys.NItems() > 0 {
		return
	}
	if !w.scanAt.IsZero() && time.Since(w.scanAt) >= 3*time.Second {
		w.emptyPage.SetTitle("No Axis devices found")
		w.emptyPage.SetDescription("No camera answered on the local network. Check the connection, " +
			"Bonjour/Avahi and the firewall, or add a camera manually.")
	} else {
		w.emptyPage.SetTitle("Searching for Axis devices …")
		w.emptyPage.SetDescription("Devices on the local network are found via Bonjour/mDNS and SSDP.")
	}
}

// ---------------------------------------------------------------- Discovery

func (w *window) rescan() {
	if w.cancelScan != nil {
		w.cancelScan()
	}
	w.keys.Splice(0, w.keys.NItems(), nil)
	w.reg = axis.NewRegistry()
	w.cells = map[string][]*cell{}
	w.manualSpecs = map[string]string{}
	w.spin = map[string]*gtk.Spinner{}
	w.infoPending = map[string]bool{}
	w.infoRunning = map[string]bool{}
	w.infoToken = map[string]uint64{}
	w.scanAt = time.Now()
	w.rebuildManualIndex()
	w.updateActions()

	if demoMode() {
		w.loadDemo()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	w.cancelScan = cancel
	scan := &scanState{ctx: ctx, w: w, pending: map[string]axis.Device{}}
	w.disc = axis.Discover(ctx, scan.add,
		func(err error) {
			ui(func() {
				if ctx.Err() == nil {
					w.toast(err.Error())
				}
			})
		})
	for _, addr := range w.manual {
		if err := w.disc.AddManual(addr); err != nil {
			w.toast("Manual camera " + addr + ": " + err.Error())
		}
	}
}

// onAddManual opens the dialog for manually added cameras: enter one or more targets
// and see the entries that are currently monitored.
func (w *window) onAddManual() {
	dlg := newFormDialog("Manual cameras", "Add", 520)
	entry := entryRow("Cameras", "")
	entry.SetTooltipText("e.g. 192.168.0.10-20, camera.local")
	dlg.add(boxedList(entry))
	// one line under the field, the full syntax behind the help button (like the macOS app)
	short := note("IP addresses, host names, URLs, ranges or CIDR prefixes – separated by " +
		"commas or spaces.")
	short.SetHExpand(true)
	syntax := gtk.NewLabel("Adds cameras that discovery doesn't find – for example in another " +
		"subnet, via host name or IPv6. Entries may be IP addresses, host names, complete " +
		"http(s) URLs, CIDR prefixes (192.168.0.0/24), ranges (192.168.0.10-192.168.0.20, " +
		"192.168.0.10-20) or wildcards (192.168.0.*). Separate several entries with comma, " +
		"semicolon and/or spaces. Ping, offline detection and the VAPIX queries run exactly " +
		"like for discovered devices. For a link-local IPv6 address append the interface, " +
		"e.g. fe80::1234%eth0.")
	syntax.SetWrap(true)
	syntax.SetMaxWidthChars(48)
	syntax.SetXAlign(0)
	for _, f := range []func(int){syntax.SetMarginTop, syntax.SetMarginBottom, syntax.SetMarginStart, syntax.SetMarginEnd} {
		f(6)
	}
	pop := gtk.NewPopover()
	pop.SetChild(syntax)
	help := gtk.NewMenuButton()
	help.SetIconName("help-about-symbolic")
	help.SetTooltipText("Accepted formats")
	help.AddCSSClass("flat")
	help.AddCSSClass("circular")
	help.SetVAlign(gtk.AlignStart)
	help.SetPopover(pop)
	hint := gtk.NewBox(gtk.OrientationHorizontal, 6)
	hint.Append(short)
	hint.Append(help)
	dlg.add(hint)

	lb := gtk.NewListBox()
	lb.SetSelectionMode(gtk.SelectionNone)
	lb.AddCSSClass("boxed-list")
	if len(w.manual) > 0 {
		dlg.add(heading("Monitored entries"))
		for _, spec := range w.manual {
			lb.Append(w.manualRow(lb, spec))
		}
		dlg.add(lb)
	}
	dlg.apply.ConnectClicked(func() {
		raw := entry.Text()
		dlg.busy(true)
		// Parsing/expanding large ranges can take a moment; keep the GTK thread free.
		async(func() ([]axis.ManualEntry, error) {
			return axis.ParseManual(raw)
		}, func(entries []axis.ManualEntry) {
			dlg.busy(false)
			if err := w.addParsed(entries); err != nil {
				dlg.toast(err.Error())
				return
			}
			dlg.Close()
		}, func(err error) {
			dlg.busy(false)
			dlg.toast(err.Error())
		})
	})
	dlg.Present(w)
	entry.GrabFocus()
}

// manualRow shows a manually added entry with a button to stop monitoring it.
func (w *window) manualRow(lb *gtk.ListBox, spec string) gtk.Widgetter {
	r := adw.NewActionRow()
	r.SetTitle(spec)
	r.SetSubtitle("Added manually")
	rm := gtk.NewButtonFromIconName("list-remove-symbolic")
	rm.SetTooltipText("Stop monitoring this entry")
	rm.SetVAlign(gtk.AlignCenter)
	rm.AddCSSClass("flat")
	var clickHandle coreglib.SignalHandle
	clickHandle = rm.ConnectClicked(func() {
		coreglib.InternObject(rm).HandlerDisconnect(clickHandle)
		w.removeManual(spec)
		lb.Remove(r)
	})
	r.AddSuffix(rm)
	return r
}

// addParsed starts monitoring all new entries and stores them in the settings.
func (w *window) addParsed(entries []axis.ManualEntry) error {
	var added []axis.ManualEntry
	seen := map[string]bool{}
	for _, e := range entries {
		if seen[e.Spec] || slices.Contains(w.manual, e.Spec) {
			continue
		}
		seen[e.Spec] = true
		added = append(added, e)
	}
	if len(added) == 0 {
		return errors.New("these cameras are already being monitored")
	}
	for _, e := range added {
		w.manual = append(w.manual, e.Spec)
		clear(w.manualSpecs)
		if w.disc != nil {
			for _, dev := range e.Devices {
				w.disc.AddDevice(dev)
			}
		}
	}
	if err := updateSettings(func(s *settings) { s.Manual = w.manual }); err != nil {
		w.toast("Entries not saved: " + err.Error())
	}
	w.rebuildManualIndex()
	return nil
}

// onRowMenu offers address and URL copies, opening via IPv6, and removing manual entries.
func (w *window) onRowMenu(key string, anchor gtk.Widgetter, x, y float64) {
	d := w.reg.Get(key)
	if d == nil {
		return
	}
	spec := w.manualSpec(d)
	if spec == "" && len(w.manual) > 0 {
		// One-off lookup on the user's right-click; routine rendering stays asynchronous.
		spec = axis.ManualSpecFor(w.manual, d)
	}
	hasIPv6 := d.PreferredIPv6() != "" && d.Online
	pop := gtk.NewPopover()
	pop.AddCSSClass("menu")
	pop.SetHasArrow(false)
	box := gtk.NewBox(gtk.OrientationVertical, 0)
	item := func(text, tip string, cb func()) {
		b := gtk.NewButtonWithLabel(text)
		b.AddCSSClass("flat")
		b.SetHAlign(gtk.AlignFill)
		b.SetTooltipText(tip)
		if l, ok := b.Child().(*gtk.Label); ok {
			l.SetXAlign(0)
		}
		b.ConnectClicked(func() {
			pop.Popdown()
			cb()
		})
		box.Append(b)
	}
	copyItem := func(label, text string) {
		if text != "" {
			item(label, text, func() { w.Clipboard().SetText(text) })
		}
	}
	for _, link := range []struct {
		idx        int
		label, via string
	}{
		{hostColumn, "hostname", "hostname"},
		{ipColumn, "IPv4 address", "IPv4"},
		{ipv6Column, "IPv6 address", "IPv6"},
	} {
		addr := columns[link.idx].text(d)
		if addr == "" {
			continue
		}
		copyItem("Copy "+link.label, addr)
		url, _ := d.WebLink(linkVia(link.idx))
		copyItem("Copy URL via "+link.via, url)
	}
	if hasIPv6 {
		if box.FirstChild() != nil {
			box.Append(gtk.NewSeparator(gtk.OrientationHorizontal))
		}
		item("Open website via IPv6", "Link-local addresses are forwarded through a local port",
			func() { w.openIPv6(d) })
	}
	if spec != "" {
		if box.FirstChild() != nil {
			box.Append(gtk.NewSeparator(gtk.OrientationHorizontal))
		}
		if spec != d.IP {
			// the entry may be a range/wildcard: name it, the whole entry is removed
			h := gtk.NewLabel("Manual entry " + spec)
			h.AddCSSClass("dim-label")
			h.SetXAlign(0)
			for _, f := range []func(int){h.SetMarginStart, h.SetMarginEnd} {
				f(12)
			}
			h.SetMarginTop(8)
			box.Append(h)
		}
		item("Remove from list", "Stop monitoring "+spec, func() { w.removeManual(spec) })
	}
	if box.FirstChild() == nil {
		return
	}
	w.selectKey(key)
	pop.SetChild(box)
	pop.SetParent(anchor)
	var closed coreglib.SignalHandle
	closed = pop.ConnectClosed(func() {
		// The menu is rebuilt each time. Release handlers that retain the popover.
		coreglib.InternObject(pop).HandlerDisconnect(closed)
		pop.SetChild(nil)
		pop.Unparent()
	})
	rect := gdk.NewRectangle(int(x), int(y), 1, 1)
	pop.SetPointingTo(&rect)
	pop.Popup()
}

// removeManual stops monitoring an entry and updates the stored list. The device list
// is rebuilt by a new discovery run (remaining entries are added to it again).
func (w *window) removeManual(spec string) {
	i := slices.Index(w.manual, spec)
	if i < 0 {
		return
	}
	w.manual = slices.Delete(w.manual, i, i+1)
	if err := updateSettings(func(s *settings) { s.Manual = w.manual }); err != nil {
		w.toast("Setting not saved: " + err.Error())
	}
	w.forgetRemoved(spec)
	w.rebuildManualIndex()
	w.rescan()
}

// forgetRemoved drops credentials/timestamps of devices that belonged to spec, so a
// camera later reusing the address doesn't get the old password.
func (w *window) forgetRemoved(spec string) {
	entries, err := axis.ParseManual(spec)
	if err != nil {
		return
	}
	match := map[string]bool{}
	for _, e := range entries {
		for _, dev := range e.Devices {
			if dev.IP != "" {
				match[dev.IP] = true
				match[strings.ToLower(dev.IP)] = true
			}
			if dev.Hostname != "" {
				match[strings.ToLower(dev.Hostname)] = true
			}
		}
	}
	for _, d := range w.reg.All() {
		if !match[d.IP] && !match[strings.ToLower(d.IP)] && !match[strings.ToLower(d.Hostname)] &&
			!match[d.ResolvedIPv4] {
			continue
		}
		delete(w.creds, d.Key())
		delete(w.infoAt, d.Key())
		delete(w.infoPending, d.Key())
		delete(w.infoRunning, d.Key())
		delete(w.infoToken, d.Key())
	}
}

func (w *window) onDevice(ctx context.Context, d axis.Device) {
	if ctx.Err() != nil {
		return // Ergebnis eines alten Suchlaufs
	}
	var wasOnline bool
	if old := w.reg.Get(d.Key()); old != nil {
		wasOnline = old.Online
	}
	ch := w.reg.Update(d)
	key := ch.Key
	if key == "" {
		return
	}
	if dev := w.reg.Get(key); !ch.Added && ch.Removed == "" && dev != nil && dev.Online == wasOnline &&
		!d.PingAt.IsZero() {
		w.rerender(key) // pure ping result: don't refilter the list (every 2 s per device)
		return
	}
	switch {
	case ch.Removed != "" && ch.Added:
		w.replaceKey(ch.Removed, key)
	case ch.Removed != "":
		w.replaceKey(ch.Removed, "")
	case ch.Added:
		w.keys.Append(key)
	}
	if ch.Removed != "" {
		w.moveKeyState(ch.Removed, key)
		delete(w.cells, ch.Removed)
		delete(w.spin, ch.Removed)
	}
	w.rerender(key)
	w.filter.Changed(gtk.FilterChangeDifferent)
	w.updateActions()
	w.refreshInfo(key)
	w.checkFirmware(key)
}

// refreshInfo reads model and firmware with login if the device doesn't reveal them
// anonymously (AXIS OS 11/12 after setup) and credentials are known.
func (w *window) refreshInfo(key string) {
	d := w.reg.Get(key)
	c, ok := w.creds[key]
	// Only after the query by the discovery: cameras often report their link-local address
	// first, the real address follows fractions of a second later.
	// Afterwards repeated in the background every axis.CheckInterval (password changed? new firmware?)
	fresh := time.Since(w.infoAt[key]) < axis.CheckInterval
	if !ok || d == nil || fresh || d.IP == "" || !d.Online || !d.Enriched || w.infoPending[key] || w.infoRunning[key] {
		return
	}
	w.infoAt[key] = time.Now()
	w.infoRunning[key] = true
	w.infoSeq++
	token := w.infoSeq
	w.infoToken[key] = token
	// spinner only on the first check – the background repetition runs silently
	// so the status doesn't keep changing briefly.
	quiet := d.Unlocked
	if !quiet {
		w.infoPending[key] = true
		w.rerender(key)
	}
	snap, reg, cred := *d, w.reg, c
	ip := snap.IP
	async(func() (axis.Device, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		client := snap.Client(c[0], c[1])
		defer client.CloseIdleConnections()
		return loginInfo(ctx, client)
	}, func(info axis.Device) {
		if w.infoToken[key] != token || w.reg != reg || w.creds[key] != cred {
			return
		}
		delete(w.infoPending, key)
		delete(w.infoRunning, key)
		dev := reg.Get(key)
		if reg != w.reg || dev == nil {
			return // searched again in the meantime
		}
		w.onDevice(context.Background(), asUpdate(info, dev))
	}, func(err error) {
		if w.infoToken[key] != token || w.reg != reg || w.creds[key] != cred {
			return
		}
		delete(w.infoPending, key)
		delete(w.infoRunning, key)
		if reg != w.reg {
			return
		}
		if errors.Is(err, axis.ErrNoUser) {
			delete(w.creds, key)
			if dev := reg.Get(key); dev != nil {
				yes := true
				w.onDevice(context.Background(), axis.Device{Serial: dev.Serial, IP: dev.IP,
					Port: dev.Port, Online: dev.Online, NeedsSetup: &yes})
			}
			return
		}
		if errors.Is(err, axis.ErrAuth) {
			w.setAuth(key, false)
			return
		}
		w.rerender(key)
		if dev := reg.Get(key); dev != nil && dev.IP != ip {
			delete(w.infoAt, key) // force a new attempt at the changed address
			w.refreshInfo(key)
		}
	})
}

// setAuth records whether the credentials for key are valid (status column).
func (w *window) setAuth(key string, ok bool) {
	delete(w.infoToken, key)
	dev := w.reg.Get(key)
	if dev == nil {
		return
	}
	u := axis.Device{Serial: dev.Serial, IP: dev.IP, Port: dev.Port, Online: dev.Online}
	if ok {
		u.Unlocked = true
	} else {
		u.AuthFailed = true
		delete(w.creds, key)
	}
	w.onDevice(context.Background(), u)
}

// moveKeyState moves credentials and query timestamps when a device is re-keyed
// (e.g. IP → serial number).
func (w *window) moveKeyState(old, key string) {
	if old == "" || old == key {
		return
	}
	if key != "" {
		if c, ok := w.creds[old]; ok {
			w.creds[key] = c
		}
		if t, ok := w.infoAt[old]; ok {
			w.infoAt[key] = t
		}
	}
	delete(w.creds, old)
	delete(w.infoAt, old)
	delete(w.infoPending, old)
	delete(w.infoRunning, old)
	delete(w.infoToken, old)
}

// replaceKey replaces old in the list with key or removes it (key == "").
func (w *window) replaceKey(old, key string) {
	for i := uint(0); i < w.keys.NItems(); i++ {
		if w.keys.String(i) == old {
			var add []string
			if key != "" {
				add = []string{key}
			}
			w.keys.Splice(i, 1, add)
			return
		}
	}
}

// openWeb opens the web interface of d. Link-local IPv6 addresses need a local
// forwarding because browsers don't support zones in URLs.
func (w *window) openWeb(d *axis.Device) {
	if strings.Contains(d.IP, "%") {
		w.openIPv6(d)
		return
	}
	w.launchWeb(d.WebURL())
}

// openIPv6 opens the web interface via IPv6. Link-local addresses need the interface
// (zone), which browsers don't support in URLs – hence via a local forwarding.
func (w *window) openIPv6(d *axis.Device) {
	scheme, host, port := d.WebTargetIPv6()
	if host == "" {
		return
	}
	var uri string
	if axis.IsIPv6LinkLocal(host) {
		if !strings.Contains(host, "%") {
			w.toast("Cannot open link-local IPv6 address: network interface unknown")
			return
		}
		local, err := w.fwd.Local(host, port)
		if err != nil {
			w.toast("Forwarding not possible: " + err.Error())
			return
		}
		uri = scheme + "://" + local + "/"
	} else {
		uri = scheme + "://" + net.JoinHostPort(host, strconv.Itoa(port)) + "/"
	}
	w.launchWeb(uri)
}

func (w *window) launchWeb(uri string) {
	launcher := gtk.NewURILauncher(uri)
	launcher.Launch(context.Background(), &w.Window, func(r gio.AsyncResulter) {
		if err := launcher.LaunchFinish(r); err != nil {
			w.toast("Web interface not opened: " + err.Error())
		}
	})
}

// tick runs every second: devices without a sign of life for axis.MaxAge go offline,
// information requiring login is refreshed.
func (w *window) tick() {
	expired := w.reg.Expire(time.Now(), axis.MaxAge)
	for _, key := range expired {
		w.rerender(key)
	}
	if len(expired) > 0 {
		w.filter.Changed(gtk.FilterChangeDifferent)
		w.updateActions()
	}
	for key := range w.creds {
		w.refreshInfo(key)
	}
	w.updateEmptyState()
	w.updateResponsive()
	w.updateLive()
}

// updateLive shows in the tooltip of the discovery indicator when a device answered last.
func (w *window) updateLive() {
	if w.live == nil {
		return
	}
	tip := fmt.Sprintf("Devices are monitored continuously: ping every %d s, "+
		"query every %d s. Offline after %d s without a reply (%d s if the device never "+
		"answers pings).", int(axis.PingInterval.Seconds()), int(axis.CheckInterval.Seconds()),
		int(axis.MaxAge.Seconds()), int(axis.MaxAgeNoPing.Seconds()))
	var last time.Time
	for _, d := range w.reg.All() {
		if d.LastSeen.After(last) {
			last = d.LastSeen
		}
	}
	if !last.IsZero() {
		tip += "\nLast reply: " + last.Format("15:04:05")
	}
	w.live.SetTooltipText(tip)
}
