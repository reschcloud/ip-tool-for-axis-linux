#!/bin/sh
# SPDX-FileCopyrightText: 2026 Michael Resch
# SPDX-License-Identifier: EUPL-1.2
# IP Tool for AXIS (Linux) – installation with one command
#
#   curl -fsSL https://github.com/reschcloud/ip-tool-for-axis-linux/releases/latest/download/install.sh | sh
#
# Options (append after "sh -s --"):
#   --uninstall     remove everything again
#   --flatpak       Flatpak instead of system package (also default when already installed)
#   --package       system package (rpm/deb/pacman) instead of Flatpak
set -eu

REPO="${IP_TOOL_FOR_AXIS_REPO:-reschcloud/ip-tool-for-axis-linux}"
BASE="https://github.com/$REPO/releases/latest/download"
APP_ID=io.github.reschcloud.iptoolforaxis
PKG=ip-tool-for-axis

mode=install app=pkg forced=
for a in "$@"; do
  case "$a" in
    --uninstall) mode=uninstall ;;
    --flatpak) app=flatpak; forced=flatpak ;;
    --package) app=pkg; forced=pkg ;;
    -h|--help) sed -n '2,11p' "$0" 2>/dev/null || true; exit 0 ;;
    *) echo "Unknown option: $a" >&2; exit 2 ;;
  esac
done

say() { printf '\033[1m%s\033[0m\n' "$*"; }
die() { printf 'Error: %s\n' "$*" >&2; exit 1; }

if [ -e /run/ostree-booted ]; then fam=ostree
elif command -v dnf >/dev/null; then fam=dnf
elif command -v apt-get >/dev/null; then fam=apt
elif command -v pacman >/dev/null; then fam=pacman
else fam=unknown; fi

flatpak_scopes() {
  command -v flatpak >/dev/null 2>&1 || return 0
  if flatpak info --user "$APP_ID" >/dev/null 2>&1; then printf '%s\n' user; fi
  if flatpak info --system "$APP_ID" >/dev/null 2>&1; then printf '%s\n' system; fi
}

pkg_installed() {
  case $fam in
    dnf)    command -v rpm >/dev/null 2>&1 && rpm -q "$PKG" >/dev/null 2>&1 ;;
    apt)    command -v dpkg-query >/dev/null 2>&1 &&
            dpkg-query -W -f='${Status}' "$PKG" 2>/dev/null | grep -q 'install ok installed' ;;
    pacman) command -v pacman >/dev/null 2>&1 && pacman -Q "$PKG" >/dev/null 2>&1 ;;
    *)      return 1 ;;
  esac
}

flatpak_scopes=$(flatpak_scopes | tr '\n' ' ')
has_flatpak=0
if [ -n "$flatpak_scopes" ]; then has_flatpak=1; fi
has_pkg=0
if pkg_installed; then has_pkg=1; fi

if [ -n "$forced" ]; then
  :
else
  case $fam in ostree|unknown) app=flatpak ;; esac
  # An existing Flatpak installation is updated in place, also on Fedora/Ubuntu/Arch.
  if [ "$mode" = install ] && [ "$app" = pkg ] && [ "$has_flatpak" = 1 ]; then
    app=flatpak
  fi
fi

need_sudo=0
if [ "$app" = pkg ]; then need_sudo=1; fi
if [ "$mode" = uninstall ]; then
  if [ "$has_pkg" = 1 ]; then need_sudo=1; fi
  case " $flatpak_scopes " in *" system "*) need_sudo=1 ;; esac
fi
if [ "$app" = flatpak ] && [ "$mode" = install ]; then
  case " $flatpak_scopes " in *" system "*) need_sudo=1 ;; esac
fi
SUDO=""
if [ "$need_sudo" = 1 ]; then
  if [ "$(id -u)" -eq 0 ]; then SUDO=""
  elif command -v sudo >/dev/null; then SUDO=sudo
  elif command -v run0 >/dev/null; then SUDO=run0
  else die "sudo is required"; fi
fi

# ---------------------------------------------------------------- Uninstall
if [ "$mode" = uninstall ]; then
  say "Removing IP Tool for AXIS (Linux) …"
  if [ "$has_pkg" = 1 ]; then
    case $fam in
      dnf)    $SUDO dnf remove -y "$PKG" || true ;;
      apt)    $SUDO apt-get remove -y "$PKG" || true ;;
      pacman) $SUDO pacman -R --noconfirm "$PKG" || true ;;
    esac
  fi
  if [ "$has_flatpak" = 1 ]; then
    for scope in $flatpak_scopes; do
      case $scope in
        user)   flatpak uninstall --user -y --noninteractive "$APP_ID" || true ;;
        system) $SUDO flatpak uninstall --system -y --noninteractive "$APP_ID" || true ;;
      esac
    done
  fi
  say "Done."
  exit 0
fi

# ---------------------------------------------------------------- Installation
case "$(uname -m)" in
  x86_64)        arch=x86_64  debarch=amd64 ;;
  aarch64|arm64) arch=aarch64 debarch=arm64 ;;
  *) die "prebuilt packages are only available for x86_64 and aarch64 – please build from source (make && sudo make install)" ;;
esac

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
get() { say "Downloading $1 …"; curl -fL --proto '=https' -o "$tmp/$1" "$BASE/$1"; }

if [ "$app" = flatpak ]; then
  command -v flatpak >/dev/null || die "flatpak is not installed"
  get "$APP_ID.$arch.flatpak"
  # Update the installations that already exist; a fresh install is user-local.
  if [ -n "$flatpak_scopes" ]; then
    for scope in $flatpak_scopes; do
      case $scope in
        user)
          flatpak install --user -y --noninteractive --reinstall "$tmp/$APP_ID.$arch.flatpak"
          ;;
        system)
          $SUDO flatpak install --system -y --noninteractive --reinstall "$tmp/$APP_ID.$arch.flatpak"
          ;;
      esac
    done
  else
    flatpak remote-add --if-not-exists --user flathub https://dl.flathub.org/repo/flathub.flatpakrepo
    flatpak install --user -y --noninteractive --reinstall "$tmp/$APP_ID.$arch.flatpak"
  fi
else
  case $fam in
    dnf)    ext=$arch.rpm ;;
    apt)    ext=$debarch.deb ;;
    pacman) ext=$arch.pkg.tar.zst ;;
  esac
  get "$PKG.$ext"
  say "Installing package (administrator password required) …"
  case $fam in
    dnf)    $SUDO dnf install -y "$tmp/$PKG.$ext" ;;
    apt)    $SUDO apt-get install -y "$tmp/$PKG.$ext" ;;
    pacman) $SUDO pacman -U --noconfirm "$tmp/$PKG.$ext" ;;
  esac
fi

say "Done! IP Tool for AXIS (Linux) is now in the app menu."
