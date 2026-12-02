# Compatibility evidence

Gate 0 originally established the stack on Go 1.25.6. The release gate's 2026-12-02 vulnerability scan found reachable standard-library issues, so the release pin is Go 1.26.11 with Bubble Tea v2.2.0, Lip Gloss v2.1.1, and modernc SQLite v1.64.0. The distributed binary is built with `CGO_ENABLED=0`; the security upgrade was followed by the complete compatibility and scenario suite rather than assumed compatible.

Run `go list -m all` to capture the complete dependency graph and `hookshift spike concurrent-writers` to report the SQLite library version compiled into the binary. Candidate archives target macOS arm64 and Linux amd64. Native execution evidence is recorded by acceptance runs rather than inferred from successful cross-compilation.

The terminal proof uses Bubble Tea's alternate-screen view, reacts to resize messages, and exits on `q` or Ctrl+C. The receiver proof commits a SQLite receipt and then aborts the real loopback HTTP response. The process proof launches two copies of the built executable against one WAL database and requires both writes to commit.

The `compatibility` workflow repeats the tests and spike commands natively on macOS 15 and Ubuntu 24.04 using official actions pinned by full commit SHA. Local Gate 0 evidence on macOS arm64 confirms the archived binary reports `hookshift 0.0.0-spike`; Linux runtime evidence comes from that native CI job.

The final release-candidate rerun embeds SQLite 3.54.1 and Go 1.26.11. It committed two competing process writes, observed a committed receiver plus transport error, and passed both killed-child recovery checkpoints. The Ubuntu job also runs the race detector.
