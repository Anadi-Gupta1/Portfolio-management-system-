# System Architecture

## 1. Architectural Style

The platform is built as a **modular monolith** in Go with clean internal package boundaries, backed by **Supabase PostgreSQL**, and paired with a **React + Vite + TypeScript** single-page application.

This avoids premature microservice complexity while preserving strict domain boundaries so high-throughput modules (such as `execution` or `reconciliation`) can be extracted into standalone services if scale demands.

## 2. Logical Components

```
+-------------------------------------------------------------------+
|                   REACT + VITE + TYPESCRIPT SPA                   |
|  Master Terminal | Client Portal | Live Monitor | Risk | PnL      |
+---------------------------------+---------------------------------+
                                  | HTTPS REST (/api/v1) + WSS (/ws)
                                  v
+-------------------------------------------------------------------+
|                        GO / GIN API GATEWAY                       |
|  RequestID | Logging | CORS | RateLimit | Auth (JWT) | RBAC      |
+---------------------------------+---------------------------------+
                                  |
         +------------------------+------------------------+
         v                        v                        v
+-----------------+    +--------------------+    +-----------------+
| Orchestration   |    | Risk Management    |    | PnL & Reporting |
| Engine          |--->| Engine             |    | Engine          |
+--------+--------+    +--------------------+    +-----------------+
         | Atomic DB Tx (master_trade_commands + execution_jobs + outbox)
         v
+-------------------------------------------------------------------+
|                DURABLE POSTGRESQL JOB QUEUE (FOR UPDATE SKIP LOCKED) |
+---------------------------------+---------------------------------+
                                  |
                                  v
+-------------------------------------------------------------------+
|                 BOUNDED PARALLEL WORKER POOL                      |
|  Per-Exchange Semaphores | Per-Account Locks | Circuit Breakers   |
+--------+------------------------+------------------------+--------+
         |                        |                        |
         v                        v                        v
+-----------------+    +--------------------+    +-----------------+
| Shark Exchange  |    | Paper / Mock       |    | Future Adapters |
| Adapter         |    | Adapter            |    | (Binance/Bybit) |
+-----------------+    +--------------------+    +-----------------+
```

## 3. Core Design Invariants

1. **Trade Distribution != Exchange Execution**: Parallel submission dispatches jobs concurrently, but each exchange account has independent fill times, prices, and error states.
2. **Idempotency & Safe Retries**: Every execution job carries a deterministic `idempotency_key` and `client_order_id`. Uncertain timeouts transition to `UNKNOWN` / `RECONCILIATION_REQUIRED` and query the exchange before any retry.
3. **Decimal-Safe Precision**: All financial quantities, prices, fees, and P&L values use `NUMERIC(28, 10)` in PostgreSQL and string-backed decimal math in Go and TypeScript.
4. **Least-Privilege Multi-Tenancy**: Organization and client ownership are enforced in both Go authorization middleware and PostgreSQL Row Level Security (RLS).
5. **Defense in Depth**: Exchange API secrets are encrypted with AES-256-GCM envelope encryption, never logged, and never returned to the frontend after creation.
