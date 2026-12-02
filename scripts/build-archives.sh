#!/bin/sh
set -eu

export GOTOOLCHAIN=local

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
  cp README.md LICENSE "$work/"
  tar -C "$dist" -czf "$work.tar.gz" "$(basename "$work")"
  rm -r "$work"
}

build_archive darwin arm64
build_archive linux amd64
