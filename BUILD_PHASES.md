# Hookshift build phases

## Follow-up — Receiver-backed route recovery

Run receiver outage, broken destination, and partial fanout through the existing loopback transport and check the receiver journal separately from the sender's attempts. Exercise both canonical and losing routes. Keep the remaining product and release gaps in [Current limitations](LIMITATIONS.md).

Acceptance: recovery records 3 requests and 1 shipment after an outage, route repair records the original HTTP 404 and ships under the same delivery ID, and partial fanout retries Shipping without repeating Inventory. Losing routes preserve receiver evidence of the incomplete recovery. Run the full tests, race detector, and vet before committing.

This execution plan distills `webhook-terminal-game-plan.md` into dependency-ordered delivery gates. A phase is committed and pushed only after every listed acceptance check passes.

## Phase 0 — Compatibility spike

Build the smallest end-to-end proof: pinned Go and UI/database dependencies, an embedded SQLite migration, a loopback receiver that commits before dropping its response, an alternate-screen terminal model, a two-process SQLite writer probe, and CGO-free release archives.

Acceptance:

- `go test ./...` passes, including independent database and receiver assertions.
- `go vet ./...` passes.
- `hookshift spike concurrent-writers` reports two committed process writers.
- `hookshift spike response-loss` reports one committed receipt and a client transport error.
- CGO-free macOS arm64 and Linux amd64 archives build and their binaries answer `--version`.
- The dependency graph and embedded SQLite version are recorded in `docs/compatibility.md`.

## Phase 1 — Complete lost-response slice

Implement durable publish/claim/complete transitions, finite deterministic retry, sender and receiver stores, stable IDs, scenario barriers, tutorial and lost-response play, inspection, ASCII dispatch, debrief, and headless verification.

Acceptance:

- The canonical stable-ID path yields two requests, one shipment, and a delivered sender record.
- The fresh-event path yields two delivery IDs and two shipments and exits as a domain failure.
- Database state and receiver request journal independently support both outcomes.
- CLI JSON follows a versioned schema and its exit codes match the documented contract.

## Phase 2 — Playable preview

Add stale-worker, rate-limit, and partial-fanout incidents; destination capacity and cooldown; targeted replay; campaign navigation; and real child-process termination checks.

Acceptance:

- The tutorial and four incidents have distinct, deterministic headless routes.
- Stale completion cannot overwrite a newer success.
- Cooldown survives restart and no request arrives early.
- Partial fanout repairs only the failed destination.
- Claim-before-send and effect-before-finalize child kills recover from the same files.

## Phase 3 — Full campaign and sandbox

Add the remaining eight incidents, route repair, quarantine, ordered business state, bounded seeded sandbox configuration, exports, progress, and display accessibility modes.

Acceptance:

- All 12 canonical campaign routes pass independently.
- Losing routes fail from persisted state evidence rather than scripted verdicts.
- Seeded sandbox compositions preserve delivery and receiver invariants.
- Plain, ASCII, no-color, reduced-motion, and non-TTY paths contain no unsafe control sequences.

## Phase 4 — Release and evidence

Add benchmark workloads and methodology, release automation, exact-archive verification, demo assets, final documentation, and clean first-run evidence. Publishing a public release remains an explicit authorization boundary.

Acceptance:

- Exact archives pass checksum, extraction-in-spaced-path, tutorial, headless verification, isolation, and clean-exit checks.
- Claimed platforms have native evidence; untested targets are labeled unverified.
- Benchmark claims include environment, command, commit, repetitions, and raw data.
- External networking is disabled during offline verification.
