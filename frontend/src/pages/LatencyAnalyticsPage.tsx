import { apiRequest } from '@/lib/api';
import { distribution, percentile } from '@/lib/timing';
import React, { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { ResponsiveContainer, BarChart, Bar, XAxis, YAxis, Tooltip, CartesianGrid } from 'recharts';
import { useAppStore } from '@/stores/useAppStore';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/Primitives';
import { INITIAL_DEMO_EXECUTIONS } from '@/lib/demoFallback';
import type { ExecutionJobResult } from '@/lib/tradingApi';

interface Stats {
  samples: ExecutionJobResult[];
  percentiles: Record<number, number>;
  p99_9_ms: number | null;
  mean_ms: number | null;
}

export const LatencyAnalyticsPage: React.FC = () => {
  const { accessToken } = useAppStore();
  const isDemoToken = accessToken?.startsWith('demo-local-token-');

  const [filters, setFilters] = useState({
    symbol: '',
    account: '',
    master: '',
    exchange: '',
    status: '',
    side: '',
    order_type: '',
    action: '',
    from: '',
    to: '',
  });
  const [rank, setRank] = useState(95);
  const [metric, setMetric] = useState<'worker_latency_ms' | 'api_submission_ms'>('worker_latency_ms');
  const params = new URLSearchParams({ metric });
  for (const [key, value] of Object.entries(filters)) {
    if (value)
      params.set(key, key === 'from' || key === 'to' ? new Date(value + 'Z').toISOString() : value);
  }
  const valid = !filters.from || !filters.to || filters.from < filters.to;
  const query = useQuery({
    queryKey: ['latency', params.toString()],
    queryFn: () => apiRequest<Stats>('/latency/percentiles?' + params),
    enabled: !isDemoToken && valid,
    refetchInterval: 10000,
  });
  const demo = INITIAL_DEMO_EXECUTIONS.filter((row) => {
    const f = filters;
    const stamp = row.fill_time || '';
    return (
      row.symbol.includes(f.symbol.toUpperCase()) &&
      (!f.account || row.account_id === f.account) &&
      (!f.master || row.master_trade_id === f.master) &&
      (!f.exchange || row.exchange_code === f.exchange.toLowerCase()) &&
      (!f.status || row.status === f.status.toUpperCase()) &&
      (!f.side || row.side === f.side) &&
      (!f.action || f.action === 'entry') &&
      (!f.order_type || f.order_type === 'MARKET') &&
      (!f.from || stamp >= params.get('from')!) &&
      (!f.to || (!!stamp && stamp < params.get('to')!))
    );
  });
  const measured = !valid ? [] : isDemoToken ? demo : (query.data?.samples ?? []);
  const sorted = measured
    .map((e) => e[metric])
    .filter(Number.isFinite)
    .sort((a, b) => a - b);
  const pct = (p: number) => {
    if (isDemoToken) return percentile(sorted, p) ?? '—';
    return (p === 99.9 ? query.data?.p99_9_ms : query.data?.percentiles[p]) ?? '—';
  };
  const latest = distribution(measured)[0];
  const mean = sorted.length ? (sorted.reduce((a, b) => a + b, 0) / sorted.length).toFixed(1) : '—';
  const update = (key: string, value: string) => setFilters((prev) => ({ ...prev, [key]: value }));
  const field = 'rounded border bg-background p-2 text-sm min-w-0';

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-xl font-bold tracking-tight">Execution Latency Analytics</h1>
        <p className="text-xs text-muted-foreground">
          {isDemoToken ? 'Demo samples by fill time' : 'Current session'} · {sorted.length} measured jobs
          · Times in milliseconds
        </p>
      </div>

      <Card>
        <CardContent className="space-y-4 p-4">
          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
            {Object.entries({
              symbol: 'Pair',
              account: 'Account ID',
              master: 'Master trade ID',
              exchange: 'Exchange',
              status: 'Status',
            }).map(([key, label]) => (
              <input
                key={key}
                className={field}
                aria-label={label}
                placeholder={label}
                value={filters[key as keyof typeof filters]}
                onChange={(e) => update(key, e.target.value)}
              />
            ))}
            {Object.entries({
              side: ['BUY', 'SELL'],
              order_type: ['MARKET', 'LIMIT'],
              action: ['entry', 'exit'],
            }).map(([key, values]) => (
              <select
                key={key}
                aria-label={key}
                className={field}
                value={filters[key as keyof typeof filters]}
                onChange={(e) => update(key, e.target.value)}
              >
                <option value="">All {key.replace('_', ' ')}s</option>
                {values.map((value) => (
                  <option key={value}>{value}</option>
                ))}
              </select>
            ))}
            {(['from', 'to'] as const).map((key) => (
              <label className="flex flex-col text-xs gap-1 sm:col-span-2" key={key}>
                {key === 'from' ? 'From UTC' : 'Until UTC (exclusive)'}
                <input
                  type="datetime-local"
                  className={field}
                  value={filters[key]}
                  onChange={(e) => update(key, e.target.value)}
                />
              </label>
            ))}
          </div>
          {!valid ? (
            <p role="alert">Choose an end after the start.</p>
          ) : query.isError ? (
            <p role="alert">Latency unavailable.</p>
          ) : !isDemoToken && query.isFetching ? (
            <p>Loading measurements…</p>
          ) : (
            !measured.length && <p>No matching submissions.</p>
          )}
          <div className="flex flex-wrap items-center gap-4">
            <select
              aria-label="Duration"
              className="rounded border bg-background p-2 text-sm"
              value={metric}
              onChange={(e) => setMetric(e.target.value as typeof metric)}
            >
              <option value="worker_latency_ms">Worker duration</option>
              <option value="api_submission_ms">Submission duration</option>
            </select>
            <label className="flex items-center gap-3 tabular-nums">
              P{rank}
              <input
                type="range"
                min="1"
                max="100"
                value={rank}
                onChange={(e) => setRank(Number(e.target.value))}
              />
              <strong>{pct(rank)} ms</strong>
            </label>
          </div>
          <div className="grid grid-cols-4 gap-4 md:grid-cols-8">
            {Object.entries({
              Min: pct(1),
              Mean: mean,
              P50: pct(50),
              P90: pct(90),
              P95: pct(95),
              P99: pct(99),
              'P99.9': pct(99.9),
              Max: pct(100),
            }).map(([name, value]) => (
              <div key={name}>
                <p className="text-xs text-muted-foreground">{name}</p>
                <strong className="text-lg tabular-nums">{value}</strong>
              </div>
            ))}
          </div>
          <p className="text-xs text-muted-foreground">
            {latest
              ? `Latest batch · ${latest.count} submissions · ${latest.skew} ms dispatch spread · ${latest.id}`
              : 'Dispatch spread requires two measured submissions for one master event.'}
          </p>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>Per-Client Submission vs Worker Latency (ms)</CardTitle>
        </CardHeader>
        <CardContent className="h-72">
          <ResponsiveContainer width="100%" height="100%">
            <BarChart data={measured}>
              <CartesianGrid strokeDasharray="3 3" stroke="hsl(var(--border))" />
              <XAxis dataKey="client_name" stroke="hsl(var(--muted-foreground))" fontSize={11} />
              <YAxis stroke="hsl(var(--muted-foreground))" fontSize={11} />
              <Tooltip
                contentStyle={{ backgroundColor: 'hsl(var(--card))', borderColor: 'hsl(var(--border))' }}
              />
              <Bar
                dataKey="api_submission_ms"
                name="API Submission (ms)"
                fill="hsl(var(--primary))"
                radius={[4, 4, 0, 0]}
              />
              <Bar
                dataKey="worker_latency_ms"
                name="Total Worker (ms)"
                fill="#10b981"
                radius={[4, 4, 0, 0]}
              />
            </BarChart>
          </ResponsiveContainer>
        </CardContent>
      </Card>
    </div>
  );
};
