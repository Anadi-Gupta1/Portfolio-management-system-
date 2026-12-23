# ApexSync Platform — Engineering Handbook & System Documentation

**Branch:** `abhigyan6/apexsync-enhancements`  
**Platform:** Multi-Client Automated Crypto Copy-Trading Platform  
**Trading Modes:** `DEMO` (simulated) · `PAPER` (sandbox) · `LIVE` (`LIVE_TRADING_ENABLED=false` by default)

---

## 1. System Architecture

ApexSync is an **exchange-driven, multi-tenant copy-trading platform**. The Master Trader places trades directly on the exchange's official UI/app (e.g., SharkExchange). ApexSync listens to the Master's authenticated private stream, normalizes and persists events durably in PostgreSQL, validates every client account independently, and dispatches parallel client orders through each client's own encrypted API credentials.

```mermaid
flowchart TB
    subgraph External["External Systems"]
        MasterUI["Master Trader\n(Official SharkExchange UI)"]
        Shark["SharkExchange\n(REST API + Socket.IO /auth-stream)"]
        Supa["Supabase Auth\n(JWT + TOTP AAL2 MFA)"]
        Providers["Email (Resend) &\nWhatsApp Cloud API"]
    end

    subgraph Backend["ApexSync Go Backend (Gin + pgx/v5)"]
        Auth["middleware.Auth\n+ RequireAAL2"]
        Mgr["ListenerManager\n(Per-Org SharkMasterListener)"]
        Svc["trading.Service\n(Sizing, Sync, P&L, Reports)"]
        Risk["risk.Validate\n(Per-Account Gate)"]
        Pool["execution.WorkerPool\n(Bounded Workers + Per-Exch Semaphores)"]
        Adapters["Exchange Adapters\n(Shark, Binance, Bybit, OKX, Mock)"]
        Notif["notifications.Service\n(Async Non-Blocking)"]
        Hub["websocket.Hub\n(/ws Real-Time Push)"]
    end

    subgraph Data["PostgreSQL 15+/18 (Supabase RLS, Migrations 001–011)"]
        DB[("Organizations, Accounts,\nAAD Credentials, Master Events,\nExecution Jobs, Attempts,\nPositions, Latency, Audit")]
    end

    subgraph Frontend["React 18 + Vite + TypeScript Dashboard"]
        UI["Master Copy Monitor · Clients · Exchanges\nPositions · Latency P1–P100 · P&L · Risk"]
    end

    MasterUI -->|"1. Places Order / Exit"| Shark
    Shark -->|"2. Socket.IO Event / REST Fallback"| Mgr
    Mgr -->|"3. Persist & Deduplicate"| DB
    Mgr -->|"4. DetectedMasterEvent"| Svc
    Svc -->|"5. Validate Each Client"| Risk
    Svc -->|"6. Persist Copy Command & Jobs"| DB
    DB -->|"7. FOR UPDATE SKIP LOCKED + 30s Lease"| Pool
    Pool -->|"8. PlaceOrder / CancelOrder / Reconcile"| Adapters
    Adapters <-->|"9. Signed HTTPS"| Shark
    Pool -->|"10. JobResult & AttemptRecord"| Svc
    Svc -->|"11. Update Positions & Latency"| DB
    Svc -->|"12. Async Alert"| Notif --> Providers
    Svc -->|"13. Broadcast"| Hub --> UI
    UI <-->|"REST + AAL2 JWT"| Auth --> Svc
    Auth <--> Supa
```

### Technology Stack
- **Backend (`backend/`):** Go `1.23+`, Gin (`github.com/gin-gonic/gin`), `pgx/v5`, `gorilla/websocket`, `shopspring/decimal`, `golang-jwt/jwt/v5`, `slog` structured JSON logging.
- **Database (`supabase/migrations/`):** PostgreSQL 15+/18 with `NUMERIC(28,10)` financial precision, Row Level Security (`WithTenantTx`), `SECURITY DEFINER` bootstrap/claiming functions, and migrations `001`–`011`.
- **Frontend (`frontend/`):** React 18, TypeScript, Vite, Tailwind CSS, Zustand, TanStack Query, React Hook Form + Zod, Recharts, Lucide Icons.

---

## 2. Data Flow Diagrams (DFD)

### 2.1 DFD Level 0 — Context Diagram

```mermaid
flowchart LR
    M(["Master Trader\n(External)"]) -->|"Trade on Exchange UI\n& Master Config"| SYS[["ApexSync\nCopy-Trading Platform"]]
    C(["Client User\n(External)"]) -->|"Authorization, API Keys,\nSync & Reports"| SYS
    SYS -->|"Live Executions,\nPositions, P&L, Alerts"| M
    SYS -->|"Account Status, Executions,\nP&L, Notifications"| C
    EX(["SharkExchange\n(External)"]) <-->|"Socket.IO Events,\nSigned REST Orders/Cancels"| SYS
    SA(["Supabase Auth\n(External)"]) <-->|"JWT & AAL2 Verification"| SYS
```

### 2.2 DFD Level 1 — Core Subsystems & Data Stores

```mermaid
flowchart TB
    M(["Master Trader"]) -->|"Connect Master / Policy"| P1(["1.0 Auth & Account\nManagement"])
    C(["Client User"]) -->|"Authorize / Rotate Keys"| P1
    P1 -->|"Encrypted AAD Envelope"| D2[("D2: encrypted_exchange_credentials\n& client_accounts")]

    EX(["SharkExchange"]) -->|"Socket.IO / REST Orders"| P2(["2.0 Master Listener\n& Normalization"])
    P2 -->|"Persist & Deduplicate"| D1[("D1: master_detected_events\n& master_order_copy_state")]
    P2 -->|"Normalized Delta / Cancel"| P3(["3.0 Replication &\nRisk Engine"])

    D2 -->|"Account State, Limits, Sync"| P3
    P3 -->|"Persist Jobs (QUEUED)"| D3[("D3: master_trade_commands,\nexecution_jobs & attempts")]

    D3 -->|"Claim (SKIP LOCKED)"| P4(["4.0 Parallel Worker Pool\n& Reconciliation"])
    D2 -->|"Decrypt Creds (Worker Only)"| P4
    P4 <-->|"Signed PlaceOrder / Cancel / Status"| EX
    P4 -->|"Update Job Lifecycle & Attempts"| D3
    P4 -->|"Fill Results"| P5(["5.0 Position, P&L,\nLatency & Alerts"])

    P5 -->|"Persist Fills, Positions, Metrics"| D4[("D4: managed_positions,\nlatency_metrics, notifications")]
    D4 -->|"WS Push & REST Reports"| M
    D4 -->|"Scoped Client Views"| C
```

---

## 3. End-to-End Trading & Synchronization Workflow

```mermaid
sequenceDiagram
    autonumber
    participant M as Master Trader (Shark UI)
    participant S as SharkExchange
    participant L as SharkMasterListener
    participant DB as PostgreSQL (RLS)
    participant T as trading.Service
    participant W as execution.WorkerPool
    participant C as Client Exchange API

    M->>S: Place BUY / SELL / EXIT order
    S-->>L: Socket.IO 42/auth-stream/{key},["orderFilled", ...]
    L->>L: Normalize symbol, marketType, orderType, limitPrice
    L->>DB: ComputeDeltaAndPersistMasterEvent (dedup + delta + cursor)
    DB-->>L: shouldDispatch = true, deltaCopyQty
    L->>T: HandleDetectedMasterEvent(evt)
    alt evt.CancelRemaining == true (ON_ACCEPT cancel)
        T->>C: CancelOrder (runs even if Auto-Copy OFF / Emergency Stop ON)
    else New / Incremental Fill
        T->>T: risk.Validate per client (permissions, sync age, balance, limits)
        T->>DB: PersistCopyCommandAndJobs (deterministic SHA1 IDs, QUEUED)
        DB->>W: app_claim_queued_execution_jobs (FOR UPDATE SKIP LOCKED)
        W->>W: Revalidate CopyAuthorized & EmergencyStop
        W->>C: PlaceOrder (ClientOrderID, MarginAsset, Price)
        C-->>W: OrderResponse (or ErrTimeoutUnknown -> reconcileOnly)
        W->>DB: RecordExecutionAttempt + UpdateExecutionJobLifecycle
        W->>T: handleJobResult -> PositionBook + Latency + WS Broadcast
    end
```

### Replication Policies
- **`ON_FILL` (default):** Copies only confirmed incremental fill deltas (`FilledQty - PreviousCopiedQty`), preventing double-copying across partial fills (`newOrder` -> `orderPartiallyFilled` -> `newTrade` -> `orderFilled`).
- **`ON_ACCEPT`:** Copies the full order quantity when `ACCEPTED`; if the Master cancels before full fill (`CancelRemaining = true`), `propagateMasterCancellation` cancels outstanding client orders on the exchange.

---

## 4. Execution Job State Machine & Crash Recovery

```mermaid
stateDiagram-v2
    [*] --> QUEUED: PersistCopyCommandAndJobs
    QUEUED --> CLAIMED: app_claim_queued_execution_jobs (30s lease)
    CLAIMED --> SUBMITTING: Worker acquires exchange semaphore
    SUBMITTING --> ACCEPTED: Exchange accepts (unfilled)
    SUBMITTING --> PARTIALLY_FILLED: Partial fill returned
    SUBMITTING --> FILLED: Full fill confirmed
    SUBMITTING --> REJECTED: Exchange rejected (no retry)
    SUBMITTING --> FAILED: Rate limit / transient error (retry w/ backoff)
    SUBMITTING --> RECONCILIATION_REQUIRED: Timeout / Ambiguous / Expired lease

    ACCEPTED --> PARTIALLY_FILLED: Fill update
    ACCEPTED --> FILLED: Final fill
    ACCEPTED --> CANCEL_PENDING: Master ON_ACCEPT cancel
    PARTIALLY_FILLED --> FILLED: Remaining filled
    PARTIALLY_FILLED --> CANCEL_PENDING: Master ON_ACCEPT cancel

    CANCEL_PENDING --> CANCELLED: Exchange CancelOrder ACK
    CANCEL_PENDING --> FILLED: Filled before cancel
    CANCEL_PENDING --> RECONCILIATION_REQUIRED: Cancel / status lookup failed

    FAILED --> CLAIMED: Retry claim (attempt < max_attempts)
    RECONCILIATION_REQUIRED --> ACCEPTED: reconcileOnly (GetOrderStatus)
    RECONCILIATION_REQUIRED --> FILLED: reconcileOnly confirmed fill
    RECONCILIATION_REQUIRED --> CANCELLED: reconcileOnly confirmed cancel
```

---

## 5. Features, Roles & Operator/Client Actions

| Role | Key Capabilities & Endpoints |
|---|---|
| **Master Trader** (`master_trader`) | Connect/test/revoke Master SharkExchange read-only API (`POST /api/v1/master/connection`, `/test`, `/revoke`), toggle Auto-Copy & policy (`POST /api/v1/master/automation`), trigger REST reconciliation (`POST /api/v1/master/reconcile`), onboard clients (`POST /api/v1/clients`), connect/verify client permissions (`POST /api/v1/accounts/:id/connect`, `/verify-permissions`), update risk limits (`PUT /api/v1/accounts/:id/risk`), trigger Emergency Stop (`POST /api/v1/trading/emergency-stop`), view copy monitor, latency P1–P100, P&L reports, and audit logs. |
| **Client** (`client`) | Authenticate independently, grant or revoke copy-trading authorization (`POST /api/v1/accounts/:id/authorize`, `/revoke-authorization`), rotate their own API credentials (`POST /api/v1/accounts/:id/rotate-credentials`), trigger manual account sync (`POST /api/v1/accounts/:id/sync`), pause/resume automated trading (`POST /api/v1/accounts/:id/toggle-automation`), revoke API keys (`POST /api/v1/accounts/:id/revoke`), and view their own executions, positions, and P&L. |
| **Platform Admin** (`platform_admin`) | Organization-level oversight, emergency stop control, permission verification, and audit access (never sees plaintext API secrets). |

### Security & AAD Envelope Encryption Flow

```mermaid
flowchart LR
    Plain["Plaintext APIKey + APISecret"] -->|"Random 32B DEK\n+ 12B Nonce"| SealData["AES-256-GCM Seal\nAAD = v2|org|acct|owner|exch|rev|purpose"]
    KEK["Master KEK (32B)"] -->|"12B Nonce + AAD"| WrapDEK["Wrap DEK (AES-256-GCM)"]
    SealData --> Store[("encrypted_exchange_credentials\nciphertext_blob, encrypted_dek, nonce")]
    WrapDEK --> Store
```

- **Supabase Auth + AAL2 MFA ([middleware.go](file:///d:/code/portfolio%20management%20platform/backend/internal/middleware/middleware.go)):** Validates JWTs locally or via Supabase `/auth/v1/user` (`verifyWithSupabaseServer`). `RequireAAL2(cfg)` enforces `aal2` on all sensitive credential, authorization, risk, and master endpoints in `PAPER`/`LIVE`/production. Local `POST /api/v1/auth/login` is disabled (`403 AUTH_DISABLED`) in `production` and `LIVE` mode.

---

## 6. Core Backend Logic & Module Reference

1. **Master Stream & Normalization ([shark_listener.go](file:///d:/code/portfolio%20management%20platform/backend/internal/listener/shark_listener.go), [manager.go](file:///d:/code/portfolio%20management%20platform/backend/internal/listener/manager.go))**
   - `ListenerManager` isolates independent `SharkMasterListener` instances by `(organizationID, masterConnectionID)`.
   - Connects to Engine.IO v4 `/socket.io/?EIO=4&transport=websocket`, sends `40/auth-stream/{listenKey},`, enforces exact namespace ACK, renews listen keys via `PUT /v1/retail/listen-key`, and recovers missed orders via REST reconciliation.
   - `parseAndIngestTradeEvent` correlates `newTrade` with `orderMetaCache` / REST snapshots to preserve `OrderType`, `LimitPrice`, `MarketType`, `PositionSide`, and `ReduceOnly`. Unknown market types and missing `positionSide` values are explicitly rejected rather than guessed.

2. **Durable Execution & Crash Recovery ([postgres.go](file:///d:/code/portfolio%20management%20platform/backend/internal/repository/postgres.go), [worker.go](file:///d:/code/portfolio%20management%20platform/backend/internal/execution/worker.go), [statemachine.go](file:///d:/code/portfolio%20management%20platform/backend/internal/execution/statemachine.go))**
   - `dispatchCopyExecution` generates deterministic `uuid.NewSHA1` IDs for `master_trade_commands` and `execution_jobs`, persisting them in PostgreSQL before any worker claims them.
   - `runDurableJobRecoveryLoop` (and standalone [worker/main.go](file:///d:/code/portfolio%20management%20platform/backend/cmd/worker/main.go)) claims `QUEUED`/retryable jobs via `app_claim_queued_execution_jobs` (`FOR UPDATE SKIP LOCKED`, 30s lease) and expired/ambiguous jobs via `app_claim_reconcilable_execution_jobs`.
   - `WorkerPool.executeOne` blocks expired leases and routes `RECONCILIATION_REQUIRED` / `ErrTimeoutUnknown` to `reconcileOnly` (`GetOrderStatus`), never blindly resubmitting `PlaceOrder`. Every attempt is recorded in `execution_attempts`.

3. **Risk Engine & Account Sync ([risk/engine.go](file:///d:/code/portfolio%20management%20platform/backend/internal/risk/engine.go), [sync.go](file:///d:/code/portfolio%20management%20platform/backend/internal/trading/sync.go))**
   - `risk.Validate` checks global/org emergency stop, exchange health/pause, account status, `CopyAuthorized`, `PermissionStatus == "READ_TRADE"`, `WithdrawalDisabled`, `PermissionEvidenceStatus == "VERIFIED"`, `MaxSyncAgeSeconds`, `MinAvailableBalanceUSDT`, `MaxQtyPerTrade`, `MaxOrderValueUSDT`, `MaxOpenExposureUSDT`, `MaxDailyLossUSDT`, `MaxLeverage`, and allowed symbols/exchanges/market types.
   - Reduce-only / `EXIT` orders bypass entry exposure caps so risk reduction is never blocked.

4. **P&L, Latency P1–P100 & Notifications ([pnl/calculator.go](file:///d:/code/portfolio%20management%20platform/backend/internal/pnl/calculator.go), [latency.go](file:///d:/code/portfolio%20management%20platform/backend/internal/trading/latency.go), [reports.go](file:///d:/code/portfolio%20management%20platform/backend/internal/trading/reports.go), [notifications/service.go](file:///d:/code/portfolio%20management%20platform/backend/internal/notifications/service.go))**
   - `PositionBook.ApplyFill` computes weighted-average entry prices, realized/unrealized P&L, and cumulative fees using exact `decimal.Decimal`.
   - `ComputeLatencyPercentiles` computes `P1`–`P100`, `min`, `max`, `mean`, `median`, `p90`, `p95`, `p99`, `p99_9`, and `distribution_skew_ms` (`GET /api/v1/latency/percentiles`).
   - `GeneratePnLReport` & `FormatPnLReportCSV` provide time-range and grouped P&L summaries (`GET /api/v1/reports/pnl`, `/reports/pnl/csv`).
   - `notifications.Service` dispatches non-blocking `IN_APP`, Resend `EMAIL`, and Meta `WHATSAPP` alerts with `(orgID, dedupKey, channel)` deduplication.

---

## 7. Database Schema & Migrations (`001`–`011`)

Located in [supabase/migrations](file:///d:/code/portfolio%20management%20platform/supabase/migrations):
- `001`–`004`: Core tenant schema (`organizations`, `profiles`, `clients`, `client_accounts`, `encrypted_exchange_credentials`, `master_trade_commands`, `execution_jobs`, `execution_attempts`, `managed_positions`, `latency_metrics`, `audit_logs`, `emergency_stop_events`), RLS policies, indexes/functions, and exchange seeds.
- `005`–`007`: `master_exchange_connections`, `master_listener_cursors`, `master_detected_events`, `master_order_copy_state`, and `app_list_active_master_connections()`.
- `008`–`009`: `SOCKET_IO` source-channel alignment, `UNKNOWN` permission status, `master_positions`, worker lease columns (`lease_expires_at`, `claimed_at`), `execution_attempts` extensions, and recoverable `master_detected_events` retry/backoff columns.
- `010`–`011`: Client authorization & 11-state `sync_status`, AAD credential revision metadata, `permission_evidence_status`, T0–T13 latency columns, `notification_deliveries`, `risk_decision_logs`, `financial_report_snapshots`, and `SECURITY DEFINER` `app_claim_queued_execution_jobs` / `app_claim_reconcilable_execution_jobs`.

---

## 8. Tests & Verified Results

All checks below were executed on branch `abhigyan6/apexsync-enhancements` inside WSL Ubuntu (`go1.23.6` / `go1.25.0`, `PostgreSQL 18.7`) and Windows (`Node v26.13.1`):

### Backend & Database Checks
| Check | Command | Result |
|---|---|---|
| **Formatting** | `gofmt -l .` | **PASSED** (0 unformatted files) |
| **Static Analysis** | `go vet ./...` | **PASSED** |
| **Race Detector & Unit/Integration Suite** | `go test -race -count=1 ./...` | **PASSED** (`exchanges`, `execution`, `listener`, `notifications`, `pnl`, `risk`, `security`, `trading` — 0 races) |
| **Binary Builds** | `go build -o /tmp/api ./cmd/api && go build -o /tmp/worker ./cmd/worker` | **PASSED** |
| **Clean DB Migrations** | `psql ... -v ON_ERROR_STOP=1 -f supabase/migrations/001..011.sql` | **PASSED** (`ALL_11_MIGRATIONS_OK 11`) |

### Frontend Checks
| Check | Command | Result |
|---|---|---|
| **TypeScript Lint** | `npm run lint` (`tsc --noEmit`) | **PASSED** |
| **Unit & Integration Tests** | `npm run test` (`vitest run`) | **PASSED** (`4/4` tests in `src/test/app.test.tsx`) |
| **Production Build** | `npm run build` (`tsc -b && vite build`) | **PASSED** (`dist/` built in `7.10s`) |

### Measured Latency & Virtual Environment Simulations
1. **In-Memory Dispatch Benchmark (`BenchmarkDispatchCopyExecution_Clients`):**
   - `1 client`: `0.1119 ms` (`0.000112 s`)
   - `10 clients`: `0.1469 ms` (`0.000147 s`)
   - `50 clients`: `0.3433 ms` (`0.000343 s`)
   - `100 clients`: `0.7298 ms` (`0.000730 s`)
2. **Virtual Environment — Master Network Simulation (`TestVirtualEnvironment_MasterNetworkConditions`, 20 uniform server-dispatched clients):**
   - **Healthy Master Network (`30 ms` stream):** Master Detect = `35.92 ms` (`0.0359 s`), Server Dispatch P50 = `42 ms` (`0.0420 s`), Max = `53 ms` (`0.0530 s`), Skew = `23 ms` (`0.0230 s`), Total End-to-End = **`104.82 ms` (`0.1048 s`)**, `20/20 FILLED`, `0` duplicates.
   - **Degraded Master Network (`350 ms` ping + WS Drop → REST Fallback):** Master Detect = `1682.87 ms` (`1.6829 s`), Server Dispatch P50 = `38 ms` (`0.0380 s`), Max = `48 ms` (`0.0480 s`), Skew = `19 ms` (`0.0190 s`), Total End-to-End = **`1741.76 ms` (`1.7418 s`)**, `20/20 FILLED`, `0` duplicates.

> **Live Trading Note:** All exchange tests above ran against local HTTP/Socket.IO contract mocks. Before setting `LIVE_TRADING_ENABLED=true`, complete authorized SharkExchange sandbox/micro-capital acceptance testing.
