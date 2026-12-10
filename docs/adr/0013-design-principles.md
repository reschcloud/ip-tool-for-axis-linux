# 0013 – Follow the shared design principles

- Status: accepted
- Date: 2026-12-10

## Context

The reschcloud apps share users and should feel like one family. This app is a GNOME desktop
application with GTK 4 and libadwaita, not a web app, so some rules of DESIGN.md do not apply
literally.

## Decision

The app follows the principles in DESIGN.md, section 1 (calm main view, few self-explanatory
controls, visible state, no surprises, works offline, one icon set), and records these
deviations:

- **Platform guidelines instead of tokens:** layout, typography and colors come from libadwaita
  and the GNOME HIG, not from the web tokens in DESIGN.md, section 2. Status colors use the
  GNOME palette; `style.go` contains a few literal colors for the action bar and the
  destructive button because libadwaita has no matching named color.
- **Theme:** the app follows the system light/dark setting through libadwaita's default; there
  is no separate Auto/Light/Dark switch, as is customary for GNOME apps.
- **Icons:** GNOME symbolic icons (icon theme) instead of Material Design Icons, as DESIGN.md,
  section 3 allows for desktop apps. Emoji are not used as icons; the 🌐 and ⚠ in the Route
  column are text markers in a table cell, not controls.
- **Language:** the UI is English only. German and English (DESIGN.md, section 8) need gettext
  on top of the GTK app; it is planned in `docs/backlog.md`. The README, release notes and UI
  are consistently English until then.
- **Screenshots:** README and AppStream metadata use `data/screenshots/`, because the metainfo
  file and the packaging reference that path; `docs/screenshots/` from the standard is not used.
- **Tracked source data:** `data/` holds the desktop file, metainfo, icons and screenshots as
  source files and stays in Git; `.gitignore` therefore covers runtime data (`backups/`, secrets)
  instead of `data/`.
- **Fixed places (DESIGN.md, section 7):** the installed version is in the About dialog, the
  update hint in the header bar.

## Consequences

New UI elements reuse libadwaita widgets and GNOME patterns; a new literal color needs a
reason and must be readable in both themes. When the UI gains gettext, the language deviation is
removed by a new ADR only if the decision itself changes.

## Alternatives considered

- **Web tokens and MDI icons in a GTK app** – fights the platform, breaks with GNOME themes and
  the system icon theme.
- **Custom Auto/Light/Dark switch** – duplicates the system setting that libadwaita follows.
