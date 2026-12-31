#!/bin/sh
# Regenerates THIRD_PARTY_NOTICES.txt from the modules linked into the program.
set -eu
cd "$(dirname "$0")/.."
{
  echo "ServerDash includes the following third-party software."
  for os in linux windows; do
    GOOS=$os go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' .
  done | sort -u | while read -r path version dir; do
    printf '\n==============================================================================\n%s %s\n==============================================================================\n\n' "$path" "$version"
    for f in "$dir"/LICENSE* "$dir"/NOTICE*; do
      if [ -f "$f" ]; then cat "$f"; echo; fi
    done
  done
  printf '\n==============================================================================\nxterm.js, the terminal in the web page\n==============================================================================\n\n'
  cat internal/web/static/vendor/LICENSE.txt
  printf '\n==============================================================================\nLogos\n==============================================================================\n\n'
  cat internal/web/static/logos/NOTICE.txt
  printf '\n==============================================================================\nThe Go programming language and standard library\n==============================================================================\n\n'
  cat "$(go env GOROOT)/LICENSE"
} | tr -d '\r' > THIRD_PARTY_NOTICES.txt
