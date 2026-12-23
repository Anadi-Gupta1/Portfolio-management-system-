# Exchange Integration Guide

All exchange adapters implement `exchanges.ExchangeAdapter` (`backend/internal/exchanges/adapter.go`). An account's credentials are **never** sent to an adapter belonging to a different exchange.

## 1. Shark Exchange (`shark.go` & `shark_listener.go`)
- **Official Docs**: https://docs.sharkexchange.in/
- **REST Base URL**: `https://api.sharkexchange.in`
- **Socket.IO Stream Base URL**: `wss://fawss-uds.sharkexchange.in/auth-stream/{listenKey}` (Engine.IO v4 / Socket.IO)
- **Authentication**:
  - Headers: `api-key`, `signature`, and `Content-Type: application/json` (for `POST`)
  - `GET` requests: `timestamp` (ms) in query parameters; HMAC-SHA256 hex digest over exact query string
  - `POST` requests: `timestamp` (ms) in compact JSON body; HMAC-SHA256 hex digest over exact JSON body
  - Listen key: `POST /v1/retail/listen-key` with `timestamp` in signed JSON body
- **Documented Socket.IO Events Handled**: `newOrder`, `orderFilled`, `orderPartiallyFilled`, `orderCancelled`, `orderFailed`, `updateOrder`, `newTrade`, `newPosition`, `updatePosition`, `closePosition`, `sessionExpired`
- The adapter advertises Spot, Futures, Market, Limit and Reduce-Only. Those flags describe implementation paths. Product access and sizing rules require exchange verification.
- A signed open-orders response establishes read access only. Trading permission, disabled withdrawals and available funds require separate evidence. Caller-chosen order identifiers remain unverified. The adapter reports `SupportsClientOrderID=false`. **LIVE Shark copying stays blocked.**
- Only Shark has a master listener. The other adapters below do not add master feeds. PAPER submissions go to a mock. A configured listener can still connect to the master exchange.
- Before a pilot, verify key scopes, available balance, symbol precision, position mode, partial fills, reconnect backfill and independent order lookup after an ambiguous response. Preserve unresolved attempts for investigation.

## 2. Binance Spot (`binance.go`)
- **Official Docs**: https://developers.binance.com/docs/binance-spot-api-docs/rest-api
- **REST Base URL**: `https://api.binance.com`
- **Authentication**: HMAC-SHA256 signed query (`X-MBX-APIKEY` + `signature`).
- **Withdrawal Check**: Queries `GET /sapi/v1/account/apiRestrictions` and rejects keys with `enableWithdrawals: true`.
- **Capabilities**: Spot only (`SupportsFutures: false`; USD-M Futures requires a separate `fapi.binance.com` adapter).

## 3. Bybit V5 (`bybit.go`)
- **Official Docs**: https://bybit-exchange.github.io/docs/v5/intro
- **REST Base URL**: `https://api.bybit.com`
- **Authentication**: HMAC-SHA256 (`X-BAPI-API-KEY`, `X-BAPI-TIMESTAMP`, `X-BAPI-RECV-WINDOW`, `X-BAPI-SIGN`).
- **Withdrawal Check**: Queries `GET /v5/user/query-api` and rejects keys containing `Withdraw` wallet permission.
- **Capabilities**: Spot & Linear Futures, Reduce-Only, `orderLinkId`.

## 4. OKX V5 (`okx.go`)
- **Official Docs**: https://www.okx.com/docs-v5/en/
- **REST Base URL**: `https://www.okx.com`
- **Authentication**: HMAC-SHA256 Base64 (`OK-ACCESS-KEY`, `OK-ACCESS-SIGN`, `OK-ACCESS-TIMESTAMP`, `OK-ACCESS-PASSPHRASE`).
- **Withdrawal Check**: Queries `GET /api/v5/account/config` and rejects keys whose `perm` includes `withdraw`.
- **Capabilities**: Spot & Swap Futures, Reduce-Only, `clOrdId`.

> **Unverified Live Status**: Adapters are implemented against official REST specifications and include `httptest` unit tests, but have **not** been executed against live exchange accounts or verified for third-party delegated access permissions in this environment. Keep `LIVE_TRADING_ENABLED=false` until verified.
