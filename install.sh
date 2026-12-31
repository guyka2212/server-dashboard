#!/bin/sh
# Downloads ServerDash and installs it as a service. Linux with systemd.
#
#   curl -fsSL https://raw.githubusercontent.com/guyka2212/server-dashboard/main/install.sh | sh
#
# Options are passed on:  ... | sh -s -- -listen 0.0.0.0:8787
set -eu

fail() { echo "Error: $*" >&2; exit 1; }

# In a function, so that nothing runs if the download of this script is cut off.
main() {
  url=${SERVERDASH_URL:-https://github.com/guyka2212/server-dashboard/releases/latest/download}
  [ "$(uname -s)" = Linux ] || fail "this script is for Linux; see the README for Windows"
  case $(uname -m) in
    x86_64 | amd64) file=serverdash-linux-amd64 ;;
    aarch64 | arm64) file=serverdash-linux-arm64 ;;
    *) fail "there is no version for $(uname -m) processors" ;;
  esac
  sudo=
  if [ "$(id -u)" != 0 ]; then
    command -v sudo >/dev/null || fail "run this as root"
    sudo=sudo
  fi
  dir=$(mktemp -d)
  trap 'rm -rf "$dir"' EXIT
  echo "Downloading ServerDash..."
  curl -fsSL -o "$dir/$file" "$url/$file" || fail "could not download $url/$file"
  curl -fsSL -o "$dir/SHA256SUMS" "$url/SHA256SUMS" || fail "could not download the checksums"
  (cd "$dir" && grep " $file\$" SHA256SUMS | sha256sum -c - >/dev/null) || fail "the download is damaged; try again"
  chmod +x "$dir/$file"
  # Containers and GitHub Codespaces have no systemd to start a service with.
  if [ ! -d /run/systemd/system ]; then
    $sudo mkdir -p /usr/local/bin
    $sudo install -m 755 "$dir/$file" /usr/local/bin/serverdash
    echo "ServerDash is installed, but this system has no systemd, so it cannot start by itself."
    echo "Start it with:"
    echo
    echo "  ${sudo:+sudo }serverdash run${*:+ $*}"
    echo
    return
  fi
  # This script itself comes from standard input, so questions need the terminal.
  if (: </dev/tty) 2>/dev/null; then
    $sudo "$dir/$file" install "$@" </dev/tty
  else
    $sudo "$dir/$file" install "$@"
  fi
}

main "$@"
