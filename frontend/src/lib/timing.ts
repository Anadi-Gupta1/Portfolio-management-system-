import type { ExecutionJobResult } from './tradingApi';

export function percentile(sorted: number[], p: number) {
  if (!sorted.length || !Number.isInteger(p) || p < 1 || p > 100) return undefined;
  return sorted[Math.ceil(sorted.length * p / 100) - 1];
}

export function distribution(rows: ExecutionJobResult[]) {
  const events = new Map<string, number[]>();
  for (const row of rows) {
    if (!row.dispatched_at || !row.master_trade_id) continue;
    const stamp = Date.parse(row.dispatched_at);
    if (!Number.isFinite(stamp)) continue;
    const batch = events.get(row.master_trade_id) ?? [];
    batch.push(stamp);
    events.set(row.master_trade_id, batch);
  }
  return [...events].filter(([, times]) => times.length > 1)
    .map(([id, times]) => ({ id, count: times.length, skew: Math.max(...times) - Math.min(...times), last: Math.max(...times) }))
    .sort((a,b) => b.last - a.last);
}
