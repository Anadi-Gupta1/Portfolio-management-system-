# Trading Workflow (BUY / SELL / EXIT)

1. **Pre-Trade Validation & Preview**: Master Trader selects exchange, market type, pair, side, order type, quantity, and target accounts. `/api/v1/trading/preview` computes each account's sizing (`FIXED_QUANTITY`, `MASTER_MULTIPLIER`, or `ALLOCATION_PERCENTAGE`) and runs all 19+ risk checks.
2. **Atomic Command Creation**: `/api/v1/trading/execute` verifies `idempotency_key`, persists `master_trade_commands` and `execution_jobs`, and enqueues eligible jobs into the bounded `WorkerPool`.
3. **Parallel Dispatch**: Workers acquire per-exchange semaphores and submit orders concurrently with `clientOrderId`.
4. **Timeout Reconciliation**: If an exchange request times out (`ErrTimeoutUnknown`), the worker queries `GetOrderStatus` before any retry—never blindly retrying uncertain orders.
5. **Controlled EXIT**: `EXIT` targets only `managed_positions` belonging to the specified `strategy_group_id` and submits `reduceOnly` closing orders. Unrelated client positions are never touched.
