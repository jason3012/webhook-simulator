# Compatibility evidence

Gate 0 pins Go 1.25.6, Bubble Tea v2.0.9, Lip Gloss v2.0.6, and modernc SQLite v1.59.0. Bubble Tea v2.0.10 and modernc SQLite v1.60.1 are the first checked tags that require Go 1.26; the spike deliberately keeps the installed stable Go 1.25.6 toolchain and records this compatibility boundary. The distributed binary is built with `CGO_ENABLED=0`.

Run `go list -m all` to capture the complete dependency graph and `hookshift spike concurrent-writers` to report the SQLite library version compiled into the binary. Candidate archives target macOS arm64 and Linux amd64. Native execution evidence is recorded by acceptance runs rather than inferred from successful cross-compilation.

The terminal proof uses Bubble Tea's alternate-screen view, reacts to resize messages, and exits on `q` or Ctrl+C. The receiver proof commits a SQLite receipt and then aborts the real loopback HTTP response. The process proof launches two copies of the built executable against one WAL database and requires both writes to commit.

The `compatibility` workflow repeats the tests and spike commands natively on macOS 15 and Ubuntu 24.04 using official actions pinned by full commit SHA. Local Gate 0 evidence on macOS arm64 confirms the archived binary reports `hookshift 0.0.0-spike`; Linux runtime evidence comes from that native CI job.
