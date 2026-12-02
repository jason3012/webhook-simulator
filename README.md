# Hookshift

Hookshift is an offline terminal game and reproducible delivery lab for learning how webhook systems fail and recover.

The project is being built in the acceptance-gated phases recorded in [BUILD_PHASES.md](BUILD_PHASES.md). Gate 0 proves the chosen terminal, database, HTTP, process, and packaging stack. Gate 1 adds the first complete incident: a receiver commits a shipment, loses the response, and safely deduplicates the sender's retry.

```sh
go build -o hookshift ./cmd/hookshift
./hookshift list --json
./hookshift verify lost-response --seed 42 --json
./hookshift verify lost-response --seed 42 --path fresh-event --plain
./hookshift play lost-response --seed 42
./hookshift verify stale-worker --seed 42 --json
./hookshift verify rate-limit --seed 42 --json
./hookshift verify partial-fanout --seed 42 --json
./hookshift spike concurrent-writers
./hookshift spike response-loss
./hookshift
```

Run the tests with `go test ./...` and build the first candidate archives with `sh scripts/build-archives.sh`.

The verifier's JSON uses `hookshift.verify.v1`. Exit code 0 means every scenario assertion passed, 1 means the scenario ran and exposed a domain failure, 2 means the invocation was invalid, and 3 means setup or execution failed. Requested machine-readable data goes to stdout; diagnostics go to stderr.

The playable preview contains the tutorial plus four incidents with different mechanics: uncertain acknowledgement, stale-worker fencing, persisted receiver cooldown, and selective repair after partial fanout. See [docs/preview.md](docs/preview.md) for the evidence each route exposes.
