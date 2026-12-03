#!/bin/sh
set -eu

out="$1"
mkdir -p "$out"
scratch="$(mktemp -d "${TMPDIR:-/tmp}/hookshift-notices.XXXXXX")"
trap 'rm -rf "$scratch"' EXIT INT TERM

template='{{with .Module}}{{if not .Main}}{{.Path}}{{"\t"}}{{.Version}}{{"\t"}}{{.Dir}}{{end}}{{end}}'
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go list -buildvcs=false -deps -f "$template" ./cmd/hookshift > "$scratch/darwin"
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go list -buildvcs=false -deps -f "$template" ./cmd/hookshift > "$scratch/linux"
LC_ALL=C sort -u "$scratch/darwin" "$scratch/linux" | sed '/^$/d' > "$scratch/modules"

tab="$(printf '\t')"
{
  printf 'module\tversion\tfile\n'
  while IFS="$tab" read -r module version directory; do
    prefix="$(printf '%s' "$module" | tr / _)"
    count=0
    for license in "$directory"/LICENSE* "$directory"/COPYING* "$directory"/NOTICE* "$directory"/COPYRIGHT* "$directory"/PATENTS; do
      [ -f "$license" ] || continue
      filename="$prefix-${license##*/}"
      cp "$license" "$out/$filename"
      printf '%s\t%s\t%s\n' "$module" "$version" "$filename"
      count=$((count + 1))
    done
    if [ "$count" -eq 0 ]; then
      printf 'No upstream license text found for %s %s\n' "$module" "$version" >&2
      exit 1
    fi
  done < "$scratch/modules"

  goroot="$(go env GOROOT)"
  goversion="$(go env GOVERSION)"
  for license in LICENSE PATENTS; do
    cp "$goroot/$license" "$out/go-$license"
    printf 'Go standard library\t%s\tgo-%s\n' "$goversion" "$license"
  done
} > "$out/INVENTORY.tsv"
