#!/bin/sh
# SPDX-FileCopyrightText: 2026 Michael Resch
# SPDX-License-Identifier: EUPL-1.2
#
# Create a release:  ./scripts/release.sh X.Y.Z
#
# Checks that the tree is clean and on main, that docs/release-notes/vX.Y.Z.md exists with
# an "## Upgrade notes" section, commits "Release vX.Y.Z", creates the tag and pushes after
# confirmation. The tag starts .github/workflows/release.yml.
#
# Deviation from the template: the app version is derived from the Git tag
# (packaging/scripts/version.sh, injected with -ldflags), so there is no version constant in
# the source to set. ADR 0014 records this.
set -eu

die() { printf 'error: %s\n' "$*" >&2; exit 1; }

# ---------------------------------------------------------------- app-specific
# Nothing to set: the Makefile builds with `VERSION=$(sh packaging/scripts/version.sh)`,
# which turns the tag (v1.2.3) into 1.2.3 at build time.
set_version() { :; }
ANNOTATED_TAG=yes
# ---------------------------------------------------------------- end

[ $# -eq 1 ] || die "usage: $0 X.Y.Z"
version="${1#v}"
printf '%s' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$' || die "not a version: $1"
tag="v$version"
notes="docs/release-notes/$tag.md"

cd "$(git rev-parse --show-toplevel)"
[ "$(git rev-parse --abbrev-ref HEAD)" = main ] || die "not on main"
[ -z "$(git status --porcelain --untracked-files=no -- . ":!$notes")" ] || die "working tree has uncommitted changes"
git fetch --quiet --tags origin
git rev-parse -q --verify "refs/tags/$tag" >/dev/null && die "tag $tag exists already"
[ "$(git rev-list --count HEAD..origin/main)" -eq 0 ] || die "main is behind origin/main – pull first"

[ -f "$notes" ] || die "$notes is missing (template: docs/release-notes/vX.Y.Z.md.template)"
grep -Eq '^## (Upgrade notes|Beim Update beachten)' "$notes" || die "$notes has no '## Upgrade notes' section"
grep -q '{{' "$notes" && die "$notes still contains placeholders"

last=$(git tag --list 'v[0-9]*.[0-9]*.[0-9]*' --sort=-v:refname | head -n 1)
printf 'Release %s (previous: %s)\n\n' "$tag" "${last:-none}"
sed -n '/^## \(Upgrade notes\|Beim Update beachten\)/,$p' "$notes" | sed '/^<!--/,/-->/d'
printf '\nCommit, tag and push %s? [y/N] ' "$tag"
if (: </dev/tty) 2>/dev/null; then
  read -r answer </dev/tty
else
  read -r answer   # no controlling terminal (CI, agent): read stdin
fi
case "$answer" in [yY]*) ;; *) echo "aborted"; exit 1 ;; esac

set_version "$version"
git add "$notes"
git commit -m "Release $tag"
if [ "$ANNOTATED_TAG" = yes ]; then git tag -a "$tag" -m "Release $tag"; else git tag "$tag"; fi
out=$(sh packaging/scripts/version.sh)
[ "$out" = "$version" ] || die "tag $tag but version.sh reports $out"
git push origin main "$tag"
printf '\nPushed %s. The release workflow builds and publishes it:\n' "$tag"
printf '  https://github.com/reschcloud/ip-tool-for-axis-linux/actions\n'
