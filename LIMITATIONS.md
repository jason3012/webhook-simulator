# Current limitations

- The terminal picker is an alternate-screen compatibility UI; incident play uses guided line-oriented choices rather than the final multi-panel dashboard described in the proposal.
- Ubuntu CI passed the SQLite contention fix. The matching macOS CI job was cancelled. The macOS arm64 archive has been run locally. See the latest compatibility run for packaged-binary checks.
- Archives are unsigned and not notarized. No smooth downloaded-first-run claim is made for macOS.
- Benchmark coverage reports deterministic database batch throughput. It does not yet report real HTTP p50/p95 latency or parallel worker scaling.
- A structured external playtest with three to five people has not been run, so the proposed two- and five-minute UX targets remain unverified.
- `THIRD_PARTY_NOTICES.md` identifies the dependency source of truth but still requires a license review before publication.
- The release gate rejected Go 1.25.6 after `govulncheck` found reachable standard-library vulnerabilities. The candidate now pins Go 1.26.11; every gate and the scan must remain green before tagging.
