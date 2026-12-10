# 0012 – Detect new releases of the app and inform the user

- Status: accepted
- Date: 2026-12-10

## Context

The app is distributed as packages and a Flatpak bundle that users install by hand. Unlike a
store app, nothing tells them that a new release exists, so security fixes and camera
compatibility updates are missed. An automatic updater would take control away from the user
and can replace a working package unattended.

## Decision

The app follows STANDARD.md, section 4:

- At most once every 24 hours it asks
  `https://api.github.com/repos/reschcloud/ip-tool-for-axis-linux/releases/latest` (the
  timestamp of the last completed check is stored in `settings.json`). Timeout 5 s; offline or
  on an API error it stays silent and retries on the next start.
- It sends nothing except the standard HTTP headers and
  `User-Agent: ip-tool-for-axis/<version>`. No installation ID, no other data.
- Off switch: menu → "Check GitHub for app updates" (`noUpdateCheck` in `settings.json`).
  "Check for updates now" runs a check immediately and reports the result.
- Development builds (version is not `X.Y.Z`, e.g. `dev` or `X.Y.Z.N.gHASH`) do not check.
- The installed version is shown in the About dialog. A newer release adds **Update
  available** in the header bar; the dialog names the version, links to its release notes and
  shows the exact update command (`curl … install.sh | sh`). The hint can be dismissed per
  version (`dismissedUpdate`); the next release shows it again.
- Nothing is installed automatically.

## Consequences

- `.github/workflows/release.yml` publishes the GitHub release only after the artifacts exist;
  the update check trusts `releases/latest`.
- `settings.json` gained `noUpdateCheck`, `updateCheckedAt`, `updateTag` and `dismissedUpdate`;
  older files keep working because the fields are optional.
- The check runs once per start at most; a start within 24 hours of the last successful check
  reuses the stored result instead of contacting GitHub.

## Alternatives considered

- **Automatic updates** (package self-replacement, Flatpak `update`) – unattended changes and
  no way to roll back; distribution package managers should stay in control.
- **No check** – users miss security fixes, like the standard says.
