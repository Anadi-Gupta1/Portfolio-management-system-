# Database

The private `desk` schema is installed by `202612210001_desk.sql`. `202612210002_stop_queue.sql` adds the restricted update policy used to reject unsubmitted work on stop. Apply through the Supabase migration workflow or on a fresh local database with `scripts/migrate.sh`.

| Tables | Purpose and relationships |
| --- | --- |
| organizations, memberships | Separate demo and paper datasets. A membership links a Supabase user UUID to an organization and role. |
| accounts | Organization-bound simulator account, optional client ownership UUID, balance, consent, connection, participation and risk rules. A composite foreign key scopes owner membership. |
| commands, jobs | Command idempotency is unique per organization and author. Each command has at most one job per account. Composite references keep account, job and organization aligned. |
| venue_orders | Persistent simulated outcome keyed by job and account. |
| fills, positions | Append-only fills keyed by job and sequence. Position cost and quantity are materialized by account, pair and trade group. |
| venue_stops, events | Venue availability and workspace-level audit/outbox events. |

Active jobs have a partial due-time index. Account job order, account ownership, fills by account and timestamp, and events by organization and sequence have separate indexes. Numeric amounts are stored as `NUMERIC(30,12)`. Quote adjustments round to 12 decimals. A complete close consumes the remaining cost basis; partial sells apportion weighted-average cost to 12 decimals.

The application switches to `desk_app`, which has no login or BYPASSRLS. The database connection must use a dedicated login granted that role in shared environments. Transaction-local claims scope every request. Composite foreign keys and RLS both apply. Only the authenticated user can see their membership rows, aside from scoped master operator membership lookup for onboarding. A client sees account rows with their ownership ID and corresponding jobs, fills and positions. The role has no update/delete permission on the fill ledger or audit events.

No encrypted live exchange credential records, deposits, withdrawals or funding histories are collected in this version.

`202612210003_preferences.sql` adds per-member notification preferences and a selectable report time zone. `202612210004_daily_reports.sql` adds immutable workspace daily summaries and a durable outbound delivery table keyed by organization, date and channel. Provider receipts stay in the backend and only status is exposed to the workspace operator.

`202612210005_shark_connections.sql` adds a workspace-scoped Shark connection record. It stores the encrypted credential pair, a concurrency revision, selected margin asset and bounded check metadata. The row-level policy requires a paper organization and the user's current Master Trader membership. No exchange credential columns are present in simulator accounts, orders, or fills.


`202612210006_shark_live.sql` adds the per-workspace live switch, allowed contract, credential revision and maximum quantity in `shark_live_settings`, plus the durable out-of-band `shark_live_orders` journal. A primary key prevents duplicate request IDs. A partial unique index allows one unknown or pending attempt per workspace. Live records are master-scoped and never posted to simulated fills, exposure, or P&L.
