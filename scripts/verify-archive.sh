#!/bin/sh
set -eu

archive="$1"
version="${VERSION:-dev}"
work="$(mktemp -d "${TMPDIR:-/tmp}/hookshift archive check.XXXXXX")"
trap 'rm -rf "$work"' EXIT INT TERM

tar -xzf "$archive" -C "$work"
binary="$(find "$work" -type f -name hookshift -perm -111 | head -1)"
test -n "$binary"
inventory="$(find "$work" -type f -path '*/notices/INVENTORY.tsv' | head -1)"
test -s "$inventory"
awk -F '\t' 'NR > 1 { print $3 }' "$inventory" | while IFS= read -r notice; do
  test -s "$(dirname "$inventory")/$notice" || exit 1
done
test "$("$binary" --version)" = "hookshift $version"
"$binary" list --json >/dev/null
"$binary" verify all --seed 42 --json >/dev/null
"$binary" verify receiver-offline --seed 42 --path connection-refused --json >/dev/null
"$binary" sandbox --seed 42 --events 4 --destinations 3 --drop-response --json >/dev/null
printf '\n' | "$binary" play tutorial --seed 42 >/dev/null
"$binary" spike crash-recovery --checkpoint claim-before-send >/dev/null
"$binary" spike crash-recovery --checkpoint effect-before-finalize >/dev/null

state_a="$work/state a"
state_b="$work/state b"
"$binary" verify lost-response --seed 101 --state-dir "$state_a" --json >/dev/null &
pid_a=$!
"$binary" verify lost-response --seed 202 --state-dir "$state_b" --json >/dev/null &
pid_b=$!
wait "$pid_a"
wait "$pid_b"

echo "verified $(basename "$archive")"
