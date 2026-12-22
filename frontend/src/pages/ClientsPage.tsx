import React, { useMemo, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Search, Eye, ShieldOff } from 'lucide-react';
import { useAppStore } from '@/stores/useAppStore';
import { tradingApi, type ClientAccount } from '@/lib/tradingApi';
import { INITIAL_DEMO_ACCOUNTS } from '@/lib/demoFallback';
import { formatUSDT } from '@/lib/decimal';
import { Badge, Button, Card, CardContent, CardHeader, CardTitle, ConfirmDialog, Input, Switch } from '@/components/ui/Primitives';

export const ClientsPage: React.FC = () => {
  const { user, accessToken, addToast } = useAppStore();
  const isDemoToken = accessToken?.startsWith('demo-local-token-');
  const queryClient = useQueryClient();

  const [search, setSearch] = useState('');
  const [statusFilter, setStatusFilter] = useState('ALL');
  const [demoAccounts, setDemoAccounts] = useState<ClientAccount[]>(INITIAL_DEMO_ACCOUNTS);
  const [selectedAccount, setSelectedAccount] = useState<ClientAccount | null>(null);
  const [revokeTarget, setRevokeTarget] = useState<ClientAccount | null>(null);

  const { data: fetchedAccounts = [] } = useQuery({
    queryKey: ['accounts'],
    queryFn: () => (isDemoToken ? Promise.resolve(demoAccounts) : tradingApi.getAccounts()),
  });

  const baseAccounts = isDemoToken ? demoAccounts : fetchedAccounts;
  const scopedAccounts = useMemo(() => {
    return baseAccounts
      .filter((a) => (user?.role === 'client' && user.client_id ? a.client_id === user.client_id : true))
      .filter((a) => (statusFilter === 'ALL' ? true : a.connection_status === statusFilter))
      .filter((a) =>
        `${a.client_name} ${a.client_id} ${a.exchange_code}`.toLowerCase().includes(search.toLowerCase()),
      );
  }, [baseAccounts, user, statusFilter, search]);

  const handleToggleAuto = async (acct: ClientAccount, nextVal: boolean) => {
    if (isDemoToken) {
      setDemoAccounts((prev) => prev.map((a) => (a.id === acct.id ? { ...a, automated_trading_enabled: nextVal } : a)));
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
      addToast({ title: 'Update Failed', description: err instanceof Error ? err.message : 'Error', variant: 'error' });
    }
  };

  const handleRevoke = () => {
    if (!revokeTarget) return;
    if (isDemoToken) {
      setDemoAccounts((prev) =>
        prev.map((a) =>
          a.id === revokeTarget.id ? { ...a, connection_status: 'DISCONNECTED', automated_trading_enabled: false } : a,
        ),
      );
    }
    addToast({ title: `API Access Revoked for ${revokeTarget.client_name}`, variant: 'warning' });
    setRevokeTarget(null);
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
                <th className="py-2.5 pr-4 font-medium">Auto Trading</th>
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
                  </td>
                  <td className="py-3 pr-4">
                    <Switch
                      checked={a.automated_trading_enabled}
                      onCheckedChange={(val) => handleToggleAuto(a, val)}
                      ariaLabel={`Toggle automated trading for ${a.client_name}`}
                    />
                  </td>
                  <td className="py-3 pr-4">{formatUSDT(a.available_balance)}</td>
                  <td className={`py-3 pr-4 font-medium ${Number(a.daily_realized_pnl) >= 0 ? 'text-emerald-500' : 'text-rose-500'}`}>
                    {formatUSDT(a.daily_realized_pnl)}
                  </td>
                  <td className="py-3 pr-4">{a.trades_today}</td>
                  <td className="py-3 flex items-center gap-1.5">
                    <Button size="sm" variant="outline" onClick={() => setSelectedAccount(a)}>
                      <Eye className="h-3.5 w-3.5" /> View
                    </Button>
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
              <CardTitle>{selectedAccount.client_name} — {selectedAccount.account_label}</CardTitle>
            </CardHeader>
            <CardContent className="space-y-2 text-xs">
              <div className="flex justify-between"><span>API Key (Masked):</span><span className="font-mono">{selectedAccount.api_key_masked}</span></div>
              <div className="flex justify-between"><span>Permissions:</span><span>{selectedAccount.permission_status} (Withdrawals Disabled)</span></div>
              <div className="flex justify-between"><span>Sizing Mode:</span><span>{selectedAccount.sizing_mode} ({selectedAccount.master_multiplier}x)</span></div>
              <div className="flex justify-between"><span>Max Order Value:</span><span>{formatUSDT(selectedAccount.risk_limits.max_order_value_usdt)}</span></div>
              <div className="pt-3 flex justify-end">
                <Button size="sm" onClick={() => setSelectedAccount(null)}>Close</Button>
              </div>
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
