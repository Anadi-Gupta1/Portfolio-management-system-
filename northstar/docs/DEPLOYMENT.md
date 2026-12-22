# Deployment

Use separate databases or projects for demo and paper in a shared hosting environment. Demo is designed for local loopback. Use `docker compose up -d postgres` for a local database or a private PostgreSQL server. Apply migrations through the Supabase CLI migration ledger for an authorized project. `scripts/migrate.sh` is for fresh databases.

For paper, create Supabase Auth users and enable TOTP and password recovery in the project. Set the sign-in site URL and allow the exact HTTPS origin and `/reset` redirect. Load each verified Auth UUID into `desk.memberships` with a real organization ID and the proper role using an administrative provisioning workflow. Provision a paper organization with `mode='paper'`. Create a dedicated PostgreSQL login with no inherited privileges beyond membership in `desk_app`. Inject its connection string securely. Use a PostgreSQL connection with TLS and certificate verification for hosted databases.

```sh
docker build \
  --build-arg VITE_SUPABASE_URL="$SUPABASE_URL" \
  --build-arg VITE_SUPABASE_PUBLISHABLE_KEY="$SUPABASE_PUBLISHABLE_KEY" \
  -t northstar:paper .
docker run --read-only --cap-drop ALL --cpus 2 --memory 512m \
  --env-file /path/to/paper-runtime.env -p 127.0.0.1:8080:8080 northstar:paper
```

Set `APP_MODE=paper`, `APP_ORIGIN` to the public HTTPS origin, and `SUPABASE_URL`, `SUPABASE_PUBLISHABLE_KEY` and `DATABASE_URL` in the runtime environment. The image serves the compiled web app and exposes `/healthz`. Configure the TLS edge to support WebSocket upgrades and preserve the host. Allow no public traffic directly to PostgreSQL. Store backups using the provider's backup/PITR service and restrict restoration credentials. Rehearse restoring into a clean database and verify fill uniqueness, balances, and open positions before rerouting traffic. Prefer forward migration fixes. For irreversible data migrations, take a tested pre-migration backup and use a maintenance window.

## Outbound report delivery

Daily consolidated closed-day snapshots use Asia/Kolkata. In-app reports run in demo and paper. Outbound delivery is disabled by default, and demo cannot enable it. To configure paper mail or WhatsApp, set `OUTBOUND_REPORTS=enabled` and `REPORT_DELIVERY_ORG_ID` to the one authorized workspace. Configure only approved senders and opted-in destinations. Resend uses `RESEND_API_KEY`, `REPORT_EMAIL_FROM` and `REPORT_EMAIL_TO`. Meta uses `WHATSAPP_API_TOKEN`, `WHATSAPP_PHONE_ID`, `REPORT_WHATSAPP_TO` (country code and digits), `WHATSAPP_GRAPH_VERSION`, `WHATSAPP_REPORT_TEMPLATE` and `WHATSAPP_REPORT_LANGUAGE`. The approved template must require no variables. Set the currently supported Graph API version for the registered Meta app.

The persisted delivery states distinguish provider acceptance, rejection and uncertain outcomes. Provider acceptance does not establish recipient delivery. An interrupted or ambiguous send is flagged UNKNOWN for review. End-to-end provider credentials, real opted-in recipients and provider webhook delivery confirmations require separate verification.

Provider contracts are documented in the [Resend email API reference](https://resend.com/docs/api-reference/emails/send-email) and the [Meta WhatsApp Cloud API overview](https://developers.secure.facebook.com/documentation/business-messaging/whatsapp/overview).

## Shark credential storage

In paper mode, apply the Shark connection migration and inject `SHARK_CONNECTION_KEY` as a base64-encoded 32-byte secret through the server runtime. Keep it stable across replicas and restore operations. The credential form appears only on HTTPS or a loopback development origin, and saves only after the real futures wallet read succeeds. Demo cannot create connections. See [Dashboard connection](SHARK_VERIFICATION.md#dashboard-connection).

For the manual Shark live ticket, also apply migration `202612210006_shark_live.sql` and set `SHARK_LIVE_ENABLED=true` only on the intended deployment. The workspace master must separately activate the connected account with MFA in the dashboard. See [Enable live Shark trading](SHARK_VERIFICATION.md#enable-live-shark-trading).
