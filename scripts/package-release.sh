#!/usr/bin/env bash
set -euo pipefail

[[ $# -eq 2 ]] || { echo "usage: $0 VERSION GOOS-GOARCH" >&2; exit 2; }
version=$1
platform=$2
[[ $version =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] || {
  echo "invalid semantic version: $version" >&2
  exit 2
}
case "$platform" in
  linux-amd64|linux-arm64) ;;
  *) echo "unsupported platform: $platform" >&2; exit 2 ;;
esac

archive="wok_${version}_${platform}.tar.gz"
directory="dist/${platform}"
mkdir -p "$directory"
cp -R config examples kuberc LICENSE README.md "$directory/"
CGO_ENABLED=0 GOOS="${platform%-*}" GOARCH="${platform#*-}" \
  go build -trimpath -ldflags="-s -w -X main.version=${version#v}" -o "$directory/wok" .
tar -C "$directory" -czf "dist/$archive" wok config examples kuberc LICENSE README.md
sha256sum "dist/$archive" >> dist/SHA256SUMS
