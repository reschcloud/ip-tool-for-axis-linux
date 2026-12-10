# 0009 – Relicense the project under EUPL-1.2

- Status: accepted
- Date: 2026-11-30

## Context

- Supersedes the licence decision in [ADR 0008](0008-language-branding-license.md).
- The project was under GPL-3.0 until v0.2.0 and under AGPL-3.0-or-later from v0.3.0 to v0.5.1.
- Michael Resch is the only copyright holder. The only other commits come from Dependabot
  (dependency bumps, no copyrightable content), so a relicensing does not need third-party
  consent.
- The project is maintained in the EU and is used by European integrators and public
  institutions, where the EUPL is a common, officially translated copyleft licence.
- The EUPL 1.2 is explicitly compatible with GPLv2, GPLv3, LGPLv2.1, LGPLv3, AGPLv3, MPLv2,
  EPLv1.0, OSLv2.1 and CeCILLv2.1 (appendix of the licence). Its copyleft is comparable in reach
  to the AGPL: it is triggered by distribution or communication, including providing access to
  the essential functionality online.
- The vendored Go dependencies are MIT (weak), BSD-2-Clause (godbus), BSD-3-Clause (x/sync,
  x/sys, go4.org) and MPL-2.0 (gotk4, gotk4-adwaita). MPL-2.0 is listed as a compatible licence
  in the EUPL appendix, so the combination can be distributed. Their LICENSE files stay in
  `vendor/`; binary packages ship the notices and licence texts in `THIRD_PARTY_NOTICES.md`
  (MPL-2.0 requires a source-availability notice).

## Decision

- License the source from v0.6.0 under the **European Union Public Licence 1.2**, SPDX
  `EUPL-1.2`. The EUPL 1.2 permits distribution under later EUPL versions, so no `-or-later`
  suffix is used (SPDX has no such identifier for the EUPL).
<!-- REUSE-IgnoreStart -->
- Keep the `SPDX-License-Identifier: EUPL-1.2` header in every Go file.
<!-- REUSE-IgnoreEnd -->
- Use `EUPL-1.2` in AppStream (`project_license`) and in the nfpm package metadata. GTK's
  `Gtk.License` has no EUPL value, so the About dialog shows the official EUPL notice as custom
  licence text.
- Releases up to v0.5.1 keep their original licence; the git history documents this.
- Do not copy code from GPL/AGPL-only sources into the project: EUPL compatibility points from
  the EUPL to the other licences, not the other way round.
- Keep `THIRD_PARTY_NOTICES.md` in sync with `vendor/` whenever dependencies change (regenerate
  it from the vendored LICENSE files and `vendor/modules.txt`).

## Consequences

- Downstream can combine the code with works under the licences listed above.
- The licence text exists in all EU languages; the English text in `LICENSE` is authoritative.
- Flathub accepts `EUPL-1.2` as a valid SPDX licence for `project_license`.
- README, `data/*.metainfo.xml`, `packaging/nfpm-app.yaml`, the About dialog and the SPDX
  headers must be changed together; a future licence change needs a new ADR.
- Contributors licence their changes under the EUPL; there is no CLA.
