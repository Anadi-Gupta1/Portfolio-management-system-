import React, { useMemo, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ArrowDownRight, ArrowUpRight, LogOut, RotateCcw, Eye, CheckCircle2, AlertTriangle } from 'lucide-react';
import { useAppStore } from '@/stores/useAppStore';
import { tradingApi, type AccountPreview } from '@/lib/tradingApi';
import { INITIAL_DEMO_ACCOUNTS } from '@/lib/demoFallback';
import { computeOrderValue, formatUSDT, toDecimal } from '@/lib/decimal';
import { Badge, Button, Card, CardContent, CardHeader, CardTitle, ConfirmDialog, Input } from '@/components/ui/Primitives';

const REFERENCE_PRICES: Record<string, string> = {
  'BTC/USDT': '94250.50',
  'ETH/USDT': '3380.25',
  'SOL/USDT': '188.40',
  'BNB/USDT': '645.10',
};

export const MasterTerminalPage: React.FC = () => {
  const { accessToken, addToast } = useAppStore();
  const isDemoToken = accessToken?.startsWith('demo-local-token-');
  const queryClient = useQueryClient();

  const [exchangeCode, setExchangeCode] = useState('shark');
  const [marketType, setMarketType] = useState<'SPOT' | 'FUTURES'>('FUTURES');
  const [symbol, setSymbol] = useState('BTC/USDT');
  const [side, setSide] = useState<'BUY' | 'SELL' | 'EXIT'>('BUY');
  const [orderType, setOrderType] = useState<'MARKET' | 'LIMIT'>('MARKET');
  const [quantity, setQuantity] = useState('0.05');
  const [limitPrice, setLimitPrice] = useState('');
  const [strategyGroupId, setStrategyGroupId] = useState('default');
  const [selectedIds, setSelectedIds] = useState<string[]>([]);
  const [previews, setPreviews] = useState<AccountPreview[] | null>(null);
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [submitting, setSubmitting] = useState(false);

  const { data: accounts = [] } = useQuery({
    queryKey: ['accounts'],
    queryFn: () => (isDemoToken ? Promise.resolve(INITIAL_DEMO_ACCOUNTS) : tradingApi.getAccounts()),
  });

  const eligibleDefaultIds = useMemo(
    () => accounts.filter((a) => a.connection_status === 'CONNECTED' && a.automated_trading_enabled).map((a) => a.id),
    [accounts],
  );

  const activeSelection = selectedIds.length > 0 ? selectedIds : eligibleDefaultIds;
  const refPrice = orderType === 'LIMIT' && limitPrice ? limitPrice : REFERENCE_PRICES[symbol] || '100.00';

  const toggleAccount = (id: string) => {
    setSelectedIds((prev) => {
      const base = prev.length > 0 ? prev : eligibleDefaultIds;
      return base.includes(id) ? base.filter((x) => x !== id) : [...base, id];
    });
  };

  const handlePreview = async () => {
    if (side !== 'EXIT' && toDecimal(quantity).lte(0)) {
      addToast({ title: 'Validation Error', description: 'Quantity must be greater than zero.', variant: 'error' });
      return;
    }

    if (isDemoToken) {
      const computed: AccountPreview[] = accounts
        .filter((a) => activeSelection.includes(a.id) || a.connection_status !== 'CONNECTED' || !a.automated_trading_enabled)
        .map((a) => {
          const failed: string[] = [];
          if (a.connection_status !== 'CONNECTED') failed.push('EXCHANGE_CONNECTION_UNHEALTHY');
          if (!a.automated_trading_enabled) failed.push('AUTOMATED_TRADING_DISABLED');
          const qty = side === 'EXIT' ? '0.0500' : toDecimal(quantity).mul(toDecimal(a.master_multiplier)).toFixed(4);
          return {
            account_id: a.id,
            client_name: a.client_name,
            exchange_code: a.exchange_code,
            eligible: failed.length === 0 && activeSelection.includes(a.id),
            final_quantity: qty,
            available_balance: a.available_balance,
            failed_checks: failed,
          };
        });
      setPreviews(computed);
      return;
    }

    try {
      const res = await tradingApi.previewTrade({
        idempotency_key: `prev-${Date.now()}`,
        exchange_code: exchangeCode,
        market_type: marketType,
        symbol,
        side,
        order_type: orderType,
        quantity,
        limit_price: orderType === 'LIMIT' && limitPrice ? limitPrice : null,
        strategy_group_id: strategyGroupId,
        target_account_ids: activeSelection,
      });
      setPreviews(res);
    } catch (err) {
      addToast({ title: 'Preview Failed', description: err instanceof Error ? err.message : 'Unable to preview trade', variant: 'error' });
    }
  };

  const handleExecute = async () => {
    setSubmitting(true);
    try {
      const idempotencyKey = `mc-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
      if (isDemoToken) {
        const eligibleCount = (previews || []).filter((p) => p.eligible).length || activeSelection.length;
        addToast({
          title: `Master ${side} Dispatched (DEMO)`,
          description: `${symbol} submitted concurrently to ${eligibleCount} eligible client accounts.`,
          variant: 'success',
        });
      } else {
        const res = await tradingApi.executeTrade({
          idempotency_key: idempotencyKey,
          exchange_code: exchangeCode,
          market_type: marketType,
          symbol,
          side,
          order_type: orderType,
          quantity,
          limit_price: orderType === 'LIMIT' && limitPrice ? limitPrice : null,
          strategy_group_id: strategyGroupId,
          target_account_ids: activeSelection,
        });
        addToast({
          title: `Master ${side} Dispatched`,
          description: `ID ${res.master_trade_id.slice(0, 8)} · ${res.eligible_count} eligible, ${res.ineligible_count} skipped.`,
          variant: 'success',
        });
        queryClient.invalidateQueries({ queryKey: ['executions'] });
        queryClient.invalidateQueries({ queryKey: ['positions'] });
      }
    } catch (err) {
      addToast({ title: 'Execution Failed', description: err instanceof Error ? err.message : 'Error submitting command', variant: 'error' });
    } finally {
      setSubmitting(false);
      setConfirmOpen(false);
    }
  };

  const eligiblePreviewCount = previews ? previews.filter((p) => p.eligible).length : activeSelection.length;

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-bold tracking-tight">Master Trading Terminal</h1>
          <p className="text-xs text-muted-foreground">
            Distribute parallel BUY, SELL, and controlled EXIT instructions across authorized client accounts
          </p>
        </div>
        <Badge variant="default">Ref {symbol}: {formatUSDT(refPrice)}</Badge>
      </div>

      <div className="grid gap-6 lg:grid-cols-12">
        {/* Order Ticket */}
        <Card className="lg:col-span-5">
          <CardHeader>
            <CardTitle>Order Instruction</CardTitle>
          </CardHeader>
          <CardContent className="space-y-4">
            <div className="grid grid-cols-2 gap-3">
              <div>
                <label className="mb-1 block text-xs font-medium text-muted-foreground">Exchange</label>
                <select
                  value={exchangeCode}
                  onChange={(e) => setExchangeCode(e.target.value)}
                  className="h-9 w-full rounded-lg border border-border bg-background px-3 text-sm"
                >
                  <option value="shark">Shark Exchange</option>
                </select>
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-muted-foreground">Market Type</label>
                <select
                  value={marketType}
                  onChange={(e) => setMarketType(e.target.value as 'SPOT' | 'FUTURES')}
                  className="h-9 w-full rounded-lg border border-border bg-background px-3 text-sm"
                >
                  <option value="FUTURES">FUTURES</option>
                  <option value="SPOT">SPOT</option>
                </select>
              </div>
            </div>

            <div className="grid grid-cols-2 gap-3">
              <div>
                <label className="mb-1 block text-xs font-medium text-muted-foreground">Trading Pair</label>
                <select
                  value={symbol}
                  onChange={(e) => setSymbol(e.target.value)}
                  className="h-9 w-full rounded-lg border border-border bg-background px-3 text-sm"
                >
                  <option value="BTC/USDT">BTC/USDT</option>
                  <option value="ETH/USDT">ETH/USDT</option>
                  <option value="SOL/USDT">SOL/USDT</option>
                  <option value="BNB/USDT">BNB/USDT</option>
                </select>
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-muted-foreground">Order Type</label>
                <select
                  value={orderType}
                  onChange={(e) => setOrderType(e.target.value as 'MARKET' | 'LIMIT')}
                  className="h-9 w-full rounded-lg border border-border bg-background px-3 text-sm"
                >
                  <option value="MARKET">MARKET</option>
                  <option value="LIMIT">LIMIT</option>
                </select>
              </div>
            </div>

            {/* Side Selector */}
            <div className="grid grid-cols-3 gap-2">
              <Button type="button" variant={side === 'BUY' ? 'success' : 'outline'} onClick={() => setSide('BUY')}>
                <ArrowUpRight className="h-4 w-4" /> BUY
              </Button>
              <Button type="button" variant={side === 'SELL' ? 'destructive' : 'outline'} onClick={() => setSide('SELL')}>
                <ArrowDownRight className="h-4 w-4" /> SELL
              </Button>
              <Button type="button" variant={side === 'EXIT' ? 'primary' : 'outline'} onClick={() => setSide('EXIT')}>
                <LogOut className="h-4 w-4" /> EXIT
              </Button>
            </div>

            <div className="grid grid-cols-2 gap-3">
              <div>
                <label className="mb-1 block text-xs font-medium text-muted-foreground">
                  {side === 'EXIT' ? 'Quantity (Auto from Open Position)' : 'Quantity'}
                </label>
                <Input
                  type="text"
                  value={side === 'EXIT' ? 'AUTO_POSITION_QTY' : quantity}
                  disabled={side === 'EXIT'}
                  onChange={(e) => setQuantity(e.target.value)}
                />
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-muted-foreground">Strategy Group ID</label>
                <Input value={strategyGroupId} onChange={(e) => setStrategyGroupId(e.target.value)} />
              </div>
            </div>

            {orderType === 'LIMIT' && (
              <div>
                <label className="mb-1 block text-xs font-medium text-muted-foreground">Limit Price (USDT)</label>
                <Input placeholder={refPrice} value={limitPrice} onChange={(e) => setLimitPrice(e.target.value)} />
              </div>
            )}

            <div className="rounded-lg border border-border bg-muted/40 p-3 text-xs space-y-1">
              <div className="flex justify-between">
                <span className="text-muted-foreground">Est. Per-Account Value</span>
                <span className="font-mono font-semibold">{side === 'EXIT' ? 'Position Close' : formatUSDT(computeOrderValue(quantity, refPrice))}</span>
              </div>
              <div className="flex justify-between">
                <span className="text-muted-foreground">Target Eligible Accounts</span>
                <span className="font-semibold">{eligiblePreviewCount} accounts</span>
              </div>
            </div>

            <div className="flex gap-2">
              <Button type="button" variant="secondary" className="flex-1" onClick={handlePreview}>
                <Eye className="h-4 w-4" /> Preview Execution
              </Button>
              <Button
                type="button"
                variant={side === 'SELL' ? 'destructive' : side === 'BUY' ? 'success' : 'primary'}
                className="flex-1"
                onClick={() => {
                  if (!previews) handlePreview();
                  setConfirmOpen(true);
                }}
                disabled={submitting}
              >
                Submit {side}
              </Button>
              <Button
                type="button"
                variant="outline"
                onClick={() => {
                  setQuantity('0.05');
                  setLimitPrice('');
                  setPreviews(null);
                }}
                aria-label="Clear form"
              >
                <RotateCcw className="h-4 w-4" />
              </Button>
            </div>
          </CardContent>
        </Card>

        {/* Account Selection & Execution Preview */}
        <Card className="lg:col-span-7">
          <CardHeader className="flex flex-row items-center justify-between">
            <CardTitle>Target Client Accounts ({activeSelection.length} selected)</CardTitle>
            <Button size="sm" variant="outline" onClick={() => setSelectedIds(eligibleDefaultIds)}>
              Select All Eligible
            </Button>
          </CardHeader>
          <CardContent className="space-y-4">
            <div className="max-h-72 overflow-y-auto rounded-lg border border-border">
              <table className="w-full text-left text-xs">
                <thead className="sticky top-0 bg-card border-b border-border text-muted-foreground">
                  <tr>
                    <th className="p-2.5">Select</th>
                    <th className="p-2.5">Client</th>
                    <th className="p-2.5">Status</th>
                    <th className="p-2.5">Balance</th>
                    <th className="p-2.5">Sizing</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-border tabular-nums">
                  {accounts.map((a) => {
                    const eligible = a.connection_status === 'CONNECTED' && a.automated_trading_enabled;
                    const checked = activeSelection.includes(a.id);
                    return (
                      <tr key={a.id} className={!eligible ? 'opacity-60' : ''}>
                        <td className="p-2.5">
                          <input
                            type="checkbox"
                            checked={checked && eligible}
                            disabled={!eligible}
                            onChange={() => toggleAccount(a.id)}
                          />
                        </td>
                        <td className="p-2.5 font-medium">{a.client_name}</td>
                        <td className="p-2.5">
                          {eligible ? (
                            <Badge variant="success">Ready</Badge>
                          ) : (
                            <Badge variant="warning">{a.connection_status !== 'CONNECTED' ? 'Disconnected' : 'Auto Paused'}</Badge>
                          )}
                        </td>
                        <td className="p-2.5">{formatUSDT(a.available_balance)}</td>
                        <td className="p-2.5">{a.sizing_mode} ({a.master_multiplier}x)</td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>

            {previews && (
              <div className="rounded-lg border border-border bg-muted/30 p-3 space-y-2">
                <div className="flex items-center justify-between text-xs font-semibold">
                  <span>Pre-Trade Risk & Sizing Preview</span>
                  <span>{previews.filter((p) => p.eligible).length} Passed · {previews.filter((p) => !p.eligible).length} Blocked</span>
                </div>
                <div className="max-h-40 overflow-y-auto space-y-1 text-xs">
                  {previews.map((p) => (
                    <div key={p.account_id} className="flex items-center justify-between rounded bg-card px-2.5 py-1.5 border border-border">
                      <span>{p.client_name}</span>
                      {p.eligible ? (
                        <span className="flex items-center gap-1 text-emerald-500 font-mono">
                          <CheckCircle2 className="h-3.5 w-3.5" /> Qty {p.final_quantity}
                        </span>
                      ) : (
                        <span className="flex items-center gap-1 text-amber-500">
                          <AlertTriangle className="h-3.5 w-3.5" /> {(p.failed_checks || ['BLOCKED']).join(', ')}
                        </span>
                      )}
                    </div>
                  ))}
                </div>
              </div>
            )}
          </CardContent>
        </Card>
      </div>

      <ConfirmDialog
        open={confirmOpen}
        title={`Confirm Master ${side} — ${symbol}`}
        description={`This will dispatch parallel ${orderType} ${side} orders for ${eligiblePreviewCount} eligible client accounts on ${exchangeCode.toUpperCase()} (${marketType}).`}
        confirmLabel={`Execute ${side}`}
        variant={side === 'SELL' ? 'destructive' : 'primary'}
        onConfirm={handleExecute}
        onCancel={() => setConfirmOpen(false)}
      />
    </div>
  );
};
