// SPDX-FileCopyrightText: 2026 Michael Resch
// SPDX-License-Identifier: EUPL-1.2

package axis

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Firmware 5.x has no basicdeviceinfo.cgi/systemready.cgi; param.cgi needs a (basic) login.
// Without credentials BasicInfo must report ErrAuth (a VAPIX device that wants a login),
// not ErrNotSupported ("No VAPIX response").
func TestBasicInfoOldFirmware(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/axis-cgi/param.cgi" {
			http.NotFound(w, r)
			return
		}
		if u, p, ok := r.BasicAuth(); !ok || u != "root" || p != "pass" {
			w.Header().Set("WWW-Authenticate", `Basic realm="AXIS_00408C000001"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		io.WriteString(w, "root.Brand.ProdFullName=AXIS 211 Network Camera\n"+
			"root.Properties.Firmware.Version=5.01\n"+
			"root.Properties.System.SerialNumber=00408C000001\n")
	}))
	t.Cleanup(srv.Close)
	host, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	p, _ := strconv.Atoi(port)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if _, err := NewClient(host, p, "", "").BasicInfo(ctx); !errors.Is(err, ErrAuth) {
		t.Fatalf("anonymous: %v, want ErrAuth", err)
	}
	d, err := NewClient(host, p, "root", "pass").BasicInfo(ctx)
	if err != nil || d.Model != "AXIS 211 Network Camera" || d.Firmware != "5.01" || d.Serial != "00408C000001" {
		t.Fatalf("with login: %+v, %v", d, err)
	}
}
