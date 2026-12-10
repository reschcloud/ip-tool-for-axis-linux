# 0014 – Record architecture decisions as ADRs

- Status: accepted
- Date: 2026-12-10

## Context

The reasons behind the VAPIX fallbacks, the thread model, the HTTPS policy and the packaging
were only in commit messages and `AGENTS.md`. Later changes, by people or coding agents, then
undo them without knowing why.

## Decision

- Decisions with real alternatives or a non-obvious reason are recorded as ADRs in
  `docs/adr/NNNN-kebab-title.md`, using [`template.md`](template.md), and listed in
  [`README.md`](README.md).
- Status values: proposed, accepted, superseded by NNNN, deprecated.
- Accepted ADRs are not rewritten. A changed decision gets a new ADR; the old one gets
  `Status: superseded by NNNN` (or a note naming the superseded part).
- `AGENTS.md` and the README describe the current state and link to the ADRs.

This ADR applies retroactively to 0001–0013, which already follow it.

## Consequences

Every larger change starts with reading the ADRs of the area. Small, obvious decisions do not
need an ADR.
