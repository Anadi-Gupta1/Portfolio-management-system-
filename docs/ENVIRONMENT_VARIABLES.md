# Environment Variables

See [`.env.example`](../.env.example) for the complete template.

| Variable | Scope | Default | Description |
| :--- | :--- | :--- | :--- |
| `APP_ENV` | Backend | `development` | `development`, `staging`, or `production` |
| `APP_PORT` | Backend | `8080` | HTTP server port |
| `TRADING_MODE` | Backend | `DEMO` | `DEMO`, `PAPER`, or `LIVE` |
| `LIVE_TRADING_ENABLED` | Backend | `false` | Must be `true` to permit `LIVE` mode |
| `DEFAULT_REPORT_TIMEZONE` | Backend | `Asia/Kolkata` | Daily report & snapshot timezone |
| `DATABASE_URL` | Backend | — | PostgreSQL connection string |
| `SUPABASE_JWT_SECRET` | Backend | — | JWT verification secret |
| `SUPABASE_SECRET_KEY` | Backend | — | Server-only Supabase secret key |
| `CREDENTIAL_MASTER_KEY_B64` | Backend | — | 32-byte base64 KEK for AES-256-GCM |
| `WORKER_POOL_SIZE` | Backend | `16` | Bounded parallel execution workers |
| `SHARK_EXCHANGE_BASE_URL` | Backend | `https://api.sharkexchange.in` | Shark Exchange REST URL |
| `VITE_API_BASE_URL` | Frontend | `http://localhost:8080/api/v1` | Backend API base URL |
| `VITE_WS_URL` | Frontend | `ws://localhost:8080/ws` | Backend WebSocket URL |
| `VITE_SUPABASE_PUBLISHABLE_KEY` | Frontend | — | Public Supabase publishable key |
