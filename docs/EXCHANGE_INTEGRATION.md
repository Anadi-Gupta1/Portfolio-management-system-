# Exchange Integration Guide

## Shark Exchange (Primary Verified Adapter)
- **Official Docs**: https://docs.sharkexchange.in/
- **REST Base URL**: `https://api.sharkexchange.in`
- **Authentication**: HMAC-SHA256 signed headers (`X-API-Key`, `X-Timestamp`, `X-Signature`).
- **Implemented Endpoints**:
  - `POST /v1/order/place-order` (supports `clientOrderId`, `reduceOnly`, and `placeType: POSITION` + `positionId`)
  - `GET /v1/order/open-orders`
  - `GET /v1/order/order-history`
  - `POST /v1/order/delete-order`
  - `GET /v1/wallet/balances`
  - `GET /v1/positions`
- **Unsupported / Unverified Capabilities**: Margin trading (`SupportsMargin: false`).

## Future Exchanges (Prepared / Disabled)
- **Binance**, **Bybit**, and **OKX** are registered with `adapter_status = PREPARED_UNVERIFIED` and `is_enabled = false`. They must not be enabled until official API documentation and account permissions are verified.
