#!/usr/bin/env bash
# Builds the files of a release in dist/: one archive for each system, with the
# licenses, and their checksums.
# Usage: scripts/release.sh v0.1.0
set -euo pipefail

version=${1:?usage: scripts/release.sh v0.1.0}
[[ $version =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$ ]] || { echo "invalid version: $version" >&2; exit 1; }
cd "$(dirname "$0")/.."
[ -f LICENSE ] || { echo "a release needs a LICENSE file" >&2; exit 1; }

rm -rf dist
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir dist

# The programs include these libraries, whose licenses ask for their notices.
{
  echo "Rock Candy includes the Go standard library and the modules below."
  printf '\n==== Go\n\n'
  cat "$(go env GOROOT)/LICENSE"
  for os in linux darwin; do
    GOOS=$os go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' .
  done | sort -u | while read -r module v dir; do
    printf '\n==== %s %s\n\n' "$module" "$v"
    find "$dir" -maxdepth 1 -type f \( -iname 'LICENSE*' -o -iname 'COPYING*' -o -iname 'NOTICE*' \) | sort > "$work/found"
    [ -s "$work/found" ] || { echo "no license found for $module" >&2; exit 1; }
    while read -r file; do cat "$file"; done < "$work/found"
  done
} > "$work/THIRD_PARTY_LICENSES"

for target in linux_amd64 linux_arm64 darwin_amd64 darwin_arm64; do
  mkdir "$work/$target"
  cp LICENSE README.md "$work/THIRD_PARTY_LICENSES" "$work/$target"
  CGO_ENABLED=0 GOOS=${target%_*} GOARCH=${target#*_} \
    go build -trimpath -ldflags "-s -w -X main.version=$version" -o "$work/$target/rock-candy" .
  tar -czf "dist/rock-candy_$target.tar.gz" -C "$work/$target" .
done
cd dist
if command -v sha256sum > /dev/null; then sha256sum -- *.tar.gz; else shasum -a 256 -- *.tar.gz; fi > checksums.txt
cat checksums.txt
