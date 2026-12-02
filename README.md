# Hookshift

Hookshift is an offline terminal game and reproducible delivery lab for learning how webhook systems fail and recover.

The project is being built in the acceptance-gated phases recorded in [BUILD_PHASES.md](BUILD_PHASES.md). Gate 0 proves the chosen terminal, database, HTTP, process, and packaging stack before the durable delivery engine is added.

```sh
go build -o hookshift ./cmd/hookshift
./hookshift spike concurrent-writers
./hookshift spike response-loss
./hookshift
```

Run the tests with `go test ./...` and build the first candidate archives with `sh scripts/build-archives.sh`.
