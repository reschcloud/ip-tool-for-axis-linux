// SPDX-FileCopyrightText: 2026 Michael Resch
// SPDX-License-Identifier: EUPL-1.2

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"ip-tool-for-axis/internal/axis"
)

// ---------------------------------------------------------------- Building blocks

type formDialog struct {
	*adw.Dialog
	apply     *gtk.Button
	cancel    *gtk.Button
	content   gtk.Widgetter
	spinner   *gtk.Spinner
	toasts    *adw.ToastOverlay
	box       *gtk.Box
	busyState bool
	closed    bool
}

func newFormDialog(title, applyLabel string, width int) *formDialog {
	d := &formDialog{Dialog: adw.NewDialog()}
	d.SetTitle(title)
	d.SetContentWidth(width)

	hb := adw.NewHeaderBar()
	hb.SetShowEndTitleButtons(false)
	hb.SetShowStartTitleButtons(false)
	d.cancel = gtk.NewButtonWithLabel("Cancel")
	d.cancel.ConnectClicked(func() {
		if !d.busyState {
			d.Close()
		}
	})
	hb.PackStart(d.cancel)
	d.apply = gtk.NewButtonWithLabel(applyLabel)
	d.apply.AddCSSClass("suggested-action")
	hb.PackEnd(d.apply)
	d.SetDefaultWidget(d.apply) // Enter in an entry = apply
	d.spinner = gtk.NewSpinner()
	d.spinner.SetVisible(false)
	hb.PackEnd(d.spinner)

	d.box = gtk.NewBox(gtk.OrientationVertical, 18)
	for _, f := range []func(int){d.box.SetMarginTop, d.box.SetMarginBottom, d.box.SetMarginStart, d.box.SetMarginEnd} {
		f(18)
	}
	scroller := gtk.NewScrolledWindow()
	scroller.SetPropagateNaturalHeight(true)
	scroller.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	scroller.SetChild(d.box)
	d.toasts = adw.NewToastOverlay()
	d.toasts.SetChild(scroller)

	tv := adw.NewToolbarView()
	tv.AddTopBar(hb)
	tv.SetContent(d.toasts)
	d.SetChild(tv)
	var closedHandle coreglib.SignalHandle
	closedHandle = d.ConnectClosed(func() {
		coreglib.InternObject(d.Dialog).HandlerDisconnect(closedHandle)
		d.closed = true
		d.SetChild(nil) // break the native widget/signal-handler cycle
		d.apply, d.cancel, d.spinner, d.toasts, d.box, d.content = nil, nil, nil, nil, nil, nil
	})
	return d
}

func (d *formDialog) add(w gtk.Widgetter) {
	if !d.closed {
		d.box.Append(w)
	}
}

func (d *formDialog) busy(on bool) {
	if d.closed {
		return
	}
	d.busyState = on
	d.spinner.SetVisible(on)
	if on {
		d.spinner.Start()
	} else {
		d.spinner.Stop()
	}
	d.apply.SetSensitive(!on)
	d.box.SetSensitive(!on)
	d.cancel.SetSensitive(!on)
	d.SetCanClose(!on)
}

// setCancellable controls whether the dialog may be closed while a background operation
// is running. It is used by multi-phase operations that are only safe to cancel in some phases.
func (d *formDialog) setCancellable(on bool) {
	if d.closed {
		return
	}
	d.SetCanClose(on)
	if d.cancel != nil {
		d.cancel.SetSensitive(on)
	}
}

func (d *formDialog) toast(msg string) {
	if d.closed {
		return
	}
	t := adw.NewToast(tr(msg))
	t.SetTimeout(5)
	d.toasts.AddToast(t)
}

// alert shows a message that may be too long for a toast (a toast cuts it off).
func (d *formDialog) alert(heading, msg string) {
	if d.closed {
		return
	}
	if msg != "" {
		msg = strings.ToUpper(msg[:1]) + msg[1:]
		if !strings.HasSuffix(msg, ".") {
			msg += "."
		}
	}
	a := adw.NewAlertDialog(heading, tr(msg))
	a.AddResponse("ok", "OK")
	a.Present(d)
}

func boxedList(rows ...gtk.Widgetter) *gtk.ListBox {
	lb := gtk.NewListBox()
	lb.SetSelectionMode(gtk.SelectionNone)
	lb.AddCSSClass("boxed-list")
	for _, r := range rows {
		lb.Append(r)
	}
	return lb
}

func heading(text string) *gtk.Label {
	l := gtk.NewLabel(tr(text))
	l.SetXAlign(0)
	l.AddCSSClass("heading")
	return l
}

func note(text string) *gtk.Label {
	l := gtk.NewLabel(tr(text))
	l.SetXAlign(0)
	l.SetWrap(true)
	l.AddCSSClass("dim-label")
	return l
}

func entryRow(title, text string) *adw.EntryRow {
	r := adw.NewEntryRow()
	r.SetTitle(title)
	r.SetText(text)
	r.SetActivatesDefault(true)
	return r
}

func passwordRow(title string) *adw.PasswordEntryRow {
	r := adw.NewPasswordEntryRow()
	r.SetTitle(title)
	r.SetActivatesDefault(true)
	return r
}

func switchRow(title string, active bool) *adw.SwitchRow {
	r := adw.NewSwitchRow()
	r.SetTitle(title)
	r.SetActive(active)
	return r
}

// disableWhenOn greys out rows while the switch is on (e.g. "via DHCP").
func disableWhenOn(sw *adw.SwitchRow, rows ...gtk.Widgetter) {
	upd := func() {
		for _, r := range rows {
			gtk.BaseWidget(r).SetSensitive(!sw.Active())
		}
	}
	sw.NotifyProperty("active", upd)
	upd()
}

func async[T any](f func() (T, error), done func(T), fail func(error)) {
	go func() {
		v, err := f()
		glib.IdleAdd(func() {
			if err != nil {
				fail(err)
			} else {
				done(v)
			}
		})
	}()
}

func label(d *axis.Device) string {
	if d.Name != "" {
		return d.Name
	}
	return d.IP
}

// actionWithoutLogin: actions that can be used without an app login. The website has
// its own login and live view may be enabled for anonymous viewers on the camera.
func actionWithoutLogin(key string) bool {
	switch key {
	case "batch", "browser", "preview":
		return true
	}
	return false
}

// requiresLogin: a user exists but no valid login is known. Actions then open the
// login dialog first; the buttons show a lock icon but stay clickable.
func requiresLogin(d *axis.Device) bool {
	if d == nil || !d.Online || d.Unlocked {
		return false
	}
	if d.NeedsSetup != nil && *d.NeedsSetup {
		return false
	}
	return !d.CanCreateUser()
}

// ---------------------------------------------------------------- Login

// withLogin runs action with stored credentials and asks for user and password
// (again) if necessary.
func withLogin[T any](w *window, d *axis.Device, what string,
	action func(context.Context, *axis.Client) (T, error), done func(T)) {

	if d.NeedsSetup != nil && *d.NeedsSetup {
		// factory state: logging in is impossible, create a user first
		w.toast(label(d) + ": no user created yet – please set a password first")
		w.selectKey(d.Key())
		w.passwordAction(d)
		return
	}
	var attempt func(user, pass string, forAll bool, keys []string)
	attempt = func(user, pass string, forAll bool, keys []string) {
		key := d.Key()
		snap := *d
		async(func() (T, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			c := snap.Client(user, pass)
			defer c.CloseIdleConnections()
			return action(ctx, c)
		}, func(v T) {
			w.creds[key] = [2]string{user, pass}
			delete(w.infoToken, key)
			done(v)
			w.refreshInfo(key)
			if forAll {
				w.unlockOthersKeys(keys, user, pass)
			}
		}, func(err error) {
			switch {
			case errors.Is(err, axis.ErrNoUser):
				delete(w.creds, key)
				if dev := w.reg.Get(key); dev != nil {
					yes := true
					w.onDevice(context.Background(), axis.Device{Serial: dev.Serial, IP: dev.IP,
						Port: dev.Port, Online: true, NeedsSetup: &yes})
				}
				w.toast(fmt.Sprintf("%s: %v", label(d), err))
			case errors.Is(err, axis.ErrAuth):
				w.setAuth(key, false)
				w.askLogin(d, err.Error(), attempt)
			default:
				w.toast(fmt.Sprintf("%s: %v", what, err))
			}
		})
	}
	if c, ok := w.creds[d.Key()]; ok {
		attempt(c[0], c[1], false, nil)
	} else {
		w.askLogin(d, "", attempt)
	}
}

func (w *window) askLogin(d *axis.Device, errMsg string, cb func(user, pass string, forAll bool, keys []string)) {
	key := d.Key()
	if w.loginOpen[key] {
		return // a dialog for this device is already open
	}
	w.loginOpen[key] = true
	allKeys := w.loginCandidates(key)
	var httpDevices []string
	seenHTTP := map[string]bool{}
	addHTTP := func(dev *axis.Device) {
		if dev == nil || dev.HTTPS == nil || *dev.HTTPS || seenHTTP[dev.Key()] {
			return
		}
		seenHTTP[dev.Key()] = true
		httpDevices = append(httpDevices, label(dev))
	}
	addHTTP(d)
	for _, k := range allKeys {
		addHTTP(w.reg.Get(k))
	}
	body := fmt.Sprintf("%s (%s)", label(d), d.IP)
	if errMsg != "" {
		body += "\n\n" + errMsg
	}
	dlg := adw.NewAlertDialog("Login required", body)
	user := entryRow("User name", "root")
	if c, ok := w.creds[d.Key()]; ok {
		user.SetText(c[0])
	} else if w.lastUser != "" {
		user.SetText(w.lastUser)
	}
	pass := passwordRow("Password")
	pass.SetActivatesDefault(true)
	extra := gtk.NewBox(gtk.OrientationVertical, 12)
	extra.Append(boxedList(user, pass))
	if len(httpDevices) > 0 {
		names := strings.Join(httpDevices, ", ")
		if len(names) > 300 {
			names = names[:300] + " …"
		}
		warn := note("⚠ These devices are only reachable via HTTP: " + names + ". " +
			"The password is transmitted unencrypted and can be read by others on the network.")
		warn.RemoveCSSClass("dim-label")
		warn.AddCSSClass("warning")
		extra.Append(warn)
	}
	forAll := gtk.NewCheckButtonWithLabel("")
	if n := len(allKeys); n > 0 {
		forAll.SetLabel(fmt.Sprintf("Use these credentials for all other devices that are not logged in too (%d)", n))
		forAll.SetActive(w.lastForAll)
		if l, ok := forAll.Child().(*gtk.Label); ok {
			l.SetWrap(true)
			l.SetXAlign(0)
		}
		extra.Append(forAll)
	}
	dlg.SetExtraChild(extra)
	dlg.AddResponse("cancel", "Cancel")
	dlg.AddResponse("ok", "Log in")
	dlg.SetResponseAppearance("ok", adw.ResponseSuggested)
	dlg.SetDefaultResponse("ok")
	dlg.SetCloseResponse("cancel")
	dlg.ConnectResponse(func(r string) {
		delete(w.loginOpen, key)
		if r == "ok" {
			all := forAll.Parent() != nil && forAll.Active()
			w.lastUser, w.lastForAll = strings.TrimSpace(user.Text()), all
			var keys []string
			if all {
				keys = append([]string(nil), allKeys...)
			}
			cb(strings.TrimSpace(user.Text()), pass.Text(), all, keys)
		}
	})
	dlg.ConnectClosed(func() { delete(w.loginOpen, key) })
	dlg.Present(w)
	pass.GrabFocus()
}

// usedIPv4 lists the IPv4 addresses of all known devices: a suggested secondary address
// must not collide with a camera.
func (w *window) usedIPv4() []string {
	var used []string
	for _, d := range w.reg.All() {
		if ip := d.IPv4(); ip != "" {
			used = append(used, ip)
		}
	}
	return used
}

// subnetHelp explains why a discovered camera cannot be configured: its address is in a
// subnet this computer has no address in, so the traffic leaves through the router. The
// dialog offers the command that adds a temporary secondary address (ADR 0010) – the app
// never changes the network configuration itself.
func (w *window) subnetHelp(d *axis.Device) {
	hint, ok := axis.ReachHint(d.IPv4(), d.Iface, w.usedIPv4())
	if !ok || hint.Command == "" {
		body := fmt.Sprintf("%s (%s) was found on the local network, but it cannot be reached.\n\n"+
			"Check whether the camera is in a different subnet than this computer and add an "+
			"address for that subnet in the network settings.", label(d), d.IP)
		dlg := adw.NewAlertDialog("Camera not reachable", body)
		dlg.AddResponse("close", "Close")
		dlg.SetCloseResponse("close")
		dlg.Present(w)
		return
	}
	body := fmt.Sprintf("%s was found on the local network, but its address %s is in %s – "+
		"this computer has no address in that subnet, so the camera cannot be reached.\n\n"+
		"A temporary secondary address makes it reachable:", label(d), hint.IP, hint.Subnet)
	dlg := adw.NewAlertDialog("Camera in a different subnet", body)
	cmd := gtk.NewLabel(hint.Command)
	cmd.SetSelectable(true)
	cmd.SetXAlign(0)
	cmd.SetWrap(true)
	cmd.AddCSSClass("monospace")
	frame := gtk.NewFrame("")
	frame.SetChild(cmd)
	extra := gtk.NewBox(gtk.OrientationVertical, 12)
	extra.Append(frame)
	extra.Append(note("Temporary: the address disappears on disconnect or reboot. " +
		"The list updates within a few seconds afterwards."))
	extra.Append(note("Undo: " + hint.Undo))
	extra.Append(note("Permanent alternative: add " + hint.CIDR() + " in the " +
		"network settings (NetworkManager: nmcli con mod \"<name>\" +ipv4.addresses " +
		hint.CIDR() + ")."))
	dlg.SetExtraChild(extra)
	dlg.AddResponse("close", "Close")
	dlg.AddResponse("copy", "Copy command")
	dlg.SetResponseAppearance("copy", adw.ResponseSuggested)
	dlg.SetDefaultResponse("copy")
	dlg.SetCloseResponse("close")
	dlg.ConnectResponse(func(r string) {
		if r != "copy" {
			return
		}
		if display := gdk.DisplayGetDefault(); display != nil {
			display.Clipboard().SetText(hint.Command)
		}
	})
	dlg.Present(w)
}

// loginCandidates: all other reachable devices without verified login
// (locked, not logged in or wrong password), but not in factory state.
func (w *window) loginCandidates(except string) []string {
	var keys []string
	for _, d := range w.reg.All() {
		if d.Key() == except || !d.Online || d.IP == "" || d.Unlocked ||
			(d.NeedsSetup != nil && *d.NeedsSetup) {
			continue
		}
		if s := d.Status(); s == axis.StatusNoVAPIX || s == axis.StatusUnresolved {
			continue
		}
		keys = append(keys, d.Key())
	}
	return keys
}

// unlockOthersKeys tries the credentials on the fixed candidate set captured when the
// login dialog was confirmed. The set does not grow if another camera appears later.
func (w *window) unlockOthersKeys(keys []string, user, pass string) {
	if len(keys) == 0 {
		return
	}
	reg := w.reg
	ok, done := 0, 0
	finish := func() {
		done++
		if done < len(keys) || reg != w.reg {
			return
		}
		switch ok {
		case 0:
			w.toast("Login failed on all other devices")
		default:
			if ok < len(keys) {
				w.toast(fmt.Sprintf("Login failed on %d of %d other devices", len(keys)-ok, len(keys)))
			}
		}
	}
	for _, key := range keys {
		d := reg.Get(key)
		if d == nil {
			finish()
			continue
		}
		snap := *d
		w.infoPending[key] = true
		w.rerender(key)
		async(func() (axis.Device, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			c := snap.Client(user, pass)
			defer c.CloseIdleConnections()
			return loginInfo(ctx, c)
		}, func(info axis.Device) {
			delete(w.infoPending, key)
			if dev := reg.Get(key); dev != nil && reg == w.reg {
				ok++
				w.creds[key] = [2]string{user, pass}
				w.onDevice(context.Background(), asUpdate(info, dev))
			}
			finish()
		}, func(error) { // different credentials: the status stays as it is
			delete(w.infoPending, key)
			if reg == w.reg {
				w.rerender(key)
			}
			finish()
		})
	}
}

// loginInfo verifies the credentials and reads model, firmware and the configured
// hostname. The result is suitable for onDevice directly (add serial/IP).
func loginInfo(ctx context.Context, c *axis.Client) (axis.Device, error) {
	if err := c.CheckLogin(ctx); err != nil {
		return axis.Device{}, err
	}
	info, err := c.BasicInfo(ctx)
	if err != nil {
		return axis.Device{}, err
	}
	out := axis.Device{Model: info.Model, Firmware: info.Firmware, Serial: info.Serial,
		Unlocked: true, Online: true}
	if n, err := c.GetNetwork(ctx); err == nil {
		if n.Hostname != "" {
			out.Hostname, out.HostnameSet = strings.ToLower(n.Hostname), true
		}
		out.IPv6Reported, out.IPv6ReportedSet = n.IPv6Addresses, true
	}
	return out, nil
}

// asUpdate adds the device identity to a loginInfo result.
func asUpdate(info axis.Device, dev *axis.Device) axis.Device {
	if info.Serial == "" {
		info.Serial = dev.Serial
	}
	info.IP, info.Port = dev.IP, dev.Port
	return info
}

// ---------------------------------------------------------------- Actions

func (w *window) onBrowser() { w.onBrowserFor(w.selected()) }

func (w *window) onBrowserFor(d *axis.Device) {
	if d == nil {
		return
	}
	w.openWeb(d)
}

func (w *window) onPassword() { w.onPasswordFor(w.selected()) }

func (w *window) onPasswordFor(d *axis.Device) {
	if d != nil {
		w.passwordAction(d)
	}
}

func (w *window) passwordAction(d *axis.Device) {
	if !d.CanCreateUser() {
		if !d.Unlocked {
			// A user exists but we are not logged in: log in first (one password
			// prompt). After that the password can be changed.
			w.unlock(d)
			return
		}
		w.changePassword(d)
		return
	}
	user := entryRow("User name", "root")
	p1 := passwordRow("Password")
	p2 := passwordRow("Repeat password")
	dlg := newFormDialog("Set password – "+label(d), "Set", 460)
	dlg.add(note("Creates the first administrator on a device in factory state. " +
		"From AXIS OS 10 on, a user name other than \"root\" is possible too."))
	addHTTPWarning(dlg, d)
	dlg.add(boxedList(user, p1, p2))
	// power line frequency/mounting position/IPv6 only at commissioning (device without user)
	freq, mount, ipv6 := setupRows()
	dlg.add(heading("Commissioning"))
	dlg.add(boxedList(freq, mount, ipv6))
	dlg.SetFocus(p1)
	key := d.Key()
	snap := *d
	dlg.apply.ConnectClicked(func() {
		u, a, b := strings.TrimSpace(user.Text()), p1.Text(), p2.Text()
		switch {
		case u == "" || a == "":
			dlg.toast("User name and password required")
			return
		case a != b:
			dlg.toast("Passwords don't match")
			return
		case len(a) < 8:
			dlg.toast("Please use at least 8 characters")
			return
		}
		setup, saveErr := readSetup(freq, mount, ipv6)
		if saveErr != nil {
			dlg.toast("Setting not saved: " + saveErr.Error())
		}
		dlg.busy(true)
		type result struct {
			skipped  []string
			setupErr error
		}
		async(func() (result, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
			defer cancel()
			anon := snap.Client("", "")
			err := anon.CreateInitialUser(ctx, u, a)
			anon.CloseIdleConnections()
			if err != nil {
				return result{}, err
			}
			// the user exists – only report errors of the image settings
			var r result
			if !setup.Empty() {
				c := snap.Client(u, a)
				r.skipped, r.setupErr = c.ApplyInitialSetup(ctx, setup)
				c.CloseIdleConnections()
			}
			return r, nil
		}, func(r result) {
			dlg.busy(false)
			w.creds[key] = [2]string{u, a}
			delete(w.infoToken, key)
			if dev := w.reg.Get(key); dev != nil {
				w.onDevice(context.Background(), axis.Device{Serial: dev.Serial, IP: dev.IP,
					Port: dev.Port, Online: dev.Online, Unlocked: true})
			}
			dlg.Close()
			if r.setupErr != nil {
				w.toast("Commissioning settings could not be fully applied: " + r.setupErr.Error())
			} else if len(r.skipped) > 0 {
				w.toast("Not supported by this camera: " + strings.Join(r.skipped, ", "))
			}
		}, func(err error) {
			if errors.Is(err, axis.ErrHasUser) {
				dlg.busy(false)
				dlg.Close()
				if dev := w.reg.Get(key); dev != nil {
					no, yes := false, true
					w.onDevice(context.Background(), axis.Device{Serial: dev.Serial, IP: dev.IP,
						Port: dev.Port, Online: dev.Online, NeedsSetup: &no, Locked: &yes})
				}
				w.toast("A user already exists on this device – please log in")
				w.unlock(d)
				return
			}
			dlg.busy(false)
			dlg.toast(err.Error())
		})
	})
	dlg.Present(w)
}

// addHTTPWarning points out that a password would be transmitted unencrypted.
func addHTTPWarning(dlg *formDialog, d *axis.Device) {
	if d.HTTPS == nil || *d.HTTPS {
		return
	}
	warn := note("⚠ This device is only reachable via HTTP. The password is transmitted " +
		"unencrypted and can be read by others on the local network.")
	warn.RemoveCSSClass("dim-label")
	warn.AddCSSClass("warning")
	dlg.add(warn)
}

// changePassword changes the password of a user. Requires an existing login on the
// device (the credentials are used as administrator).
func (w *window) changePassword(d *axis.Device) {
	key := d.Key()
	creds, ok := w.creds[key]
	if !ok {
		w.unlock(d)
		return
	}
	user := entryRow("User name", creds[0])
	p1 := passwordRow("New password")
	p2 := passwordRow("Repeat password")
	dlg := newFormDialog("Change password – "+label(d), "Change", 460)
	dlg.add(note("Changes the password of an existing user. Administrator rights are required."))
	addHTTPWarning(dlg, d)
	dlg.add(boxedList(user, p1, p2))
	dlg.SetFocus(p1)
	snap := *d
	dlg.apply.ConnectClicked(func() {
		target := strings.TrimSpace(user.Text())
		a, b := p1.Text(), p2.Text()
		switch {
		case target == "" || a == "":
			dlg.toast("User name and password required")
			return
		case a != b:
			dlg.toast("Passwords don't match")
			return
		case len(a) < 8:
			dlg.toast("Please use at least 8 characters")
			return
		}
		dlg.busy(true)
		async(func() (struct{}, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			c := snap.Client(creds[0], creds[1])
			defer c.CloseIdleConnections()
			return struct{}{}, c.ChangePassword(ctx, target, a)
		}, func(struct{}) {
			dlg.busy(false)
			if target == creds[0] {
				w.creds[key] = [2]string{target, a}
				delete(w.infoToken, key)
				if dev := w.reg.Get(key); dev != nil {
					w.onDevice(context.Background(), axis.Device{Serial: dev.Serial, IP: dev.IP,
						Port: dev.Port, Online: dev.Online, Unlocked: true})
				}
			}
			dlg.Close()
		}, func(err error) {
			dlg.busy(false)
			dlg.toast(err.Error())
		})
	})
	dlg.Present(w)
}

func (w *window) onNetwork() { w.onNetworkFor(w.selected()) }

type networkLoad struct {
	cfg        axis.NetworkConfig
	interfaces []string
}

func (w *window) onNetworkFor(d *axis.Device) {
	if d == nil || d.IP == "" {
		return
	}
	if d.NeedsSetup != nil && *d.NeedsSetup {
		w.toast("Set a password first")
		w.passwordAction(d)
		return
	}
	withLogin(w, d, "Network", func(ctx context.Context, c *axis.Client) (networkLoad, error) {
		cfg, err := c.GetNetwork(ctx)
		if errors.Is(err, axis.ErrNetworkInterfaceAmbiguous) {
			return networkLoad{interfaces: cfg.NetworkInterfaces}, nil
		}
		return networkLoad{cfg: cfg}, err
	}, func(load networkLoad) {
		if len(load.interfaces) > 1 {
			w.chooseNetworkInterface(d, load.interfaces)
			return
		}
		w.networkDialog(d, load.cfg)
	})
}

func (w *window) chooseNetworkInterface(d *axis.Device, names []string) {
	dlg := adw.NewAlertDialog("Choose network interface",
		"This camera reports more than one network interface. Choose the interface to configure.")
	dd := gtk.NewDropDownFromStrings(names)
	extra := gtk.NewBox(gtk.OrientationVertical, 6)
	extra.Append(dd)
	dlg.SetExtraChild(extra)
	dlg.AddResponse("cancel", "Cancel")
	dlg.AddResponse("ok", "Continue")
	dlg.SetResponseAppearance("ok", adw.ResponseSuggested)
	dlg.SetDefaultResponse("ok")
	dlg.SetCloseResponse("cancel")
	dlg.ConnectResponse(func(r string) {
		if r != "ok" {
			return
		}
		i := int(dd.Selected())
		if i < 0 || i >= len(names) {
			return
		}
		name := names[i]
		withLogin(w, d, "Network", func(ctx context.Context, c *axis.Client) (axis.NetworkConfig, error) {
			return c.GetNetworkInterface(ctx, name)
		}, func(cfg axis.NetworkConfig) { w.networkDialog(d, cfg) })
	})
	dlg.Present(w)
}

func (w *window) addressConflict(ip, exceptKey string) bool {
	for _, dev := range w.reg.All() {
		if dev.Key() == exceptKey {
			continue
		}
		if dev.IPv4() == ip || dev.IP == ip {
			return true
		}
	}
	return false
}

func (w *window) updateManualAfterAddressChange(oldIP, newIP string) bool {
	if oldIP == "" || newIP == "" || oldIP == newIP {
		return false
	}
	changed := false
	for i, spec := range w.manual {
		entries, err := axis.ParseManual(spec)
		if err != nil || len(entries) != 1 || len(entries[0].Devices) != 1 {
			continue
		}
		if entries[0].Devices[0].IP != oldIP {
			continue
		}
		w.manual[i] = strings.Replace(spec, oldIP, newIP, 1)
		changed = true
	}
	if changed {
		clear(w.manualSpecs)
		if err := updateSettings(func(s *settings) { s.Manual = w.manual }); err != nil {
			w.toast("Setting not saved: " + err.Error())
		}
		w.rebuildManualIndex()
	}
	return changed
}

// offerManualRangeUpdate asks explicitly before replacing a range/wildcard entry after a
// camera received a new static address. The old entry may contain other cameras and is
// therefore never changed silently.
func (w *window) offerManualRangeUpdate(spec, oldIP, newIP string) {
	if oldIP == "" || newIP == "" || oldIP == newIP || spec == "" {
		return
	}
	if entries, err := axis.ParseManual(spec); err == nil {
		for _, e := range entries {
			for _, dev := range e.Devices {
				if dev.IP == newIP {
					return // the entry already covers the new address
				}
			}
		}
	}
	dlg := adw.NewAlertDialog("Update manual camera entry?",
		fmt.Sprintf("The camera moved from %s to %s. The manual entry \"%s\" still contains the old address. "+
			"Replace it with the new address?", oldIP, newIP, spec))
	dlg.AddResponse("keep", "Keep entry")
	dlg.AddResponse("update", "Replace with "+newIP)
	dlg.SetResponseAppearance("update", adw.ResponseSuggested)
	dlg.SetDefaultResponse("keep")
	dlg.SetCloseResponse("keep")
	dlg.ConnectResponse(func(r string) {
		if r != "update" {
			return
		}
		for i, s := range w.manual {
			if s == spec {
				w.manual[i] = newIP
			}
		}
		clear(w.manualSpecs)
		if err := updateSettings(func(s *settings) { s.Manual = w.manual }); err != nil {
			w.toast("Setting not saved: " + err.Error())
		}
		w.rebuildManualIndex()
		w.rescan()
	})
	dlg.Present(w)
}

func (w *window) applyNetwork(d *axis.Device, dlg *formDialog, snap axis.Device, cfg axis.NetworkConfig, n axis.NetworkConfig, oldIP string) {
	key := d.Key()
	oldSpec := w.manualSpec(&snap)
	creds := w.creds[key]
	dlg.busy(true)
	async(func() (struct{}, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		c := snap.Client(creds[0], creds[1])
		defer c.CloseIdleConnections()
		return struct{}{}, c.SetNetwork(ctx, n)
	}, func(struct{}) {
		dlg.busy(false)
		dlg.Close()
		switch {
		case !n.DHCP && n.Address != oldIP:
			w.creds[key] = creds
			delete(w.infoToken, key)
			updated := w.updateManualAfterAddressChange(oldIP, n.Address)
			if !updated && oldSpec != "" {
				w.offerManualRangeUpdate(oldSpec, oldIP, n.Address)
			}
			glib.TimeoutSecondsAdd(5, func() { w.rescan() })
		case n.DHCP != cfg.DHCP:
			glib.TimeoutSecondsAdd(8, func() { w.rescan() })
		}
		if dev := w.reg.Get(key); dev != nil && !n.HostnameFromDHCP && n.Hostname != "" {
			w.onDevice(context.Background(), axis.Device{Serial: dev.Serial, IP: dev.IP, Port: dev.Port,
				Online: true, Hostname: strings.ToLower(n.Hostname), HostnameSet: true})
		}
	}, func(err error) {
		dlg.busy(false)
		dlg.alert("Network settings incomplete", "Some settings may already have been saved. "+
			"Check the camera's network settings again.\n\n"+err.Error())
	})
}

func (w *window) networkDialog(d *axis.Device, cfg axis.NetworkConfig) {
	dhcp := switchRow("Obtain IPv4 via DHCP", cfg.DHCP)
	addr := entryRow("IP address", cfg.Address)
	mask := entryRow("Subnet mask / prefix", axis.PrefixToMask(cfg.Prefix))
	gw := entryRow("Default gateway", cfg.Gateway)
	disableWhenOn(dhcp, addr, mask, gw)

	hostDHCP := switchRow("Hostname via DHCP", cfg.HostnameFromDHCP)
	host := entryRow("Hostname", cfg.Hostname)
	disableWhenOn(hostDHCP, host)

	dnsDHCP := switchRow("DNS servers via DHCP", cfg.DNSFromDHCP)
	dns := []string{"", ""}
	copy(dns, cfg.DNS)
	dns1, dns2 := entryRow("DNS server 1", dns[0]), entryRow("DNS server 2", dns[1])
	disableWhenOn(dnsDHCP, dns1, dns2)

	ipv6 := switchRow("Enable IPv6", cfg.IPv6 != nil && *cfg.IPv6)
	if cfg.IPv6 == nil {
		ipv6.SetSensitive(false)
		ipv6.SetSubtitle("This firmware doesn't offer the setting")
	} else {
		ipv6.SetSubtitle("Lets clients reach the camera via IPv6 (recommended)")
	}

	dlg := newFormDialog("Network – "+label(d), "Apply", 500)
	dlg.add(heading("IPv4"))
	dlg.add(boxedList(dhcp, addr, mask, gw))
	dlg.add(heading("IPv6"))
	dlg.add(boxedList(ipv6))
	dlg.add(heading("Hostname"))
	dlg.add(boxedList(hostDHCP, host))
	dlg.add(heading("DNS"))
	dlg.add(boxedList(dnsDHCP, dns1, dns2))
	if cfg.Legacy {
		dlg.add(note("Older firmware: configuration via param.cgi"))
	}

	oldIP, key := d.IPv4(), d.Key()
	if oldIP == "" {
		oldIP = d.IP
	}
	snap := *d
	dlg.apply.ConnectClicked(func() {
		n := cfg
		n.DHCP = dhcp.Active()
		n.HostnameFromDHCP, n.Hostname = hostDHCP.Active(), strings.TrimSpace(host.Text())
		n.DNSFromDHCP, n.DNS = dnsDHCP.Active(), nil
		if cfg.IPv6 != nil {
			on := ipv6.Active()
			n.IPv6 = &on
		}
		if !n.DHCP {
			n.Address, n.Gateway = strings.TrimSpace(addr.Text()), strings.TrimSpace(gw.Text())
			p, err := axis.ParsePrefix(mask.Text())
			if err != nil {
				dlg.toast(err.Error())
				return
			}
			n.Prefix = p
		}
		if !n.DNSFromDHCP {
			for _, r := range []*adw.EntryRow{dns1, dns2} {
				if s := strings.TrimSpace(r.Text()); s != "" {
					n.DNS = append(n.DNS, s)
				}
			}
		}
		if err := n.Validate(); err != nil {
			dlg.alert("Check the settings", err.Error())
			return
		}
		if !n.DHCP && n.Address != oldIP && w.addressConflict(n.Address, key) {
			dlg.alert("Address already in use", "Another camera in the list already uses "+n.Address+".")
			return
		}
		if !n.DHCP && n.Address != oldIP {
			dlg.busy(true)
			async(func() (bool, error) {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				return axis.AddressInUse(ctx, n.Address), nil
			}, func(used bool) {
				if used {
					dlg.busy(false)
					dlg.alert("Address already in use", "A device already answers at "+n.Address+".")
					return
				}
				w.applyNetwork(d, dlg, snap, cfg, n, oldIP)
			}, func(err error) {
				dlg.busy(false)
				dlg.toast(err.Error())
			})
			return
		}
		w.applyNetwork(d, dlg, snap, cfg, n, oldIP)
	})
	dlg.Present(w)
}

// ntpState is the result of the NTP query; Err != nil means "NTP not configurable".
type ntpState struct {
	Cfg axis.NTPConfig
	Err error
}

func (w *window) onTime() { w.onTimeFor(w.selected()) }

func (w *window) onTimeFor(d *axis.Device) {
	if d == nil {
		return
	}
	if d.NeedsSetup != nil && *d.NeedsSetup {
		w.toast("Set a password first")
		w.passwordAction(d)
		return
	}
	withLogin(w, d, "Date & time", func(ctx context.Context, c *axis.Client) (ntpState, error) {
		cfg, err := c.GetNTP(ctx)
		if errors.Is(err, axis.ErrAuth) {
			return ntpState{}, err
		}
		return ntpState{cfg, err}, nil
	}, func(st ntpState) { w.timeDialog(d, st) })
}

func (w *window) timeDialog(d *axis.Device, st ntpState) {
	cfg := st.Cfg
	tz := entryRow("Time zone (IANA, e.g. Europe/Vienna)", localTZ())

	ntpOn := switchRow("Synchronize time via NTP", cfg.Enabled)
	ntpDHCP := switchRow("Obtain NTP servers via DHCP", cfg.FromDHCP)
	srv := []string{"", ""}
	copy(srv, cfg.Servers)
	if !cfg.Enabled && srv[0] == "" {
		srv[0] = "pool.ntp.org"
	}
	ntp1, ntp2 := entryRow("NTP server 1", srv[0]), entryRow("NTP server 2", srv[1])
	manual := switchRow("Take the time from this computer now", !cfg.Enabled)
	manual.SetSubtitle("Only useful without NTP")

	upd := func() {
		on := ntpOn.Active() && st.Err == nil
		ntpDHCP.SetSensitive(on)
		ntp1.SetSensitive(on && !ntpDHCP.Active())
		ntp2.SetSensitive(on && !ntpDHCP.Active())
		manual.SetSensitive(!on)
	}
	ntpOn.NotifyProperty("active", upd)
	ntpDHCP.NotifyProperty("active", upd)
	upd()

	dlg := newFormDialog("Date & time – "+label(d), "Apply", 500)
	dlg.add(heading("Time zone"))
	dlg.add(boxedList(tz))
	dlg.add(heading("Time synchronization (NTP)"))
	if st.Err != nil {
		ntpOn.SetSensitive(false)
		dlg.add(note("NTP settings could not be read: " + st.Err.Error()))
	} else {
		dlg.add(boxedList(ntpOn, ntpDHCP, ntp1, ntp2))
		var info []string
		if cfg.Enabled && len(cfg.Active) > 0 {
			info = append(info, "Servers in use: "+strings.Join(cfg.Active, ", "))
		}
		if cfg.Enabled && cfg.Synced != nil {
			info = append(info, map[bool]string{true: "Time is synchronized.",
				false: "Time is not synchronized yet."}[*cfg.Synced])
		}
		if cfg.Legacy {
			info = append(info, "Older firmware: only one NTP server via param.cgi.")
		}
		if len(info) > 0 {
			dlg.add(note(strings.Join(info, "\n")))
		}
	}
	dlg.add(heading("Manual"))
	dlg.add(boxedList(manual))

	key := d.Key()
	snap := *d
	dlg.apply.ConnectClicked(func() {
		name := strings.TrimSpace(tz.Text())
		n := cfg
		n.Enabled, n.FromDHCP, n.Servers = ntpOn.Active(), ntpDHCP.Active(), nil
		for _, r := range []*adw.EntryRow{ntp1, ntp2} {
			if s := strings.TrimSpace(r.Text()); s != "" {
				n.Servers = append(n.Servers, s)
			}
		}
		setNTP := st.Err == nil
		syncNow := manual.Active() && !(setNTP && n.Enabled)
		creds := w.creds[key]
		dlg.busy(true)
		async(func() (struct{}, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			c := snap.Client(creds[0], creds[1])
			defer c.CloseIdleConnections()
			if setNTP {
				if err := c.SetNTP(ctx, n); err != nil {
					return struct{}{}, err
				}
			}
			return struct{}{}, c.SetTime(ctx, name, syncNow)
		}, func(struct{}) {
			dlg.busy(false)
			dlg.Close()
		}, func(err error) {
			dlg.busy(false)
			dlg.toast(err.Error())
		})
	})
	dlg.Present(w)
}

// ---------------------------------------------------------------- Live view (liveview.go)

func (w *window) onPreview() { w.onPreviewFor(w.selected()) }

func (w *window) onPreviewFor(d *axis.Device) {
	if d == nil {
		return
	}
	open := func(st previewStart) { w.previewDialog(d, st) }
	if d.Unlocked || w.creds[d.Key()] != ([2]string{}) {
		withLogin(w, d, "Live view", loadPreview, open)
		return
	}
	// Not logged in (or factory state): the camera may allow anonymous viewers. Try
	// that first and only ask for credentials / the initial password if it is disabled.
	snap := *d
	async(func() (previewStart, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		c := snap.Client("", "")
		defer c.CloseIdleConnections()
		return loadPreviewAnonymous(ctx, c)
	}, open, func(err error) {
		if errors.Is(err, axis.ErrAuth) || errors.Is(err, axis.ErrNoUser) {
			withLogin(w, d, "Live view", loadPreview, open)
			return
		}
		w.toast(fmt.Sprintf("%s: %v", label(d), err))
	})
}

func (w *window) onRestart() { w.onRestartFor(w.selected()) }

func (w *window) onRestartFor(d *axis.Device) {
	if d == nil {
		return
	}
	dlg := adw.NewAlertDialog("Restart device?", fmt.Sprintf("%s (%s) will be restarted.\n\n"+
		"The device is unavailable for about a minute.", label(d), d.IP))
	dlg.AddResponse("cancel", "Cancel")
	dlg.AddResponse("restart", "Restart")
	dlg.SetResponseAppearance("restart", adw.ResponseDestructive)
	dlg.SetCloseResponse("cancel")
	dlg.ConnectResponse(func(r string) {
		if r != "restart" {
			return
		}
		withLogin(w, d, "Restart", func(ctx context.Context, c *axis.Client) (struct{}, error) {
			if err := c.CheckLogin(ctx); err != nil {
				return struct{}{}, err
			}
			return struct{}{}, c.Restart(ctx)
		}, func(struct{}) {})
	})
	dlg.Present(w)
}

// onIdentify makes the device flash its status LED and offers to stop it early.
func (w *window) onIdentify() { w.onIdentifyFor(w.selected()) }

func (w *window) onIdentifyFor(d *axis.Device) {
	if d == nil {
		return
	}
	withLogin(w, d, "Identify", func(ctx context.Context, c *axis.Client) (struct{}, error) {
		if err := c.CheckLogin(ctx); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, c.Identify(ctx, axis.IdentifyDuration)
	}, func(struct{}) {
		secs := uint(axis.IdentifyDuration / time.Second)
		dlg := adw.NewAlertDialog("Identify camera",
			fmt.Sprintf("%s flashes its status LED for %d seconds.", label(d), secs))
		dlg.AddResponse("close", "Close")
		dlg.AddResponse("stop", "Stop flashing")
		dlg.SetCloseResponse("close")
		snap, creds := *d, w.creds[d.Key()]
		dlg.ConnectResponse(func(r string) {
			if r != "stop" {
				return
			}
			async(func() (struct{}, error) {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				c := snap.Client(creds[0], creds[1])
				defer c.CloseIdleConnections()
				return struct{}{}, c.StopIdentify(ctx)
			}, func(struct{}) {}, func(err error) {
				if errors.Is(err, axis.ErrNotSupported) {
					w.toast(label(&snap) + ": this firmware cannot stop the LED early")
					return
				}
				w.toast(fmt.Sprintf("%s: %v", label(&snap), err))
			})
		})
		var timer glib.SourceHandle
		timer = glib.TimeoutSecondsAdd(secs, func() {
			timer = 0
			dlg.Close()
		})
		dlg.ConnectClosed(func() {
			if timer != 0 {
				glib.SourceRemove(timer)
			}
		})
		dlg.Present(w)
	})
}

// onReset resets the device to factory defaults after confirmation.
func (w *window) onReset() { w.onResetFor(w.selected()) }

func (w *window) onResetFor(d *axis.Device) {
	if d == nil {
		return
	}
	dlg := adw.NewAlertDialog("Reset to factory defaults?",
		fmt.Sprintf("%s (%s)\n\nAll settings, users and passwords will be deleted. "+
			"The device restarts (about 1–2 minutes) and must then be set up again with an initial password.",
			label(d), d.IP))
	keep := gtk.NewCheckButtonWithLabel("Keep network settings (IP address)")
	keep.SetActive(true)
	hint := note("")
	hint.SetMarginStart(28)
	updHint := func() {
		if keep.Active() {
			hint.SetText("The device stays reachable at " + d.IP + ".")
		} else {
			hint.SetText("The device then obtains an address via DHCP; without a DHCP server " +
				"it uses 192.168.0.90. Search again after the restart.")
		}
	}
	keep.ConnectToggled(updHint)
	updHint()
	extra := gtk.NewBox(gtk.OrientationVertical, 6)
	extra.Append(keep)
	extra.Append(hint)
	dlg.SetExtraChild(extra)
	dlg.AddResponse("cancel", "Cancel")
	dlg.AddResponse("reset", "Reset")
	dlg.SetResponseAppearance("reset", adw.ResponseDestructive)
	dlg.SetDefaultResponse("cancel")
	dlg.SetCloseResponse("cancel")
	key := d.Key()
	dlg.ConnectResponse(func(r string) {
		if r != "reset" {
			return
		}
		keepNet := keep.Active()
		withLogin(w, d, "Reset", func(ctx context.Context, c *axis.Client) (struct{}, error) {
			if err := c.CheckLogin(ctx); err != nil { // don't allow triggering it anonymously
				return struct{}{}, err
			}
			return struct{}{}, c.FactoryReset(ctx, keepNet)
		}, func(struct{}) {
			delete(w.creds, key)
			delete(w.infoToken, key)
			if dev := w.reg.Get(key); dev != nil {
				yes := true
				w.onDevice(context.Background(), axis.Device{Serial: dev.Serial, IP: dev.IP,
					Port: dev.Port, Online: true, NeedsSetup: &yes})
			}
		})
	})
	dlg.Present(w)
}

func localTZ() string {
	if l, err := os.Readlink("/etc/localtime"); err == nil {
		if i := strings.Index(l, "zoneinfo/"); i >= 0 {
			return l[i+9:]
		}
	}
	if b, err := os.ReadFile("/etc/timezone"); err == nil {
		return strings.TrimSpace(string(b))
	}
	return "Europe/Vienna"
}
