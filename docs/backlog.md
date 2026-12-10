# Backlog

Open points and ideas. Done items are removed (the release notes record them); decisions
go into an ADR.

## Next

- [ ] Test applying network and time settings in the GUI on real cameras.
- [ ] Live view, PTZ and optics on more models (so far tested via the fake camera and partly
      via CLI on a P3225-VE Mk II).
- [ ] SSDP discovery against many real devices; more AXIS OS 12 and 9.x devices in general.
- [ ] GUI offline transitions and IPv6 double-click.
- [ ] My Axis sign-in with a real account.
- [ ] `make packages`, Flatpak build and `install.sh` outside this development environment.

## Later

- [ ] gettext translations: the UI is English only (see ADR 0013).
- [ ] Blueprint (.blp) for the GTK UI.
- [ ] Batch configuration in the GUI on real cameras.
- [ ] Flathub submission (see [FLATHUB.md](../FLATHUB.md)).

## Ideas, not decided

- Re-implement ARP/ping IP assignment (removed 2026-11-17) for cameras without a usable address.
- A settings page instead of menu entries once the app has more options.
