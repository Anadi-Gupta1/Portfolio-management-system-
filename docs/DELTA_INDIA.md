# Delta Exchange India clients

Shark remains the only master. A Delta client receives supported futures events through the existing risk checks, durable execution jobs, worker pool and reconciliation path. The master command retains its original exchange and symbol. The account determines each job's destination.

## Setup

1. On a database already at 015, apply only [016](../supabase/migrations/016_delta_india.sql). It adds the exchange and its capabilities without adding tables. For a fresh installation follow [deployment](DEPLOYMENT.md).
2. Use PAPER mode with live execution disabled. Follow the existing Supabase membership and MFA setup. Sign in as the master, open Client Accounts, add a client and select Delta Exchange India. Link the email belonging to the client member.
3. As the client owner, open Client Accounts and select Connect API. **Test wallet access** makes a signed request to the India USD wallet through the backend. It requires network access from the backend and an allowed IP where applicable. It does not save the credentials, place orders or authorize copying. Keep withdrawals disabled. Use only a trusted deployment over TLS.
4. For simulated copying, leave both fields blank and select **Set up paper client**. This saves a simulated identifier. Review risk limits and grant copy consent. The paper balance is simulated even after a successful wallet check. Paper mode can still listen to the configured Shark master.
5. Check the monitor and client ledger for the destination symbol. An invalid contract size or unsupported product excludes that client. Review RISK_BLOCKED audit events for details.

## Supported linear perpetual contracts

| Shark | Delta India | Units per contract | Price tick in USD |
| --- | --- | ---: | ---: |
| BTC/USDT | [BTCUSD](https://api.india.delta.exchange/v2/products/BTCUSD) | 0.001 BTC | 0.5 |
| ETH/USDT | [ETHUSD](https://api.india.delta.exchange/v2/products/ETHUSD) | 0.01 ETH | 0.05 |
| SOL/USDT | [SOLUSD](https://api.india.delta.exchange/v2/products/SOLUSD) | 1 SOL | 0.0001 |

The adapter checks product metadata and converts base units to whole contracts. Paper limits assume equal numerical USD and USDT prices. Delta account risk values use USD in the existing numeric fields. USD totals are separate. Scheduled USDT summaries exclude Delta. Spot, options and other pairs are excluded.

## Qualification

Live Delta order dispatch and submission are blocked even when global live mode is enabled. Before release, establish exchange-backed trade and withdrawal permission evidence, a USD/USDT pricing and divergence policy, and controlled account tests for submissions, partial fills, cancellation, timeout recovery and position matching. A successful wallet request alone leaves permissions unverified. See the [Delta India API reference](https://docs.delta.exchange/).

## Local verification

- The HTTP fixture checks signed wallet, limit exit, ambiguous submission, recovery by client order ID, partial fills, wrong order identity, open orders, short positions and cancellation.
- Contract tests cover three mappings, unsupported pairs, spot, tick mismatch, nonpositive, fractional and oversized quantities.
- The temporary PostgreSQL workflow checks a Shark master, two consenting Shark clients, a Delta India client and an excluded client. It checks duplicate suppression, six attempts, persisted exchange and symbol, positions after restart, exit and reporting.
- The browser fixture checks that the wallet action clears its secret and paper setup sends simulated credentials.

These fixtures do not authenticate an exchange account or submit real orders.
