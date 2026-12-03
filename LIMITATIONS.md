# Current limitations and proposed solutions

| Gap | Proposed solution | Acceptance evidence |
|---|---|---|
| The dashboard shows live pre-decision evidence for lost response. Other missions show their verified queues, worker attempts, and receiver logs when the action finishes. | Publish intermediate snapshots at decision points in the other missions so players can inspect evidence and act over multiple turns. | Play each incident through its decision points and compare the dashboard outcomes with the headless verifier. |
| Benchmarks measure SQLite batch throughput. | Add a loopback workload runner with real workers and timestamp each accepted order through acknowledgement. Use fixed workloads for healthy traffic, outage recovery, and destination isolation. | Record repeated runs at 1, 2, and 4 workers with p50/p95 latency, throughput, recovery time, healthy queue age, requests per delivery, and raw data. |
| Native CI covers packaged binaries on macOS arm64 and Linux amd64. Browser download and OS trust remain unverified. | Download the exact draft assets on clean systems. Test the macOS candidate using Developer ID signing and notarization when credentials are available. Keep a source-install path documented. | Verify checksums, launch as a standard user from a path with spaces, finish the tutorial, run offline verification, and record platform and trust behavior. |
| The proposed tutorial and first-incident time targets lack player evidence. | Recruit three to five first-time players and record time, errors, and points where they need help. | Participants complete the tutorial and one incident without coaching. Record observed times and use the proposed two- and five-minute targets to prioritize fixes. |
| Third-party notices still need review. | Generate a dependency license inventory from the tagged build, collect required upstream texts, and review the packaged notices. | Review every linked dependency and confirm the exact archives include the required notices. |

The Go 1.25.6 vulnerability scan failed. The candidate pins Go 1.26.11, which passed the scan. Repeat the scan against tagged source before drafting a release.

The campaign now checks real receiver evidence on both paths for all 12 incidents. Run `hookshift verify receiver-offline --path connection-refused --json` to exercise a transport outage separately from HTTP 503.
