# Database Schema & Security Model

## Overview
All financial quantities, prices, fees, and P&L entries use `NUMERIC(28, 10)` in PostgreSQL. Floating-point types (`FLOAT`, `DOUBLE PRECISION`) are prohibited for financial data. All timestamps are `TIMESTAMPTZ` in UTC.

## Migration Files
1. [`001_initial_schema.sql`](../supabase/migrations/001_initial_schema.sql): Core tables for auth/RBAC, clients, exchange connections, encrypted credentials, master trade commands, execution jobs, exchange orders, immutable `trade_fills`, `managed_positions`, risk rules, immutable `pnl_ledger`, latency metrics, reports, notifications, audit logs, and outbox events.
2. [`002_rls_policies.sql`](../supabase/migrations/002_rls_policies.sql): Row Level Security policies enforcing organization and client-level isolation via `app_current_user_id()`, `app_current_org_id()`, and `app_is_org_operator()`.
3. [`003_indexes_and_functions.sql`](../supabase/migrations/003_indexes_and_functions.sql): Operational indexes (including partial index for `FOR UPDATE SKIP LOCKED` job polling) and immutability triggers on `trade_fills` and `pnl_ledger`.
4. [`004_seed_exchanges.sql`](../supabase/migrations/004_seed_exchanges.sql): Roles, permissions, and exchange registry (Shark Exchange verified; Binance/Bybit/OKX prepared/unverified and disabled).
