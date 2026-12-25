# Delta Exchange India clients

Shark remains the only master. A Delta client receives supported futures events through the existing risk checks, durable execution jobs, worker pool and reconciliation path. The master command retains its original exchange and symbol. The account determines each job's destination.

## Paper setup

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

## Live client workflow

The Shark listener, client consent, risk engine, PostgreSQL queue and reconciliation worker remain in place. Live Delta clients use the India production REST host. There is no user-controlled endpoint override. A system running in PAPER mode always simulates client execution.

The worker uses the stored Shark average fill price, falling back to the limit for accepted orders. A missing reference blocks submission. The age limit is 30 seconds from event detection. This does not detect an old exchange event first discovered during recovery. Check listener health before enabling copying.

The worker compares both sides of the Delta book to the numeric Shark reference using the account's maximum price deviation. This is a price comparison across USD and USDT, without independent FX conversion. A nonpositive tolerance or one above 5% blocks execution. Quotes older than five seconds or more than one second ahead fail closed. The order guard expires after at most two seconds. Keep the API host clock synchronized.

- A market copy becomes a price-bounded immediate-or-cancel limit. It can fill fully, partially or expire unfilled. Check residual exposure after any exit.
- A limit copy retains its numerical limit only when on tick and within the allowed band. The book may move after submission.
- A reduce-only request requires a matching local position and a compatible exchange position. Price protections also apply to exits. Monitor rejected exits and use Delta directly if intervention is needed.
- A deterministic client order ID allows lookup after a lost response. An ambiguous request must be reconciled before considering another order. Confirm cancellation and cumulative fills on the exchange.
- Independent accounts and venues can fill at different times and prices. Reserve each linked account for one strategy and avoid unrelated orders in that account.

## Key approval and deployment

The [live API profile](../config/delta-live.env) enables live execution for Shark and Delta India. Load it only after qualification. The default development environment stays in DEMO. Use a separate deployment and database for production. Never repurpose a PAPER database containing simulated credentials or queued jobs.

1. Review the client's Delta India key in the exchange console with the owner. Confirm the correct account, Read Data and Trading permissions, disabled withdrawals and the backend's allowlisted IP. Keep the API secret exclusively in the owner connection flow. See [Delta's permissions guide](https://www.delta.exchange/support/solutions?articleId=80001217990&categoryId=80000464981&folderId=80000731576).
2. The signed wallet request verifies read access. The operator separately attests to trading and withdrawal restrictions. ApexSync does not automatically inspect those permissions. A read-only key approved by mistake could appear eligible and then fail at submission. Record the review externally and revoke approval immediately when scope changes.
3. Set DELTA_INDIA_APPROVAL_FILE to a server-managed regular file outside the repository. Make it read-only to the API process, writable only by the trusted operator and inaccessible to browser users. Use one line per key with its lowercase SHA-256 fingerprint, one space and the expiry in Unix seconds. The fingerprint uses the exact API key bytes without a newline. Never include the secret. This local command produces a one-hour example after review.

```bash
python3 -c 'import getpass,hashlib,time; k=getpass.getpass("Delta API key (hidden) "); assert k; print(hashlib.sha256(k.encode()).hexdigest(),int(time.time())+3600)'
```

4. Load config/delta-live.env into the backend process environment after the deployment settings. For a shell launched from the repository root, run `set -a && . ./config/delta-live.env && set +a` before starting the API. The profile sets TRADING_MODE=LIVE, LIVE_TRADING_ENABLED=true and DELTA_INDIA_LIVE_ENABLED=true. The organization must separately allow live execution. Keep global and account stops in place during setup. The exchange listing reflects configuration, not the permission status of an individual client.
5. Have the client owner connect the matching key via Client Accounts. Check that the signed wallet sync succeeds. Refresh after approval or key rotation. Verify limits, position state, the master connection and copy consent. Production submissions require both current key approval and existing application authorization. No new database migration is needed after 016.
6. To stop new copies, use the existing pause or emergency stop. Inspect outstanding orders and positions directly. Removing a fingerprint or allowing it to expire also blocks cancellation and reduce-only submissions. Approval removal cannot close exposure. Reconcile before resuming.

## Testnet checks

Run from the backend directory. The [India API reference](https://docs.delta.exchange/) lists the separate demo host. Production keys must never be used for these tests.

```bash
APEX_DELTA_PUBLIC_TEST=1 go test -count=1 -v ./internal/exchanges -run '^TestDeltaPublicTestnet$'
```

This checks product metadata and bid/ask quotes. The observed BTC testnet tick is 0.1 USD. The production mapping above remains separate.

For the signed test, provide DELTA_TESTNET_API_KEY and DELTA_TESTNET_API_SECRET to the test process through the environment. Use a dedicated flat demo account with no BTC orders. The opt-in test places one simulated BTCUSD contract at a limit below the current bid, looks it up by client ID, attempts cancellation and checks for residual exposure. A fast price move can still cause a demo fill. Inspect the demo account after any failure before retrying. The test does not use the production API host.

```bash
APEX_DELTA_DEMO_ORDER=1 go test -count=1 -v ./internal/exchanges -run '^TestDeltaAuthenticatedTestnet$'
```

## Verification scope

The local suite runs the typed Shark event through both PAPER and LIVE configurations using a disposable database. LIVE uses the actual Delta adapter with intercepted HTTP. It verifies a lost entry acknowledgement, lookup without resubmission, two consenting Shark clients, one Delta client, an excluded client, restored positions, a reduce-only exit and reporting. Additional fixtures cover signing, order identity, quote age, price bounds, sizes, approval expiry, cancellation and partial fills.

Public testnet checks ran for BTC, ETH and SOL. Signed testnet placement, authenticated permissions and production execution remain unverified. Keep production disabled pending account testing.
