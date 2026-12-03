# Current limitations

- The alternate-screen mission picker launches guided line-oriented play. The proposed live multi-panel dashboard is still outstanding. Several campaign routes and the sandbox use simulated sender outcomes without a separate HTTP receiver.
- macOS arm64 and Linux amd64 passed packaged-binary checks on hosted runners. Clean-machine browser download and OS trust checks remain open.
- Archives are unsigned and not notarized. No smooth downloaded-first-run claim is made for macOS.
- Benchmark coverage reports deterministic database batch throughput. It does not yet report real HTTP p50/p95 latency or parallel worker scaling.
- A structured external playtest with three to five people has not been run, so the proposed two- and five-minute UX targets remain unverified.
- `THIRD_PARTY_NOTICES.md` identifies the dependency source of truth but still requires a license review before publication.
- The release gate rejected Go 1.25.6 after `govulncheck` found reachable standard-library vulnerabilities. The candidate now pins Go 1.26.11; every gate and the scan must remain green before tagging.
