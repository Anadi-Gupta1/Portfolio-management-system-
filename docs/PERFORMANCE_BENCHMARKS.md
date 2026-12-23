# Performance Benchmarks

- **Benchmark Suite:** `BenchmarkDispatchCopyExecution_Clients` in [enhancements_test.go](file:///d:/code/portfolio%20management%20platform/backend/internal/trading/enhancements_test.go) covers 1, 10, 50, and 100 client accounts.
- **Execution Status:** **NOT RUN** on this Windows host because `go test -bench` is blocked by Windows Application Control on `C:\Program Files\Go\pkg\tool\windows_amd64\compile.exe`.
- **Architecture Notes:**
  - `WorkerPool` uses bounded goroutines (`WORKER_POOL_SIZE`, default 16) and per-exchange semaphores (`MAX_CONCURRENCY_PER_EXCHANGE`, default 8).
  - Distribution skew (`distribution_skew_ms`) is measured server-side in `ComputeLatencyPercentiles` as `max(api_submission_ms) - min(api_submission_ms)` per `master_trade_id`.
