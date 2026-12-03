#!/bin/sh
set -eu

version="${VERSION:-dev}"
dist="${DIST_DIR:-dist}"
mkdir -p "$dist"

build_archive() {
  target_os="$1"
  target_arch="$2"
  work="$dist/hookshift_${version}_${target_os}_${target_arch}"
  mkdir -p "$work"
  CGO_ENABLED=0 GOOS="$target_os" GOARCH="$target_arch" go build \
    -trimpath -ldflags "-s -w -X main.version=$version" \
    -o "$work/hookshift" ./cmd/hookshift
  cp README.md LICENSE THIRD_PARTY_NOTICES.md "$work/"
  sh scripts/collect-notices.sh "$work/notices"
  tar -C "$dist" -czf "$work.tar.gz" "$(basename "$work")"
  rm -r "$work"
}

build_archive darwin arm64
build_archive linux amd64

(
  cd "$dist"
  if command -v shasum >/dev/null 2>&1; then
    shasum -a 256 hookshift_*.tar.gz > SHA256SUMS
  else
    sha256sum hookshift_*.tar.gz > SHA256SUMS
  fi
)
