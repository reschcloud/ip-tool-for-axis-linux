# 0017 – Device list: links to the web interface, route symbol in the Ping cell, fitted columns

- Status: accepted
- Date: 2026-12-15

## Context

The macOS app reworked its device table after parity with Linux v0.9.2; Linux is the
functional reference and takes the changes over. The table had grown to eleven columns and
scrolled horizontally. The web interface was opened by a double-click on the IPv4/IPv6 cell,
which nothing in the UI announced; a double-click elsewhere on the row opens the network
settings. ADR 0005 and ADR 0010 describe a separate Route column (🌐/⚠).

## Decision

- **No Route column.** The Ping cell shows the round-trip time on the left and the route symbol
  on the right: nothing for the local network, a fork when an address is reached through a
  router, an orange warning triangle for "Different subnet" (ADR 0010). The symbol has its own
  tooltip (route per family plus an explanation). Sorting by route is dropped.
- **Links.** Host name, IPv4 and IPv6 address are links: a single click on the text opens the
  web interface via exactly that address (`Device.WebLink`; scheme and port as `WebURL`, host
  names via `WebHostname`). The second click of a double-click is claimed and ignored. A
  link-local IPv6 URL (zone percent-encoded, `https://[fe80::1%25eth0]/`) is copied to the
  clipboard instead, because browsers cannot be launched with a zone; the row context menu entry
  "Open website via IPv6" keeps the local forwarding of ADR 0005. A click on the IPv4 address
  of a "Different subnet" device shows the subnet hint. Clickable statuses look like links too.
- **Link look.** Accent color, underline on hover, pointer cursor; on a selected row the normal
  foreground with a permanent underline. Links are the one exception to "color marks glyphs,
  not text" (ADR 0013).
- **"M" badge** in the Status cell for manually added cameras (tooltip "Added manually: <spec>").
- **Fitted columns.** The table never scrolls horizontally. Columns with fixed content (serial
  number, IPv4, interface, firmware, ping, connection) have a fixed width; Model, Hostname, IPv6
  and Status expand with a minimum width. The Interface column is hidden by default and can be
  shown from the column header context menu (stored in `settings.json`).
- Host names and addresses use a monospace font; host names are truncated at the end, addresses
  in the middle.

## Consequences

- Double-click on a row (or Enter) consistently opens the network settings.
- The table fits the window; a very narrow window cuts the flexible columns, not the status.
- The route classification is still in the filter ("local"/"remote") and the CLI's Route column.

## Alternatives considered

- **Keep the double-click on addresses** – undiscoverable and in conflict with the row
  double-click.
- **Open link-local IPv6 via the forwarding on click** – works, but the URL then shows a
  `127.0.0.1` port instead of the address the user clicked; the forwarding stays available in
  the context menu.
