// SPDX-FileCopyrightText: 2026 Michael Resch
// SPDX-License-Identifier: EUPL-1.2

package main

import (
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

// The action bar buttons are flat by default in libadwaita. Give them a card-like
// background so they are recognizable as buttons; the login lock sits inside the card.
// Colors are theme colors or work in light and dark themes (ADR 0013).
const appCSS = `
button.action-button {
	border-radius: 8px;
	padding: 4px 10px;
	min-height: 30px;
}
button.action-button:not(.destructive-action) {
	background-color: rgba(128, 128, 128, 0.16);
	background-image: none;
	border: 1px solid rgba(128, 128, 128, 0.38);
}
button.action-button:not(.destructive-action):hover {
	background-color: rgba(128, 128, 128, 0.26);
	border-color: rgba(128, 128, 128, 0.58);
}
button.action-button:not(.destructive-action):active {
	background-color: rgba(128, 128, 128, 0.36);
}
button.action-button.destructive-action {
	background-color: #c01c28;
	background-image: none;
	color: #ffffff;
	border: 1px solid #a51d2d;
}
button.action-button.destructive-action:hover {
	background-color: #a51d2d;
}
button.action-button.destructive-action:active {
	background-color: #8d151f;
}

/* Device list: host names, addresses and clickable statuses are links. On a selected row
   the link color is hard to read on the selection color: use the normal foreground there
   and keep the underline. */
label.link-cell {
	color: @accent_color;
}
label.link-cell:hover {
	text-decoration-line: underline;
}
columnview row:selected label.link-cell {
	color: inherit;
	text-decoration-line: underline;
}

/* "M" for manually added cameras */
label.manual-badge {
	font-size: 0.75em;
	font-weight: 600;
	padding: 0 4px;
	border: 1px solid alpha(currentColor, 0.45);
	border-radius: 4px;
	opacity: 0.7;
}

/* Help window */
label.help-title {
	font-size: 1.8em;
	font-weight: 800;
}
`

// installStyles registers the application CSS once a display is available.
func installStyles() {
	p := gtk.NewCSSProvider()
	p.LoadFromString(appCSS)
	if d := gdk.DisplayGetDefault(); d != nil {
		gtk.StyleContextAddProviderForDisplay(d, p, gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)
	}
}
