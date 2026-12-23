# Environment Variables

See [`.env.example`](../.env.example) for the complete template.

| Variable | Scope | Default | Description |
| :--- | :--- | :--- | :--- |
| `APP_ENV` | Backend | `development` | `development`, `staging`, or `production` |
| `APP_PORT` | Backend | `8080` | HTTP server port |
| `TRADING_MODE` | Backend | `DEMO` | `DEMO`, `PAPER`, or `LIVE` |
| `LIVE_TRADING_ENABLED` | Backend | `false` | Must be `true` to permit `LIVE` mode |
| `DEFAULT_REPORT_TIMEZONE` | Backend | `Asia/Kolkata` | Display preference. Daily summaries use UTC |
| `DATABASE_URL` | Backend | — | PostgreSQL connection string |
| `SUPABASE_URL`, `SUPABASE_PUBLISHABLE_KEY` | Backend | — | Supabase Auth user verification |
| `VITE_SUPABASE_URL` | Frontend | — | Same Auth project as API |
| `CREDENTIAL_MASTER_KEY_B64` | Backend | — | 32-byte base64 KEK for AES-256-GCM |
| `WORKER_POOL_SIZE` | Backend | `16` | Bounded parallel execution workers |
| `SHARK_EXCHANGE_BASE_URL` | Backend | `https://api.sharkexchange.in` | Shark Exchange REST URL |
| `VITE_API_BASE_URL` | Frontend | `http://localhost:8080/api/v1` | Backend API base URL |
| `VITE_WS_URL` | Frontend | `ws://localhost:8080/ws` | Backend WebSocket URL |
| `VITE_SUPABASE_PUBLISHABLE_KEY` | Frontend | — | Public Supabase publishable key |

Keep live execution and external delivery disabled for fixture runs. Set the exchange concurrency limit with `MAX_CONCURRENCY_PER_EXCHANGE`. The report worker reads `APEX_EXTERNAL_DELIVERY`, `RESEND_API_KEY`, `REPORT_EMAIL_FROM` and the template, language, phone ID, Graph version and token under `WHATSAPP_*`. Use the template in the root example for exact names. Delivery also requires user opt-in and contact details. Never expose server settings through Vite.
