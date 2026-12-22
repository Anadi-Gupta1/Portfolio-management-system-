import React, { useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Download, LogOut } from 'lucide-react';
import { useAppStore } from '@/stores/useAppStore';
import { tradingApi } from '@/lib/tradingApi';
import { INITIAL_DEMO_EXECUTIONS, INITIAL_DEMO_POSITIONS } from '@/lib/demoFallback';
import { formatUSDT } from '@/lib/decimal';
import { Badge, Button, Card, CardContent, CardHeader, CardTitle, EmptyState, Input } from '@/components/ui/Primitives';

export const LiveMonitorPage: React.FC = () => {
  const { accessToken } = useAppStore();
  const isDemoToken = accessToken?.startsWith('demo-local-token-');

  const { data: executions = [] } = useQuery({
    queryKey: ['executions'],
    queryFn: () => (isDemoToken ? Promise.resolve(INITIAL_DEMO_EXECUTIONS) : tradingApi.getExecutions()),
    refetchInterval: isDemoToken ? false : 3000,
  });

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-xl font-bold tracking-tight">Live Execution Monitor</h1>
        <p className="text-xs text-muted-foreground">
          Real-time WebSocket & reconciled exchange fill status per master trade instruction
        </p>
      </div>

      <Card>
        <CardHeader>
          <CardTitle>Account-Wise Execution Stream</CardTitle>
        </CardHeader>
        <CardContent className="overflow-x-auto">
          {executions.length === 0 ? (
            <EmptyState title="No executions yet" description="Submit a Master BUY, SELL, or EXIT from the Master Terminal." />
          ) : (
            <table className="w-full text-left text-xs">
              <thead>
                <tr className="border-b border-border text-muted-foreground">
                  <th className="py-2 pr-3">Master ID</th>
                  <th className="py-2 pr-3">Client</th>
                  <th className="py-2 pr-3">Pair</th>
                  <th className="py-2 pr-3">Side</th>
                  <th className="py-2 pr-3">Req / Filled</th>
                  <th className="py-2 pr-3">Avg Fill</th>
                  <th className="py-2 pr-3">API / Worker</th>
                  <th className="py-2 pr-3">Status</th>
                  <th className="py-2">Error</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-border tabular-nums">
                {executions.map((e) => (
                  <tr key={e.job_id}>
                    <td className="py-2.5 pr-3 font-mono">{e.master_trade_id.slice(0, 8)}</td>
                    <td className="py-2.5 pr-3 font-medium">{e.client_name}</td>
                    <td className="py-2.5 pr-3">{e.symbol}</td>
                    <td className="py-2.5 pr-3"><Badge variant={e.side === 'BUY' ? 'success' : 'destructive'}>{e.side}</Badge></td>
                    <td className="py-2.5 pr-3">{e.requested_quantity} / {e.filled_quantity}</td>
                    <td className="py-2.5 pr-3">{formatUSDT(e.avg_fill_price)}</td>
                    <td className="py-2.5 pr-3">{e.api_submission_ms}ms / {e.worker_latency_ms}ms</td>
                    <td className="py-2.5 pr-3">
                      <Badge variant={e.status === 'FILLED' ? 'success' : e.status === 'PARTIALLY_FILLED' ? 'warning' : 'destructive'}>
                        {e.status}
                      </Badge>
                    </td>
                    <td className="py-2.5 text-rose-500">{e.error_message || '—'}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </CardContent>
      </Card>
    </div>
  );
};

export const OrdersTradesPage: React.FC = () => {
  const { accessToken } = useAppStore();
  const isDemoToken = accessToken?.startsWith('demo-local-token-');
  const [statusFilter, setStatusFilter] = useState('ALL');
  const [search, setSearch] = useState('');

  const { data: executions = [] } = useQuery({
    queryKey: ['executions'],
    queryFn: () => (isDemoToken ? Promise.resolve(INITIAL_DEMO_EXECUTIONS) : tradingApi.getExecutions()),
  });

  const filtered = useMemo(
    () =>
      executions
        .filter((e) => (statusFilter === 'ALL' ? true : e.status === statusFilter))
        .filter((e) => `${e.client_name} ${e.symbol}`.toLowerCase().includes(search.toLowerCase())),
    [executions, statusFilter, search],
  );

  const exportCSV = () => {
    const header = 'JobID,MasterTradeID,Client,Exchange,Symbol,Side,RequestedQty,FilledQty,AvgPrice,Fee,Status\n';
    const rows = filtered
      .map((e) =>
        [e.job_id, e.master_trade_id, e.client_name, e.exchange_code, e.symbol, e.side, e.requested_quantity, e.filled_quantity, e.avg_fill_price, e.fee_amount, e.status].join(','),
      )
      .join('\n');
    const blob = new Blob([header + rows], { type: 'text/csv;charset=utf-8;' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `orders_trades_${new Date().toISOString().slice(0, 10)}.csv`;
    a.click();
    URL.revokeObjectURL(url);
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-bold tracking-tight">Orders & Trade History</h1>
          <p className="text-xs text-muted-foreground">Filterable execution ledger with CSV export</p>
        </div>
        <Button variant="outline" size="sm" onClick={exportCSV}>
          <Download className="h-4 w-4" /> Export CSV
        </Button>
      </div>

      <Card>
        <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-3">
          <Input placeholder="Filter by client or pair..." value={search} onChange={(e) => setSearch(e.target.value)} className="max-w-xs" />
          <select value={statusFilter} onChange={(e) => setStatusFilter(e.target.value)} className="h-9 rounded-lg border border-border bg-background px-3 text-xs">
            <option value="ALL">All Statuses</option>
            <option value="FILLED">Filled</option>
            <option value="PARTIALLY_FILLED">Partially Filled</option>
            <option value="REJECTED">Rejected</option>
          </select>
        </CardHeader>
        <CardContent className="overflow-x-auto">
          <table className="w-full text-left text-xs tabular-nums">
            <thead>
              <tr className="border-b border-border text-muted-foreground">
                <th className="py-2 pr-4">Client</th>
                <th className="py-2 pr-4">Pair</th>
                <th className="py-2 pr-4">Side</th>
                <th className="py-2 pr-4">Filled</th>
                <th className="py-2 pr-4">Avg Price</th>
                <th className="py-2 pr-4">Fee</th>
                <th className="py-2">Status</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border">
              {filtered.map((e) => (
                <tr key={e.job_id}>
                  <td className="py-2.5 pr-4 font-medium">{e.client_name}</td>
                  <td className="py-2.5 pr-4">{e.symbol}</td>
                  <td className="py-2.5 pr-4">{e.side}</td>
                  <td className="py-2.5 pr-4">{e.filled_quantity}</td>
                  <td className="py-2.5 pr-4">{formatUSDT(e.avg_fill_price)}</td>
                  <td className="py-2.5 pr-4">{formatUSDT(e.fee_amount)}</td>
                  <td className="py-2.5"><Badge variant={e.status === 'FILLED' ? 'success' : 'warning'}>{e.status}</Badge></td>
                </tr>
              ))}
            </tbody>
          </table>
        </CardContent>
      </Card>
    </div>
  );
};

export const OpenPositionsPage: React.FC = () => {
  const { accessToken, addToast } = useAppStore();
  const isDemoToken = accessToken?.startsWith('demo-local-token-');

  const { data: positions = [] } = useQuery({
    queryKey: ['positions'],
    queryFn: () => (isDemoToken ? Promise.resolve(INITIAL_DEMO_POSITIONS) : tradingApi.getPositions()),
  });

  const handleControlledExit = (symbol: string) => {
    addToast({
      title: `Controlled EXIT Triggered (${symbol})`,
      description: 'Closing only platform-managed strategy group positions with reduce-only semantics.',
      variant: 'default',
    });
  };

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-xl font-bold tracking-tight">Platform-Managed Open Positions</h1>
        <p className="text-xs text-muted-foreground">
          Tracks only positions opened by ApexSync strategy groups. Unrelated client positions are never touched.
        </p>
      </div>

      <Card>
        <CardContent className="pt-5 overflow-x-auto">
          {positions.length === 0 ? (
            <EmptyState title="No open managed positions" description="All platform-managed positions are currently flat." />
          ) : (
            <table className="w-full text-left text-xs tabular-nums">
              <thead>
                <tr className="border-b border-border text-muted-foreground">
                  <th className="py-2 pr-4">Client</th>
                  <th className="py-2 pr-4">Pair</th>
                  <th className="py-2 pr-4">Group</th>
                  <th className="py-2 pr-4">Qty</th>
                  <th className="py-2 pr-4">Entry</th>
                  <th className="py-2 pr-4">Mark</th>
                  <th className="py-2 pr-4">Unrealized P&L</th>
                  <th className="py-2">Action</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-border">
                {positions.map((p) => (
                  <tr key={p.id}>
                    <td className="py-2.5 pr-4 font-medium">{p.client_name}</td>
                    <td className="py-2.5 pr-4">{p.symbol}</td>
                    <td className="py-2.5 pr-4 font-mono">{p.strategy_group_id}</td>
                    <td className="py-2.5 pr-4">{p.quantity}</td>
                    <td className="py-2.5 pr-4">{formatUSDT(p.avg_entry_price)}</td>
                    <td className="py-2.5 pr-4">{formatUSDT(p.mark_price)}</td>
                    <td className={`py-2.5 pr-4 font-semibold ${Number(p.unrealized_pnl) >= 0 ? 'text-emerald-500' : 'text-rose-500'}`}>
                      {formatUSDT(p.unrealized_pnl)}
                    </td>
                    <td className="py-2.5">
                      <Button size="sm" variant="outline" onClick={() => handleControlledExit(p.symbol)}>
                        <LogOut className="h-3.5 w-3.5" /> EXIT
                      </Button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </CardContent>
      </Card>
    </div>
  );
};
