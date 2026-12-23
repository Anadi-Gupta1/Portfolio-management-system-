# Parallel dispatch benchmark

Run `go test -v -run TestParallelBatches -count=1 ./internal/execution` from backend. This sample used Go 1.26.12 on macOS arm64, 32 workers, a 16-request exchange semaphore, a 512-job channel and a deterministic adapter with a 12 ms delay. Each batch ran once with race instrumentation off. Each result ID was unique and all expected filled results arrived.

| Clients | Dispatch spread ms | Jobs/s | P50 ms | P95 ms | P99 ms | Goroutines | Allocated KiB |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1 | 0.000 | 72.5 | 13 | 13 | 13 | 34 | 12 |
| 5 | 0.018 | 406.3 | 12 | 12 | 12 | 34 | 11 |
| 10 | 0.089 | 703.7 | 13 | 14 | 14 | 34 | 22 |
| 25 | 13.127 | 971.0 | 13 | 25 | 25 | 34 | 54 |
| 50 | 41.895 | 870.0 | 27 | 29 | 30 | 34 | 103 |
| 100 | 77.419 | 1103.9 | 25 | 27 | 27 | 34 | 205 |
| 250 | 192.639 | 1214.7 | 25 | 26 | 26 | 34 | 517 |
| 500 | 403.190 | 1201.2 | 26 | 26 | 28 | 34 | 1037 |

Spread is the last minus first adapter call timestamp within a batch. Durations start when a worker dequeues its job and include semaphore wait. Throughput includes enqueue through pool shutdown. Allocations use process-wide TotalAlloc differences. Goroutines are sampled after enqueue.

These results exclude the parser, SQL, authentication, credential retrieval, WebSocket delivery, risk queries and exchange networks. The durable service wakes after local commits and job completions. The one-second poll provides a fallback. Claims are bounded by available worker capacity (default 16 per API process). The separate PostgreSQL workflow test took 0.15 seconds in one local run with two eligible clients, including entry, recovery and exit. That duration measures the whole fixture. The worker benchmark cannot predict real distribution latency. Queue depth, CPU, database load, recovery duration and browser delivery timing were not profiled. No simultaneity or production throughput guarantee follows from this sample.

## Master stream interruption

Run `go test -race -v -count=1 -run TestVirtualEnvironment ./internal/trading` from backend. The adapted GitHub fixture uses localhost HTTP and WebSocket endpoints, an in-memory service, 20 workers, 20 exchange slots and a simulated 25–40 ms downstream delay.

| Master event path | Detection ms | Dispatch spread ms | Total through observation ms |
| --- | ---: | ---: | ---: |
| 30 ms stream delay | 32.2 | 1.496 | 78.2 |
| 350 ms delay, disconnect and REST recovery | 1685.0 | 4.487 | 1735.3 |

Each scenario observed 20 filled jobs for 20 distinct accounts and exactly 20 submission requests. One sample per condition. Detection starts before master connection setup. Total includes the test polling interval. These timings do not include PostgreSQL or real exchange traffic.
