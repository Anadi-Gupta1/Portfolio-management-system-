import React from 'react';
import { useQuery } from '@tanstack/react-query';
import {
  Users,
  Activity,
  CheckCircle2,
  XCircle,
  TrendingUp,
  Gauge,
  ShieldCheck,
  WifiOff,
} from 'lucide-react';
import {
  ResponsiveContainer,
  AreaChart,
  Area,
  XAxis,
  YAxis,
  Tooltip,
  CartesianGrid,
  BarChart,
  Bar,
} from 'recharts';
import { useAppStore } from '@/stores/useAppStore';
import { tradingApi } from '@/lib/tradingApi';
import { INITIAL_DEMO_ACCOUNTS, INITIAL_DEMO_EXECUTIONS, INITIAL_DEMO_POSITIONS } from '@/lib/demoFallback';
import { formatUSDT, toDecimal } from '@/lib/decimal';
import { Badge, Card, CardContent, CardHeader, CardTitle, Skeleton } from '@/components/ui/Primitives';

const DAILY_PNL_SERIES = [
  { day: 'Mon', pnl: 420 },
  { day: 'Tue', pnl: 685 },
  { day: 'Wed', pnl: 510 },
  { day: 'Thu', pnl: 940 },
  { day: 'Fri', pnl: 1180 },
  { day: 'Sat', pnl: 1090 },
  { day: 'Sun', pnl: 1465 },
];

const COIN_PERF = [
  { coin: 'BTC', pnl: 890 },
  { coin: 'ETH', pnl: 410 },
  { coin: 'SOL', pnl: 215 },
  { coin: 'BNB', pnl: -50 },
];

export const DashboardPage: React.FC = () => {
  const { user, accessToken } = useAppStore();
  const isDemoToken = accessToken?.startsWith('demo-local-token-');

  const { data: accounts, isLoading: acctsLoading } = useQuery({
    queryKey: ['accounts'],
    queryFn: () => (isDemoToken ? Promise.resolve(INITIAL_DEMO_ACCOUNTS) : tradingApi.getAccounts()),
  });

  const { data: executions } = useQuery({
    queryKey: ['executions'],
    queryFn: () => (isDemoToken ? Promise.resolve(INITIAL_DEMO_EXECUTIONS) : tradingApi.getExecutions()),
  });

  const { data: positions } = useQuery({
    queryKey: ['positions'],
    queryFn: () => (isDemoToken ? Promise.resolve(INITIAL_DEMO_POSITIONS) : tradingApi.getPositions()),
  });

  const visibleAccounts =
    user?.role === 'client' && user.client_id
      ? (accounts || []).filter((a) => a.client_id === user.client_id)
      : accounts || [];

  const connectedCount = visibleAccounts.filter((a) => a.connection_status === 'CONNECTED').length;
  const activeTradingCount = visibleAccounts.filter((a) => a.connection_status === 'CONNECTED' && a.automated_trading_enabled).length;
  const disconnectedCount = visibleAccounts.filter((a) => a.connection_status !== 'CONNECTED').length;

  const execList = executions || [];
  const successCount = execList.filter((e) => e.status === 'FILLED' || e.status === 'PARTIALLY_FILLED').length;
  const failedCount = execList.filter((e) => e.status === 'REJECTED' || e.status === 'FAILED').length;

  const deltaAccounts = visibleAccounts.filter((a) => a.exchange_code === 'delta_india');
  const realizedUSD = deltaAccounts.reduce((acc, a) => acc.add(toDecimal(a.daily_realized_pnl)), toDecimal(0));
  const unrealizedUSD = (positions || []).filter((p) => p.exchange_code === 'delta_india').reduce((acc, p) => acc.add(toDecimal(p.unrealized_pnl)), toDecimal(0));
  const totalRealized = visibleAccounts.filter((a) => a.exchange_code !== 'delta_india').reduce((acc, a) => acc.add(toDecimal(a.daily_realized_pnl)), toDecimal(0));
  const totalUnrealized = (positions || []).filter((p) => p.exchange_code !== 'delta_india').reduce((acc, p) => acc.add(toDecimal(p.unrealized_pnl)), toDecimal(0));
  const avgLatency =
    execList.length > 0 ? Math.round(execList.reduce((acc, e) => acc + e.worker_latency_ms, 0) / execList.length) : 0;

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-bold tracking-tight">Operations Overview</h1>
          <p className="text-xs text-muted-foreground">
            Real-time multi-client account health, execution throughput, and consolidated P&L
          </p>
        </div>
        <Badge variant="success">
          <ShieldCheck className="mr-1 h-3.5 w-3.5" /> System Operational
        </Badge>
      </div>

      {/* Top KPI Cards */}
      {acctsLoading ? (
        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-5">
          {Array.from({ length: 5 }).map((_, i) => (
            <Skeleton key={i} className="h-24 w-full" />
          ))}
        </div>
      ) : (
        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-5">
          <KpiCard title="Connected Accounts" value={`${connectedCount} / ${visibleAccounts.length}`} sub={`${activeTradingCount} auto-enabled`} icon={<Users className="h-4 w-4 text-primary" />} />
          <KpiCard title="Disconnected" value={String(disconnectedCount)} sub="Requires API re-sync" icon={<WifiOff className="h-4 w-4 text-amber-500" />} />
          <KpiCard title="Executions Today" value={String(execList.length)} sub={`${successCount} filled · ${failedCount} failed`} icon={<Activity className="h-4 w-4 text-primary" />} />
          <KpiCard title="Realized / Unrealized (USDT)" value={formatUSDT(totalRealized)} sub={`Unrealized: ${formatUSDT(totalUnrealized)}`} icon={<TrendingUp className="h-4 w-4 text-emerald-500" />} />
          {deltaAccounts.length > 0 && <KpiCard title="Delta India (USD)" value={formatUSDT(realizedUSD)} sub={`Unrealized: ${formatUSDT(unrealizedUSD)}`} icon={<TrendingUp className="h-4 w-4 text-emerald-500" />} />}
          <KpiCard title="Avg Worker Latency" value={`${avgLatency} ms`} sub="Measured monotonic" icon={<Gauge className="h-4 w-4 text-primary" />} />
        </div>
      )}

      {/* Charts */}
      <div className="grid gap-4 lg:grid-cols-3">
        <Card className="lg:col-span-2">
          <CardHeader>
            <CardTitle>Daily Consolidated P&L (USDT) · Sample</CardTitle>
          </CardHeader>
          <CardContent className="h-64">
            <ResponsiveContainer width="100%" height="100%">
              <AreaChart data={DAILY_PNL_SERIES}>
                <CartesianGrid strokeDasharray="3 3" stroke="hsl(var(--border))" />
                <XAxis dataKey="day" stroke="hsl(var(--muted-foreground))" fontSize={12} />
                <YAxis stroke="hsl(var(--muted-foreground))" fontSize={12} />
                <Tooltip contentStyle={{ backgroundColor: 'hsl(var(--card))', borderColor: 'hsl(var(--border))' }} />
                <Area type="monotone" dataKey="pnl" stroke="hsl(var(--primary))" fill="hsl(var(--primary))" fillOpacity={0.18} />
              </AreaChart>
            </ResponsiveContainer>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>Coin-Wise Performance · Sample</CardTitle>
          </CardHeader>
          <CardContent className="h-64">
            <ResponsiveContainer width="100%" height="100%">
              <BarChart data={COIN_PERF}>
                <CartesianGrid strokeDasharray="3 3" stroke="hsl(var(--border))" />
                <XAxis dataKey="coin" stroke="hsl(var(--muted-foreground))" fontSize={12} />
                <YAxis stroke="hsl(var(--muted-foreground))" fontSize={12} />
                <Tooltip contentStyle={{ backgroundColor: 'hsl(var(--card))', borderColor: 'hsl(var(--border))' }} />
                <Bar dataKey="pnl" fill="hsl(var(--primary))" radius={[4, 4, 0, 0]} />
              </BarChart>
            </ResponsiveContainer>
          </CardContent>
        </Card>
      </div>

      {/* Recent Executions */}
      <Card>
        <CardHeader>
          <CardTitle>Latest Execution Events</CardTitle>
        </CardHeader>
        <CardContent className="overflow-x-auto">
          <table className="w-full text-left text-xs">
            <thead>
              <tr className="border-b border-border text-muted-foreground">
                <th className="py-2 pr-4 font-medium">Client</th>
                <th className="py-2 pr-4 font-medium">Pair</th>
                <th className="py-2 pr-4 font-medium">Side</th>
                <th className="py-2 pr-4 font-medium">Requested</th>
                <th className="py-2 pr-4 font-medium">Filled</th>
                <th className="py-2 pr-4 font-medium">Avg Price</th>
                <th className="py-2 pr-4 font-medium">Latency</th>
                <th className="py-2 font-medium">Status</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border tabular-nums">
              {execList.slice(0, 8).map((e) => (
                <tr key={e.job_id}>
                  <td className="py-2.5 pr-4 font-medium">{e.client_name}</td>
                  <td className="py-2.5 pr-4">{e.symbol}</td>
                  <td className="py-2.5 pr-4">
                    <Badge variant={e.side === 'BUY' ? 'success' : 'destructive'}>{e.side}</Badge>
                  </td>
                  <td className="py-2.5 pr-4">{e.requested_quantity}</td>
                  <td className="py-2.5 pr-4">{e.filled_quantity}</td>
                  <td className="py-2.5 pr-4">{formatUSDT(e.avg_fill_price)}</td>
                  <td className="py-2.5 pr-4">{e.worker_latency_ms} ms</td>
                  <td className="py-2.5">
                    <Badge
                      variant={
                        e.status === 'FILLED'
                          ? 'success'
                          : e.status === 'PARTIALLY_FILLED'
                            ? 'warning'
                            : e.status === 'REJECTED' || e.status === 'FAILED'
                              ? 'destructive'
                              : 'default'
                      }
                    >
                      {e.status === 'FILLED' ? <CheckCircle2 className="mr-1 h-3 w-3" /> : e.status === 'REJECTED' ? <XCircle className="mr-1 h-3 w-3" /> : null}
                      {e.status}
                    </Badge>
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

const KpiCard: React.FC<{ title: string; value: string; sub: string; icon: React.ReactNode }> = ({
  title,
  value,
  sub,
  icon,
}) => (
  <Card>
    <CardContent className="p-4">
      <div className="flex items-center justify-between">
        <span className="text-xs font-medium text-muted-foreground">{title}</span>
        {icon}
      </div>
      <div className="mt-2 text-xl font-bold tabular-nums">{value}</div>
      <p className="mt-1 text-xs text-muted-foreground">{sub}</p>
    </CardContent>
  </Card>
);
