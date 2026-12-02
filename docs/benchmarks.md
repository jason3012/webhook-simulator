# Benchmark methodology and initial results

These measurements are engineering evidence, not a broad performance claim. They were captured on 2026-12-02 with Go 1.26.11 on a macOS amd64 process running under a `VirtualApple @ 2.50GHz` environment. The source was the Phase 4 candidate based on commit `5fbde6a`; the benchmark file is committed with the result. Reproduce with:

```sh
GOTOOLCHAIN=go1.26.11 go test ./internal/scenario -run '^$' \
  -bench 'Benchmark(HealthyTraffic|OutageBacklog1000|SlowDestinationShared)$' \
  -benchtime=1x -count=3
```

Every repetition creates a fresh file-backed WAL database with `synchronous=FULL`, publishes fixed `{}` payloads, then claims and completes the workload. Healthy runs contain 100 deliveries across 1, 2, or 4 destination lanes. The outage-recovery proxy drains a 1,000-delivery backlog across four lanes. The shared-slow proxy drains 200 deliveries with half concentrated on one lane. The median batch results are:

| Workload | Median batch time | Approximate batch throughput |
|---|---:|---:|
| Healthy, 1 lane | 80.20 ms / 100 | 1,247 deliveries/s |
| Healthy, 2 lanes | 64.35 ms / 100 | 1,554 deliveries/s |
| Healthy, 4 lanes | 62.70 ms / 100 | 1,595 deliveries/s |
| Backlog after outage | 1.325 s / 1,000 | 755 deliveries/s |
| Slow destination shared | 131.28 ms / 200 | 1,524 deliveries/s |

The [raw output](benchmarks/raw-2026-12-02.txt) is preserved verbatim. The current benchmark measures storage/scheduling batch throughput, not real HTTP latency, per-delivery p50/p95, or true parallel worker scaling—the store intentionally uses a one-connection pool in this release. Those are explicit follow-up measurements, so the README makes no latency or concurrency-performance claim.
