#!/bin/sh
# Installs Rock Candy's latest release, for Linux and macOS, in ~/.local/bin.
# Another folder: ROCK_CANDY_BIN. Another version: ROCK_CANDY_VERSION=v0.1.0.
set -eu

fail() { echo "error: $*" >&2; exit 1; }

# Everything is in a function, so a download cut short runs nothing.
main() {
  case $(uname -s) in
    Linux) os=linux ;;
    Darwin) os=darwin ;;
    *) fail "Rock Candy runs on Linux and macOS" ;;
  esac
  case $(uname -m) in
    x86_64 | amd64) arch=amd64 ;;
    arm64 | aarch64) arch=arm64 ;;
    *) fail "no release for $(uname -m); use go install" ;;
  esac
  command -v curl > /dev/null || fail "curl not found"

  base=https://github.com/rock-candy-labs/rock-candy/releases
  if [ -n "${ROCK_CANDY_VERSION:-}" ]; then base=$base/download/$ROCK_CANDY_VERSION; else base=$base/latest/download; fi
  base=${ROCK_CANDY_RELEASE:-$base} # where the files are, to test this script
  bin=${ROCK_CANDY_BIN:-$HOME/.local/bin}
  file=rock-candy_${os}_$arch.tar.gz

  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  curl -fsSL "$base/$file" -o "$tmp/$file" || fail "could not download $base/$file"
  curl -fsSL "$base/checksums.txt" -o "$tmp/checksums.txt" || fail "could not download the checksums"
  if command -v sha256sum > /dev/null; then sum=$(sha256sum "$tmp/$file"); else sum=$(shasum -a 256 "$tmp/$file"); fi
  grep -qxF "${sum%% *}  $file" "$tmp/checksums.txt" || fail "the checksum of $file does not match"

  tar -xzf "$tmp/$file" -C "$tmp" ./rock-candy
  mkdir -p "$bin"
  # Replaced in one step: a Rock Candy that is open keeps running.
  cp "$tmp/rock-candy" "$bin/.rock-candy.new"
  chmod 755 "$bin/.rock-candy.new"
  mv -f "$bin/.rock-candy.new" "$bin/rock-candy"
  "$bin/rock-candy" version
  echo "Installed in $bin/rock-candy"
  case :$PATH: in
    *":$bin:"*) ;;
    *) echo "Add $bin to your PATH to run it as rock-candy." ;;
  esac
  command -v git > /dev/null || echo "Rock Candy also needs git."
}

main
