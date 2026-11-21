#!/bin/sh
# pack.sh rootfs OUT   tar on stdin -> read-only ext4 image /out/OUT
# pack.sh empty OUT MB  -> empty ext4 image (the build VM's dependency cache)
set -eu
mode=$1 out=/out/$2
case $mode in
rootfs)
  mkdir /rootfs
  tar -x -C /rootfs --numeric-owner -f -
  for d in proc sys dev tmp run work input cache aoc; do mkdir -p "/rootfs/$d"; done
  mb=$(du -sm /rootfs | cut -f1)
  mke2fs -q -t ext4 -O ^has_journal -m 0 -L aoc -E root_owner=0:0 -d /rootfs "$out" "$((mb + mb / 4 + 64))M"
  ;;
empty)
  mke2fs -q -t ext4 -m 0 -L aoc-cache -E root_owner=0:0 "$out" "$3M"
  ;;
*) echo "pack.sh: unknown mode $mode" >&2; exit 2 ;;
esac
chown "${OWNER:-0:0}" "$out"
