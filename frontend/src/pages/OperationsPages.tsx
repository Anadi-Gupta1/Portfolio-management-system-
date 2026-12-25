import { ConfirmationReport } from '@/components/reports/ConfirmationReport';
import { MasterAdminControls } from '@/components/settings/MasterAdminControls';
import {apiRequest} from '@/lib/api';
import React, { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Download, Sun, Moon, Bell } from 'lucide-react';
import { useAppStore } from '@/stores/useAppStore';
import { tradingApi } from '@/lib/tradingApi';
import { INITIAL_DEMO_ACCOUNTS } from '@/lib/demoFallback';
import { Badge, Button, Card, CardContent, CardHeader, CardTitle, EmptyState, Switch } from '@/components/ui/Primitives';

export const ReportsPage: React.FC = () => {
  const { accessToken, addToast } = useAppStore();
  const isDemoToken = accessToken?.startsWith('demo-local-token-');
  const [reportType, setReportType] = useState('DAILY_TRADE_REPORT');
  const [timezone, setTimezone] = useState('Asia/Kolkata');

  const { data: accounts = [] } = useQuery({
    queryKey: ['accounts'],
    queryFn: () => (isDemoToken ? Promise.resolve(INITIAL_DEMO_ACCOUNTS) : tradingApi.getAccounts()),
  });

  if (!isDemoToken) return <div className="space-y-6"><h1 className="text-xl font-bold tracking-tight">Reports &amp; Exports</h1><ConfirmationReport /></div>;

  const handleExportCSV = () => {
    const header = 'Client,Exchange,Status,AvailableBalance,DailyRealizedPnL,TradesToday\n';
    const rows = accounts
      .map((a) => [a.client_name, a.exchange_code, a.connection_status, a.available_balance, a.daily_realized_pnl, a.trades_today].join(','))
      .join('\n');
    const blob = new Blob([header + rows], { type: 'text/csv;charset=utf-8;' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `${reportType.toLowerCase()}_${new Date().toISOString().slice(0, 10)}.csv`;
    a.click();
    URL.revokeObjectURL(url);
    addToast({ title: 'Report Exported (CSV)', description: `Timezone: ${timezone}`, variant: 'success' });
  };

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-xl font-bold tracking-tight">Reports & Exports</h1>
        <p className="text-xs text-muted-foreground">
          Automated daily and custom-range reports in configurable timezone (default Asia/Kolkata)
        </p>
      </div>

      <Card>
        <CardHeader><CardTitle>Generate Report</CardTitle></CardHeader>
        <CardContent className="flex flex-wrap items-end gap-4">
          <div>
            <label className="mb-1 block text-xs text-muted-foreground">Report Type</label>
            <select value={reportType} onChange={(e) => setReportType(e.target.value)} className="h-9 rounded-lg border border-border bg-background px-3 text-xs">
              <option value="DAILY_TRADE_REPORT">Daily Trade Report</option>
              <option value="CLIENT_PNL_REPORT">Client-Wise P&L Report</option>
              <option value="LATENCY_REPORT">Latency Performance Report</option>
              <option value="FAILED_EXECUTION_REPORT">Failed Execution Report</option>
            </select>
          </div>
          <div>
            <label className="mb-1 block text-xs text-muted-foreground">Reporting Timezone</label>
            <select value={timezone} onChange={(e) => setTimezone(e.target.value)} className="h-9 rounded-lg border border-border bg-background px-3 text-xs">
              <option value="Asia/Kolkata">Asia/Kolkata (IST)</option>
              <option value="UTC">UTC</option>
            </select>
          </div>
          <Button onClick={handleExportCSV}><Download className="h-4 w-4" /> Export CSV</Button>
          <Button variant="outline" onClick={() => window.print()}>Print / Save PDF</Button>
        </CardContent>
      </Card>
    </div>
  );
};

export const NotificationsPage: React.FC = () => {
  const { accessToken, addToast } = useAppStore();
  const isDemoToken = accessToken?.startsWith('demo-local-token-');

  const [prefs, setPrefs] = useState({ inApp: false, email: false, whatsapp: false });
  const [saving,setSaving] = useState(false);
  const preferences = useQuery({
    queryKey:['daily-preferences'], enabled:!isDemoToken,
    queryFn:()=>apiRequest<typeof prefs>('/notifications/daily'),
  });
  React.useEffect(()=>{ if(preferences.data) setPrefs(preferences.data); },[preferences.data]);
  async function change(key:keyof typeof prefs,value:boolean) {
    if(saving) return;
    const next = {...prefs,[key]:value};
    setSaving(true);
    try {
      const saved=isDemoToken?next:await apiRequest<typeof prefs>('/notifications/daily',{method:'PUT',body:JSON.stringify(next)});
      setPrefs(saved);
      if(!isDemoToken) await preferences.refetch();
      addToast({title:isDemoToken?'Demo preference updated':'Daily preference saved',variant:'success'});
    } catch {addToast({title:'Could not save. Check your profile contact details.',variant:'error'});}
    finally {setSaving(false);}
  }

  const { data: items = [] } = useQuery({
    queryKey: ['notifications'],
    queryFn: () =>
      isDemoToken
        ? Promise.resolve([
            {
              id: 'n-1',
              channel: 'IN_APP',
              event_type: 'TRADE_FILLED',
              title: 'Master BUY BTC/USDT Completed',
              body: '7 accounts filled, 1 partially filled, 2 skipped due to disconnect/pause.',
              delivery_status: 'DELIVERED',
              created_at: new Date().toISOString(),
            },
          ])
        : tradingApi.getNotifications(),
  });

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-xl font-bold tracking-tight">Notifications Center</h1>
        <p className="text-xs text-muted-foreground">In-app, Email, and WhatsApp Business delivery tracking</p>
      </div>

      <Card>
        <CardHeader><CardTitle>Daily reports · UTC</CardTitle></CardHeader>
        <CardContent className="flex flex-wrap gap-6 text-xs"><p className="w-full text-muted-foreground">Opt in using your profile contacts. External delivery requires configured providers.</p>
          <div className="flex items-center gap-2">
            <span>In-App</span>
            <Switch checked={prefs.inApp} onCheckedChange={(v) => change('inApp',v)} />
          </div>
          <div className="flex items-center gap-2">
            <span>Email</span>
            <Switch checked={prefs.email} onCheckedChange={(v) => change('email',v)} />
          </div>
          <div className="flex items-center gap-2">
            <span>WhatsApp Business</span>
            <Switch checked={prefs.whatsapp} onCheckedChange={(v) => change('whatsapp',v)} />
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader><CardTitle>Delivery Log</CardTitle></CardHeader>
        <CardContent className="space-y-2">
          {items.length === 0 ? (
            <EmptyState title="No notifications yet" description="Execution and risk alerts will appear here." icon={<Bell className="h-6 w-6" />} />
          ) : (
            items.map((n) => (
              <div key={n.id} className="flex items-start justify-between rounded-lg border border-border p-3 text-xs">
                <div>
                  <p className="font-semibold">{n.title}</p>
                  <p className="text-muted-foreground">{n.body}</p>
                </div>
                <Badge variant={n.delivery_status === 'DELIVERED' ? 'success' : 'default'}>{n.channel} · {n.delivery_status}</Badge>
              </div>
            ))
          )}
        </CardContent>
      </Card>
    </div>
  );
};

export const AuditLogsPage: React.FC = () => {
  const { accessToken } = useAppStore();
  const isDemoToken = accessToken?.startsWith('demo-local-token-');

  const { data: logs = [] } = useQuery({
    queryKey: ['audit'],
    queryFn: () =>
      isDemoToken
        ? Promise.resolve([
            {
              id: 'aud-1',
              actor_user_id: 'demo-master_trader',
              actor_role: 'master_trader',
              action: 'MASTER_ORDER_SUBMITTED',
              resource_type: 'master_trade_command',
              resource_id: 'mt-demo-100',
              details: 'BUY 0.05 BTC/USDT (8 eligible, 2 ineligible)',
              created_at: new Date().toISOString(),
            },
          ])
        : tradingApi.getAuditLogs(),
  });

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-xl font-bold tracking-tight">Security & Operational Audit Logs</h1>
        <p className="text-xs text-muted-foreground">Immutable trail of trading commands, risk changes, and emergency stops</p>
      </div>

      <Card>
        <CardContent className="pt-5 overflow-x-auto">
          <table className="w-full text-left text-xs">
            <thead>
              <tr className="border-b border-border text-muted-foreground">
                <th className="py-2 pr-4">Timestamp</th>
                <th className="py-2 pr-4">Actor</th>
                <th className="py-2 pr-4">Action</th>
                <th className="py-2 pr-4">Resource</th>
                <th className="py-2">Details</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border">
              {logs.map((l) => (
                <tr key={l.id}>
                  <td className="py-2.5 pr-4 font-mono">{new Date(l.created_at).toLocaleString()}</td>
                  <td className="py-2.5 pr-4">{l.actor_role}</td>
                  <td className="py-2.5 pr-4"><Badge variant="outline">{l.action}</Badge></td>
                  <td className="py-2.5 pr-4 font-mono">{l.resource_type}</td>
                  <td className="py-2.5 text-muted-foreground">{l.details}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </CardContent>
      </Card>
    </div>
  );
};

export const SettingsPage: React.FC = () => {
  const { theme, setTheme, user, accessToken } = useAppStore();
  const isDemoToken = accessToken?.startsWith('demo-local-token-');

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-xl font-bold tracking-tight">Platform Settings</h1>
        <p className="text-xs text-muted-foreground">Appearance, timezone, trading mode, role access, and session security</p>
      </div>

      <div className="grid gap-4 md:grid-cols-2">
        <Card>
          <CardHeader><CardTitle>Appearance & Theme</CardTitle></CardHeader>
          <CardContent className="flex items-center justify-between text-xs">
            <div>
              <p className="font-medium">Color Theme</p>
              <p className="text-muted-foreground">Persists across reloads and updates all surfaces & charts.</p>
            </div>
            <div className="flex gap-2">
              <Button size="sm" variant={theme === 'dark' ? 'primary' : 'outline'} onClick={() => setTheme('dark')}>
                <Moon className="h-3.5 w-3.5" /> Dark
              </Button>
              <Button size="sm" variant={theme === 'light' ? 'primary' : 'outline'} onClick={() => setTheme('light')}>
                <Sun className="h-3.5 w-3.5" /> Light
              </Button>
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader><CardTitle>Active Session</CardTitle></CardHeader>
          <CardContent className="space-y-1.5 text-xs">
            <div className="flex justify-between"><span className="text-muted-foreground">Email</span><span>{user?.email}</span></div>
            <div className="flex justify-between"><span className="text-muted-foreground">Role</span><span>{user?.role === 'master_trader' ? 'Master Admin (Full Access)' : user?.role === 'platform_admin' ? 'Restricted Admin' : 'Client'}</span></div>
            <div className="flex justify-between"><span className="text-muted-foreground">Trading Mode</span><Badge variant={user?.trading_mode === 'LIVE' ? 'destructive' : user?.trading_mode === 'PAPER' ? 'warning' : 'default'}>{user?.trading_mode}</Badge></div>
            <div className="flex justify-between"><span className="text-muted-foreground">Report Timezone</span><span>Asia/Kolkata</span></div>
          </CardContent>
        </Card>
      </div>

      {!isDemoToken && user?.role === 'master_trader' && <MasterAdminControls />}

      {user?.role === 'platform_admin' && (
        <Card className="border-amber-500/40">
          <CardHeader><CardTitle>Restricted Admin Access</CardTitle></CardHeader>
          <CardContent className="space-y-2 text-xs text-muted-foreground">
            <p>Your account has <strong>Restricted Admin (platform_admin)</strong> permissions. You can monitor operations, add clients, pause exchanges, view audit logs, and activate the Emergency Stop.</p>
            <p>Dangerous actions are blocked server-side and reserved exclusively for <strong>Master Admin (master_trader)</strong>: switching PAPER ↔ LIVE trading mode, managing Master Exchange API keys, approving Delta live key fingerprints, releasing Emergency Stop, and managing team roles.</p>
          </CardContent>
        </Card>
      )}
    </div>
  );
};
