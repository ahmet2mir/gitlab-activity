#!/usr/bin/env bash
# Install the gitlab-activity binary from the GitHub releases.
#
#   bash -c "$(curl -fsSL https://raw.githubusercontent.com/ahmet2mir/gitlab-activity/main/install.sh)"
#
# On Windows, use install.ps1.
#
# Environment:
#   VERSION      release to install, e.g. 0.1.0 (default: latest)
#   INSTALL_DIR  target directory (default: /usr/local/bin, sudo if needed)
set -euo pipefail

REPO=ahmet2mir/gitlab-activity
NAME=gitlab-activity
INSTALL_DIR=${INSTALL_DIR:-/usr/local/bin}

die() { echo "error: $*" >&2; exit 1; }

command -v curl >/dev/null 2>&1 || die "curl is required"
fetch() { curl -fsSL "$1"; }
download() { curl -fsSL -o "$2" "$1"; }

os=$(uname -s | tr '[:upper:]' '[:lower:]')
case $os in
  linux | darwin) ;;
  *) die "unsupported OS: $os (on Windows, use install.ps1)" ;;
esac
arch=$(uname -m)
case $arch in
  x86_64 | amd64) arch=amd64 ;;
  aarch64 | arm64) arch=arm64 ;;
  *) die "unsupported architecture: $arch" ;;
esac

version=${VERSION:-}
if [ -z "$version" ]; then
  version=$(fetch "https://api.github.com/repos/$REPO/releases/latest" |
    sed -n 's/.*"tag_name": *"v\{0,1\}\([^"]*\)".*/\1/p' | head -n1)
  [ -n "$version" ] || die "cannot find the latest release"
fi
version=${version#v}

archive="${NAME}_${version}_${os}_${arch}.tar.gz"
base="https://github.com/$REPO/releases/download/v$version"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

echo "Downloading $NAME $version ($os/$arch)..."
download "$base/$archive" "$tmp/$archive"
download "$base/checksums.txt" "$tmp/checksums.txt"

expected=$(awk -v f="$archive" '$2 == f { print $1 }' "$tmp/checksums.txt")
[ -n "$expected" ] || die "$archive not listed in checksums.txt"
if command -v sha256sum >/dev/null 2>&1; then
  actual=$(sha256sum "$tmp/$archive" | awk '{ print $1 }')
else
  actual=$(shasum -a 256 "$tmp/$archive" | awk '{ print $1 }')
fi
[ "$expected" = "$actual" ] || die "checksum mismatch for $archive"

tar -xzf "$tmp/$archive" -C "$tmp" "$NAME"

sudo=
if [ ! -d "$INSTALL_DIR" ] || [ ! -w "$INSTALL_DIR" ]; then
  if [ "$(id -u)" -ne 0 ] && command -v sudo >/dev/null 2>&1; then
    sudo=sudo
  fi
fi
$sudo mkdir -p "$INSTALL_DIR"
$sudo install -m 0755 "$tmp/$NAME" "$INSTALL_DIR/$NAME"

echo "Installed $INSTALL_DIR/$NAME"
case ":$PATH:" in
  *":$INSTALL_DIR:"*) ;;
  *) echo "note: $INSTALL_DIR is not in your PATH" ;;
esac
