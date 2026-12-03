# Third-party notices

Release archives include upstream license and notice texts in `notices/`. The `notices/INVENTORY.tsv` file records each linked module, its exact version, and the corresponding text files. The bundle covers dependencies of the macOS arm64 and Linux amd64 binaries, plus the Go standard library license and patent notice.

The archive builders regenerate the bundle from tagged source using `scripts/collect-notices.sh`. Archive smoke tests require every listed text file to be present. For a source-only checkout, the versions are recorded in `go.mod` and `go.sum`.
