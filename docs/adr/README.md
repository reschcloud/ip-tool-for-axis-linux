# Architecture decision records

Decisions behind IP Tool for AXIS (Linux) with their reasons. Format and rules:
[template.md](template.md) and [AGENTS.md](../../AGENTS.md) ("Architecture decisions"). Follows the
reschcloud project standard 1.0, section 5. Accepted ADRs are not rewritten; a changed decision
gets a new ADR that supersedes the old one.

| ADR | Decision | Status |
|---|---|---|
| [0001](0001-shared-device-core.md) | One shared, GUI-independent device core for GUI and CLI | accepted |
| [0002](0002-discovery-and-monitoring.md) | Dual-track discovery, continuous monitoring and the registry model | accepted |
| [0003](0003-gui-thread-and-model.md) | GTK thread model, live cell updates and login gating | accepted |
| [0004](0004-vapix-compatibility-and-auth.md) | VAPIX compatibility fallbacks, factory state and credential handling | accepted |
| [0005](0005-https-and-ipv6.md) | HTTPS policy, IPv6/link-local handling and browser forwarding | accepted |
| [0006](0006-manual-devices-and-input.md) | Manual devices, hostnames/URLs/ranges and their monitoring semantics | accepted |
| [0007](0007-packaging-release-flathub.md) | Packaging, fixed artifacts, Flatpak/Flathub and release metadata | accepted |
| [0008](0008-language-branding-license.md) | English artifacts and unofficial-Axis branding (licence part superseded by 0009) | accepted |
| [0009](0009-relicense-eupl-1.2.md) | Relicense to EUPL-1.2 from v0.6.0 | accepted |
| [0010](0010-foreign-subnet-hint.md) | Cameras in a foreign subnet: status and copyable `ip addr add` hint, no automatic configuration | accepted |
| [0011](0011-ipv6-first-vapix.md) | VAPIX over IPv6 first, IPv4 as automatic fallback | accepted |
| [0012](0012-app-update-check.md) | Detect new releases once a day and inform the user, never install automatically | accepted |
| [0013](0013-design-principles.md) | Follow the shared design principles, with documented offline deviations | accepted |
| [0014](0014-record-architecture-decisions.md) | Record architecture decisions as ADRs | accepted |
| [0015](0015-certificate-check-for-display.md) | Check the HTTPS certificate against the host name, for display only | accepted |
| [0016](0016-in-app-help.md) | Help as an in-app window, not Mallard/Yelp | accepted |
| [0017](0017-device-list-links-and-layout.md) | Device list: links to the web interface, route symbol in the Ping cell, fitted columns (Route column of 0005/0010 superseded) | accepted |
| [0018](0018-open-and-copy-camera-addresses.md) | Open camera addresses on click; copy addresses and URLs from the row context menu (link-local click behavior of 0017 superseded) | accepted |
