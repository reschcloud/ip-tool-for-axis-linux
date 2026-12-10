// SPDX-FileCopyrightText: 2026 Michael Resch
// SPDX-License-Identifier: EUPL-1.2

package axis

import (
	"encoding/csv"
	"encoding/json"
	"io"
	"strings"
	"time"
)

// DeviceRecord is the exported view of a device (device list export, CLI -json).
// Empty fields mean "unknown".
type DeviceRecord struct {
	Model      string    `json:"model"`
	Serial     string    `json:"serial"`
	MAC        string    `json:"mac"`
	Hostname   string    `json:"hostname"`
	IPv4       string    `json:"ipv4"`
	IPv6       string    `json:"ipv6"`     // preferred address
	IPv6All    []string  `json:"ipv6_all"` // all known addresses
	Interface  string    `json:"interface"`
	Firmware   string    `json:"firmware"`
	Connection string    `json:"connection"` // "HTTPS", "HTTP" or ""
	Status     string    `json:"status"`
	Online     bool      `json:"online"`
	URL        string    `json:"url"`
	Source     string    `json:"source"`
	LastSeen   time.Time `json:"last_seen,omitzero"`
}

// Record converts a device for export.
func (d Device) Record() DeviceRecord {
	r := DeviceRecord{
		Model:      d.Model,
		Serial:     d.Serial,
		MAC:        FormatMAC(d.Serial),
		Hostname:   d.Hostname,
		IPv4:       d.IPv4(),
		IPv6:       d.PreferredIPv6(),
		IPv6All:    nonNil(d.IPv6),
		Interface:  d.Iface,
		Firmware:   d.Firmware,
		Connection: d.Connection(),
		Status:     d.Status(),
		Online:     d.Online,
		Source:     d.Source,
		LastSeen:   d.LastSeen,
	}
	if d.IP != "" {
		r.URL = d.WebURL()
	}
	return r
}

// FormatMAC turns a serial number (= MAC without separators) into "AC:CC:8E:00:00:01",
// or returns "" if it is not a MAC address.
func FormatMAC(serial string) string {
	m := NormMAC(serial)
	if len(m) != 12 {
		return ""
	}
	var b strings.Builder
	for i := 0; i < 12; i += 2 {
		if i > 0 {
			b.WriteByte(':')
		}
		b.WriteString(m[i : i+2])
	}
	return b.String()
}

// WriteDevicesJSON writes the devices as an indented JSON array.
func WriteDevicesJSON(w io.Writer, devs []Device) error {
	recs := make([]DeviceRecord, 0, len(devs))
	for _, d := range devs {
		recs = append(recs, d.Record())
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(recs)
}

// WriteDevicesCSV writes the devices semicolon-separated with a header row (for
// spreadsheets, like WriteResultsCSV). Cells that a spreadsheet would run as a formula are
// prefixed with an apostrophe: hostnames and models come from the network.
func WriteDevicesCSV(w io.Writer, devs []Device) error {
	cw := csv.NewWriter(w)
	cw.Comma = ';'
	cw.Write([]string{"Model", "Serial", "MAC", "Hostname", "IPv4", "IPv6", "Interface",
		"Firmware", "Connection", "Status", "URL", "Source", "Last seen"})
	for _, d := range devs {
		r := d.Record()
		seen := ""
		if !r.LastSeen.IsZero() {
			seen = r.LastSeen.Format(time.RFC3339)
		}
		row := []string{r.Model, r.Serial, r.MAC, r.Hostname, r.IPv4, r.IPv6, r.Interface,
			r.Firmware, r.Connection, r.Status, r.URL, r.Source, seen}
		for i, v := range row {
			row[i] = csvSafe(v)
		}
		cw.Write(row)
	}
	cw.Flush()
	return cw.Error()
}

func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
