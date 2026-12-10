// SPDX-FileCopyrightText: 2026 Michael Resch
// SPDX-License-Identifier: EUPL-1.2

package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"ip-tool-for-axis/internal/axis"
)

// onExport saves the devices that match the filter as CSV (semicolon-separated, for
// spreadsheets) or JSON – chosen by the file extension.
func (w *window) onExport() {
	var devs []axis.Device
	for _, d := range w.reg.All() {
		if deviceMatches(d, w.search.Text()) {
			devs = append(devs, *d)
		}
	}
	if len(devs) == 0 {
		w.toast("No devices to export")
		return
	}
	fd := gtk.NewFileDialog()
	fd.SetTitle("Export device list")
	fd.SetInitialName("axis-devices-" + time.Now().Format("2006-01-02-1504") + ".csv")
	filters := gio.NewListStore(gtk.GTypeFileFilter)
	for _, f := range [][2]string{{"CSV for spreadsheets (*.csv)", "*.csv"}, {"JSON (*.json)", "*.json"}} {
		filter := gtk.NewFileFilter()
		filter.SetName(f[0])
		filter.AddPattern(f[1])
		filters.Append(filter.Object)
	}
	fd.SetFilters(filters)
	fd.Save(context.Background(), &w.Window, func(r gio.AsyncResulter) {
		f, err := fd.SaveFinish(r)
		if err != nil || f == nil {
			return
		}
		var buf bytes.Buffer
		if strings.HasSuffix(strings.ToLower(f.Path()), ".json") {
			err = axis.WriteDevicesJSON(&buf, devs)
		} else {
			err = axis.WriteDevicesCSV(&buf, devs)
		}
		if err == nil {
			err = os.WriteFile(f.Path(), buf.Bytes(), 0o644)
		}
		if err != nil {
			w.toast("Device list not saved: " + err.Error())
			return
		}
		w.toast(fmt.Sprintf("%d device(s) exported", len(devs)))
	})
}
