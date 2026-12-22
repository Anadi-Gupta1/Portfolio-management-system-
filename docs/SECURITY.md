# Security Architecture

1. **Authentication**: JWT verification with `iss`, `aud`, and `exp` validation. MFA and step-up authentication supported.
2. **Authorization & Multi-Tenancy**: RBAC (`master_trader`, `client`, `platform_admin`) enforced in Go middleware AND PostgreSQL Row Level Security (`002_rls_policies.sql`) via transaction-scoped `SET LOCAL` tenant context.
3. **Exchange API Credentials**:
   - Never request or store exchange login passwords.
   - Withdrawal permissions must be disabled (`withdrawal_disabled_verified = true`).
   - Encrypted at rest using AES-256-GCM envelope encryption (`backend/internal/security/crypto.go`).
   - Masked on display (`shrk_****_9a2f`); full secrets are never returned or logged.
4. **API Hardening**: Security headers (`X-Frame-Options: DENY`, `nosniff`, `no-store`), strict CORS allowlist, per-IP rate limiting, 1 MB request size limit, request timeouts, and panic recovery without stack trace exposure.
5. **Key Hygiene**: Only `VITE_SUPABASE_PUBLISHABLE_KEY` may be exposed in frontend; `SUPABASE_SECRET_KEY` and `CREDENTIAL_MASTER_KEY_B64` remain strictly server-side.
