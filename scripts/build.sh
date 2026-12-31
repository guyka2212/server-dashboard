#!/bin/sh
# Builds the programs for all supported systems into dist/.
set -eu
cd "$(dirname "$0")/.."
version=${VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}
rm -f dist/serverdash-* dist/SHA256SUMS
mkdir -p dist
for target in linux/amd64 linux/arm64 windows/amd64 windows/arm64; do
  os=${target%/*} arch=${target#*/} ext=
  [ "$os" = windows ] && ext=.exe
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "-s -w -X main.version=$version" -o "dist/serverdash-$os-$arch$ext" .
done
(cd dist && sha256sum serverdash-* > SHA256SUMS)
ls -l dist
