# Shark Exchange account verification

Northstar now includes `backend/cmd/sharkctl`, a separate operator tool targeting the documented Shark production API. The authenticated app supports a separate Shark live ticket. Simulation workers never use the private Shark client.

| Command | Exchange behavior |
| --- | --- |
| `probe -margin-asset <margin asset>` | Signed read of the futures wallet. Prints whether the wallet response was authenticated and omits balances. |
| `lookup -id <Shark client order ID>` | Signed read of a known order. |
| `place` | Sends one explicitly confirmed MARKET or LIMIT order with the contract, side, quantity and margin asset selected by the operator. The limit price is required for LIMIT. |
| `recover -attempt <journal path>` | Looks up a previously acknowledged order, or scans open orders and order history for candidates after a submission with no acknowledgement. This command only reads. |

Use the official API origin by default. A separately approved HTTPS test origin can be selected with `-origin` on every command for that environment. Inject `SHARK_API_KEY` and `SHARK_API_SECRET` through the shell's secret manager or a secure runtime. Keep those values out of command arguments, source, and documentation. The credentials are scoped to the chosen origin and are never forwarded through redirects.

Start with a read-only probe from `backend`.

```sh
go run ./cmd/sharkctl probe -margin-asset '<your futures margin asset>'
```

If an exact test order has been authorized, `place` requires `-confirm-submit` and a new `-attempt` path. It writes a mode-0600 journal with the order details and UNKNOWN state before performing the POST. The acknowledgement stores the Shark client order ID. Running the same attempt again does not issue a second POST. The operator should keep and reuse that attempt path for the entire investigation.

On timeout, use `recover` with the original journal and the same Shark account and origin. Without the exchange ID, it returns possible matching orders from the first page of each lookup in the attempt's time window. This is evidence for operator review. It does not infer which candidate belongs to the attempt, clear UNKNOWN, or submit another order. Shark documents a returned `clientOrderId` on placement and its use on lookup. The public submission documentation does not establish an idempotency field that the caller can send and later use to identify a response lost before receipt. [Official Shark API reference](https://docs.sharkexchange.in/)

## Current evidence

The signed transport and journal paths are verified with local HTTP fixtures. Tests cover exact wire quantities, HMAC request signing, credential-free public data, receipt decoding, lookup, timeout classification, and rejection of a second submission through the same journal. Authenticated requests have not been exercised against Shark because no account or approved sandbox credentials were available. Production payload compatibility, key permissions, exchange-side order acceptance and ambiguous-order reconciliation require a controlled account test. Multi-client live routing and custody remain separate work.

## Dashboard connection

For a deployed paper workspace, apply migration `202612210005_shark_connections.sql` through the normal migration workflow. Generate a dedicated 32-byte encryption key and inject its standard base64 encoding as server-only `SHARK_CONNECTION_KEY` through the deployment's secret manager. Back up that key separately and keep it stable across restarts and replicas. Without it, the dashboard offers no credential submission. Use a trusted HTTPS app origin for hosted access.

1. Sign in as the paper workspace master and complete MFA in **Settings**.
2. Open **Exchange connections → Shark Exchange → Connect Shark account**. Enter the API key, secret, and correct futures margin asset using a key intended for wallet reads.
3. **Verify and save** makes a signed read against the official Shark futures wallet endpoint. Only a successful wallet response saves the connection. The dashboard shows its margin asset, last verification time, and latest check status. It never returns the credentials or balance.
4. Use **Recheck wallet** after an exchange-side change, **Replace credentials** to rotate the API key, or **Disconnect** to remove the saved pair from the active database.

A successful check confirms futures wallet access. Shark's wallet response does not attest to order permissions or account readiness for automated trading. The dashboard can use these credentials only through the separately activated manual live ticket. Practice-order workers and `sharkctl` do not use dashboard credentials.

Credentials use AES-256-GCM with a random nonce and are bound to the workspace, credential revision and margin asset. Lost or changed vault keys require recovery of the old key or replacement of the saved Shark credentials. Only one Shark connection is stored per paper workspace. The connection audit events carry status and margin asset only.


## Enable live Shark trading

A Northstar workspace is the set of accounts, roles and orders visible to its members. The configuration value `APP_MODE=paper` enables authenticated workspaces where the existing practice terminal simulates fills. The separate **Shark live trading** page routes manually confirmed futures limit orders to the connected real Shark account when enabled.

1. Apply `202612210006_shark_live.sql` after the Shark connection migration. Set the server-only `SHARK_CONNECTION_KEY` and opt into live routing with `SHARK_LIVE_ENABLED=true` on the intended deployment.
2. Connect the real account from **Exchange connections**. Use a key with the permissions Shark requires for wallet checks and order placement. Wallet verification checks the credentials and margin asset through a signed read.
3. Sign in as the workspace master with MFA. In **Shark live trading**, enable one exchange contract and set a maximum Shark quantity per order. Northstar rechecks the saved futures wallet before enabling. Shark applies the leverage and margin settings on that exchange account.
4. Prepare a limit ticket, verify the side, quantity, limit price and reduce-only selection, then explicitly confirm the live order. Northstar commits the exact request and its idempotency ID before trying Shark once. Acknowledgements and verified fills are shown separately.

An unknown outcome or interrupted pending attempt blocks subsequent orders in that workspace. Inspect the account directly in Shark before recording an operator review. Recording a review acknowledges that the account was checked and clears the hold without replaying the order or asserting it filled. A known exchange ID can be refreshed against Shark for fill status while the matching credential revision is still connected.

The live disable action and the workspace emergency stop stop new live submissions. An order already handed to Shark can still fill and must be managed at the exchange. The emergency stop disarms live settings even if the workspace later resumes practice orders. Replacing or disconnecting the credential pair invalidates authorization for the prior connection revision.

This initial live ticket supports one connected Shark futures account, one enabled contract at a time, and explicitly confirmed limit orders. It has no scheduled trades or multi-client fan-out. A real account is required to verify the deployment, order permission, exchange acceptance and settlement.
