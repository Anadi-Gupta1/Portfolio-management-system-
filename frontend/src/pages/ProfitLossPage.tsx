import React from 'react';
import { useQuery } from '@tanstack/react-query';
import { useAppStore } from '@/stores/useAppStore';
import { tradingApi } from '@/lib/tradingApi';
import { INITIAL_DEMO_ACCOUNTS } from '@/lib/demoFallback';
import { formatUSDT, toDecimal } from '@/lib/decimal';
import { Badge, Card, CardContent, CardHeader, CardTitle } from '@/components/ui/Primitives';
import { ConfirmationReport } from '@/components/reports/ConfirmationReport';

export const ProfitLossPage: React.FC = () => {
  const { user, accessToken } = useAppStore();
  const isDemoToken = accessToken?.startsWith('demo-local-token-');

  const { data: accounts = [] } = useQuery({
    queryKey: ['accounts'],
    queryFn: () => (isDemoToken ? Promise.resolve(INITIAL_DEMO_ACCOUNTS) : tradingApi.getAccounts()),
  });

  const scoped =
    user?.role === 'client' && user.client_id
      ? accounts.filter((a) => a.client_id === user.client_id)
      : accounts;
  const delta = scoped.filter((a) => a.exchange_code === 'delta_india');
  const totalUSD = delta.reduce((sum, a) => sum.add(toDecimal(a.daily_realized_pnl)), toDecimal(0));
  const totalRealized = scoped.filter((a) => a.exchange_code !== 'delta_india').reduce(
    (acc, a) => acc.add(toDecimal(a.daily_realized_pnl)),
    toDecimal(0),
  );

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-bold tracking-tight">Profit & Loss Ledger</h1>
          <p className="text-xs text-muted-foreground">
            Session estimates use confirmed order quantities. Funding and external transfers are
            excluded.
          </p>
        </div>
        <Badge variant="outline">Cost Basis: WEIGHTED_AVERAGE</Badge>
      </div>

      <div className="grid gap-4 sm:grid-cols-3">
        <Card>
          <CardContent className="p-4">
            <p className="text-xs text-muted-foreground">Total Realized P&L</p>
            <p className="mt-1 text-xl font-bold tabular-nums text-emerald-500">
              {formatUSDT(totalRealized)} USDT
              {delta.length > 0 && <span className="block">{formatUSDT(totalUSD)} USD</span>}
            </p>
          </CardContent>
        </Card>
        <Card>
          <CardContent className="p-4">
            <p className="text-xs text-muted-foreground">Tracked Accounts</p>
            <p className="mt-1 text-xl font-bold tabular-nums">{scoped.length}</p>
          </CardContent>
        </Card>
        <Card>
          <CardContent className="p-4">
            <p className="text-xs text-muted-foreground">Accounting Status</p>
            <p className="mt-1 text-xl font-bold">Session estimate</p>
          </CardContent>
        </Card>
      </div>

      {!isDemoToken && <ConfirmationReport />}
      <Card>
        <CardHeader>
          <CardTitle>Session breakdown</CardTitle>
        </CardHeader>
        <CardContent className="overflow-x-auto">
          <table className="w-full text-left text-xs tabular-nums">
            <thead>
              <tr className="border-b border-border text-muted-foreground">
                <th className="py-2 pr-4">Client</th>
                <th className="py-2 pr-4">Exchange</th>
                <th className="py-2 pr-4">Trades Today</th>
                <th className="py-2 pr-4">Available Balance</th>
                <th className="py-2">Daily Realized P&L</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border">
              {scoped.map((a) => (
                <tr key={a.id}>
                  <td className="py-2.5 pr-4 font-medium">{a.client_name}</td>
                  <td className="py-2.5 pr-4 uppercase">{a.exchange_code}</td>
                  <td className="py-2.5 pr-4">{a.trades_today}</td>
                  <td className="py-2.5 pr-4">{formatUSDT(a.available_balance)}</td>
                  <td
                    className={`py-2.5 font-semibold ${Number(a.daily_realized_pnl) >= 0 ? 'text-emerald-500' : 'text-rose-500'}`}
                  >
                    {formatUSDT(a.daily_realized_pnl)}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </CardContent>
      </Card>
    </div>
  );
};
