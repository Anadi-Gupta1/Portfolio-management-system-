import { apiRequest } from './api';

export interface ClientAccount {
  id: string;
  organization_id: string;
  client_id: string;
  client_name: string;
  exchange_code: string;
  account_label: string;
  account_status: string;
  connection_status: string;
  api_key_masked: string;
  permission_status: string;
  withdrawal_disabled: boolean;
  automated_trading_enabled: boolean;
  copy_master_buy: boolean;
  copy_master_sell: boolean;
  copy_master_exit: boolean;
  allow_spot_trading: boolean;
  allow_derivatives_trading: boolean;
  sizing_mode: 'FIXED_QUANTITY' | 'MASTER_MULTIPLIER' | 'ALLOCATION_PERCENTAGE';
  fixed_quantity: string;
  master_multiplier: string;
  allocation_percentage: string;
  available_balance: string;
  open_exposure: string;
  daily_realized_pnl: string;
  trades_today: number;
  last_sync_at: string;
  risk_limits: {
    risk_protection_enabled: boolean;
    max_qty_per_trade: string;
    max_order_value_usdt: string;
    max_open_exposure_usdt: string;
    max_daily_loss_usdt: string;
    max_open_positions: number;
    max_trades_per_day: number;
    max_price_deviation_pct: string;
    max_leverage: number;
    allowed_symbols: string[];
    allowed_exchanges: string[];
    allowed_market_types: string[];
  };
}

export interface ExecutionJobResult {
  job_id: string;
  master_trade_id: string;
  account_id: string;
  client_name: string;
  exchange_code: string;
  symbol: string;
  side: string;
  requested_quantity: string;
  filled_quantity: string;
  avg_fill_price: string;
  fee_amount: string;
  status: string;
  exchange_order_id?: string;
  error_code?: string;
  error_message?: string;
  worker_latency_ms: number;
  api_submission_ms: number;
  fill_time?: string;
}

export interface ManagedPosition {
  id: string;
  account_id: string;
  client_name: string;
  exchange_code: string;
  strategy_group_id: string;
  symbol: string;
  market_type: string;
  side: string;
  quantity: string;
  avg_entry_price: string;
  mark_price: string;
  unrealized_pnl: string;
  realized_pnl: string;
  total_fees: string;
  status: string;
  opened_at: string;
}

export interface AccountPreview {
  account_id: string;
  client_name: string;
  exchange_code: string;
  eligible: boolean;
  final_quantity: string;
  available_balance: string;
  failed_checks?: string[];
}

export interface DashboardMetrics {
  trading_mode: 'DEMO' | 'PAPER' | 'LIVE';
  global_emergency_stop: boolean;
  total_accounts: number;
  active_accounts: number;
  disconnected_accounts: number;
  total_trades_today: number;
  successful_executions: number;
  failed_executions: number;
  open_positions_count: number;
}

export interface ExchangeInfo {
  code: string;
  name: string;
  adapter_status: string;
  is_enabled: boolean;
  is_paused: boolean;
  docs_url: string;
}

export interface MasterConnectionState {
  connection_id?: string;
  exchange_code: string;
  connection_status: 'DISCONNECTED' | 'CONNECTED' | 'ERROR' | 'REVOKED';
  api_key_masked: string;
  permission_status: string;
  withdrawal_disabled: boolean;
  replication_policy: 'ON_FILL' | 'ON_ACCEPT';
  auto_copy_enabled: boolean;
  last_sync_at?: string;
  last_event_at?: string;
  last_error?: string;
  listener: {
    ws_status: string;
    reconnect_count: number;
    last_cursor: string;
    last_heartbeat?: string;
    last_error?: string;
  };
}

export interface MasterDetectedEventRecord {
  event_id: string;
  dedup_key: string;
  exchange_code: string;
  exchange_order_id: string;
  symbol: string;
  market_type: string;
  side: string;
  order_type: string;
  reduce_only: boolean;
  order_status: string;
  total_qty: string;
  filled_qty: string;
  delta_copy_qty: string;
  avg_fill_price: string;
  source_channel: string;
  detected_at: string;
  master_trade_id?: string;
  eligible_count: number;
  ineligible_count: number;
  copy_status: string;
}

export const tradingApi = {
  getDashboard: () => apiRequest<DashboardMetrics>('/dashboard'),
  getMasterConnection: () => apiRequest<MasterConnectionState>('/master/connection'),
  connectMasterExchange: (payload: {
    exchange_code: 'shark';
    api_key: string;
    api_secret: string;
    replication_policy: 'ON_FILL' | 'ON_ACCEPT';
  }) =>
    apiRequest<MasterConnectionState>('/master/connection', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  testMasterConnection: () =>
    apiRequest<MasterConnectionState>('/master/connection/test', { method: 'POST' }),
  revokeMasterConnection: () =>
    apiRequest<MasterConnectionState>('/master/connection/revoke', { method: 'POST' }),
  setMasterAutomation: (auto_copy_enabled: boolean, replication_policy: 'ON_FILL' | 'ON_ACCEPT') =>
    apiRequest<MasterConnectionState>('/master/automation', {
      method: 'POST',
      body: JSON.stringify({ auto_copy_enabled, replication_policy }),
    }),
  reconcileMaster: () =>
    apiRequest<{ new_events_detected: number }>('/master/reconcile', { method: 'POST' }),
  getMasterEvents: () => apiRequest<MasterDetectedEventRecord[]>('/master/events'),
  getAccounts: () => apiRequest<ClientAccount[]>('/accounts'),
  createClient: (payload: {
    client_code: string;
    display_name: string;
    email: string;
    phone_e164?: string;
    exchange_code: 'shark' | 'binance' | 'bybit' | 'okx';
    account_label: string;
    sizing_mode: 'FIXED_QUANTITY' | 'MASTER_MULTIPLIER' | 'ALLOCATION_PERCENTAGE';
    master_multiplier: string;
    max_qty_per_trade: string;
    max_order_value_usdt: string;
    max_daily_loss_usdt: string;
    max_leverage: number;
  }) =>
    apiRequest<ClientAccount>('/clients', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  connectAccountAPI: (
    accountId: string,
    payload: { exchange_code: string; api_key: string; api_secret: string; passphrase?: string },
  ) =>
    apiRequest<ClientAccount>(`/accounts/${accountId}/connect`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  revokeAccountAPI: (accountId: string) =>
    apiRequest<{ account_id: string }>(`/accounts/${accountId}/revoke`, {
      method: 'POST',
    }),
  toggleAutomation: (accountId: string, enabled: boolean) =>
    apiRequest<ClientAccount>(`/accounts/${accountId}/toggle-automation`, {
      method: 'POST',
      body: JSON.stringify({ enabled }),
    }),
  authorizeAccount: (accountId: string) =>
    apiRequest<ClientAccount>(`/accounts/${accountId}/authorize`, { method: 'POST' }),
  revokeAccountAuthorization: (accountId: string) =>
    apiRequest<ClientAccount>(`/accounts/${accountId}/revoke-authorization`, { method: 'POST' }),
  syncAccountNow: (accountId: string) =>
    apiRequest<ClientAccount>(`/accounts/${accountId}/sync`, { method: 'POST' }),
  updateRiskLimits: (
    accountId: string,
    payload: {
      risk_protection_enabled: boolean;
      max_qty_per_trade: string;
      max_order_value_usdt: string;
      max_daily_loss_usdt: string;
      max_leverage: number;
      automated_trading_enabled?: boolean;
      copy_master_buy?: boolean;
      copy_master_sell?: boolean;
      copy_master_exit?: boolean;
      allow_spot_trading?: boolean;
      allow_derivatives_trading?: boolean;
    },
  ) =>
    apiRequest<ClientAccount>(`/accounts/${accountId}/risk`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  setNotificationPreference: (channel: 'IN_APP' | 'EMAIL' | 'WHATSAPP', recipient: string) =>
    apiRequest<{ channel: string }>('/notifications/preferences', {
      method: 'POST',
      body: JSON.stringify({ channel, recipient }),
    }),
  getLatencyPercentiles: (params?: { exchange?: string; symbol?: string }) => {
    const q = new URLSearchParams();
    if (params?.exchange) q.set('exchange', params.exchange);
    if (params?.symbol) q.set('symbol', params.symbol);
    const qs = q.toString();
    return apiRequest<{
      sample_count: number;
      min_ms: number;
      max_ms: number;
      mean_ms: number;
      median_ms: number;
      p90_ms: number;
      p95_ms: number;
      p99_ms: number;
      p99_9_ms: number;
      distribution_skew_ms: number;
      percentiles: Record<string, number>;
      api_submission_p95_ms: number;
    }>(`/latency/percentiles${qs ? `?${qs}` : ''}`);
  },
  getPnLReport: (params?: { granularity?: string; timezone?: string }) => {
    const q = new URLSearchParams();
    if (params?.granularity) q.set('granularity', params.granularity);
    if (params?.timezone) q.set('timezone', params.timezone);
    const qs = q.toString();
    return apiRequest<{
      timezone: string;
      granularity: string;
      total_fills: number;
      gross_profit: string;
      gross_loss: string;
      net_realized_pnl: string;
      unrealized_pnl: string;
      total_fees: string;
      open_exposure: string;
      best_client?: string;
      worst_client?: string;
      top_coin?: string;
    }>(`/reports/pnl${qs ? `?${qs}` : ''}`);
  },
  getExchanges: () => apiRequest<ExchangeInfo[]>('/exchanges'),
  pauseExchange: (code: string, paused: boolean) =>
    apiRequest<{ code: string; paused: boolean }>(`/exchanges/${code}/pause`, {
      method: 'POST',
      body: JSON.stringify({ paused }),
    }),
  emergencyStop: (active: boolean, reason: string) =>
    apiRequest<{ active: boolean }>('/trading/emergency-stop', {
      method: 'POST',
      body: JSON.stringify({ active, reason }),
    }),
  getExecutions: () => apiRequest<ExecutionJobResult[]>('/executions'),
  getPositions: () => apiRequest<ManagedPosition[]>('/positions'),
  getLatency: () =>
    apiRequest<
      Array<{
        master_trade_id: string;
        job_id: string;
        client_name: string;
        exchange_code: string;
        symbol: string;
        worker_latency_ms: number;
        api_submission_ms: number;
        recorded_at: string;
      }>
    >('/analytics/latency'),
  getNotifications: () =>
    apiRequest<
      Array<{
        id: string;
        channel: string;
        event_type: string;
        title: string;
        body: string;
        delivery_status: string;
        created_at: string;
      }>
    >('/notifications'),
  getAuditLogs: () =>
    apiRequest<
      Array<{
        id: string;
        actor_user_id: string;
        actor_role: string;
        action: string;
        resource_type: string;
        resource_id: string;
        details: string;
        created_at: string;
      }>
    >('/audit'),
};
