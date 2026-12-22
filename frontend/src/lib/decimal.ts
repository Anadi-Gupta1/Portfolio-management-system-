import Decimal from 'decimal.js';

Decimal.set({ precision: 28, rounding: Decimal.ROUND_HALF_UP });

export function toDecimal(value: string | number | Decimal | null | undefined): Decimal {
  if (value === null || value === undefined || value === '') return new Decimal(0);
  try {
    return new Decimal(value);
  } catch {
    return new Decimal(0);
  }
}

export function formatUSDT(value: string | number | Decimal | null | undefined, dp = 2): string {
  const d = toDecimal(value);
  const sign = d.isNegative() ? '-' : '';
  return `${sign}$${d.abs().toFixed(dp)}`;
}

export function formatQty(value: string | number | Decimal | null | undefined, dp = 4): string {
  return toDecimal(value).toFixed(dp);
}

export function computeOrderValue(qty: string | number, price: string | number): string {
  return toDecimal(qty).mul(toDecimal(price)).toFixed(2);
}
