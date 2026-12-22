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

export const tradingApi = {
  getDashboard: () => apiRequest<DashboardMetrics>('/dashboard'),
  getAccounts: () => apiRequest<ClientAccount[]>('/accounts'),
  toggleAutomation: (accountId: string, enabled: boolean) =>
    apiRequest<ClientAccount>(`/accounts/${accountId}/toggle-automation`, {
      method: 'POST',
      body: JSON.stringify({ enabled }),
    }),
  getExchanges: () => apiRequest<ExchangeInfo[]>('/exchanges'),
  pauseExchange: (code: string, paused: boolean) =>
    apiRequest<{ code: string; paused: boolean }>(`/exchanges/${code}/pause`, {
      method: 'POST',
      body: JSON.stringify({ paused }),
    }),
  previewTrade: (payload: Record<string, unknown>) =>
    apiRequest<AccountPreview[]>('/trading/preview', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  executeTrade: (payload: Record<string, unknown>) =>
    apiRequest<{ master_trade_id: string; eligible_count: number; ineligible_count: number; jobs: ExecutionJobResult[] }>(
      '/trading/execute',
      {
        method: 'POST',
        body: JSON.stringify(payload),
      },
    ),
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
