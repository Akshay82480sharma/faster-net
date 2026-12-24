#!/bin/sh
# Installs faster-net on macOS or Linux from its newest GitHub release:
#
#   curl -fsSL https://raw.githubusercontent.com/Akshay82480sharma/faster-net/main/install.sh | sh
#
# Then it starts the tray. FASTER_NET_NO_START=1 leaves the tray off.
#
# Uninstall, however it was installed:
#
#   curl -fsSL https://raw.githubusercontent.com/Akshay82480sharma/faster-net/main/install.sh | sh -s -- uninstall
set -eu

REPO=https://github.com/Akshay82480sharma/faster-net

say() { printf '\033[1;32m==>\033[0m %s\n' "$*"; }
die() { printf 'faster-net install: %s\n' "$*" >&2; exit 1; }
have() { command -v "$1" >/dev/null 2>&1; }
fetch() { # fetch URL: the body on stdout
    if have curl; then curl -fsSL "$1"; elif have wget; then wget -qO- "$1"; else die "needs curl or wget"; fi
}

if [ "$(id -u)" = 0 ]; then SUDO=
elif have sudo; then SUDO=sudo
elif have doas; then SUDO=doas
else die "run it as root, or install sudo"; fi

{ have tar && have gzip; } || [ "${1:-}" = uninstall ] || die "install tar and gzip first"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# ---- the release tarball, for any CPU faster-net is built for
tarball() {
    if [ "$(uname -s)" = Darwin ]; then
        name=macos-universal
    else
        case $(uname -m) in
            i?86) name=linux-i686 ;;
            armv8l) name=linux-armv7l ;;
            *) name=linux-$(uname -m) ;;
        esac
    fi
    say "Downloading faster-net ($name)"
    fetch "$REPO/releases/latest/download/faster-net-$name.tar.gz" | tar -xz -C "$tmp" faster-net ||
        die "no download for $name; see $REPO/releases"
    if [ "$(uname -s)" = Darwin ]; then
        $SUDO "$tmp/faster-net" install   # copies it to /usr/local/bin, lets the tray start without a password
    else
        $SUDO install -D -m 755 "$tmp/faster-net" /usr/local/bin/faster-net
        if have setcap; then
            $SUDO setcap cap_net_admin,cap_net_raw+ep /usr/local/bin/faster-net
        else
            say "setcap not found: install libcap, then run: sudo setcap cap_net_admin,cap_net_raw+ep /usr/local/bin/faster-net"
        fi
    fi
}

# ---- uninstall: stop it, then remove it, whether it came from this script or from a downloaded package
uninstall() {
    say "Stopping faster-net"
    if have faster-net; then
        faster-net quit >/dev/null 2>&1 || true           # the tray
        $SUDO faster-net off >/dev/null 2>&1 || true      # system-wide mode started from a terminal
        faster-net autostart off >/dev/null 2>&1 || true  # start at sign-in
        sleep 2
    fi
    if [ "$(uname -s)" = Darwin ]; then
        for exe in /opt/faster-net/bin/faster-net /usr/local/bin/faster-net; do
            [ -x "$exe" ] && { $SUDO "$exe" uninstall || true; break; }   # the root-owned copy and the sudoers rule
        done
        $SUDO rm -rf /var/run/faster-net "/Library/Application Support/faster-net" "$HOME/Library/Logs/faster-net.log"
    else
        if have dpkg && dpkg -s faster-net >/dev/null 2>&1; then
            say "Removing with apt"
            $SUDO env DEBIAN_FRONTEND=noninteractive apt-get remove -y -qq faster-net
        elif have rpm && rpm -q faster-net >/dev/null 2>&1; then
            if have zypper; then
                say "Removing with zypper"
                $SUDO zypper --non-interactive remove faster-net
            else
                pm=dnf; have dnf || pm=yum
                say "Removing with $pm"
                $SUDO "$pm" remove -y faster-net
            fi
        elif have apk && apk info -e faster-net >/dev/null 2>&1; then
            say "Removing with apk"
            $SUDO apk del faster-net
        elif have pacman && pacman -Q faster-net >/dev/null 2>&1; then
            say "Removing with pacman"
            $SUDO pacman -R --noconfirm faster-net
        fi
        $SUDO rm -f /usr/local/bin/faster-net   # the tarball
        rm -rf "${XDG_CACHE_HOME:-$HOME/.cache}/faster-net"
    fi
    hash -r 2>/dev/null || true
    have faster-net && die "a faster-net is still at $(command -v faster-net); remove it by hand"
    say "faster-net is uninstalled. Your network settings are back to normal."
}

case ${1:-} in
    uninstall|--uninstall) uninstall; exit 0 ;;
    '') ;;
    *) die "unknown option $1 (use: uninstall)" ;;
esac

# ---- install
if [ "$(uname -s)" = Darwin ]; then
    # a running tray holds the old binary: stop it before replacing it
    pgrep -qf 'faster-net tray' && { faster-net quit 2>/dev/null || true; sleep 2; }
    $SUDO mkdir -p /usr/local/bin   # where `faster-net install` puts its root-owned copy
    tarball
elif [ "$(uname -s)" = Linux ]; then
    if [ -f /etc/NIXOS ]; then
        die "on NixOS use the module instead: $REPO#nixos"
    fi
    tarball
else
    die "this script is for macOS and Linux; on Windows run in PowerShell: irm https://raw.githubusercontent.com/Akshay82480sharma/faster-net/main/install.ps1 | iex"
fi

have faster-net || PATH=$PATH:/usr/local/bin
say "Installed $(faster-net version)"

# ---- start the tray: on a Mac, or on a Linux desktop session that isn't root's
# a tray that is still running has the old version: it is stopped only once the new one is in place,
# and only where it can be started again
running=
have pgrep && pgrep -f 'faster-net tray' >/dev/null && running=1
if [ "${FASTER_NET_NO_START:-}" = 1 ]; then
    say "Start it with: faster-net tray${running:+ (quit the running one first)}"
elif [ "$(uname -s)" = Darwin ] || { [ -n "${DISPLAY:-}${WAYLAND_DISPLAY:-}" ] && [ "$(id -u)" != 0 ]; }; then
    [ -n "$running" ] && { faster-net quit >/dev/null 2>&1 || true; sleep 2; }
    nohup faster-net tray >/dev/null 2>&1 &
    say "Started: look for the faster-net icon in the menu bar or tray. To start it at sign-in: faster-net autostart on"
else
    say "Start it with: faster-net tray (from your desktop session), or faster-net run (any terminal, as root)"
    [ -n "$running" ] && say "The running faster-net is still the old version: quit it and start it again"
fi
