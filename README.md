# Hookshift

Hookshift is an offline terminal game and reproducible delivery lab for learning how webhook systems fail and recover.

The project is being built in the acceptance-gated phases recorded in [BUILD_PHASES.md](BUILD_PHASES.md). Gate 0 proves the chosen terminal, database, HTTP, process, and packaging stack. Gate 1 adds the first complete incident: a receiver commits a shipment, loses the response, and safely deduplicates the sender's retry.

```sh
go build -o hookshift ./cmd/hookshift
./hookshift
./hookshift list --json
./hookshift verify lost-response --seed 42 --json
./hookshift verify lost-response --seed 42 --path fresh-event --plain
./hookshift play lost-response --seed 42
./hookshift verify stale-worker --seed 42 --json
./hookshift verify rate-limit --seed 42 --json
./hookshift verify partial-fanout --seed 42 --json
./hookshift verify all --seed 42 --json
./hookshift sandbox --seed 42 --events 5 --destinations 2 --json
./hookshift spike concurrent-writers
./hookshift spike response-loss
```

In an interactive terminal, `play` opens the incident dashboard. Use Tab to move between the delivery queue, worker attempts, and receiver log on narrow screens. Press 1 or Enter for the first action, 2 for the alternative, and q to quit. The headless verifier runs the same incident actions.

Run the tests with `go test ./...` and build the first candidate archives with `sh scripts/build-archives.sh`.

The verifier's JSON uses `hookshift.verify.v1`. Exit code 0 means every scenario assertion passed, 1 means the scenario ran and exposed a domain failure, 2 means the invocation was invalid, and 3 means setup or execution failed. Requested machine-readable data goes to stdout; diagnostics go to stderr.

The playable preview contains the tutorial plus four incidents with different mechanics: uncertain acknowledgement, stale-worker fencing, persisted receiver cooldown, and selective repair after partial fanout. See [docs/preview.md](docs/preview.md) for the evidence each route exposes.

The full campaign contains 12 incidents, each with canonical and losing routes backed by sender or receiver state. The sandbox accepts 1–100 events and 1–3 fixture destinations. `--ascii`, `--no-color`, and `--reduced-motion` are accepted by play and sandbox paths; plain verifier output never emits ANSI control sequences. See [docs/campaign.md](docs/campaign.md).

Release candidates are CGO-free, checksummed archives for macOS arm64 and Linux amd64. Read [the release evidence](docs/release.md), [benchmark methodology](docs/benchmarks.md), and [current limitations](LIMITATIONS.md) before making a platform or performance claim. No GitHub Release has been published yet.

Phase-by-phase results and commit IDs are collected in [acceptance evidence](docs/acceptance-evidence.md).
