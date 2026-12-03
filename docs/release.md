# Release process and support evidence

The tag workflow tests the tagged source and uses GoReleaser to build CGO-free `hookshift_<version>_<os>_<arch>.tar.gz` archives and a `SHA256SUMS` manifest. Native macOS and Linux jobs download and run those exact candidates. The Linux job enables only loopback in its network namespace and runs the binary as the runner user. When both jobs pass, the workflow attaches the same verified files to a draft GitHub Release.

Local candidate build and verification:

```sh
VERSION=1.0.0-rc1 DIST_DIR=dist sh scripts/build-archives.sh
(cd dist && shasum -a 256 -c SHA256SUMS)
VERSION=1.0.0-rc1 sh scripts/verify-archive.sh \
  dist/hookshift_1.0.0-rc1_darwin_arm64.tar.gz
```

The verifier extracts into a path containing spaces, runs the archived binary's version and 12-incident campaign checks, then launches two lost-response verifiers concurrently with isolated state directories. Scenario networking is restricted to app-owned `127.0.0.1` listeners; the HTTP client disables proxies and redirects.

| Target | Status before a published tag |
|---|---|
| macOS arm64 | Locally verified archive on the Phase 4 machine. The unsigned archive may trigger macOS download trust warnings; signing and notarization are not configured. |
| Linux amd64 | CGO-free archive passed native Ubuntu CI smoke checks. Clean-machine download checks remain open. |
| macOS amd64, Linux arm64, Windows | Unverified and not included in the release configuration. |

The maintainer publishes the draft after reviewing third-party notices, signing policy, and clean-machine download evidence.

Use the [release validation record](release-validation.md) to capture clean-machine trust and offline install results, as well as first-time player observations.

The release security gate is:

```sh
CGO_ENABLED=0 GOTOOLCHAIN=go1.26.11 \
  go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...
```

The initial Go 1.25.6 candidate failed this gate on reachable standard-library vulnerabilities. After upgrading the toolchain and dependency pins, the scan reported `No vulnerabilities found.` GoReleaser v2.13.3 validates `.goreleaser.yaml`; both the action commit and distribution version are pinned.
