import { apiRequest } from '@/lib/api';
import React, { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useAppStore } from '@/stores/useAppStore';
import { tradingApi } from '@/lib/tradingApi';
import { INITIAL_DEMO_ACCOUNTS } from '@/lib/demoFallback';
import {
  Button,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  Input,
  Switch,
} from '@/components/ui/Primitives';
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

  const cache = useQueryClient();
  const [saving, setSaving] = useState(false);
  React.useEffect(() => {
    if (!selected) return;
    setMaxQty(selected.risk_limits.max_qty_per_trade);
    setMaxOrderVal(selected.risk_limits.max_order_value_usdt);
    setMaxDailyLoss(selected.risk_limits.max_daily_loss_usdt);
    setMaxLeverage(String(selected.risk_limits.max_leverage));
    setToggles((prev) => ({
      ...prev,
      copyBuy: selected.copy_master_buy,
      copySell: selected.copy_master_sell,
      copyExit: selected.copy_master_exit,
      allowSpot: selected.allow_spot_trading,
      allowDerivatives: selected.allow_derivatives_trading,
    }));
  }, [selected]);
  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!selected || saving) return;
    if (isDemoToken) {
      addToast({ title: 'Demo changes stay on this screen', variant: 'default' });
      return;
    }
    setSaving(true);
    try {
      await apiRequest('/accounts/' + selected.id + '/limits', {
        method: 'PUT',
        body: JSON.stringify({
          quantity: maxQty,
          value: maxOrderVal,
          loss: maxDailyLoss,
          leverage: Number(maxLeverage),
          buy: toggles.copyBuy,
          sell: toggles.copySell,
          exit: toggles.copyExit,
          spot: toggles.allowSpot,
          derivatives: toggles.allowDerivatives,
        }),
      });
      await cache.invalidateQueries({ queryKey: ['accounts'] });
      addToast({ title: 'Account limits saved', variant: 'success' });
    } catch (error) {
      addToast({
        title: 'Changes were not saved',
        description: error instanceof Error ? error.message : undefined,
        variant: 'error',
      });
    } finally {
      setSaving(false);
    }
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
            <option key={a.id} value={a.id}>
              {a.client_name} ({a.exchange_code.toUpperCase()})
            </option>
          ))}
        </select>
      </div>

      <form onSubmit={handleSave} className="grid gap-6 lg:grid-cols-2">
        <Card>
          <CardHeader>
            <CardTitle>Numeric Exposure & Order Limits</CardTitle>
          </CardHeader>
          <CardContent className="grid grid-cols-2 gap-4 text-xs">
            <div>
              <label className="mb-1 block font-medium text-muted-foreground">Max Qty / Trade</label>
              <Input value={maxQty} onChange={(e) => setMaxQty(e.target.value)} />
            </div>
            <div>
              <label className="mb-1 block font-medium text-muted-foreground">
                Max Order Value (USDT)
              </label>
              <Input value={maxOrderVal} onChange={(e) => setMaxOrderVal(e.target.value)} />
            </div>
            <div>
              <label className="mb-1 block font-medium text-muted-foreground">
                Max Daily Loss (USDT)
              </label>
              <Input value={maxDailyLoss} onChange={(e) => setMaxDailyLoss(e.target.value)} />
            </div>
            <div>
              <label className="mb-1 block font-medium text-muted-foreground">
                Max Leverage (Futures)
              </label>
              <Input value={maxLeverage} onChange={(e) => setMaxLeverage(e.target.value)} />
            </div>
            <div className="col-span-2 pt-2">
              <Button type="submit" disabled={!selected || saving}>
                Save & Audit Risk Limits
              </Button>
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>Permission & Protection Toggles</CardTitle>
          </CardHeader>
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
