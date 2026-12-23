# ApexSync architecture

The master trades on the exchange. React controls connections, consent, limits, monitoring and reports. Gin handles authenticated API calls and WebSocket sessions. PostgreSQL stores membership, keys, events, jobs, attempts and confirmations. The API process runs the existing listener and execution pool. The separate report worker processes daily summaries.

## Exchange to client

1. The Shark listener parses stream events and reconciles with REST. A cumulative fill contributes only its uncopied delta. Event identity and per-client jobs survive restarts.
2. A client owns its credential and consent. Operators can pause copying and tighten limits. Bounded refresh checks account evidence separately from the event path. Missing or stale evidence prevents submission.
3. Local wakeups signal the queue after commits and completions. Polling covers missed signals. Workers claim leased jobs, wait for exchange capacity and check the current credential revision and eligibility. A submission attempt must be durable before exchange I/O.
4. Uncertain submissions require lookup. An expired claim cannot complete on behalf of a newer lease. Unknown outcomes require investigation when exchange identity is insufficient.
5. Confirmation changes update net managed positions by account, market and symbol. Restored books bound reductions. Fees retain their original currency. See [position limitations](WORKFLOW_ALIGNMENT.md) before using mixed accounts.

## Observability

WebSocket and HTTP access use server-resolved membership. Session latency samples, per-event dispatch spread and device UTC time help diagnose delays. A dispatch timestamp records an attempt. Only exchange evidence can confirm a fill. The daily worker reads completed UTC days and tracks delivery attempts independently of execution.
