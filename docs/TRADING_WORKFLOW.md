# Master Trade Copy Workflow (SharkExchange)

ApexSync is **not** a manual trading terminal. The Master Trader places trades directly on the official **SharkExchange** web/mobile app.

1. **Master Exchange Connection**: Master connects a read-only SharkExchange API key & secret (`POST /api/v1/master/connection`). Credentials are validated against SharkExchange, encrypted with AES-256-GCM, and persisted separately from client accounts.
2. **Master Trade Detection**: `SharkMasterListener` obtains a `listenKey` (`POST /v1/retail/listen-key`), subscribes to `wss://fawss-uds.sharkexchange.in/auth-stream`, and runs periodic REST reconciliation (`GET /v1/order/open-orders` and `GET /v1/order/order-history`) with a durable cursor.
3. **Deduplication & Incremental Partial Fills**: Events are deduplicated by `shark:<orderId>:<status>:<filledQty>`. Under `ON_FILL` (default), partial fills replicate only the incremental delta (`filledQty - alreadyCopiedQty`).
4. **Same-Exchange Eligibility & Risk Validation**: Only client accounts connected to `shark` with `automated_trading_enabled = true` and passing `risk.Validate` are eligible. Non-Shark accounts are rejected.
5. **Parallel Client Execution**: Each eligible client job is executed concurrently via the bounded `WorkerPool` using **that client's own** decrypted SharkExchange API credentials (never the Master's API credentials).
6. **Exit / Close Handling**: Master `reduceOnly` / position-close events propagate `EXIT` semantics to matching client positions.
