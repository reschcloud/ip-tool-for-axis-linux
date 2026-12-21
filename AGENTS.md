# IP Tool for AXIS (Linux) – agent guide

Instructions for coding agents working on IP Tool for AXIS (Linux). This file is the single
source of truth; `CLAUDE.md` only points here. Keep it current: when a command, an invariant or
a convention changes, change it here in the same commit.

Follows the reschcloud project standard 1.0
(<https://github.com/reschcloud/project-template/blob/main/STANDARD.md>).

## Overview

GNOME app + CLI for finding Axis cameras and doing their basic configuration (model: AXIS IP
Utility). Repository artifacts (UI text, comments, docs, ADRs, commit messages) are in English;
the maintainer may talk to the agent in German.

Stack: Go; `cmd/ip-tool-for-axis` with gotk4 + libadwaita (cgo), `cmd/ip-tool-for-axis-cli` and
`internal/axis` pure Go; packaged as rpm/deb/arch (nfpm) and Flatpak.

**`CLAUDE.md` only links here.** Architecture principles are recorded as ADRs in
[`docs/adr/`](docs/adr/README.md).

## Commands

```sh
make                 # build everything -> build/
make test            # go vet + go test (no GUI, fast)
make gui|cli         # single binaries
sudo make install    # to /usr
make packages        # rpm/deb/arch into dist/ (needs nfpm)
make flatpak         # Flatpak bundle into dist/
./build/ip-tool-for-axis-cli list -t 5
IP_TOOL_FOR_AXIS_DEMO=1 IP_TOOL_FOR_AXIS_SCREENSHOT=$PWD/data/screenshots/main-window.png ./build/ip-tool-for-axis

reuse lint                  # licensing check (CI runs it too)
./scripts/release.sh X.Y.Z  # release (see "Release")
./scripts/github-settings.sh  # Dependabot alerts/security updates, secret scanning + push protection (--check)
```

- Start with `make test`: it vets `./internal/... ./cmd/ip-tool-for-axis-cli` and tests
  `./internal/...`. It does **not** compile the GUI. The default suite uses loopback fixtures, not
  cameras or Avahi; run one workflow with `go test ./internal/axis -run '^TestWorkflow$' -count=1`.
  The live catalog check is opt-in: `AXIS_ONLINE_TEST=1 go test ./internal/axis -run
  '^TestFirmwareCatalogOnline$' -count=1` (contacts axis.com).
- GUI build deps: `gtk4-devel libadwaita-devel gobject-introspection-devel` (Fedora) or
  `libgtk-4-dev libadwaita-1-dev libgirepository1.0-dev` (Debian/Ubuntu). The first GUI build
  takes 10–15 minutes (cgo GTK bindings); it is cached afterwards. The CLI is pure Go
  (`CGO_ENABLED=0`) and builds in seconds.
- Keep `-trimpath` when building manually; a plain `go build` has a separate cache and rebuilds
  the expensive GTK bindings. Use `make gui` for quick checks.
- CI uses the latest stable Go, not the `go.mod` minimum, for a patched stdlib and govulncheck.
  The GUI compatibility floor is Ubuntu 24.04 (GTK 4.14, GLib 2.80, libadwaita 1.5); keep the
  gotk4 pins and avoid newer libadwaita APIs unless the floor changes.
- For desktop metadata changes, validate with `desktop-file-validate data/*.desktop` and
  `appstreamcli validate --no-net data/*.metainfo.xml`.
- The screenshot developer mode needs `GDK_BACKEND=x11 GSK_RENDERER=cairo` on some Wayland/GTK
  setups; otherwise the renderer may return no node. Use 1400×788 (16:9) for Flathub.
  `IP_TOOL_FOR_AXIS_DEMO=1` (`demo.go`) shows made-up cameras instead of discovering, sends
  nothing to the network – use it for every published screenshot (no real host names, serial
  numbers or addresses). Run it with a scratch `XDG_CONFIG_HOME` so your settings don't leak in.
  The metainfo screenshot URL points to the release tag: update it with every release that
  changes the screenshot.
- Go modules are vendored (`vendor/`); offline builds use `GOFLAGS=-mod=vendor GOPROXY=off`.
  Re-run `go mod vendor` when dependencies change.

## Architecture

`internal/axis` contains everything device-specific and has no GUI dependency:

- `discovery.go`: `Discover(ctx, found, warn)` – Avahi via D-Bus (`_axis-video._tcp`,
  `_vapix-http._tcp`) + SSDP M-SEARCH; every result is enriched via
  `basicdeviceinfo.cgi`/`systemready.cgi`. Callbacks come from goroutines. `monitor` pings and
  resolves hostnames.
- `registry.go`: merges partial results (key = serial number, otherwise address incl. non-default
  port; SSDP entries without serial are re-keyed). Used by CLI and GUI.
- `vapix.go`: `Client` with its own digest auth (`digest.go`, MD5 + SHA-256), JSON APIs with
  fallbacks to `param.cgi`/`date.cgi` for old firmware. `ErrAuth` means "log in again";
  `CheckLogin` is the only credential check.
- `manual.go`: parsing/expansion of manual devices (addresses, hostnames, URLs, CIDR, ranges,
  wildcards; comma/semicolon/whitespace separated). `localnet.go`: local/routed classification and
  interface lookup.
- `batch.go`: batch configuration. `PlanBatch` (IP range, skips used IPs/gateway/network/
  broadcast; hostname pattern `#`/`##`/`@`), `CheckAssignments`, `ParsePlanCSV` (English/German
  headers)/`ApplyPlan`, `AddressInUse`, `RunBatch` (sequential, IP last, errors don't stop others).
- `firmware.go` / `fwmgr.go`: axis.com catalog (public listings, SHA-256, track choices; download
  needs the My Axis session cookie), `firmwaremanagement.cgi` upgrade and `WaitForUpgrade`.
  Own User-Agent on purpose; do not rely on the default Go UA being served without login.
- `identify.go`: `Client.Identify`/`StopIdentify` – `findmydevice.cgi` (`find`/`stop`, admin,
  max. 3600 s), fallback `ledcontrol/getleds.cgi` + `ledcontrol/set.cgi` (status LED, first
  color; cannot be stopped early). `export.go`: `DeviceRecord`, `WriteDevicesCSV` (semicolon,
  formula cells prefixed with `'`) and `WriteDevicesJSON` for the GUI export and CLI `list -json/-csv`.
- `certcheck.go`: `CertificateValid` – separate TLS handshake with the host name as SNI, chain
  verified against the system roots; for the lock color only, connections still accept any
  certificate (ADR 0015). `enrich` starts it first and in parallel. `Device.WebLink`/
  `WebHostname` build the per-address web interface URLs the table links use (ADR 0017).
- `ptz.go` / `stream.go`: PTZ/optics APIs and the MJPEG stream (own multipart parser using
  Content-Length; no 8 s client timeout; snapshot polling fallback).

`cmd/ip-tool-for-axis` is the GTK4/libadwaita GUI; `cmd/ip-tool-for-axis-cli` is the CLI with
subcommands. Both use the same core types.

`internal/appupdate` checks GitHub for a newer release of the app itself (not camera firmware).
The GUI runs it at most once a day, honours the off setting and the dismissed version, and only
shows the hint. See ADR 0012.

## Invariants and pitfalls

- Keep device logic in `internal/axis`; do not add GTK imports there. The CLI must stay cgo-free.
- `Discover` emits partial updates from goroutines. Serialize `Registry` access; updates can
  re-key an address-only entry when its serial becomes known. See ADR 0002.
- In the GUI, keep network/DNS/ICMP work off the GTK thread and marshal results back with `ui()`
  (`glib.IdleAdd`); reuse `async()`/`withLogin()` in `actions.go`. ColumnView factories use the
  `listCell` interface, not a `*gtk.ListItem` assertion. Refresh bound cells (`cell`: label plus
  spinner/badge/route symbol/lock) via `window.cells`
  instead of replacing model items on routine updates, so selection survives. See ADR 0003.
- Login/action gating: when a user exists but no valid login is known, actions show a lock and open
  the login first; after login the original action continues. Open website and live view are
  exempt; live view tries anonymous access first. Guard against duplicate login dialogs.
- `CheckLogin` (not device-info) verifies credentials: device-info endpoints can answer
  anonymously even with a wrong password. Keep `context` in JSON requests for older firmware; a
  heuristic `pwdgrp.cgi` 401 means `ErrSetupUnknown`, not "already configured".
- Distinguish `ErrNoUser` from `ErrAuth` before showing "wrong password"; handle `ErrHasUser` by
  switching to login. See ADR 0004.
- HTTPS is probed on 443 (cached for `CheckInterval`); fall back to HTTP unless HTTPS-only.
  Certificates are deliberately not verified or pinned. A manual URL's scheme/port wins. Warn
  before sending passwords over HTTP. See ADR 0005.
- Background monitoring: ping every 2 s (unprivileged ICMP v4/v6, IPv4 first, IPv6 fallback for
  hostnames; if the kernel refuses the socket with EACCES/EPERM – `ping_group_range` on
  Ubuntu/Mint – `Ping`/`PingAllNodes` switch to the system `ping` binary for the session),
  re-query every `CheckInterval` (10 s), IPv6 neighbors/SSDP every 10 s (a failing SSDP round
  is reported once, again only after the error changed or a round succeeded – `repeatWarn`). Offline after `MaxAge`
  (10 s) or 25 s for devices that never answer pings. A failed ping must not swallow the update:
  resolved addresses/interface/route travel with it. `Merge` only sets `Online` true or false on
  `Gone`; `Registry.Expire` clears it. Avoid status flicker: spinner only on first check or user
  actions, routine updates silent (`infoRunning` vs `infoPending`).
- IPv6: Axis often announces only IPv4 via mDNS. `ipv6.go` pings `ff02::1` on interfaces with
  devices and reads the neighbor table via netlink (no root), matched by MAC = serial. Prefer
  link-local (EUI-64 from MAC when possible). Browsers cannot open `fe80::…%iface` URLs; the GUI
  forwards a local port via `axis.Forwarder`. Keep the zone out of URLs.
- `mDNS _vapix-http._tcp` may lack the MAC suffix; take the serial from TXT `sn=`.
- gotk4 is pinned to the libadwaita 1.5 branch (`gotk4-adwaita` `adw-1.5`, gotk4
  `v0.3.2-0.20250703…`) so Ubuntu 24.04 (GTK 4.14/GLib 2.80) works. Newer gotk4 requires GLib
  ≥ 2.86. Do not use Adw APIs > 1.5 (e.g. no `Adw.Spinner`, `Adw.ToggleGroup`).
- gotk4 cannot pass `GskRenderNode`s (not GObjects); `screenshot.go` renders the window via cgo/C.
  GNOME blocks screenshots from other programs.
- The `go.mod` `replace` directives point to GitHub mirrors of `golang.org/x/*` and `go4.org/…`
  (the development environment had no proxy access). They are harmless.
- App ID: `io.github.reschcloud.iptoolforaxis` (lowercase) in `main.go`, `APP_ID` in the Makefile/
  install.sh and file names in `data/`/`packaging/`. License: EUPL-1.2 (AGPL-3.0-or-later in
  v0.3.0–v0.5.1, GPL-3.0 before v0.3.0); see ADR 0009. The tool is unofficial; do not ship Axis
  logos.
- Settings and the manual-device list are stored in `~/.config/ip-tool-for-axis/settings.json`
  (atomic write). The My Axis session lives in
  `~/.config/ip-tool-for-axis/myaxis-session.json` (0600) or `$AXIS_MYAXIS_SESSION`.

## Camera compatibility notes

- **Factory state**: detect via `systemready.cgi` (`needsetup`, no login). AXIS OS 11 answers
  `pwdgrp.cgi?action=get` with 401 even in factory state; the old heuristic is only a fallback.
  P3225-VE Mk II (9.80.49) rejects `systemready.cgi` without `"context"` ("Invalid POST data");
  `jsonCall` always sends it. This firmware also locks `basicdeviceinfo.cgi`/`apidiscovery.cgi` in
  factory state, so the model may come from mDNS until login.
- **Firmware 5.x–8.x without `basicdeviceinfo.cgi`**: `BasicInfo` falls back to `param.cgi`
  even without a login; its 401 proves a VAPIX device (status "Not logged in", not "No VAPIX
  response"). Not tested on a real 5.x camera.
- **Locked device info**: some firmware answers `basicdeviceinfo.cgi` only with login (401). The
  GUI loads firmware/model via `refreshInfo()` once credentials are known.
- **Commissioning** (`setup.go`, `ApplyInitialSetup`): power line frequency
  `ImageSource.I<n>.CaptureFrequency` (`50Hz`/`60Hz`) + `System.CaptureFrequencySet=yes`; mounting
  position `ImageSource.I<n>.CameraTiltOrientation` (`-90` ceiling, `0` wall, `90` desk); IPv6 via
  the `Network.IPv6` group (`Network.IPv6.Enable`, the name is matched loosely because firmware
  versions differ). Missing parameters are skipped (`SettingPowerFrequency`/`SettingMount`/
  `SettingIPv6`). Defaults: 50 Hz/ceiling/IPv6 on; the GUI remembers the last choice, CLI
  `init`/`batch -init` use `-freq`/`-mount`/`-ipv6`.
- **IPv6 on/off** is available in the commissioning dialog and in the network dialog
  (`NetworkConfig.IPv6 *bool`, `ipv6Enabled`/`setIPv6` via the `Network.IPv6` group; nil =
  firmware without the setting, the switch is then disabled).
- **VAPIX address choice**: `Device.Client()` prefers IPv6 (`Device.Endpoints()`: IPv6 endpoint
  first, link-local with zone, then IPv4, then the hostname). `Client.Prefer` stores the
  candidates, `Client.dial` tries them in order (2 s per candidate), remembers the winner and
  falls back when it stops answering; the HTTPS probe uses the same dialing. URLs keep the
  device's own address, only the dial target changes.
- **Live view**: MJPEG via `Client.Stream` (own multipart parser; fallback to snapshot polling on
  `ErrNotSupported`). The action bar names the address family in use (`Client.RemoteHost()` →
  "IPv4"/"IPv6", empty while a dual-stack device hasn't answered yet; tooltip has the address).
  Fixed sidebar; capabilities loaded with the first snapshot so they are
  available when the dialog opens. Lens info from `ptz.cgi` (caps `PTZ.Support.S1.*`, only if
  `Properties.PTZ.PTZ=yes`) and `opticscontrol.cgi` (apiVersion `"1"`; admin only; error 2105 means
  "Allow anonymous viewers" is on).
- **Motorized lens on old firmware** (P3225-VE Mk II, 9.80): no `opticscontrol.cgi`; use
  `opticssetup.cgi`: `monitor=poll` (XML state), `azoom`/`afocus=0…1`, `rzoom`/`rfocus=±minstep|
  ±bigstep` (literal `+`; `%2B` → 400), `autofocus=perform`, `calibrate=focus,zoom`,
  `stop=focus|zoom`, `action=resetfocus`. Calibrate/autofocus block (~50 s); always send
  `&nonblocking=yes` and poll. `Optics.Legacy` selects this API; zoom is a 0…1 position.
  `ptz.cgi` on fixed cameras is only digital PTZ of view areas: `PTZ.Support.S1.*` may claim
  support, but channel 1 (overview) answers "PTZ disabled"; only report PTZ when the position
  query returns values.
- Device commands go through one ordered worker queue so a stop never overtakes its start; hold
  buttons use `GestureDrag` (GestureClick emits "stopped" on long press). PTZ stop on close.
- **Firmware / My Axis**: catalog from public `axis.com/ftp/pub_soft/{MPQT,PACS}/<Product>/<ver>/`
  listings; model match via normalized ProdNbr (exact, else longest prefix); `FirmwareChoices`
  (current track: LTS stays on major.minor; latest LTS/latest). Download requires the
  `axis_connect_session_sid` cookie (else 302 to login); SHA-256 checked; cache by hash.
  `firmwaremanagement.cgi` 1.0 `status`/`upgrade` (multipart json+file, streamed; status call
  primes digest); `WaitForUpgrade` polls BasicInfo. `UpgradeNotes` (`upgradenotes.go`) summarises Axis's cautions
  for upgrades into AXIS OS 12/13 and skipped LTS steps (enforced from 12.6.85) with links to
  help.axis.com/en-us/axis-os; the GUI shows them under "Before updating", the CLI prints them.
  Add a note there for every new major version. The GUI embeds the My Axis sign-in with
  WebKitGTK 6.0 via dlopen (optional; packages only recommend it); CLI uses the same session.
- **ARP/ping IP assignment** was removed on 2026-11-17 (helper, D-Bus service, polkit,
  `internal/arpping`, old `axisctl assign`). Re-implement if needed.

## Manual devices and displayed information

Manual input supports addresses (IPv4/IPv6, link-local with `%iface`), hostnames, complete
`http(s)://` URLs, CIDR prefixes, ranges and last-octet wildcards, in mixed lists separated by
commas, semicolons and/or whitespace. Expand atomically, cap at 1024 addresses, reject host-bit
CIDRs/loopback/broadcast/malformed URLs, and keep hostnames lowercased. Hostnames are resolved in
the background; the table shows resolved IPv4/IPv6 and the outgoing interface, the route symbol
in the Ping cell distinguishes local vs routed per family, and the Ping tooltip names the address (IPv4/IPv6)
used. DNS failures show "Hostname not resolved"; reachable non-VAPIX targets show "No VAPIX
response". See ADR 0006.

Device list (ADRs 0017 and 0018): no horizontal scrolling – fixed widths for fixed-content columns, Model/
Hostname/IPv6/Status expand with a minimum; Interface is hidden by default (column header context
menu, `showInterface` setting). The route symbol sits at the right of the Ping cell (fork =
via router, warning triangle = "Different subnet", own tooltip). Hostname, IPv4 and IPv6 are
links (single click on the text, second click of a double-click ignored). Link-local IPv6 opens
through local forwarding. A row double-click/Enter opens the network settings. After login the
camera's own IPv6 list (`getNetworkInfo`) is kept in
`Device.IPv6Reported` – display only, never dialed; for a routed camera without another IPv6
address the IPv6 cell shows its link-local address dimmed (`UnusableLinkLocal`), not as a link,
with a tooltip that link-local is not routed. Clickable statuses look like links; on a selected row links use the normal foreground
with an underline. "M" in the Status cell marks manually added cameras. Connection: green lock =
certificate valid for the host name, grey = otherwise, red open lock = HTTP (ADR 0015).

Help (`help.go`, ADR 0016): an in-app window with a searchable topic sidebar (F1, main menu;
Ctrl+? opens the shortcuts topic). **Keep it in step with the menus, the action bar, the columns
and the shortcuts** – change the help in the same commit.

Right-click a row to copy hostnames, IP addresses or web URLs (link-local URLs retain the
`%25`-encoded zone when known). Manually added cameras can also be removed from this menu
(`ManualSpecFor` maps the device back to the stored entry; the whole entry is removed, e.g. a
range). The "Manual cameras" dialog keeps its remove buttons.

Use toasts only for errors, including failed actions or validation; routine successes are silent.
Keep actionable controls (such as stopping Identify) out of toasts.

Cameras in a foreign subnet are found (mDNS/SSDP are link-local multicast) but unreachable:
`enrich` sets `Device.NoRouteIPv4` only for mDNS/SSDP results whose IPv4 is outside every local
prefix, the status shows "Different subnet" and the Ping cell a warning triangle instead of the
router fork. `ReachHint`
builds the copyable `sudo ip addr add <addr>/24 dev <iface>` command (GUI dialog with a copy
button, CLI note in `list` and after connection errors). Never configure an address
automatically – that needs `CAP_NET_ADMIN`, which neither a normal app nor a Flatpak has. See
ADR 0010.

## Tests

- Automated: VAPIX flow against a fake camera (digest auth, locked info, NTP, snapshot, registry,
  link-local precedence, expiry, parsers, IPv6 selection/netlink, forwarder), manual input/ranges,
  ping fallback, password change, discovery/registry races (`go test -race ./internal/...`), the
  update check including the 24-hour interval.
- Real cameras used during development: AXIS P3225-VE Mk II (9.80.x) and Q2101-TE (AXIS OS 11.11),
  plus an AXIS I8116-E (12.11.x) for anonymous live view/hostname/route/status checks.
- **Not fully tested**: applying network/time settings in the GUI on real cameras, NTP/preview on
  all models, SSDP against many real devices, `make packages`/Flatpak build/install.sh in this
  environment, GUI offline transitions, the link-local IPv6 copy link and the certificate lock with a
  CA-signed camera certificate, My Axis sign-in with a real
  account, Identify (`findmydevice.cgi` and the `ledcontrol` fallback) on real cameras – the
  `getleds.cgi` response format is parsed loosely because it is not documented. Live view/PTZ/
  optics were tested via the fake camera and partly via CLI on a P3225.
- Ideas and open points: [`docs/backlog.md`](docs/backlog.md).
- Credentials are deliberately kept in memory only (`window.creds`); no keyring, no passwords in
  `settings.json`.

## Release

- Write `docs/release-notes/vX.Y.Z.md` first (user's point of view, section `## Upgrade notes`,
  "None." if there are none); template: `docs/release-notes/vX.Y.Z.md.template`. Then run
  `./scripts/release.sh X.Y.Z`: it checks the tree and the notes, commits "Release vX.Y.Z", tags
  and pushes after asking.
- The version is derived from the Git tag (`packaging/scripts/version.sh`) and injected with
  `-ldflags`; there is no version constant to bump.
- One package `ip-tool-for-axis` (GUI + CLI) for x86_64/arm64. Release builds natively on Ubuntu
  24.04 (`ubuntu-24.04`/`ubuntu-24.04-arm`, oldest glibc) so they also run on Fedora ≥ 40/Arch.
  nfpm architecture comes from `$ARCH` (`go env GOARCH`). Fixed release filenames
  (`ip-tool-for-axis.<arch>.rpm` etc.) are consumed by `packaging/install.sh`; change both together.
  openSUSE dependency names differ → build from source.
- `.github/workflows/release.yml` runs `ci.yml`, verifies the tag against `version.sh` and the
  release notes, builds the packages and publishes the GitHub release last (the update check
  trusts `releases/latest`). The release body is `docs/release-notes/vX.Y.Z.md`.
- `make packages` uses `nfpm` for RPM/DEB/Arch in `dist/`; `make flatpak` uses `flatpak-builder`.
  The AppStream screenshot URL and release notes are pinned to the release tag.
- Flathub preparation: lowercase app ID, vendored Go modules, offline build
  (`GOFLAGS=-mod=vendor`, `GOPROXY=off`), license in `/app/share/licenses/<app-id>/`, separate
  Flathub manifest in `packaging/flathub/`, screenshot 16:9. See [`FLATHUB.md`](FLATHUB.md) and
  ADR 0007 for the checklist and remaining submission steps.

## Architecture decisions

Read the ADRs before changing fundamental behavior. Index:
[`docs/adr/README.md`](docs/adr/README.md), template `docs/adr/template.md`.

- [0001 – shared device core](docs/adr/0001-shared-device-core.md)
- [0002 – discovery, monitoring, registry](docs/adr/0002-discovery-and-monitoring.md)
- [0003 – GTK thread model and login gating](docs/adr/0003-gui-thread-and-model.md)
- [0004 – VAPIX compatibility and credentials](docs/adr/0004-vapix-compatibility-and-auth.md)
- [0005 – HTTPS, IPv6 and forwarding](docs/adr/0005-https-and-ipv6.md)
- [0006 – manual devices and input](docs/adr/0006-manual-devices-and-input.md)
- [0007 – packaging, release and Flathub](docs/adr/0007-packaging-release-flathub.md)
- [0008 – language, branding, license](docs/adr/0008-language-branding-license.md)
- [0009 – relicensing to EUPL-1.2](docs/adr/0009-relicense-eupl-1.2.md)
- [0010 – cameras in a foreign subnet](docs/adr/0010-foreign-subnet-hint.md)
- [0011 – IPv6-first VAPIX](docs/adr/0011-ipv6-first-vapix.md)
- [0012 – app update check](docs/adr/0012-app-update-check.md)
- [0013 – design principles and deviations](docs/adr/0013-design-principles.md)
- [0014 – record architecture decisions](docs/adr/0014-record-architecture-decisions.md)
- [0015 – certificate check for display](docs/adr/0015-certificate-check-for-display.md)
- [0016 – in-app help](docs/adr/0016-in-app-help.md)
- [0017 – device list links and layout](docs/adr/0017-device-list-links-and-layout.md)
- [0018 – open and copy camera addresses](docs/adr/0018-open-and-copy-camera-addresses.md)

## Conventions

- Language: code, comments, commit messages, this file, ADRs, script output and workflow files in
  English; UI and README in English (German UI is a backlog item, ADR 0013). One language per
  document type.
<!-- REUSE-IgnoreStart -->
- Every new source file starts with
  `SPDX-FileCopyrightText: 2026 Michael Resch` and `SPDX-License-Identifier: EUPL-1.2`.
  Documentation and files without comment syntax are covered by `REUSE.toml`; CI runs
  `reuse lint`. Quoted tags in documentation go between the ignore markers of this item.
<!-- REUSE-IgnoreEnd -->
- New shipped third-party code (vendored module, font, data set) goes into
  `THIRD_PARTY_NOTICES.md` with version, license and location of the license text.
- UI follows the shared design principles (ADR 0013); new literal colors must be readable in both
  themes.
- `packaging/install.sh` must also uninstall (`--uninstall`) everything it installs, and the
  README Quickstart shows install, update and uninstall (with details in `## Update` and
  `## Uninstall`). Uninstalling keeps user data; the README says where it lives.
- The app loads nothing from third parties in the UI; the server-side fetches (update check,
  axis.com firmware catalog) send only what they need and can be switched off.
- Never commit `.env` or other secrets (API keys, tokens, passwords, private keys, certificates),
  files from `backups/`, or real personal data. Personal data only when explicitly asked to; use
  made-up example data instead (`ACCC8E000001` etc.).
- Do not change behavior described in an accepted ADR without writing a new ADR.
