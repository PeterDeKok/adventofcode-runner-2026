#!/bin/sh
# Install the aoc runner from a GitHub release, then run `aoc setup`:
#
#   curl -fsSL https://github.com/PeterDeKok/adventofcode-runner-2026/releases/latest/download/install.sh | sh
#
# It downloads aoc_<os>_<arch>.tar.gz and SHA256SUMS from the same release,
# refuses an archive whose checksum does not match, installs the binary into
# ~/.local/bin (AOC_BIN_DIR) and runs `aoc setup` on your terminal.
#
#   AOC_INSTALL_URL  release download URL (default: the latest release)
#   AOC_BIN_DIR      where to install (default: ~/.local/bin)
#   AOC_SETUP_ARGS   arguments for `aoc setup` (e.g. -yes -contact you@example.com)
#   AOC_NO_SETUP=1   install only
set -eu

url=${AOC_INSTALL_URL:-https://github.com/PeterDeKok/adventofcode-runner-2026/releases/latest/download}
bin_dir=${AOC_BIN_DIR:-$HOME/.local/bin}

fail() { echo "install.sh: $*" >&2; exit 1; }

case $(uname -s) in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  *) fail "unsupported OS $(uname -s) (linux and macOS only)" ;;
esac
case $(uname -m) in
  x86_64 | amd64) arch=amd64 ;;
  aarch64 | arm64) arch=arm64 ;;
  *) fail "unsupported CPU $(uname -m) (amd64 and arm64 only)" ;;
esac
asset=aoc_${os}_${arch}.tar.gz

if command -v curl >/dev/null 2>&1; then
  fetch() { curl -fsSL --proto '=https,http' -o "$2" "$1"; }
elif command -v wget >/dev/null 2>&1; then
  fetch() { wget -q -O "$2" "$1"; }
else
  fail "needs curl or wget"
fi
if command -v sha256sum >/dev/null 2>&1; then
  sha256() { sha256sum "$1" | cut -d' ' -f1; }
elif command -v shasum >/dev/null 2>&1; then
  sha256() { shasum -a 256 "$1" | cut -d' ' -f1; }
else
  fail "needs sha256sum or shasum to verify the download"
fi

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT INT TERM

echo "downloading $asset"
fetch "$url/$asset" "$tmp/$asset" || fail "download failed: $url/$asset"
fetch "$url/SHA256SUMS" "$tmp/SHA256SUMS" || fail "download failed: $url/SHA256SUMS"
want=$(awk -v f="$asset" '$2 == f || $2 == "*" f { print $1 }' "$tmp/SHA256SUMS")
[ -n "$want" ] || fail "$asset is not listed in SHA256SUMS"
got=$(sha256 "$tmp/$asset")
[ "$got" = "$want" ] || fail "checksum mismatch for $asset (got $got, want $want); not installing"

tar -xzf "$tmp/$asset" -C "$tmp" aoc
mkdir -p "$bin_dir"
install -m 0755 "$tmp/aoc" "$bin_dir/aoc" 2>/dev/null || { cp "$tmp/aoc" "$bin_dir/aoc" && chmod 0755 "$bin_dir/aoc"; }
echo "installed $("$bin_dir/aoc" version) to $bin_dir/aoc"
# Linux archives carry two optional helpers, copied next to aoc unprivileged:
# aoc-perf (`aoc vm perf-helper`) and aoc-bench-mode (`aoc vm bench-mode`).
for helper in aoc-perf aoc-bench-mode; do
  if tar -xzf "$tmp/$asset" -C "$tmp" "$helper" 2>/dev/null; then
    install -m 0755 "$tmp/$helper" "$bin_dir/$helper" 2>/dev/null || { cp "$tmp/$helper" "$bin_dir/$helper" && chmod 0755 "$bin_dir/$helper"; }
  fi
done
case ":$PATH:" in
  *":$bin_dir:"*) ;;
  *) echo "note: $bin_dir is not on your PATH; add it to your shell profile" ;;
esac

[ -n "${AOC_NO_SETUP:-}" ] && exit 0
# Piped from curl, stdin is this script: ask the questions on the terminal.
# shellcheck disable=SC2086 # AOC_SETUP_ARGS is a list of words
if [ -z "${AOC_SETUP_ARGS:-}" ] && [ -r /dev/tty ] && (exec </dev/tty) 2>/dev/null; then
  "$bin_dir/aoc" setup </dev/tty
else
  "$bin_dir/aoc" setup ${AOC_SETUP_ARGS:-}
fi
