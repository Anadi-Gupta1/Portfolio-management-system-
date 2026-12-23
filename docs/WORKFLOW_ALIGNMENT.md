# Workflow alignment

ApexSync remains the application. The comparison used ApexSync 40839c4 and Northstar 2578118. Trades originate on the master exchange. The operator dashboard has no order tickets.

| Area | What changed | Remaining evidence or limitation |
| --- | --- | --- |
| Master identity | Password, recovery, TOTP enrollment and challenge, remote bearer check and membership lookup | Browser and Auth fixtures only. Test enrollment, recovery, expiry and factor loss on a hosted tenant. |
| Client relationship | Existing active profile and membership link by email. Client connects its key. Consent and operator pause are separate. | Provision profiles first. Membership currently selects a single client record per organization. |
| Secret handling | Fresh DEK per envelope, authenticated owner, organization, account, exchange, revision, purpose and format. Serials for replacement. | Format 1 remains readable. No automated KEK rollover or bulk rewrap. |
| Account refresh | Manual and automatic refresh share eight slots. The UI shows freshness and permission states. Persist known USDT balances and revision evidence. | Orders and positions lack a complete periodic cross-exchange snapshot. |
| Evidence | Missing verification blocks submission. Paper adapters simulate validation. | Shark trading, withdrawal restrictions, spendable funds and caller-supplied order identity remain unverified. |
| Replication | Socket.IO and REST listener, cumulative deltas, SQL transaction, per-account jobs and bounded workers | Shark is the only master path. A paced queue and exchange limits contribute to skew. |
| Crash handling | Pre-I/O intent, expiry fencing, recovery lookup, uncertain transport handling, cancellation before submission | Unknown Shark identities require investigation. No forced process kill or network partition test. |
| Positions | Signed weighted-average books, reversals, incremental cumulative confirmations and restore. Reduction checks use managed exposure. | Net book per account, market and symbol. Multiple strategies, hedge mode, manual drift and exact position IDs need further work. |
| Timing | UTC device clock, dispatch times, per-event spread, filtered worker and API session ranks P1 through P100 and P99.9 | Session samples. Incomplete T0–T13 capture, historical range filters, clock offset estimation and skew alerts. |
| Risk | Saved limits, client-only increases, permission restrictions, stop checks, preflight and risk audit | Concurrent aggregate exposure, daily budget reservations and exchange-level slippage need stronger enforcement. |
| Reports | UTC confirmation changes by client, pair, master and period, signed gross P&L, fee currency, CSV, print and daily USDT summaries | Observations of cumulative execution reports. Individual trade IDs, funding, transfers, FX and final economic reconciliation remain open. |
| Notifications | In-app logs plus optional daily Resend and WhatsApp worker with receipts and deduplication | No external sends tested. Provider delivery webhooks and full alert coverage remain open. |
| Performance | Eight isolated batch sizes and a PostgreSQL recovery fixture | See [measurements](PERFORMANCE_BENCHMARKS.md) for scope. |
