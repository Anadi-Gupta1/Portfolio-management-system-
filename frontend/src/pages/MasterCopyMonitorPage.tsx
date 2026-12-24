import React, { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Radio,
  KeyRound,
  RefreshCw,
  ShieldCheck,
  ShieldOff,
  CheckCircle2,
  AlertTriangle,
  Activity,
} from 'lucide-react';
import { useAppStore } from '@/stores/useAppStore';
import { tradingApi, type MasterConnectionState } from '@/lib/tradingApi';
import { INITIAL_DEMO_ACCOUNTS, INITIAL_DEMO_EXECUTIONS } from '@/lib/demoFallback';
import { formatUSDT } from '@/lib/decimal';
import {
  Badge,
  Button,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  ConfirmDialog,
  EmptyState,
  Input,
  Switch,
} from '@/components/ui/Primitives';

const DEFAULT_MASTER_STATE: MasterConnectionState = {
  exchange_code: 'shark',
  connection_status: 'DISCONNECTED',
  api_key_masked: '',
  permission_status: 'UNVERIFIED',
  withdrawal_disabled: false,
  replication_policy: 'ON_FILL',
  auto_copy_enabled: true,
  listener: {
    ws_status: 'DISCONNECTED',
    reconnect_count: 0,
    last_cursor: '',
  },
};

export const MasterCopyMonitorPage: React.FC = () => {
  const { user, accessToken, addToast } = useAppStore();
  const isDemoToken = accessToken?.startsWith('demo-local-token-');
  const queryClient = useQueryClient();

  const [connectModalOpen, setConnectModalOpen] = useState(false);
  const [revokeOpen, setRevokeOpen] = useState(false);
  const [apiKey, setApiKey] = useState('');
  const [apiSecret, setApiSecret] = useState('');
  const [policy, setPolicy] = useState<'ON_FILL' | 'ON_ACCEPT'>('ON_FILL');
  const [connectError, setConnectError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const { data: masterState = DEFAULT_MASTER_STATE } = useQuery({
    queryKey: ['master-connection'],
    queryFn: () => (isDemoToken ? Promise.resolve(DEFAULT_MASTER_STATE) : tradingApi.getMasterConnection()),
    refetchInterval: isDemoToken ? false : 5000,
  });

  const { data: masterEvents = [] } = useQuery({
    queryKey: ['master-events'],
    queryFn: () => (isDemoToken ? Promise.resolve([]) : tradingApi.getMasterEvents()),
    refetchInterval: isDemoToken ? false : 3000,
  });

  const { data: accounts = [] } = useQuery({
    queryKey: ['accounts'],
    queryFn: () => (isDemoToken ? Promise.resolve(INITIAL_DEMO_ACCOUNTS) : tradingApi.getAccounts()),
  });

  const { data: executions = [] } = useQuery({
    queryKey: ['executions'],
    queryFn: () => (isDemoToken ? Promise.resolve(INITIAL_DEMO_EXECUTIONS) : tradingApi.getExecutions()),
    refetchInterval: isDemoToken ? false : 3000,
  });

  const { data: exchanges = [] } = useQuery({
    queryKey: ['exchanges'],
    queryFn: () => tradingApi.getExchanges(),
    enabled: !isDemoToken,
    refetchInterval: 15000,
  });
  const deltaReady = exchanges.some((e) => e.code === 'delta_india' && e.is_enabled && !e.is_paused);
  const eligibleClients = accounts.filter((a) =>
    (a.exchange_code === 'shark' || (a.exchange_code === 'delta_india' && deltaReady && a.permission_status === 'READ_TRADE' && a.withdrawal_disabled && a.balance_available)) &&
    a.connection_status === 'CONNECTED' && a.automated_trading_enabled,
  );
  const ineligibleClients = accounts.filter((a) => !eligibleClients.includes(a));

  const handleConnectMaster = async (e: React.FormEvent) => {
    e.preventDefault();
    setConnectError(null);
    if (!apiKey.trim() || !apiSecret.trim()) {
      setConnectError('SharkExchange Master API Key and Secret are required.');
      return;
    }
    if (isDemoToken) {
      setConnectError(
        'DEMO mode cannot authenticate real SharkExchange Master API keys. Sign in with the running Go backend to connect and listen to SharkExchange.',
      );
      return;
    }
    setSubmitting(true);
    try {
      await tradingApi.connectMasterExchange({
        exchange_code: 'shark',
        api_key: apiKey,
        api_secret: apiSecret,
        replication_policy: policy,
      });
      setApiKey('');
      setApiSecret('');
      setConnectModalOpen(false);
      queryClient.invalidateQueries({ queryKey: ['master-connection'] });
      addToast({
        title: 'Master SharkExchange Connected',
        description: 'Read-only credentials validated & encrypted; private WebSocket + REST listener started.',
        variant: 'success',
      });
    } catch (err) {
      setConnectError(err instanceof Error ? err.message : 'Master API validation failed.');
    } finally {
      setSubmitting(false);
    }
  };

  const handleTest = async () => {
    if (isDemoToken) {
      addToast({ title: 'Connect to live backend to test SharkExchange API', variant: 'warning' });
      return;
    }
    try {
      await tradingApi.testMasterConnection();
      queryClient.invalidateQueries({ queryKey: ['master-connection'] });
      addToast({ title: 'Master API Connection Verified', variant: 'success' });
    } catch (err) {
      addToast({ title: 'Master API Test Failed', description: err instanceof Error ? err.message : 'Error', variant: 'error' });
    }
  };

  const handleReconcile = async () => {
    if (isDemoToken) {
      addToast({ title: 'Connect to live backend to reconcile SharkExchange orders', variant: 'warning' });
      return;
    }
    try {
      const res = await tradingApi.reconcileMaster();
      queryClient.invalidateQueries({ queryKey: ['master-events'] });
      addToast({ title: 'REST Reconciliation Complete', description: `${res.new_events_detected} new events ingested.`, variant: 'success' });
    } catch (err) {
      addToast({ title: 'Reconciliation Failed', description: err instanceof Error ? err.message : 'Error', variant: 'error' });
    }
  };

  const handleRevoke = async () => {
    try {
      if (!isDemoToken) {
        await tradingApi.revokeMasterConnection();
        queryClient.invalidateQueries({ queryKey: ['master-connection'] });
      }
      addToast({ title: 'Master SharkExchange API Revoked', description: 'Listener stopped and active credentials purged.', variant: 'warning' });
    } finally {
      setRevokeOpen(false);
    }
  };

  const handleToggleAutoCopy = async (enabled: boolean) => {
    if (isDemoToken) {
      addToast({ title: 'Auto-copy toggle requires connected Go backend', variant: 'warning' });
      return;
    }
    await tradingApi.setMasterAutomation(enabled, masterState.replication_policy);
    queryClient.invalidateQueries({ queryKey: ['master-connection'] });
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-bold tracking-tight">Master Copy-Trading Monitor</h1><MonitorClock />
          <p className="text-xs text-muted-foreground">
            Trade directly on SharkExchange. ApexSync listens to your Master API and automatically replicates trades to eligible clients. Delta India futures · {deltaReady ? user?.trading_mode : 'disabled or paused'}.
          </p>
        </div>
        <div className="flex items-center gap-2">
          <Button variant="outline" size="sm" onClick={handleReconcile}>
            <RefreshCw className="h-3.5 w-3.5" /> Reconcile Master Orders
          </Button>
          <Button size="sm" onClick={() => { setConnectError(null); setConnectModalOpen(true); }}>
            <KeyRound className="h-3.5 w-3.5" />
            {masterState.connection_status === 'CONNECTED' ? 'Reconnect Master API' : 'Connect Master SharkExchange API'}
          </Button>
        </div>
      </div>

      {/* Master Exchange Connection Status Card */}
      <Card>
        <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-2">
            <Radio className={`h-4 w-4 ${masterState.connection_status === 'CONNECTED' ? 'text-emerald-500' : 'text-amber-500'}`} />
            <CardTitle>Master Exchange Connection (SharkExchange)</CardTitle>
          </div>
          <div className="flex items-center gap-2">
            <Badge variant={masterState.connection_status === 'CONNECTED' ? 'success' : 'warning'}>
              API: {masterState.connection_status}
            </Badge>
            <Badge variant={masterState.listener.ws_status === 'CONNECTED' ? 'success' : 'outline'}>
              Stream: {masterState.listener.ws_status}
            </Badge>
          </div>
        </CardHeader>
        <CardContent className="grid gap-4 md:grid-cols-4 text-xs">
          <div className="rounded-lg border border-border p-3 space-y-1">
            <span className="text-muted-foreground">Masked API Key</span>
            <p className="font-mono font-semibold">{masterState.api_key_masked || 'Not connected'}</p>
            <p className="text-[11px] text-muted-foreground">Perm: {masterState.permission_status} (Minimum Read)</p>
          </div>
          <div className="rounded-lg border border-border p-3 space-y-1">
            <span className="text-muted-foreground">Replication Policy</span>
            <p className="font-semibold">{masterState.replication_policy}</p>
            <div className="flex items-center justify-between pt-1">
              <span className="text-[11px] text-muted-foreground">Auto-Copy Enabled</span>
              <Switch
                checked={masterState.auto_copy_enabled}
                onCheckedChange={handleToggleAutoCopy}
                ariaLabel="Toggle automatic master copy-trading"
              />
            </div>
          </div>
          <div className="rounded-lg border border-border p-3 space-y-1">
            <span className="text-muted-foreground">Client Eligibility</span>
            <p className="font-semibold text-emerald-500">{eligibleClients.length} Eligible</p>
            <p className="text-[11px] text-muted-foreground">{ineligibleClients.length} Ineligible / Disconnected / Other Exchange</p>
          </div>
          <div className="rounded-lg border border-border p-3 space-y-2">
            <span className="text-muted-foreground">Last Sync / Event</span>
            <p className="font-mono text-[11px]">
              {masterState.last_event_at ? new Date(masterState.last_event_at).toLocaleString() : 'Awaiting SharkExchange trade'}
            </p>
            <div className="flex gap-2">
              <Button size="sm" variant="outline" onClick={handleTest}>Test</Button>
              {masterState.connection_status === 'CONNECTED' && (
                <Button size="sm" variant="destructive" onClick={() => setRevokeOpen(true)}>
                  <ShieldOff className="h-3.5 w-3.5" /> Revoke
                </Button>
              )}
            </div>
          </div>
        </CardContent>
      </Card>

      {/* Detected Master Events & Master-vs-Client Execution Matrix */}
      <div className="grid gap-6 lg:grid-cols-2">
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2">
              <Activity className="h-4 w-4 text-primary" /> Detected Master Events (SharkExchange)
            </CardTitle>
          </CardHeader>
          <CardContent className="overflow-x-auto">
            {masterEvents.length === 0 ? (
              <EmptyState
                title="No Master events detected yet"
                description="Connect your Master SharkExchange API and place a trade on SharkExchange. Detected orders, fills, and exits appear here automatically."
              />
            ) : (
              <table className="w-full text-left text-xs tabular-nums">
                <thead>
                  <tr className="border-b border-border text-muted-foreground">
                    <th className="py-2 pr-3">Order ID</th>
                    <th className="py-2 pr-3">Pair / Side</th>
                    <th className="py-2 pr-3">Delta / Filled</th>
                    <th className="py-2 pr-3">Source</th>
                    <th className="py-2">Copy Status</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-border">
                  {masterEvents.map((ev) => (
                    <tr key={ev.dedup_key}>
                      <td className="py-2 pr-3 font-mono">{ev.exchange_order_id}</td>
                      <td className="py-2 pr-3">
                        {ev.symbol} <Badge variant={ev.side === 'BUY' ? 'success' : 'destructive'}>{ev.reduce_only ? 'EXIT' : ev.side}</Badge>
                      </td>
                      <td className="py-2 pr-3">{ev.delta_copy_qty} / {ev.filled_qty}</td>
                      <td className="py-2 pr-3">{ev.source_channel}</td>
                      <td className="py-2">
                        <Badge variant={ev.copy_status === 'DISPATCHED' ? 'success' : 'warning'}>
                          {ev.copy_status} ({ev.eligible_count}/{ev.eligible_count + ev.ineligible_count})
                        </Badge>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>Client Copy Execution Status</CardTitle>
          </CardHeader>
          <CardContent className="overflow-x-auto">
            {executions.length === 0 ? (
              <EmptyState title="No client copy orders yet" description="Client executions triggered by Master activity will stream here live." />
            ) : (
              <table className="w-full text-left text-xs tabular-nums">
                <thead>
                  <tr className="border-b border-border text-muted-foreground">
                    <th className="py-2 pr-3">Client</th>
                    <th className="py-2 pr-3">Pair</th>
                    <th className="py-2 pr-3">Filled</th>
                    <th className="py-2 pr-3">Avg Price</th>
                    <th className="py-2 pr-3">Dispatch UTC</th><th className="py-2 pr-3">Latency</th>
                    <th className="py-2">Status</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-border">
                  {executions.slice(0, 10).map((ex) => (
                    <tr key={ex.job_id}>
                      <td className="py-2 pr-3 font-medium">{ex.client_name}</td>
                      <td className="py-2 pr-3">{ex.symbol}</td>
                      <td className="py-2 pr-3">{ex.filled_quantity}/{ex.requested_quantity}</td>
                      <td className="py-2 pr-3">{formatUSDT(ex.avg_fill_price)}</td>
                      <td className="py-2 pr-3 font-mono">{ex.dispatched_at ? new Date(ex.dispatched_at).toISOString().slice(11,23) : "—"}</td><td className="py-2 pr-3">{ex.dispatched_at ? ex.worker_latency_ms+" ms" : "—"}</td>
                      <td className="py-2">
                        <Badge variant={ex.status === 'FILLED' ? 'success' : ex.status === 'PARTIALLY_FILLED' ? 'warning' : 'destructive'}>
                          {ex.status === 'FILLED' ? <CheckCircle2 className="mr-1 h-3 w-3" /> : <AlertTriangle className="mr-1 h-3 w-3" />}
                          {ex.status}
                        </Badge>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </CardContent>
        </Card>
      </div>

      {/* Connect Master SharkExchange API Modal */}
      {connectModalOpen && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4">
          <Card className="w-full max-w-md">
            <CardHeader>
              <CardTitle className="flex items-center gap-2">
                <ShieldCheck className="h-4 w-4 text-emerald-500" /> Connect Master SharkExchange API
              </CardTitle>
            </CardHeader>
            <CardContent>
              <form onSubmit={handleConnectMaster} className="space-y-3 text-xs">
                <p className="text-muted-foreground">
                  This connection is exclusively for listening to your Master SharkExchange orders & fills. Use minimum read-only permissions (never enable withdrawals, and never enter your exchange login password).
                </p>
                {connectError && (
                  <div className="rounded-lg border border-rose-500/40 bg-rose-500/10 p-2.5 text-rose-500" role="alert">
                    {connectError}
                  </div>
                )}
                <div>
                  <label className="mb-1 block font-medium">Master SharkExchange API Key</label>
                  <Input value={apiKey} onChange={(e) => setApiKey(e.target.value)} placeholder="SharkExchange Master API Key" />
                </div>
                <div>
                  <label className="mb-1 block font-medium">Master SharkExchange API Secret</label>
                  <Input type="password" value={apiSecret} onChange={(e) => setApiSecret(e.target.value)} placeholder="••••••••" />
                </div>
                <div>
                  <label className="mb-1 block font-medium">Copy Trigger Policy</label>
                  <select
                    value={policy}
                    onChange={(e) => setPolicy(e.target.value as 'ON_FILL' | 'ON_ACCEPT')}
                    className="h-9 w-full rounded-lg border border-border bg-background px-3 text-xs"
                  >
                    <option value="ON_FILL">ON_FILL (Replicate actual fill deltas — Recommended)</option>
                    <option value="ON_ACCEPT">ON_ACCEPT (Replicate when Master order is accepted)</option>
                  </select>
                </div>
                <div className="flex justify-end gap-2 pt-2">
                  <Button type="button" variant="outline" onClick={() => setConnectModalOpen(false)}>Cancel</Button>
                  <Button type="submit" disabled={submitting}>{submitting ? 'Authenticating...' : 'Validate, Encrypt & Listen'}</Button>
                </div>
              </form>
            </CardContent>
          </Card>
        </div>
      )}

      <ConfirmDialog
        open={revokeOpen}
        title="Revoke Master SharkExchange API?"
        description="This immediately stops the Master Trade Listener and revokes encrypted Master API credentials."
        confirmLabel="Revoke Master API"
        variant="destructive"
        onConfirm={handleRevoke}
        onCancel={() => setRevokeOpen(false)}
      />
    </div>
  );
};

function MonitorClock() {
  const [now, setNow] = useState(() => new Date());
  React.useEffect(() => {
    const timer = window.setInterval(() => setNow(new Date()), 100);
    return () => window.clearInterval(timer);
  }, []);
  return <time className="font-mono text-xs tabular-nums text-muted-foreground" dateTime={now.toISOString()}>
    {now.toISOString().slice(11,23)} UTC · Device clock
  </time>;
}
