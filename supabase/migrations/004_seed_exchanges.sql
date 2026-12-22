-- ============================================================================
-- 004_seed_exchanges.sql
-- Initial Roles, Permissions, and Exchange Adapter Registry
-- ============================================================================

INSERT INTO roles (name, description) VALUES
    ('master_trader', 'Authorized Master Trader who manages client trading operations and risk'),
    ('client', 'Independent client portal user who can monitor their own accounts and toggle/revoke access'),
    ('platform_admin', 'Restricted platform operator managing system configuration, adapters, and audit logs')
ON CONFLICT (name) DO NOTHING;

INSERT INTO permissions (code, description) VALUES
    ('trading:execute', 'Submit Master BUY, SELL, and EXIT commands'),
    ('trading:emergency_stop', 'Activate or deactivate global/account/exchange emergency stops'),
    ('clients:manage', 'Create and manage client accounts and trading configurations'),
    ('clients:view_own', 'View own client accounts, positions, orders, and PnL'),
    ('clients:toggle_own_automation', 'Enable/disable automated trading or revoke API access for own account'),
    ('risk:manage', 'Configure account and global risk limits'),
    ('reports:export', 'Generate and export CSV/PDF reports'),
    ('admin:system_config', 'Manage platform-wide settings, feature flags, and exchange adapters'),
    ('audit:read', 'View security and operational audit logs')
ON CONFLICT (code) DO NOTHING;

-- Seed Exchanges: Shark Exchange is prioritized and verified; others are prepared/unverified until official docs & permissions are verified.
INSERT INTO exchanges (code, name, base_rest_url, base_ws_url, docs_url, adapter_status, is_enabled, rate_limit_rps) VALUES
    ('shark', 'Shark Exchange', 'https://api.sharkexchange.in', 'wss://ws.sharkexchange.in', 'https://docs.sharkexchange.in/', 'VERIFIED', TRUE, 10),
    ('binance', 'Binance', 'https://api.binance.com', 'wss://stream.binance.com:9443', 'https://developers.binance.com/', 'PREPARED_UNVERIFIED', FALSE, 20),
    ('bybit', 'Bybit', 'https://api.bybit.com', 'wss://stream.bybit.com', 'https://bybit-exchange.github.io/docs/', 'PREPARED_UNVERIFIED', FALSE, 15),
    ('okx', 'OKX', 'https://www.okx.com', 'wss://ws.okx.com:8443', 'https://www.okx.com/docs-v5/', 'PREPARED_UNVERIFIED', FALSE, 15)
ON CONFLICT (code) DO NOTHING;

INSERT INTO exchange_capabilities (
    exchange_id, supports_spot, supports_futures, supports_margin,
    supports_market_orders, supports_limit_orders, supports_reduce_only,
    supports_client_order_id, supports_private_ws, supports_funding_history,
    notes, verified_at
)
SELECT
    id,
    TRUE,  -- Spot
    TRUE,  -- Futures (Shark Exchange primary focus)
    FALSE, -- Margin
    TRUE,  -- Market orders
    TRUE,  -- Limit orders
    TRUE,  -- Reduce-only supported on Futures position close
    TRUE,  -- Client order ID for idempotency
    TRUE,  -- Private WebSocket
    TRUE,  -- Funding history
    'Verified against https://docs.sharkexchange.in/ REST /v1/order/* and wallet endpoints',
    NOW()
FROM exchanges WHERE code = 'shark'
ON CONFLICT (exchange_id) DO NOTHING;

INSERT INTO exchange_capabilities (exchange_id, notes)
SELECT id, 'Prepared adapter skeleton — disabled until official API permissions and endpoints are verified for this deployment.'
FROM exchanges WHERE code IN ('binance', 'bybit', 'okx')
ON CONFLICT (exchange_id) DO NOTHING;
