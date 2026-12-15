# 0016 – Help as an in-app window, not Mallard/Yelp

- Status: accepted
- Date: 2026-12-15

## Context

The app had no help beyond tooltips and the README. The macOS app added a help window with a
searchable topic sidebar. GNOME's own mechanism is Mallard pages opened in Yelp through a
`help:` URI. That needs Yelp installed (not guaranteed on Ubuntu/Mint or KDE), needs the pages
installed under `/usr/share/help` – in a Flatpak they are not visible to a host Yelp – and keeps
the texts in a second format next to the UI strings. GTK's `GtkShortcutsWindow` is deprecated
from GTK 4.18.

## Decision

- Help is a window of the app (`help.go`): an `AdwNavigationSplitView` with a `GtkSearchEntry`
  that filters a sidebar of topics grouped Introduction / Topics / More, and a detail pane with
  a large title and short term/explanation pairs. Main menu › Help and F1 open it.
- Keyboard shortcuts are a help topic; main menu › Keyboard shortcuts and Ctrl+? open the help
  at that topic instead of a separate `GtkShortcutsWindow`.
- Topics and texts follow the macOS help, adapted to the Linux UI (menu names, buttons,
  shortcuts, "this computer"). The help is kept in step with the menus, the action bar and the
  columns (AGENTS.md).

## Consequences

- Works the same in packages and the Flatpak, without Yelp.
- The help texts live in Go code next to the UI; a future translation covers both together.
- No help index or Mallard tooling to maintain; no deep links from other apps into the help.

## Alternatives considered

- **Mallard pages in Yelp** – native on GNOME, but an extra dependency, awkward in the Flatpak
  and a second text format.
- **GtkShortcutsWindow for the shortcuts** – GNOME standard in GTK 4.14, deprecated in 4.18;
  six shortcuts fit a help topic.
