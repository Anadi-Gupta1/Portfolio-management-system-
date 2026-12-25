import React, { useMemo, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Search, Eye, ShieldOff, Plus, KeyRound } from 'lucide-react';
import { useAppStore } from '@/stores/useAppStore';
import { tradingApi, type ClientAccount } from '@/lib/tradingApi';
import { INITIAL_DEMO_ACCOUNTS } from '@/lib/demoFallback';
import { formatUSDT } from '@/lib/decimal';
import {
  Badge,
  Button,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  ConfirmDialog,
  Input,
  Switch,
} from '@/components/ui/Primitives';

export const ClientsPage: React.FC = () => {
  const { user, accessToken, addToast } = useAppStore();
  const isDemoToken = accessToken?.startsWith('demo-local-token-');
  const queryClient = useQueryClient();

  const [search, setSearch] = useState('');
  const [statusFilter, setStatusFilter] = useState('ALL');
  const [demoAccounts, setDemoAccounts] = useState<ClientAccount[]>(INITIAL_DEMO_ACCOUNTS);
  const [selectedAccount, setSelectedAccount] = useState<ClientAccount | null>(null);
  const [revokeTarget, setRevokeTarget] = useState<ClientAccount | null>(null);
  const [addOpen, setAddOpen] = useState(false);
  const [connectTarget, setConnectTarget] = useState<ClientAccount | null>(null);
  const [connectError, setConnectError] = useState<string | null>(null);
  const [connecting, setConnecting] = useState(false);

  const [newClient, setNewClient] = useState({
    client_code: '',
    display_name: '',
    email: '',
    exchange_code: 'shark' as 'shark' | 'binance' | 'bybit' | 'okx' | 'delta_india',
    account_label: '',
    sizing_mode: 'MASTER_MULTIPLIER' as 'FIXED_QUANTITY' | 'MASTER_MULTIPLIER' | 'ALLOCATION_PERCENTAGE',
    master_multiplier: '1.0',
    max_qty_per_trade: '1.0',
    max_order_value_usdt: '10000',
    max_daily_loss_usdt: '2000',
    max_leverage: 5,
  });

  const [creds, setCreds] = useState({ api_key: '', api_secret: '', passphrase: '' });

  const [refreshing, setRefreshing] = useState('');
  const [approving, setApproving] = useState('');
  const approve = async (id: string) => {
    setApproving(id);
    try {
      await tradingApi.approvePermissions(id);
      await queryClient.invalidateQueries({ queryKey: ['accounts'] });
      addToast({ title: 'API Permissions Approved', description: 'Marked READ_TRADE with withdrawals disabled by Master Admin.', variant: 'success' });
    } catch (err) {
      addToast({ title: 'Approval failed', description: err instanceof Error ? err.message : 'Unable to approve key permissions.', variant: 'error' });
    } finally {
      setApproving('');
    }
  };
  const refresh = async (id: string) => {
    setRefreshing(id);
    try {
      await tradingApi.syncAccount(id);
      addToast({ title: 'Account refreshed', variant: 'default' });
    } catch {
      addToast({
        title: 'Refresh unavailable',
        description: 'Check the exchange connection and try again.',
        variant: 'error',
      });
    } finally {
      await queryClient.invalidateQueries({ queryKey: ['accounts'] });
      setRefreshing('');
    }
  };
  const deltaPaper = connectTarget?.exchange_code === 'delta_india' && user?.trading_mode === 'PAPER';
  const testDelta = async () => {
    if (!connectTarget) return;
    setConnecting(true);
    setConnectError(null);
    try {
      const wallet = await tradingApi.testDelta(connectTarget.id, creds.api_key, creds.api_secret);
      addToast({ title: 'Delta India wallet read succeeded', description: wallet.available_usd + ' USD available. Key discarded. Trading remains unverified.', variant: 'success' });
    } catch {
      setConnectError('Wallet check failed. Check your Delta India key, permissions and IP allowlist.');
    } finally {
      setCreds({ api_key: '', api_secret: '', passphrase: '' });
      setConnecting(false);
    }
  };
  const rotating =
    !!connectTarget?.api_key_masked && connectTarget.connection_status !== 'REVOKED' && !isDemoToken;
  const { data: fetchedAccounts = [] } = useQuery({
    queryKey: ['accounts'],
    refetchInterval: isDemoToken ? false : 30000,
    queryFn: () => (isDemoToken ? Promise.resolve(demoAccounts) : tradingApi.getAccounts()),
  });

  const baseAccounts = isDemoToken ? demoAccounts : fetchedAccounts;
  const scopedAccounts = useMemo(() => {
    return baseAccounts
      .filter((a) => (user?.role === 'client' && user.client_id ? a.client_id === user.client_id : true))
      .filter((a) => (statusFilter === 'ALL' ? true : a.connection_status === statusFilter))
      .filter((a) =>
        `${a.client_name} ${a.client_id} ${a.exchange_code}`
          .toLowerCase()
          .includes(search.toLowerCase()),
      );
  }, [baseAccounts, user, statusFilter, search]);

  const handleToggleAuto = async (acct: ClientAccount, nextVal: boolean) => {
    if (isDemoToken) {
      setDemoAccounts((prev) =>
        prev.map((a) => (a.id === acct.id ? { ...a, automated_trading_enabled: nextVal } : a)),
      );
      addToast({
        title: `${acct.client_name}: Automated Trading ${nextVal ? 'Enabled' : 'Disabled'}`,
        variant: nextVal ? 'success' : 'warning',
      });
      return;
    }
    try {
      await tradingApi.toggleAutomation(acct.id, nextVal);
      queryClient.invalidateQueries({ queryKey: ['accounts'] });
      addToast({ title: `Updated ${acct.client_name}`, variant: 'success' });
    } catch (err) {
      addToast({
        title: 'Update Failed',
        description: err instanceof Error ? err.message : 'Error',
        variant: 'error',
      });
    }
  };

  const handleRevoke = async () => {
    if (!revokeTarget) return;
    if (isDemoToken) {
      setDemoAccounts((prev) =>
        prev.map((a) =>
          a.id === revokeTarget.id
            ? { ...a, connection_status: 'REVOKED', automated_trading_enabled: false }
            : a,
        ),
      );
      addToast({
        title: `API Access Revoked (DEMO) for ${revokeTarget.client_name}`,
        variant: 'warning',
      });
      setRevokeTarget(null);
      return;
    }
    try {
      await tradingApi.revokeAccountAPI(revokeTarget.id);
      queryClient.invalidateQueries({ queryKey: ['accounts'] });
      addToast({ title: `API Access Revoked for ${revokeTarget.client_name}`, variant: 'warning' });
    } catch (err) {
      addToast({
        title: 'Revoke Failed',
        description: err instanceof Error ? err.message : 'Error',
        variant: 'error',
      });
    } finally {
      setRevokeTarget(null);
    }
  };

  const handleCreateClient = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newClient.display_name.trim() || !newClient.client_code.trim() || !newClient.email.trim()) {
      addToast({ title: 'Name, client code, and email are required', variant: 'error' });
      return;
    }
    const label =
      newClient.account_label.trim() ||
      `${newClient.exchange_code.toUpperCase()} - ${newClient.client_code}`;
    if (isDemoToken) {
      const created: ClientAccount = {
        id: `acct-${Date.now()}`,
        organization_id: 'org-default',
        client_id: newClient.client_code.trim(),
        client_name: newClient.display_name.trim(),
        exchange_code: newClient.exchange_code,
        account_label: label,
        account_status: 'ACTIVE',
        connection_status: 'PENDING',
        api_key_masked: '',
        permission_status: 'UNVERIFIED',
        withdrawal_disabled: false,
        automated_trading_enabled: false,
        copy_master_buy: true,
        copy_master_sell: true,
        copy_master_exit: true,
        allow_spot_trading: newClient.exchange_code !== 'delta_india',
        allow_derivatives_trading: newClient.exchange_code !== 'binance',
        sizing_mode: newClient.sizing_mode,
        fixed_quantity: '0',
        master_multiplier: newClient.master_multiplier,
        allocation_percentage: '0',
        available_balance: '0.00',
        open_exposure: '0.00',
        daily_realized_pnl: '0.00',
        trades_today: 0,
        last_sync_at: new Date().toISOString(),
        risk_limits: {
          risk_protection_enabled: true,
          max_qty_per_trade: newClient.max_qty_per_trade,
          max_order_value_usdt: newClient.max_order_value_usdt,
          max_open_exposure_usdt: String(Number(newClient.max_order_value_usdt) * 5),
          max_daily_loss_usdt: newClient.max_daily_loss_usdt,
          max_open_positions: 10,
          max_trades_per_day: 50,
          max_price_deviation_pct: '2.5',
          max_leverage: newClient.max_leverage,
          allowed_symbols: newClient.exchange_code === 'delta_india' ? ['BTC/USD', 'ETH/USD', 'SOL/USD'] : ['BTC/USDT', 'ETH/USDT', 'SOL/USDT'],
          allowed_exchanges: [newClient.exchange_code],
          allowed_market_types: newClient.exchange_code === 'delta_india' ? ['FUTURES'] : ['SPOT', 'FUTURES'],
        },
      };
      setDemoAccounts((prev) => [created, ...prev]);
      setAddOpen(false);
      setConnectTarget(created);
      addToast({
        title: 'Client created (DEMO)',
        description: 'Status is PENDING until API credentials are validated.',
        variant: 'default',
      });
      return;
    }
    try {
      const created = await tradingApi.createClient({ ...newClient, account_label: label });
      await queryClient.invalidateQueries({ queryKey: ['accounts'] });
      setAddOpen(false);
      if (user?.role === 'master_trader' || user?.role === 'client') {
        setCreds({ api_key: '', api_secret: '', passphrase: '' });
        setConnectError(null);
        setConnectTarget(created);
      } else {
        addToast({
          title: 'Client created',
          description: 'Master Admin or the client owner can now connect the exchange API key.',
          variant: 'default',
        });
      }
    } catch (err) {
      addToast({
        title: 'Failed to create client',
        description: err instanceof Error ? err.message : 'Error',
        variant: 'error',
      });
    }
  };

  const handleConnectAPI = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!connectTarget) return;
    setConnectError(null);
    if (deltaPaper && (creds.api_key || creds.api_secret)) return;
    if (!deltaPaper && (!creds.api_key.trim() || !creds.api_secret.trim())) {
      setConnectError('API Key and API Secret are required.');
      return;
    }
    if (isDemoToken) {
      setConnectError(
        'Cannot genuinely authenticate exchange API credentials in DEMO mode. Connect to the live Go backend to validate against the exchange.',
      );
      return;
    }
    setConnecting(true);
    try {
      const connected = await tradingApi.connectAccountAPI(
        connectTarget.id,
        {
          exchange_code: connectTarget.exchange_code,
          api_key: deltaPaper ? 'delta-paper-' + connectTarget.id : creds.api_key,
          api_secret: deltaPaper ? 'simulated-only' : creds.api_secret,
          passphrase: creds.passphrase || undefined,
        },
        rotating,
      );
      setCreds({ api_key: '', api_secret: '', passphrase: '' });
      setConnectTarget(null);
      queryClient.invalidateQueries({ queryKey: ['accounts'] });
      addToast({
        title:
          user?.trading_mode === 'PAPER'
            ? 'Paper connection saved · simulated validation'
            : 'Exchange connection saved',
        description: connectTarget.exchange_code === 'delta_india' && !deltaPaper && connected.permission_status !== 'READ_TRADE'
          ? 'Pending key approval. Ask the operator to review trading access, then refresh this account.'
          : `Check permissions and available funds before enabling replication on ${connectTarget.exchange_code.toUpperCase()}.`,
        variant: 'success',
      });
    } catch (err) {
      setConnectError(err instanceof Error ? err.message : 'Exchange authentication failed.');
    } finally {
      setConnecting(false);
    }
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-bold tracking-tight">
            {user?.role === 'client' ? 'My Linked Exchange Account' : 'Client Accounts'}
          </h1>
          <p className="text-xs text-muted-foreground">
            Manage independent client API authorizations, automated trading consent, and balances
          </p>
        </div>
        {user?.role !== 'client' && (
          <Button onClick={() => setAddOpen(true)}>
            <Plus className="h-4 w-4" /> Add Client
          </Button>
        )}
      </div>

      <Card>
        <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-3">
          <div className="relative w-full max-w-xs">
            <Search className="absolute left-2.5 top-2.5 h-4 w-4 text-muted-foreground" />
            <Input
              placeholder="Search client or ID..."
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              className="pl-8"
            />
          </div>
          <select
            value={statusFilter}
            onChange={(e) => setStatusFilter(e.target.value)}
            className="h-9 rounded-lg border border-border bg-background px-3 text-xs"
          >
            <option value="ALL">All Connections</option>
            <option value="CONNECTED">Connected</option>
            <option value="DISCONNECTED">Disconnected</option>
          </select>
        </CardHeader>

        <CardContent className="overflow-x-auto">
          <table className="w-full text-left text-xs">
            <thead>
              <tr className="border-b border-border text-muted-foreground">
                <th className="py-2.5 pr-4 font-medium">Client</th>
                <th className="py-2.5 pr-4 font-medium">Exchange</th>
                <th className="py-2.5 pr-4 font-medium">Connection</th>
                <th className="py-2.5 pr-4 font-medium">
                  {user?.role === 'client' ? 'Copy consent' : user?.role === 'master_trader' ? 'Auto Copy' : 'Operator pause'}
                </th>
                <th className="py-2.5 pr-4 font-medium">Available Balance</th>
                <th className="py-2.5 pr-4 font-medium">Daily P&L</th>
                <th className="py-2.5 pr-4 font-medium">Trades</th>
                <th className="py-2.5 font-medium">Actions</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border tabular-nums">
              {scopedAccounts.map((a) => (
                <tr key={a.id}>
                  <td className="py-3 pr-4">
                    <div className="font-medium">{a.client_name}</div>
                    <div className="text-[11px] text-muted-foreground">{a.client_id}</div>
                  </td>
                  <td className="py-3 pr-4 uppercase">{a.exchange_code}</td>
                  <td className="py-3 pr-4">
                    <Badge variant={a.connection_status === 'CONNECTED' ? 'success' : 'destructive'}>
                      {a.connection_status}
                    </Badge>
                    <div className="mt-1 text-[11px] text-muted-foreground">{a.permission_status}</div>
                    {a.sync_state && (
                      <div className="mt-1 text-[11px]">
                        {a.sync_state.replace(/_/g, ' ')} ·{' '}
                        {Date.parse(a.last_sync_at) > 0
                          ? new Date(a.last_sync_at).toLocaleTimeString()
                          : 'Never synced'}
                      </div>
                    )}
                  </td>
                  <td className="py-3 pr-4">
                    <Switch
                      checked={
                        isDemoToken
                          ? a.automated_trading_enabled
                          : user?.role === 'client'
                            ? !!a.consent_granted
                            : user?.role === 'master_trader'
                              ? !!(a.consent_granted && !a.operator_paused)
                              : !!a.operator_paused
                      }
                      onCheckedChange={(val) =>
                        handleToggleAuto(a, !isDemoToken && user?.role === 'platform_admin' ? !val : val)
                      }
                      ariaLabel={`${user?.role === 'client' ? 'Copy consent' : user?.role === 'master_trader' ? 'Auto copy' : 'Operator pause'} for ${a.client_name}`}
                    />
                    {!isDemoToken && (
                      <div className="mt-1 text-[11px] text-muted-foreground">
                        {!a.api_key_masked || a.connection_status === 'REVOKED'
                          ? 'Awaiting API key'
                          : !a.consent_granted
                            ? 'Paused (turn on to copy)'
                            : a.operator_paused
                              ? 'Paused by operator'
                              : a.sync_state !== 'SYNCED' ||
                                  !a.withdrawal_disabled ||
                                  a.permission_status !== 'READ_TRADE' ||
                                  !a.balance_available
                                ? 'Needs permission approval'
                                : 'Ready to copy'}
                      </div>
                    )}
                  </td>
                  <td className="py-3 pr-4">
                    {a.balance_available === false ? 'Unavailable' : formatUSDT(a.available_balance)}
                  </td>
                  <td
                    className={`py-3 pr-4 font-medium ${Number(a.daily_realized_pnl) >= 0 ? 'text-emerald-500' : 'text-rose-500'}`}
                  >
                    {formatUSDT(a.daily_realized_pnl)}
                  </td>
                  <td className="py-3 pr-4">{a.trades_today}</td>
                  <td className="py-3 flex items-center gap-1.5">
                    <Button size="sm" variant="outline" onClick={() => setSelectedAccount(a)}>
                      <Eye className="h-3.5 w-3.5" /> View
                    </Button>
                    {!isDemoToken && a.api_key_masked && a.connection_status !== 'REVOKED' && (
                      <Button
                        size="sm"
                        variant="outline"
                        disabled={!!refreshing || a.sync_state === 'SYNCING'}
                        onClick={() => refresh(a.id)}
                      >
                        {refreshing === a.id ? 'Refreshing…' : 'Refresh'}
                      </Button>
                    )}
                    {(user?.role === 'client' || user?.role === 'master_trader' || isDemoToken) && (
                      <Button
                        size="sm"
                        variant="secondary"
                        onClick={() => {
                          setCreds({ api_key: '', api_secret: '', passphrase: '' });
                          setConnectError(null);
                          setConnectTarget(a);
                        }}
                      >
                        <KeyRound className="h-3.5 w-3.5" />{' '}
                        {!isDemoToken && a.api_key_masked && a.connection_status !== 'REVOKED'
                          ? 'Rotate key'
                          : 'Connect API'}
                      </Button>
                    )}
                    {!isDemoToken && user?.role === 'master_trader' && a.api_key_masked && a.connection_status !== 'REVOKED' && (a.permission_status !== 'READ_TRADE' || !a.withdrawal_disabled) && (
                      <Button
                        size="sm"
                        variant="outline"
                        disabled={approving === a.id}
                        onClick={() => approve(a.id)}
                      >
                        {approving === a.id ? 'Approving…' : 'Approve'}
                      </Button>
                    )}
                    <Button size="sm" variant="destructive" onClick={() => setRevokeTarget(a)}>
                      <ShieldOff className="h-3.5 w-3.5" /> Revoke
                    </Button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </CardContent>
      </Card>

      {selectedAccount && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4">
          <Card className="w-full max-w-lg">
            <CardHeader>
              <CardTitle>
                {selectedAccount.client_name} — {selectedAccount.account_label}
              </CardTitle>
            </CardHeader>
            <CardContent className="space-y-2 text-xs">
              <div className="flex justify-between">
                <span>API Key (Masked):</span>
                <span className="font-mono">{selectedAccount.api_key_masked}</span>
              </div>
              <div className="flex justify-between">
                <span>Permissions:</span>
                <span>
                  {selectedAccount.permission_status} ·{' '}
                  {selectedAccount.withdrawal_disabled
                    ? 'Withdrawals disabled'
                    : 'Withdrawals unverified'}
                </span>
              </div>
              <div className="flex justify-between">
                <span>Sizing Mode:</span>
                <span>
                  {selectedAccount.sizing_mode} ({selectedAccount.master_multiplier}x)
                </span>
              </div>
              <div className="flex justify-between">
                <span>Max Order Value:</span>
                <span>{formatUSDT(selectedAccount.risk_limits.max_order_value_usdt)}</span>
              </div>
              <div className="pt-3 flex justify-end">
                <Button size="sm" onClick={() => setSelectedAccount(null)}>
                  Close
                </Button>
              </div>
            </CardContent>
          </Card>
        </div>
      )}

      {addOpen && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4">
          <Card className="w-full max-w-lg max-h-[90vh] overflow-y-auto">
            <CardHeader>
              <CardTitle>Add Client Account</CardTitle>
            </CardHeader>
            <CardContent>
              <form onSubmit={handleCreateClient} className="grid grid-cols-2 gap-3 text-xs">
                <div className="col-span-2">
                  <label className="mb-1 block font-medium">Client Full Name</label>
                  <Input
                    value={newClient.display_name}
                    onChange={(e) => setNewClient({ ...newClient, display_name: e.target.value })}
                    placeholder="e.g. Rohan Kapoor"
                  />
                </div>
                <div>
                  <label className="mb-1 block font-medium">Internal Client ID</label>
                  <Input
                    value={newClient.client_code}
                    onChange={(e) => setNewClient({ ...newClient, client_code: e.target.value })}
                    placeholder="CL-101"
                  />
                </div>
                <div>
                  <label className="mb-1 block font-medium">Email</label>
                  <Input
                    type="email"
                    value={newClient.email}
                    onChange={(e) => setNewClient({ ...newClient, email: e.target.value })}
                    placeholder="client@domain.com"
                  />
                </div>
                <div>
                  <label className="mb-1 block font-medium">Exchange (v1 Copy Trading)</label>
                  <select
                    value={newClient.exchange_code}
                    onChange={(e) =>
                      setNewClient({
                        ...newClient,
                        exchange_code: e.target.value as 'shark' | 'binance' | 'bybit' | 'okx' | 'delta_india',
                      })
                    }
                    className="h-9 w-full rounded-lg border border-border bg-background px-3 text-xs"
                  >
                    <option value="shark">Shark Exchange (Supported)</option>
                    <option value="delta_india">Delta Exchange India · Perpetual futures client</option>
                    <option value="binance" disabled>
                      Binance — Disabled (Must match Master SharkExchange)
                    </option>
                    <option value="bybit" disabled>
                      Bybit — Disabled (Must match Master SharkExchange)
                    </option>
                    <option value="okx" disabled>
                      OKX — Disabled (Must match Master SharkExchange)
                    </option>
                  </select>
                </div>
                <div>
                  <label className="mb-1 block font-medium">Account Label</label>
                  <Input
                    value={newClient.account_label}
                    onChange={(e) => setNewClient({ ...newClient, account_label: e.target.value })}
                    placeholder="Primary Trading Acct"
                  />
                </div>
                <div>
                  <label className="mb-1 block font-medium">Sizing Mode</label>
                  <select
                    value={newClient.sizing_mode}
                    onChange={(e) =>
                      setNewClient({
                        ...newClient,
                        sizing_mode: e.target.value as
                          | 'FIXED_QUANTITY'
                          | 'MASTER_MULTIPLIER'
                          | 'ALLOCATION_PERCENTAGE',
                      })
                    }
                    className="h-9 w-full rounded-lg border border-border bg-background px-3 text-xs"
                  >
                    <option value="MASTER_MULTIPLIER">Master Multiplier</option>
                    <option value="FIXED_QUANTITY">Fixed Quantity</option>
                    <option value="ALLOCATION_PERCENTAGE">Allocation %</option>
                  </select>
                </div>
                <div>
                  <label className="mb-1 block font-medium">Master Multiplier</label>
                  <Input
                    value={newClient.master_multiplier}
                    onChange={(e) => setNewClient({ ...newClient, master_multiplier: e.target.value })}
                  />
                </div>
                <div>
                  <label className="mb-1 block font-medium">Max Order Value ({newClient.exchange_code === 'delta_india' ? 'USD' : 'USDT'})</label>
                  <Input
                    value={newClient.max_order_value_usdt}
                    onChange={(e) =>
                      setNewClient({ ...newClient, max_order_value_usdt: e.target.value })
                    }
                  />
                </div>
                <div>
                  <label className="mb-1 block font-medium">Max Daily Loss ({newClient.exchange_code === 'delta_india' ? 'USD' : 'USDT'})</label>
                  <Input
                    value={newClient.max_daily_loss_usdt}
                    onChange={(e) => setNewClient({ ...newClient, max_daily_loss_usdt: e.target.value })}
                  />
                </div>
                <div className="col-span-2 flex justify-end gap-2 pt-2">
                  <Button type="button" variant="outline" onClick={() => setAddOpen(false)}>
                    Cancel
                  </Button>
                  <Button type="submit">Create & Proceed to API Setup</Button>
                </div>
              </form>
            </CardContent>
          </Card>
        </div>
      )}

      {connectTarget && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4">
          <Card className="w-full max-w-md">
            <CardHeader>
              <CardTitle>
                {rotating ? 'Rotate key for' : 'Connect'} {connectTarget.exchange_code.toUpperCase()} API
                — {connectTarget.client_name}
              </CardTitle>
            </CardHeader>
            <CardContent>
              <form onSubmit={handleConnectAPI} className="space-y-3 text-xs">
                <p className="text-muted-foreground">
                   {connectTarget.exchange_code === 'delta_india' ? (
                    <>BTC, ETH and SOL perpetual futures only. Test wallet access reads Delta India without saving your keys. {deltaPaper ? 'Paper setup uses simulated funds. Leave both fields blank for setup.' : 'Live copying requires operator review of this trading key, disabled withdrawals and your copy consent. Market copies can fill partially or expire at the price limit.'}</>
                  ) : <>Credentials are authenticated against {connectTarget.exchange_code.toUpperCase()}{' '}
                  server-side before saving. Never enter an exchange login password. Withdrawals must be
                  disabled.</>}
                </p>
                {connectError && (
                  <div
                    className="rounded-lg border border-rose-500/40 bg-rose-500/10 p-2.5 text-rose-500"
                    role="alert"
                  >
                    {connectError}
                  </div>
                )}
                <div>
                  <label className="mb-1 block font-medium">API Key</label>
                  <Input
                    aria-label="API Key"
                    value={creds.api_key}
                    onChange={(e) => setCreds({ ...creds, api_key: e.target.value })}
                  />
                </div>
                <div>
                  <label className="mb-1 block font-medium">API Secret</label>
                  <Input
                    type="password"
                    aria-label="API Secret"
                    value={creds.api_secret}
                    onChange={(e) => setCreds({ ...creds, api_secret: e.target.value })}
                  />
                </div>
                {connectTarget.exchange_code === 'okx' && (
                  <div>
                    <label className="mb-1 block font-medium">OKX Passphrase</label>
                    <Input
                      type="password"
                      value={creds.passphrase}
                      onChange={(e) => setCreds({ ...creds, passphrase: e.target.value })}
                    />
                  </div>
                )}
                <div className="flex justify-end gap-2 pt-2">
                  <Button
                    type="button"
                    variant="outline"
                    onClick={() => {
                      setCreds({ api_key: '', api_secret: '', passphrase: '' });
                      setConnectTarget(null);
                    }}
                  >
                    Cancel
                  </Button>
                   {connectTarget.exchange_code === 'delta_india' && !isDemoToken && (
                    <Button type="button" disabled={connecting || !creds.api_key || !creds.api_secret} onClick={testDelta}>Test wallet access</Button>
                  )}
                  <Button type="submit" disabled={connecting || (deltaPaper && Boolean(creds.api_key || creds.api_secret))}>
                    {connecting ? 'Validating...' : deltaPaper ? 'Set up paper client' : 'Validate & Encrypt'}
                  </Button>
                </div>
              </form>
            </CardContent>
          </Card>
        </div>
      )}

      <ConfirmDialog
        open={Boolean(revokeTarget)}
        title="Revoke Exchange API Access?"
        description={`This will disconnect ${revokeTarget?.client_name}'s API credentials and disable automated trading immediately.`}
        confirmLabel="Revoke Access"
        variant="destructive"
        onConfirm={handleRevoke}
        onCancel={() => setRevokeTarget(null)}
      />
    </div>
  );
};
