# Master trader workflow

| Step | Northstar workflow |
| --- | --- |
| 1. Sign in | Open the authenticated workspace with Supabase. Complete MFA in **Settings** before changing credentials or confirming a trade batch. Demo uses local fixtures. |
| 2. Connect the master | In **Exchange connections**, verify the master Shark futures wallet with the account's authorized API credentials. The separate **Shark live trading** ticket uses this connection for manually confirmed orders when enabled. |
| 3. Add clients | In **Client accounts**, the master adds an account for a registered client member. The client signs in, opens the account, and connects their own Shark credentials. Saving shares read-only wallet status and balances with the workspace master. The owner can rotate, recheck, or remove the connection. |
| 4. Check readiness | The account directory shows simulated participation and Shark wallet status separately. Account details show the Shark check time, margin asset, and reported wallet and margin balances. Trade permission remains unverified. The simulated terminal preflight checks consent, connection, quantity, balance and risk limits. |
| 5. Prepare BUY | In **Trading terminal**, choose the market, order type, sizing and trade group. Select up to 100 accounts, preview each quantity and review blocked targets before confirming. |
| 6. Dispatch | The simulated command creates one durable job per target. Ten workers process independent accounts in parallel and serialize work on the same account. |
| 7. Monitor | **Execution monitor** shows independent fills, rejections and unresolved submissions. The batch shows confirm-click to API response for the current browser navigation, creation to first dispatch, and first-to-latest dispatch spread. Account changes and execution events refresh through the WebSocket and REST fallback. **Latency analytics** shows the past 24 hours with P1 through P100. |
| 8. EXIT | In **Open positions**, prepare EXIT for a specific account, market and trade group. For multiple clients, choose the same market and group in **Trading terminal**, select the accounts and preview. Each simulated order uses that account's remaining managed quantity. |
| 9. Report | **Reports** aggregates fills across the entire selected UTC interval, grouped by client, market, or hour. The range CSV contains all three breakdowns, fees, gains, losses and consolidated realized P&L. Existing daily reports and optional outbound provider configuration are managed separately. |

The simulated batch and reporting workflow requires migration `202612210007_workflow.sql`. Shark wallet snapshots require a configured authenticated workspace and the existing server-side Shark connection key. They are refreshed by the account owner. Shark reports total wallet and margin balances. Trade capacity and order permissions require separate verification. [Shark API reference](https://docs.sharkexchange.in/)

## Live integration milestones

1. Verify wallet checks with an authorized real Shark account. Confirm the venue contract for reading trade permissions, available order capacity, and account status.
2. Verify order attribution and timeout handling against Shark. The published placement response provides the exchange-assigned order ID. A response lost before receipt requires unambiguous evidence before replay.
3. Verify position and fill attribution before dispatching live parallel orders or offering live EXIT for managed positions. Reconcile fills, fees, funding and currencies before consolidating live P&L.

The existing PostgreSQL queue and WebSocket support the simulation workflow. Measure dispatch spread and fill latency under representative loads before changing the transport or job queue.
