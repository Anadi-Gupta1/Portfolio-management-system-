import { apiRequest } from '@/lib/api';
import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { toDecimal } from '@/lib/decimal';
import { Button, Card, CardContent, CardHeader, CardTitle } from '@/components/ui/Primitives';
type Confirmation = {
  period: string;
  master_trade_id: string;
  account: string;
  name: string;
  symbol: string;
  market: string;
  fee_asset: string;
  volume: string;
  gross: string;
  fees: string;
  confirmations: number;
};

export function ConfirmationReport() {
  const today = new Date().toISOString().slice(0, 10);
  const [start, setStart] = useState(today);
  const [end, setEnd] = useState(today);
  const [group, setGroup] = useState('client');
  const [period, setPeriod] = useState('');
  const [symbol, setSymbol] = useState('');
  const valid = Boolean(start && end && start <= end);
  const query = useQuery({
    queryKey: ['confirmations', start, end, group, period, symbol],
    enabled: valid,
    queryFn: () => {
      const range = new URLSearchParams({
        group,
        period,
        symbol,
        from: new Date(start).toISOString(),
        to: new Date(Date.parse(end) + 86400000).toISOString(),
      });
      return apiRequest<Confirmation[]>('/reports/confirmations?' + range);
    },
  });
  const rows = query.data ?? [];
  const exportCsv = () => {
    const quote = (value: string | number) => {
      const text = String(value);
      const safe = /^[\s=+@-]/.test(text) && !/^-?\d+(\.\d+)?$/.test(text) ? "'" + text : text;
      return '"' + safe.replace(/"/g, '""') + '"';
    };
    const data = [Object.keys(rows[0]), ...rows.map((row) => Object.values(row))];
    const blob = new Blob([data.map((row) => row.map(quote).join(',')).join('\r\n')], {
      type: 'text/csv',
    });
    const a = document.createElement('a');
    a.href = URL.createObjectURL(blob);
    a.download = `confirmations-${start}-${end}.csv`;
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 1000);
  };
  return (
    <Card>
      <CardHeader>
        <CardTitle>Confirmed execution changes</CardTitle>
      </CardHeader>
      <CardContent className="space-y-4 overflow-x-auto">
        <div className="flex flex-wrap items-center gap-3 text-sm">
          <label>
            From UTC{' '}
            <input
              className="rounded border bg-background p-2"
              type="date"
              value={start}
              onChange={(e) => setStart(e.target.value)}
            />
          </label>
          <label>
            Through UTC{' '}
            <input
              className="rounded border bg-background p-2"
              type="date"
              value={end}
              onChange={(e) => setEnd(e.target.value)}
            />
          </label>
          <select
            aria-label="Group by"
            className="rounded border bg-background p-2"
            value={group}
            onChange={(e) => setGroup(e.target.value)}
          >
            <option value="client">By client</option>
            <option value="coin">By pair</option>
            <option value="master">By master trade</option>
          </select>
          <select
            aria-label="Period"
            className="rounded border bg-background p-2"
            value={period}
            onChange={(e) => setPeriod(e.target.value)}
          >
            <option value="">Whole range</option>
            {['hour', 'day', 'week', 'month'].map((v) => (
              <option key={v} value={v}>
                Per {v}
              </option>
            ))}
          </select>
          <input
            aria-label="Exact pair"
            className="rounded border bg-background p-2"
            placeholder="Pair, e.g. BTC/USDT"
            value={symbol}
            onChange={(e) => setSymbol(e.target.value)}
          />
          <Button disabled={!rows.length} onClick={exportCsv}>
            CSV
          </Button>
          <Button disabled={!rows.length} onClick={() => window.print()}>
            Print
          </Button>
        </div>
        <p className="text-xs text-muted-foreground">
          Grouped by market and fee currency using the time ApexSync observed each increase in filled
          quantity. Gross realized P&amp;L is in quote currency before fees.
        </p>
        {!valid ? (
          'Choose a valid date range.'
        ) : query.isError ? (
          'Report unavailable. Check the database and date range.'
        ) : query.isPending ? (
          'Loading…'
        ) : !rows.length ? (
          'No confirmations in this period.'
        ) : (
          <table className="w-full text-left text-xs tabular-nums">
            <thead>
              <tr>
                {[
                  'Period UTC',
                  group === 'master' ? 'Master trade' : 'Client',
                  'Market',
                  'Changes',
                  'Volume',
                  'Gross realized',
                  'Reported fees',
                ].map((h) => (
                  <th className="py-2 pr-4" key={h}>
                    {h}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {rows.map((r) => (
                <tr
                  key={[r.period, r.master_trade_id, r.account, r.symbol, r.market, r.fee_asset].join(
                    '/',
                  )}
                  className="border-t"
                >
                  <td className="py-3">{r.period || 'Full range'}</td>
                  <td>{r.master_trade_id || r.name}</td>
                  <td>
                    {r.symbol} · {r.market}
                  </td>
                  <td>{r.confirmations}</td>
                  <td>{r.volume}</td>
                  <td>{toDecimal(r.gross).toString()}</td>
                  <td>{r.fee_asset === 'UNKNOWN' ? 'Unknown' : r.fees + ' ' + r.fee_asset}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </CardContent>
    </Card>
  );
}
