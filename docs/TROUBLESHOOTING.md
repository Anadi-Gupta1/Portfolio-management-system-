# Troubleshooting

| Symptom | Cause | Resolution |
| :--- | :--- | :--- |
| `TRADING_MODE=LIVE requires LIVE_TRADING_ENABLED=true` | Safety guard prevented accidental live trading | Set `TRADING_MODE=DEMO` or `PAPER`, or explicitly enable `LIVE_TRADING_ENABLED=true` after readiness checks |
| Order stuck in `RECONCILIATION_REQUIRED` | Exchange request timed out (`ErrTimeoutUnknown`) | Check exchange order history by `clientOrderId` and run reconciliation worker |
| `INSUFFICIENT_OR_UNSAFE_API_PERMISSIONS` | API key lacks trade permission or has withdrawal enabled | Regenerate API key with Read + Trade only and withdrawals disabled |
