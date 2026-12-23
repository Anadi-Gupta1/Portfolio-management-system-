import { expect, test } from 'vitest';
import { percentile, distribution } from './timing';
import type { ExecutionJobResult } from './tradingApi';

test('nearest rank handles boundaries and missing measurements', () => {
  const data = Array.from({length: 100}, (_, i) => i+1);
  for (const p of data) expect(percentile(data,p)).toBe(p);
  expect(percentile(data,99.9)).toBe(100);
  expect(percentile([],99)).toBeUndefined();
  expect(percentile([1,3],50)).toBe(1);
});

test('skew excludes missing timestamps and separate master events', () => {
  const rows = [5,1,9,undefined].map((ms,i) => ({
    master_trade_id: i===2 ? 'b' : 'a', dispatched_at: ms && new Date(ms).toISOString(),
  })) as ExecutionJobResult[];
  expect(distribution(rows)).toEqual([{id:'a',count:2,skew:4,last:5}]);
});
