import {apiRequest} from '@/lib/api';
import {distribution, percentile} from '@/lib/timing';
import React, { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ResponsiveContainer, BarChart, Bar, XAxis, YAxis, Tooltip, CartesianGrid } from 'recharts';
import { useAppStore } from '@/stores/useAppStore';
import { tradingApi } from '@/lib/tradingApi';
import { INITIAL_DEMO_ACCOUNTS, INITIAL_DEMO_EXECUTIONS } from '@/lib/demoFallback';
import { formatUSDT, toDecimal } from '@/lib/decimal';
import { Badge, Button, Card, CardContent, CardHeader, CardTitle, Input, Switch } from '@/components/ui/Primitives';

export const RiskManagementPage: React.FC = () => {
  const { accessToken, addToast } = useAppStore();
  const isDemoToken = accessToken?.startsWith('demo-local-token-');
  const { data: accounts = [] } = useQuery({
    queryKey: ['accounts'],
    queryFn: () => (isDemoToken ? Promise.resolve(INITIAL_DEMO_ACCOUNTS) : tradingApi.getAccounts()),
  });

  const [selectedId, setSelectedId] = useState('acct-01');
  const selected = accounts.find((a) => a.id === selectedId) || accounts[0];

  const [toggles, setToggles] = useState({
    copyBuy: true,
    copySell: true,
    copyExit: true,
    allowSpot: true,
    allowDerivatives: true,
  });

  const [maxQty, setMaxQty] = useState('2.0');
  const [maxOrderVal, setMaxOrderVal] = useState('50000');
  const [maxDailyLoss, setMaxDailyLoss] = useState('2500');
  const [maxLeverage, setMaxLeverage] = useState('10');

  const cache=useQueryClient();
  const [saving,setSaving]=useState(false);
  React.useEffect(()=>{
    if(!selected)return;
    setMaxQty(selected.risk_limits.max_qty_per_trade);
    setMaxOrderVal(selected.risk_limits.max_order_value_usdt);
    setMaxDailyLoss(selected.risk_limits.max_daily_loss_usdt);
    setMaxLeverage(String(selected.risk_limits.max_leverage));
    setToggles(prev=>({...prev,copyBuy:selected.copy_master_buy,copySell:selected.copy_master_sell,copyExit:selected.copy_master_exit,allowSpot:selected.allow_spot_trading,allowDerivatives:selected.allow_derivatives_trading}));
  },[selected]);
  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    if(!selected || saving)return;
    if(isDemoToken){addToast({title:'Demo changes stay on this screen',variant:'default'});return;}
    setSaving(true);
    try {
      await apiRequest('/accounts/'+selected.id+'/limits',{method:'PUT',body:JSON.stringify({
        quantity:maxQty,value:maxOrderVal,loss:maxDailyLoss,leverage:Number(maxLeverage),
        buy:toggles.copyBuy,sell:toggles.copySell,exit:toggles.copyExit,spot:toggles.allowSpot,derivatives:toggles.allowDerivatives,
      })});
      await cache.invalidateQueries({queryKey:['accounts']});
      addToast({title:'Account limits saved',variant:'success'});
    } catch(error){addToast({title:'Changes were not saved',description:error instanceof Error ? error.message : undefined,variant:'error'});}
    finally{setSaving(false);}
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-bold tracking-tight">Account-Level Risk Management</h1>
          <p className="text-xs text-muted-foreground">
            Operators can tighten limits. Only the account owner can raise limits or restore permissions.
          </p>
        </div>
        <select
          value={selected?.id ?? ''}
          onChange={(e) => setSelectedId(e.target.value)}
          className="h-9 rounded-lg border border-border bg-background px-3 text-xs"
        >
          {accounts.map((a) => (
            <option key={a.id} value={a.id}>{a.client_name} ({a.exchange_code.toUpperCase()})</option>
          ))}
        </select>
      </div>

      <form onSubmit={handleSave} className="grid gap-6 lg:grid-cols-2">
        <Card>
          <CardHeader><CardTitle>Numeric Exposure & Order Limits</CardTitle></CardHeader>
          <CardContent className="grid grid-cols-2 gap-4 text-xs">
            <div>
              <label className="mb-1 block font-medium text-muted-foreground">Max Qty / Trade</label>
              <Input value={maxQty} onChange={(e) => setMaxQty(e.target.value)} />
            </div>
            <div>
              <label className="mb-1 block font-medium text-muted-foreground">Max Order Value (USDT)</label>
              <Input value={maxOrderVal} onChange={(e) => setMaxOrderVal(e.target.value)} />
            </div>
            <div>
              <label className="mb-1 block font-medium text-muted-foreground">Max Daily Loss (USDT)</label>
              <Input value={maxDailyLoss} onChange={(e) => setMaxDailyLoss(e.target.value)} />
            </div>
            <div>
              <label className="mb-1 block font-medium text-muted-foreground">Max Leverage (Futures)</label>
              <Input value={maxLeverage} onChange={(e) => setMaxLeverage(e.target.value)} />
            </div>
            <div className="col-span-2 pt-2">
              <Button type="submit" disabled={!selected || saving}>Save & Audit Risk Limits</Button>
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader><CardTitle>Permission & Protection Toggles</CardTitle></CardHeader>
          <CardContent className="space-y-3 text-xs">
            {(
              [
                ['copyBuy', 'Copy Master BUY'],
                ['copySell', 'Copy Master SELL'],
                ['copyExit', 'Copy Master EXIT'],
                ['allowSpot', 'Allow Spot Trading'],
                ['allowDerivatives', 'Allow Derivatives Trading'],
              ] as const
            ).map(([key, label]) => (
              <div key={key} className="flex items-center justify-between">
                <span>{label}</span>
                <Switch
                  checked={toggles[key]}
                  onCheckedChange={(v) => setToggles((prev) => ({ ...prev, [key]: v }))}
                  ariaLabel={label}
                />
              </div>
            ))}
          </CardContent>
        </Card>
      </form>
    </div>
  );
};

export const LatencyAnalyticsPage: React.FC = () => {
  const { accessToken } = useAppStore();
  const isDemoToken = accessToken?.startsWith('demo-local-token-');

  const { data: executions = [] } = useQuery({
    queryKey: ['executions'],
    queryFn: () => (isDemoToken ? Promise.resolve(INITIAL_DEMO_EXECUTIONS) : tradingApi.getExecutions()),
  });

  const [rank, setRank] = useState(95);
  const [metric, setMetric] = useState<'worker_latency_ms'|'api_submission_ms'>('worker_latency_ms');
  const [symbol, setSymbol] = useState('');
  const measured = executions.filter(e => (isDemoToken || !!e.dispatched_at) && e.symbol.includes(symbol.toUpperCase()));
  const sorted = measured.map(e=>e[metric]).filter(Number.isFinite).sort((a,b)=>a-b);
  const pct = (p: number) => percentile(sorted,p) ?? '—';
  const latest = distribution(measured)[0];
  const mean = sorted.length ? (sorted.reduce((a,b)=>a+b,0)/sorted.length).toFixed(1) : '—';

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-xl font-bold tracking-tight">Execution Latency Analytics</h1>
        <p className="text-xs text-muted-foreground">
          {isDemoToken ? "Demo samples" : "Current session"} · {sorted.length} measured jobs · Times in milliseconds
        </p>
      </div>

      <Card><CardContent className="space-y-4 p-4">
        <div className="flex flex-wrap items-center gap-4">
          <select aria-label="Duration" className="rounded border bg-background p-2 text-sm" value={metric} onChange={e=>setMetric(e.target.value as typeof metric)}>
            <option value="worker_latency_ms">Worker duration</option>
            <option value="api_submission_ms">Submission duration</option>
          </select>
          <input className="rounded border bg-background p-2 text-sm" placeholder="Filter by pair" aria-label="Pair" value={symbol} onChange={e=>setSymbol(e.target.value)} />
          <label className="flex items-center gap-3 tabular-nums">P{rank}
            <input type="range" min="1" max="100" value={rank} onChange={e=>setRank(Number(e.target.value))} />
            <strong>{pct(rank)} ms</strong>
          </label>
        </div>
        <div className="grid grid-cols-4 gap-4 md:grid-cols-7">
          {Object.entries({Min:pct(1),Mean:mean,P50:pct(50),P90:pct(90),P95:pct(95),P99:pct(99),Max:pct(100)}).map(([name,value])=>
            <div key={name}><p className="text-xs text-muted-foreground">{name}</p><strong className="text-lg tabular-nums">{value}</strong></div>)}
        </div>
        <p className="text-xs text-muted-foreground">{latest ? `Latest batch · ${latest.count} submissions · ${latest.skew} ms dispatch spread · ${latest.id}` : 'Dispatch spread requires two measured submissions for one master event.'}</p>
      </CardContent></Card>

      <Card>
        <CardHeader><CardTitle>Per-Client Submission vs Worker Latency (ms)</CardTitle></CardHeader>
        <CardContent className="h-72">
          <ResponsiveContainer width="100%" height="100%">
            <BarChart data={measured}>
              <CartesianGrid strokeDasharray="3 3" stroke="hsl(var(--border))" />
              <XAxis dataKey="client_name" stroke="hsl(var(--muted-foreground))" fontSize={11} />
              <YAxis stroke="hsl(var(--muted-foreground))" fontSize={11} />
              <Tooltip contentStyle={{ backgroundColor: 'hsl(var(--card))', borderColor: 'hsl(var(--border))' }} />
              <Bar dataKey="api_submission_ms" name="API Submission (ms)" fill="hsl(var(--primary))" radius={[4, 4, 0, 0]} />
              <Bar dataKey="worker_latency_ms" name="Total Worker (ms)" fill="#10b981" radius={[4, 4, 0, 0]} />
            </BarChart>
          </ResponsiveContainer>
        </CardContent>
      </Card>
    </div>
  );
};

export const ProfitLossPage: React.FC = () => {
  const { user, accessToken } = useAppStore();
  const isDemoToken = accessToken?.startsWith('demo-local-token-');

  const { data: accounts = [] } = useQuery({
    queryKey: ['accounts'],
    queryFn: () => (isDemoToken ? Promise.resolve(INITIAL_DEMO_ACCOUNTS) : tradingApi.getAccounts()),
  });

  const scoped = user?.role === 'client' && user.client_id ? accounts.filter((a) => a.client_id === user.client_id) : accounts;
  const totalRealized = scoped.reduce((acc, a) => acc.add(toDecimal(a.daily_realized_pnl)), toDecimal(0));

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-bold tracking-tight">Profit & Loss Ledger</h1>
          <p className="text-xs text-muted-foreground">
            Session estimates use confirmed order quantities. Funding and external transfers are excluded.
          </p>
        </div>
        <Badge variant="outline">Cost Basis: WEIGHTED_AVERAGE</Badge>
      </div>

      <div className="grid gap-4 sm:grid-cols-3">
        <Card><CardContent className="p-4"><p className="text-xs text-muted-foreground">Total Realized P&L</p><p className="mt-1 text-xl font-bold tabular-nums text-emerald-500">{formatUSDT(totalRealized)}</p></CardContent></Card>
        <Card><CardContent className="p-4"><p className="text-xs text-muted-foreground">Tracked Accounts</p><p className="mt-1 text-xl font-bold tabular-nums">{scoped.length}</p></CardContent></Card>
        <Card><CardContent className="p-4"><p className="text-xs text-muted-foreground">Accounting Status</p><p className="mt-1 text-xl font-bold">Session estimate</p></CardContent></Card>
      </div>

      {!isDemoToken && <ConfirmationReport />}
      <Card>
        <CardHeader><CardTitle>Session breakdown</CardTitle></CardHeader>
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
                  <td className={`py-2.5 font-semibold ${Number(a.daily_realized_pnl) >= 0 ? 'text-emerald-500' : 'text-rose-500'}`}>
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

type Confirmation = {
  account: string; name: string; symbol: string; market: string; fee_asset: string;
  volume: string; gross: string; fees: string; confirmations: number;
};

export function ConfirmationReport() {
  const today = new Date().toISOString().slice(0,10);
  const [start,setStart] = useState(today);
  const [end,setEnd] = useState(today);
  const valid = Boolean(start && end && start <= end);
  const query = useQuery({
    queryKey: ['confirmations',start,end],
    enabled: valid,
    queryFn: () => {
      const range = new URLSearchParams({
        from: new Date(start).toISOString(),
        to: new Date(Date.parse(end)+86400000).toISOString(),
      });
      return apiRequest<Confirmation[]>('/reports/confirmations?'+range);
    },
  });
  const rows = query.data ?? [];
  const exportCsv = () => {
    const quote = (value: string|number) => {
      const text = String(value);
      const safe = /^[\s=+@-]/.test(text) && !/^-?\d+(\.\d+)?$/.test(text) ? "'"+text : text;
      return '"'+safe.replace(/"/g,'""')+'"';
    };
    const data = [Object.keys(rows[0]), ...rows.map(row => Object.values(row))];
    const blob = new Blob([data.map(row => row.map(quote).join(',')).join('\r\n')],{type:'text/csv'});
    const a = document.createElement('a');
    a.href = URL.createObjectURL(blob);
    a.download = `confirmations-${start}-${end}.csv`;
    a.click();
    setTimeout(()=>URL.revokeObjectURL(a.href),1000);
  };
  return <Card>
    <CardHeader><CardTitle>Confirmed execution changes</CardTitle></CardHeader>
    <CardContent className="space-y-4 overflow-x-auto">
      <div className="flex flex-wrap items-center gap-3 text-sm">
        <label>From UTC <input className="rounded border bg-background p-2" type="date" value={start} onChange={e=>setStart(e.target.value)} /></label>
        <label>Through UTC <input className="rounded border bg-background p-2" type="date" value={end} onChange={e=>setEnd(e.target.value)} /></label>
        <Button disabled={!rows.length} onClick={exportCsv}>CSV</Button>
        <Button disabled={!rows.length} onClick={()=>window.print()}>Print</Button>
      </div>
      <p className="text-xs text-muted-foreground">Grouped by account, market and fee currency using the time ApexSync observed each increase in filled quantity. Gross realized P&amp;L is in quote currency before fees.</p>
      {!valid ? 'Choose a valid date range.' : query.isError ? 'Report unavailable. Check the database and date range.' : query.isPending ? 'Loading…' : !rows.length ? 'No confirmations in this period.' :
        <table className="w-full text-left text-xs tabular-nums">
          <thead><tr>{['Client','Market','Changes','Volume','Gross realized','Reported fees'].map(h=><th className="py-2 pr-4" key={h}>{h}</th>)}</tr></thead>
          <tbody>{rows.map(r=><tr key={[r.account,r.symbol,r.market,r.fee_asset].join('/')} className="border-t">
            <td className="py-3">{r.name}</td><td>{r.symbol} · {r.market}</td><td>{r.confirmations}</td>
            <td>{r.volume}</td><td>{toDecimal(r.gross).toString()}</td><td>{r.fee_asset==='UNKNOWN'?'Unknown':r.fees+' '+r.fee_asset}</td>
          </tr>)}</tbody>
        </table>}
    </CardContent>
  </Card>;
}
