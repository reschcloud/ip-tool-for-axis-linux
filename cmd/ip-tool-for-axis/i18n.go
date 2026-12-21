// SPDX-FileCopyrightText: 2026 Michael Resch
// SPDX-License-Identifier: EUPL-1.2

package main

import (
	"fmt"
	"strings"

	"github.com/diamondburned/gotk4/pkg/glib/v2"
)

// Translation domain for gettext catalogs installed with the application.
const translationDomain = "ip-tool-for-axis"

func tr(msg string) string { return glib.Dgettext(translationDomain, msg) }

func ntr(n int, one, many string) string {
	return glib.Dngettext(translationDomain, one, many, uint32(n))
}

func nfmt(n int, one, many string) string {
	format := ntr(n, one, many)
	if strings.Contains(format, "%d") {
		return fmt.Sprintf(format, n)
	}
	return format
}
