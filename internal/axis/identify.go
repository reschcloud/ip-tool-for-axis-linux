// SPDX-FileCopyrightText: 2026 Michael Resch
// SPDX-License-Identifier: EUPL-1.2

package axis

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// IdentifyDuration is the default time a device signals its location.
const IdentifyDuration = 30 * time.Second

// maxIdentify is the upper limit of findmydevice.cgi.
const maxIdentify = time.Hour

// Identify makes the device show where it is: it flashes its status LED (and, depending on
// the model, plays a sound) for the duration d. Needs administrator rights.
//
// Newer firmware has the "Find my device" API (findmydevice.cgi). Older firmware only has the
// LED control CGIs of the action rules (ledcontrol/getleds.cgi, ledcontrol/set.cgi); the
// first LED whose name contains "status" (otherwise the first LED) flashes in its first
// color. Returns ErrNotSupported if the device has neither.
func (c *Client) Identify(ctx context.Context, d time.Duration) error {
	secs := int(min(max(d, time.Second), maxIdentify) / time.Second)
	err := c.jsonCall(ctx, "findmydevice.cgi", "find", map[string]any{"duration": secs}, true, nil)
	var apiErr *APIError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &apiErr) && apiErr.Code == 2201:
		return nil // busy: already signalling
	case !errors.Is(err, ErrNotSupported) && !(errors.As(err, &apiErr) && apiErr.Code == 2102):
		return err
	}
	return c.identifyLED(ctx, secs)
}

// StopIdentify ends Identify early. The LED fallback of old firmware cannot be stopped
// (ErrNotSupported); it ends after its duration.
func (c *Client) StopIdentify(ctx context.Context) error {
	err := c.jsonCall(ctx, "findmydevice.cgi", "stop", nil, true, nil)
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.Code == 2102 {
		return ErrNotSupported
	}
	return err
}

func (c *Client) identifyLED(ctx context.Context, secs int) error {
	_, data, err := c.do(ctx, http.MethodGet, "/axis-cgi/ledcontrol/getleds.cgi?schemaversion=1", nil, "", true)
	if err != nil {
		return err
	}
	name, color := pickLED(string(data))
	if name == "" || color == "" {
		return fmt.Errorf("%w (no LED found)", ErrNotSupported)
	}
	q := url.Values{}
	q.Set("schemaversion", "1")
	q.Set("name", name)
	q.Set("color", color)
	q.Set("duration", strconv.Itoa(secs))
	_, data, err = c.do(ctx, http.MethodGet, "/axis-cgi/ledcontrol/set.cgi?"+q.Encode(), nil, "", true)
	if err != nil {
		return err
	}
	if s := string(data); strings.Contains(s, "Error") || strings.Contains(s, "error") {
		return fmt.Errorf("LED control: %s", xmlText(s))
	}
	return nil
}

var (
	ledNameRe  = regexp.MustCompile(`(?i)<LedName>\s*([^<\s]+)\s*</LedName>|LedName="([^"]+)"`)
	ledColorRe = regexp.MustCompile(`(?i)<ColorName>\s*([^<\s]+)\s*</ColorName>|ColorName="([^"]+)"`)
	xmlTagRe   = regexp.MustCompile(`<[^>]*>`)
)

// pickLED chooses an LED and a color from the getleds.cgi response. The colors of an LED
// are those between its name and the next LED name.
func pickLED(resp string) (name, color string) {
	names := ledNameRe.FindAllStringSubmatchIndex(resp, -1)
	for i, m := range names {
		end := len(resp)
		if i+1 < len(names) {
			end = names[i+1][0]
		}
		n := group(resp, m)
		cm := ledColorRe.FindStringSubmatchIndex(resp[m[1]:end])
		if n == "" || cm == nil {
			continue
		}
		c := group(resp[m[1]:end], cm)
		if name == "" || (strings.Contains(strings.ToLower(n), "status") &&
			!strings.Contains(strings.ToLower(name), "status")) {
			name, color = n, c
		}
	}
	return name, color
}

// group returns the first non-empty submatch of an alternation.
func group(s string, m []int) string {
	for i := 2; i+1 < len(m); i += 2 {
		if m[i] >= 0 && m[i+1] > m[i] {
			return s[m[i]:m[i+1]]
		}
	}
	return ""
}

// xmlText reduces an XML error answer to its text for an error message.
func xmlText(s string) string {
	s = strings.Join(strings.Fields(xmlTagRe.ReplaceAllString(s, " ")), " ")
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}
