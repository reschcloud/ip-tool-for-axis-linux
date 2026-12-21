# IP Tool for AXIS (Linux)

GNOME app and command line tool for finding Axis network cameras and doing their basic
configuration – modeled on the **AXIS IP Utility**.
Not an official product of Axis Communications AB.

![Main window: discovered cameras with model, serial number, hostname, IPv4/IPv6 address, interface, firmware, ping and login status](data/screenshots/main-window.png)

## Quickstart

You need Linux with GTK 4 and libadwaita ≥ 1.5 (Fedora, Ubuntu 24.04 or newer, Arch; x86_64
or arm64). The script installs the package for your distribution – on Silverblue, Bazzite & co.
or when the app is already installed as a Flatpak, it updates the Flatpak bundle.

```sh
curl -fsSL https://github.com/reschcloud/ip-tool-for-axis-linux/releases/latest/download/install.sh | sh
```

Open **IP Tool for AXIS (Linux)** from the app grid, or run `ip-tool-for-axis` in a terminal.

**Update:** run the same command again; your settings stay (details: [Update](#update)).

**Uninstall:** the same script with `--uninstall`; your settings stay unless you delete them
(details: [Uninstall](#uninstall)):

```sh
curl -fsSL https://github.com/reschcloud/ip-tool-for-axis-linux/releases/latest/download/install.sh | sh -s -- --uninstall
```

Flathub availability is planned; the packaging/release checklist is in [FLATHUB.md](FLATHUB.md).

### Other installation methods

**Package:** download it from the release page and install it, e.g.
`sudo dnf install ./ip-tool-for-axis*.rpm` or `sudo apt install ./ip-tool-for-axis*.deb`.
The package manager pulls in the dependencies (GTK 4, libadwaita ≥ 1.5).

**From source:**

```sh
# Fedora: sudo dnf install golang gtk4-devel libadwaita-devel gobject-introspection-devel
# Ubuntu: sudo apt install golang libgtk-4-dev libadwaita-1-dev libgirepository1.0-dev
make            # the first build takes ~10–15 min because of the GTK bindings
sudo make install
```

To remove the app again, see [Uninstall](#uninstall).

## Update

Run the install command again – it downloads the latest release and replaces the installed
version, keeping the settings and the list of manually added cameras:

```sh
curl -fsSL https://github.com/reschcloud/ip-tool-for-axis-linux/releases/latest/download/install.sh | sh
```

The app checks GitHub once a day and shows **Update available** in the header bar; it never
updates itself. The installed version is in Menu → "About IP Tool for AXIS (Linux)" or
`ip-tool-for-axis-cli version`, and you can browse the
[release history](https://github.com/reschcloud/ip-tool-for-axis-linux/releases).

**Installed manually:** download the new package from the release page and install it the same
way as the first time (`sudo dnf install ./ip-tool-for-axis*.rpm`, `sudo apt install ./ip-tool-for-axis*.deb`
or `sudo pacman -U ./ip-tool-for-axis*.pkg.tar.zst`) – the package manager replaces the old version
when the package name matches.

**Flatpak:** `flatpak update` does not update the app – it is installed from a bundle file, not
from a Flatpak repository, so Flatpak knows no source for new versions. The install command
above updates it; by hand, download the bundle for your architecture from the release page and
install it again:

```sh
flatpak install --user --reinstall ./io.github.reschcloud.iptoolforaxis.x86_64.flatpak   # or .aarch64
```

Settings stay in `~/.var/app/io.github.reschcloud.iptoolforaxis`. Once the app is on Flathub,
`flatpak update` will work.

**From source:**

```sh
git pull
make
sudo make install
```

### Moving from the old package

The new package (`ip-tool-for-axis`) and Flatpak ID (`io.github.reschcloud.iptoolforaxis`) do not
replace the old `axis-ip-tool` package or `io.github.reschcloud.AxisIpTool` Flatpak automatically.
Remove the old installation separately if you no longer need it. Scripts that used `axisctl`
should call `ip-tool-for-axis-cli` instead.

To keep your preferences, close both apps and copy `settings.json` from the old `axis-ip-tool/`
config directory to the new `ip-tool-for-axis/` directory (`~/.config` by default; Flatpak uses
`~/.var/app/<app-id>/config` for each app ID). Sign in to My Axis again if you use firmware downloads.

## Uninstall

The install script removes the package or the Flatpak, whichever is installed:

```sh
curl -fsSL https://github.com/reschcloud/ip-tool-for-axis-linux/releases/latest/download/install.sh | sh -s -- --uninstall
```

**Manually:** remove it with your package manager or Flatpak:

```sh
sudo dnf remove ip-tool-for-axis        # Fedora
sudo apt remove ip-tool-for-axis        # Debian/Ubuntu
sudo pacman -R ip-tool-for-axis         # Arch
flatpak uninstall io.github.reschcloud.iptoolforaxis
```

**Installed from source:** run `sudo make uninstall` in the source directory (with the same
`PREFIX` as for the installation).

**Your data stays** – settings, the list of manually added cameras, the My Axis session and
downloaded firmware are kept, so a later reinstall picks them up. To delete them as well:

```sh
rm -rf ~/.config/ip-tool-for-axis ~/.cache/ip-tool-for-axis ~/.local/share/ip-tool-for-axis
rm -rf ~/.var/app/io.github.reschcloud.iptoolforaxis    # Flatpak
```

The app never changes your system's network configuration, so there is nothing else to undo.
Settings on the cameras themselves stay as you configured them.

## Features

| Feature | Implementation |
|---|---|
| Discover devices | Bonjour/mDNS via Avahi (D-Bus) + SSDP/UPnP |
| Add camera manually | address, hostname, http(s) URL, CIDR or range; monitored like a discovered device, removed again with a right-click |
| Device behind a router | fork symbol at the right of the Ping cell when the address is outside the directly attached networks |
| Continuous monitoring | ping every 2 s (IPv4 first, IPv6 fallback), query every 10 s; offline after 10 s without a reply (25 s if it never answers pings) |
| Model, serial number, firmware | `basicdeviceinfo.cgi` (without login, with login for locked devices) |
| IPv6 address and interface | Avahi + kernel neighbor table; link-local preferred, EUI-64 from the MAC |
| VAPIX over IPv6 | IPv6 first, IPv4 as fallback (whichever answers); HTTPS detection uses the same path |
| Camera in a foreign subnet | detected from mDNS/SSDP, marked as "Different subnet", copyable `ip addr add` hint |
| Open or copy a camera address | click the hostname, IPv4 or IPv6 link to open the web interface (link-local IPv6 uses a local forwarding port); right-click the row to copy an address or URL |
| Certificate at a glance | lock in the "Connection" column: green = valid for the host name, grey = not verifiable (e.g. self-signed), red = HTTP |
| Help | in-app help with search (F1, menu → "Help") |
| Detect factory state / initial password | `systemready.cgi`, `pwdgrp.cgi` |
| Change an existing password | `pwdgrp.cgi` after login; all actions show a lock and open the login first |
| Commissioning: power line frequency, mounting position, IPv6 | `param.cgi` (50/60 Hz; ceiling/wall/desk; IPv6 on by default) |
| IPv4 (DHCP/static), IPv6 on/off, hostname, DNS | `network_settings.cgi`, fallback `param.cgi` |
| Time zone + time | `time.cgi`, fallback `date.cgi` |
| NTP servers | `ntp.cgi`, fallback `param.cgi` |
| Live view | `mjpg/video.cgi` (MJPEG stream, fallback `jpg/image.cgi` 1 image/s); shows whether the stream runs over IPv4 or IPv6 |
| PTZ: pan/tilt, zoom, focus, presets, click to center | `com/ptz.cgi` |
| Motorized lens: zoom, focus, autofocus, lens calibration | `opticscontrol.cgi` (Optics Control API) |
| Several devices at once | password, sequential IPs, hostname pattern, time/NTP; CSV plan; log |
| Open website, restart | default browser, `restart.cgi` |
| Identify: flash the status LED (some models also play a sound) | `findmydevice.cgi`, fallback `ledcontrol/set.cgi` |
| Export the device list | CSV (semicolon-separated, for spreadsheets) or JSON; menu → "Export device list", CLI `list -json`/`-csv` |
| Factory defaults (optionally including IP) | `factorydefault.cgi` / `hardfactorydefault.cgi` |
| Firmware: compare with axis.com, download, update (several devices) | AXIS OS listings on axis.com (SHA-256), My Axis sign-in, `firmwaremanagement.cgi` |

### Command line

```sh
ip-tool-for-axis-cli list                     # discover devices
ip-tool-for-axis-cli list -ip 192.168.0.90 -ip fe80::1234%eth0   # include manual targets
ip-tool-for-axis-cli list -ip 'https://cam.example.com:8443, camera.local, 10.0.0.20-30'
ip-tool-for-axis-cli list -json > devices.json   # or -csv for spreadsheets
ip-tool-for-axis-cli identify 192.168.0.90    # flash the status LED for 30 s (-d 2m, -stop)
ip-tool-for-axis-cli init 192.168.0.90        # create the first admin (50 Hz, ceiling mount)
ip-tool-for-axis-cli init 192.168.0.90 -freq 60 -mount wall
ip-tool-for-axis-cli net 192.168.0.90 -ip 10.0.0.20/24 -gw 10.0.0.1 -hostname camera-yard
ip-tool-for-axis-cli time 192.168.0.90 -tz Europe/Vienna -ntp pool.ntp.org
ip-tool-for-axis-cli reset 192.168.0.90       # factory defaults (IP is kept; -all: IP too)

# Several cameras: sequential IPs from .20, hostnames camera-01, camera-02 …
ip-tool-for-axis-cli batch -init -ip 10.0.0.20/24 -gw 10.0.0.1 -hostname 'camera-##' \
    -ntp pool.ntp.org ACCC8E000001 ACCC8E000002 ACCC8E000003
ip-tool-for-axis-cli batch -ip 10.0.0.1/24 -csv plan.csv -dry-run   # preview CSV plan
ip-tool-for-axis-cli firmware 192.168.0.90                        # compare with axis.com
ip-tool-for-axis-cli firmware 192.168.0.90 -version track         # update within the track
ip-tool-for-axis-cli firmware 192.168.0.90 -file P3225-VE_Mk_II_9_80_132.bin
ip-tool-for-axis-cli firmware 192.168.0.90 192.168.0.91 -version lts   # one after another
```

### Batch configuration

Select several devices in the list (Ctrl/Shift + click, Ctrl+A) → **Configure multiple**.
A wizard asks for the shared settings, shows a preview with the planned addresses and hostnames
(editable individually, conflicts are highlighted) and configures the devices one after another.
At the end a log can be saved as CSV.

Hostnames: fixed text plus `#` for a sequential number (`camera-##` → camera-01, camera-02 …,
start value configurable) and/or `@` for the last octet of the IP address
(`cam-@` → cam-20 for 10.0.0.20).

Instead of an address range, a **CSV file** can define the assignment (separator `;`, `,` or tab,
header row optional):

```csv
Serial;IP;Hostname
ACCC8E000001;10.0.0.20;camera-entrance
ACCC8E000002;10.0.0.21;camera-yard
```

## Configuration

The app keeps its settings in `~/.config/ip-tool-for-axis/settings.json` (Flatpak:
`~/.var/app/io.github.reschcloud.iptoolforaxis/config`).

**Where credentials are kept:**

- **Camera logins (app):** in memory only, per camera, from a successful login until you quit
  the app or choose Menu → "Forget stored credentials". They are never written to disk or to
  a keyring, so you log in again after every start.
- **Camera logins (`ip-tool-for-axis-cli`):** taken from `$AXIS_PASSWORD` or asked for on each
  run; nothing is stored.
- **My Axis (firmware downloads):** only the session cookie, never the password, in
  `~/.config/ip-tool-for-axis/myaxis-session.json` (mode 0600) or the file named by
  `$AXIS_MYAXIS_SESSION`, until it expires (about four weeks) or you sign out.

| Setting | Default | Meaning |
|---|---|---|
| Use HTTPS only | off | Forbid the fallback to HTTP (Menu → "Use HTTPS only", `ip-tool-for-axis-cli --https-only`) |
| Check axis.com for firmware updates | on | Compare the firmware column with axis.com in the background |
| Check GitHub for app updates | on | At most once a day; "Check for updates now" runs it immediately |
| Commissioning | 50 Hz, ceiling, IPv6 on | Remembered for the next `init` |
| Manual cameras | – | The addresses, hostnames, URLs, CIDR prefixes and ranges added with **+** |

Communication with the cameras uses **HTTPS** if the device offers it, otherwise HTTP
(column "Connection").

**Security note:** cameras ship with self-signed certificates, so the app accepts any
certificate – this also applies to cameras with certificates from a public or company CA. The
connection is encrypted, but not protected against an active attacker on the network. The lock
in the "Connection" column only shows the certificate: green = trusted by this computer and
valid for the camera's host name, grey = otherwise, red = unencrypted HTTP. A green lock does
not mean that the app's own connections are verified.

**Firmware update:** the firmware column shows when axis.com has a newer version on the device's
track (LTS tracks stay on their track; menu → "Check axis.com for firmware updates" turns this
off). Downloading needs a free Axis account: "Firmware" → "Sign in" opens the Axis sign-in page
in an embedded browser (WebKitGTK 6.0, optional package); the app keeps only the session cookie
(`~/.config/ip-tool-for-axis/myaxis-session.json`, mode 0600, valid for about four weeks), never
the password. `ip-tool-for-axis-cli` uses the same session or `$AXIS_MYAXIS_SESSION`. Downloads
are checked against the SHA-256 from axis.com and cached in `~/.cache/ip-tool-for-axis/firmware`;
the device verifies the signature itself.

## Operation

- Devices are found in the same network segment (multicast is not routed). Cameras in other
  subnets or with a known address can be added manually (button **+** / menu → "Manual
  cameras") as an address, hostname, complete `http(s)://` URL, CIDR prefix, range
  (`192.168.0.10-20`) or wildcard (`192.168.0.*`); several entries may be separated by
  comma, semicolon and/or spaces. They are pinged and queried exactly like discovered
  devices; hostnames are resolved, their IPv4/IPv6 addresses and interface are shown, and
  the ping tries IPv4 first, then IPv6 (hover over the Ping column to see the address
  used). A fork symbol at the right of the Ping cell marks devices outside the directly
  attached networks – their traffic goes through a router.
- When a camera has a user but the app is not logged in, the action buttons show a small
  padlock and open the login dialog first. After login, "Change password" changes an
  existing password via `pwdgrp.cgi`.
- **Backup and restore** only concerns the local settings: copy
  `~/.config/ip-tool-for-axis/settings.json` (and the My Axis session file if you want to stay
  signed in) to the new machine.
- **Rollback:** install the previous package from the release page the same way as the update
  (`sudo dnf install ./ip-tool-for-axis*.rpm`, `sudo apt install ./ip-tool-for-axis*.deb`,
  `flatpak install --reinstall <older bundle>`), or check out the older tag and run
  `make && sudo make install` for a source build. Settings survive because they are optional
  JSON fields.
- **Troubleshooting:** SSDP replies arrive on a random UDP port. A strict firewall may block
  them; the mDNS discovery via Avahi is not affected. Ping uses unprivileged ICMP sockets
  (`net.ipv4.ping_group_range`). Where the kernel refuses them (e.g. Ubuntu/Linux Mint), the
  system `ping` is run instead; if that is missing too (Flatpak), reachability is checked via HTTP
  only. For the faster socket ping there, run
  `sudo sysctl -w net.ipv4.ping_group_range="0 2147483647"` (put it into `/etc/sysctl.d/` to keep
  it). A manually added hostname that cannot be resolved shows
  **Hostname not resolved**; a reachable service that doesn't speak VAPIX (e.g. a web server on
  the same address) shows **No VAPIX response**.

## Development

Instructions for development and for coding agents are in [AGENTS.md](AGENTS.md), decisions
with their reasons in [docs/adr/](docs/adr/README.md), the Flathub checklist in
[FLATHUB.md](FLATHUB.md).

```sh
git clone https://github.com/reschcloud/ip-tool-for-axis-linux.git
cd ip-tool-for-axis-linux
make                 # build everything into build/
make test            # vet + tests (no GUI, fast)
make gui             # GNOME app only
make cli             # CLI only (pure Go)
sudo make install    # install to /usr
make packages        # rpm/deb/arch into dist/ (needs nfpm)
make flatpak         # Flatpak bundle into dist/
```

```
cmd/ip-tool-for-axis      GNOME app (Go, gotk4 + libadwaita)
cmd/ip-tool-for-axis-cli  CLI (pure Go)
internal/axis             discovery, VAPIX client, data model
internal/appupdate        update check for the app itself
data/                     desktop file, metainfo, icons, screenshots
packaging/                nfpm configuration, Flatpak manifests, install.sh, package scripts
docs/adr/                 architecture decision records
vendor/                   vendored Go modules (offline/Flathub builds)
FLATHUB.md                Flathub release checklist
```

Screenshot for this README: `IP_TOOL_FOR_AXIS_SCREENSHOT=data/screenshots/main-window.png ip-tool-for-axis`
renders the window after a few seconds and quits.

## License

IP Tool for AXIS (Linux) is licensed under the [European Union Public Licence 1.2](LICENSE)
(EUPL-1.2). Third-party components and their licenses are listed in
[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

Copyright © 2026 Michael Resch. This program is distributed without any warranty. Releases up to
0.5.1 were published under AGPL-3.0-or-later; from 0.6.0 the source is licensed under EUPL-1.2
(see [ADR 0009](docs/adr/0009-relicense-eupl-1.2.md)).
