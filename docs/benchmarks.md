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

The [raw output](benchmarks/raw-2026-12-02.txt) covers the original SQLite-only runs.

## Loopback HTTP runs

Run the benchmark on a quiet host:

```sh
GOTOOLCHAIN=go1.26.11 go test ./internal/scenario -run '^$' \
  -bench '^BenchmarkLoopbackDelivery$' -benchtime=1x -count=3
```

Each repetition starts a fresh sender database and a separate loopback HTTP receiver backed by its own database. The benchmark starts 1, 2, or 4 Go workers. It submits 100 orders for healthy traffic, 1,000 for the outage, or 100 split evenly between healthy Inventory and Shipping with a 5 ms response delay. In the outage run, every first attempt receives HTTP 503 before the fixture is restored.

Acknowledgement latency runs from durable acceptance through the final sender commit. Healthy queue age ends when the worker claims the healthy delivery. Drain throughput and recovery time start when the receiver is available. Distinct receipts and shipments must match the number of accepted deliveries. The raw [per-run metrics](benchmarks/loopback-runs.csv) were collected with Go 1.26.11 on a macOS amd64 process reporting VirtualApple @ 2.50GHz, with the benchmark code in the same change as the data.

| Workload | Workers | Ack p50 | Ack p95 | Deliveries/s | Healthy queue p95 | Recovery |
|---|---:|---:|---:|---:|---:|---:|
| Healthy | 1 | 52 ms | 85 ms | 1,241 | 83 ms | — |
| Healthy | 2 | 42 ms | 62 ms | 1,964 | 61 ms | — |
| Healthy | 4 | 44 ms | 68 ms | 1,760 | 67 ms | — |
| Outage | 1 | 2.19 s | 2.67 s | 756 | 2.67 s | 1.32 s |
| Outage | 2 | 2.25 s | 2.79 s | 788 | 2.79 s | 1.27 s |
| Outage | 4 | 2.31 s | 2.74 s | 772 | 2.74 s | 1.30 s |
| Isolation | 1 | 166 ms | 389 ms | 250 | 335 ms | — |
| Isolation | 2 | 54 ms | 336 ms | 278 | 58 ms | — |
| Isolation | 4 | 54 ms | 328 ms | 282 | 57 ms | — |

The table gives the median of three runs for each metric. Healthy and isolation workloads required one request per delivery. The outage workload required two. These numbers describe local HTTP and SQLite behavior under the specified batch workloads.
