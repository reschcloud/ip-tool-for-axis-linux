// SPDX-FileCopyrightText: 2026 Michael Resch
// SPDX-License-Identifier: EUPL-1.2

package axis

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"testing"
	"time"
)

func TestExportDevices(t *testing.T) {
	https := true
	devs := []Device{
		{Serial: "ACCC8E000001", IP: "192.168.1.10", Model: "AXIS M3045-V", Hostname: "=cmd|x",
			Firmware: "11.11.73", HTTPS: &https, Online: true, Source: SourceMDNS,
			IPv6: []string{"fe80::aecc:8eff:fe00:1"}, Iface: "eth0",
			LastSeen: time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)},
		{IP: "cam.example", Source: SourceManual},
	}
	var js bytes.Buffer
	if err := WriteDevicesJSON(&js, devs); err != nil {
		t.Fatal(err)
	}
	var recs []DeviceRecord
	if err := json.Unmarshal(js.Bytes(), &recs); err != nil || len(recs) != 2 {
		t.Fatalf("JSON = %s, %v", js.String(), err)
	}
	r := recs[0]
	if r.MAC != "AC:CC:8E:00:00:01" || r.IPv4 != "192.168.1.10" || r.IPv6 != "fe80::aecc:8eff:fe00:1" ||
		r.URL != "https://192.168.1.10/" || r.Connection != "HTTPS" || !r.Online || r.Hostname != "=cmd|x" {
		t.Fatalf("record = %+v", r)
	}
	if recs[1].IPv6All == nil || recs[1].MAC != "" || recs[1].Status != StatusOffline {
		t.Fatalf("record 2 = %+v", recs[1])
	}
	if bytes.Contains(js.Bytes(), []byte(`"last_seen": "0001`)) {
		t.Fatal("zero last_seen exported")
	}

	var cs bytes.Buffer
	if err := WriteDevicesCSV(&cs, devs); err != nil {
		t.Fatal(err)
	}
	cr := csv.NewReader(&cs)
	cr.Comma = ';'
	rows, err := cr.ReadAll()
	if err != nil || len(rows) != 3 {
		t.Fatalf("CSV = %v, %v", rows, err)
	}
	if rows[0][0] != "Model" || rows[1][3] != "'=cmd|x" || rows[1][12] != "2026-12-10T08:00:00Z" {
		t.Fatalf("CSV rows = %v", rows)
	}
}
