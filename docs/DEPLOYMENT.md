# Deployment Guide

## Prerequisites
- Supabase PostgreSQL project (with Point-in-Time Recovery enabled)
- KMS / Secret Manager for `CREDENTIAL_MASTER_KEY_B64` and `SUPABASE_SECRET_KEY`
- Container runtime for `backend/Dockerfile` (non-root distroless image)
- Static CDN / Edge host for `frontend/dist` (with SPA fallback to `index.html`)

## Steps
1. Apply migrations `supabase/migrations/001` through `004` via Supabase CLI (`supabase db push`) or CI migration job.
2. Deploy Go backend container with `TRADING_MODE=PAPER` and `LIVE_TRADING_ENABLED=false` initially.
3. Verify `/health/live` and `/health/ready` return HTTP 200.
4. Deploy Vite production build (`npm run build`).
5. Complete the Production Readiness Checklist before explicitly enabling `LIVE_TRADING_ENABLED=true`.
