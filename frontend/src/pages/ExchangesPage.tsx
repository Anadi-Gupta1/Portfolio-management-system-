import React, { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { KeyRound, PauseCircle, PlayCircle, ShieldCheck } from 'lucide-react';
import { useAppStore } from '@/stores/useAppStore';
import { tradingApi } from '@/lib/tradingApi';
import { INITIAL_DEMO_EXCHANGES } from '@/lib/demoFallback';
import { Badge, Button, Card, CardContent, CardHeader, CardTitle, Input } from '@/components/ui/Primitives';

export const ExchangesPage: React.FC = () => {
  const { accessToken, addToast } = useAppStore();
  const isDemoToken = accessToken?.startsWith('demo-local-token-');
  const queryClient = useQueryClient();

  const [exchanges, setExchanges] = useState(INITIAL_DEMO_EXCHANGES);
  const [connectOpen, setConnectOpen] = useState(false);
  const [selectedAccountId, setSelectedAccountId] = useState('');
  const [apiKey, setApiKey] = useState('');
  const [apiSecret, setApiSecret] = useState('');
  const [passphrase, setPassphrase] = useState('');
  const [connectError, setConnectError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const { data: allAccounts = [] } = useQuery({
    queryKey: ['accounts'],
    queryFn: () => (isDemoToken ? Promise.resolve([]) : tradingApi.getAccounts()),
  });

  const { data: fetchedExchanges = [] } = useQuery({
    queryKey: ['exchanges'],
    queryFn: () => (isDemoToken ? Promise.resolve(exchanges) : tradingApi.getExchanges()),
  });

  const accounts = allAccounts.filter((a) => a.exchange_code === 'shark');
  const list = isDemoToken ? exchanges : fetchedExchanges;

  const togglePause = async (code: string, paused: boolean) => {
    if (isDemoToken) {
      setExchanges((prev) => prev.map((e) => (e.code === code ? { ...e, is_paused: paused } : e)));
      addToast({ title: `${code.toUpperCase()} ${paused ? 'Paused' : 'Resumed'}`, variant: paused ? 'warning' : 'success' });
      return;
    }
    try {
      await tradingApi.pauseExchange(code, paused);
      queryClient.invalidateQueries({ queryKey: ['exchanges'] });
      addToast({ title: `${code.toUpperCase()} updated`, variant: 'success' });
    } catch (err) {
      addToast({ title: 'Action Failed', description: err instanceof Error ? err.message : 'Error', variant: 'error' });
    }
  };

  const handleSaveCredentials = async (e: React.FormEvent) => {
    e.preventDefault();
    setConnectError(null);
    if (!apiKey.trim() || !apiSecret.trim()) {
      setConnectError('API Key and API Secret are required.');
      return;
    }
    if (isDemoToken) {
      setConnectError('Real exchange authentication is disabled in DEMO mode. Connect to the live Go backend to validate and encrypt credentials.');
      return;
    }
    const targetAcct = accounts.find((a) => a.id === selectedAccountId) || accounts[0];
    if (!targetAcct) {
      setConnectError('Create a client account first before connecting exchange API credentials.');
      return;
    }
    setSubmitting(true);
    try {
      await tradingApi.connectAccountAPI(targetAcct.id, {
        exchange_code: targetAcct.exchange_code,
        api_key: apiKey,
        api_secret: apiSecret,
        passphrase: passphrase || undefined,
      });
      setApiKey('');
      setApiSecret('');
      setPassphrase('');
      setConnectOpen(false);
      queryClient.invalidateQueries({ queryKey: ['accounts'] });
      addToast({
        title: 'API Credentials Validated & Encrypted',
        description: `Verified against ${targetAcct.exchange_code.toUpperCase()} with withdrawals disabled.`,
        variant: 'success',
      });
    } catch (err) {
      setConnectError(err instanceof Error ? err.message : 'Exchange authentication failed.');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-bold tracking-tight">Exchange Connections</h1>
          <p className="text-xs text-muted-foreground">
            Multi-exchange adapter registry. Only verified, withdrawal-disabled API credentials are permitted.
          </p>
        </div>
        <Button onClick={() => setConnectOpen(true)}>
          <KeyRound className="h-4 w-4" /> Connect Shark API Key
        </Button>
      </div>

      <div className="grid gap-4 md:grid-cols-2">
        {list.map((ex) => (
          <Card key={ex.code}>
            <CardHeader className="flex flex-row items-center justify-between">
              <div>
                <CardTitle className="text-base">{ex.name}</CardTitle>
                <a href={ex.docs_url} target="_blank" rel="noreferrer" className="text-xs text-primary hover:underline">
                  {ex.docs_url}
                </a>
              </div>
              <Badge variant={ex.adapter_status === 'VERIFIED' ? 'success' : 'outline'}>
                {ex.adapter_status}
              </Badge>
            </CardHeader>
            <CardContent className="space-y-3 text-xs">
              <div className="flex justify-between">
                <span className="text-muted-foreground">Adapter State</span>
                <span>{ex.is_enabled ? (ex.is_paused ? 'Paused' : 'Active') : 'Disabled (Unverified)'}</span>
              </div>
              <div className="flex justify-between">
                <span className="text-muted-foreground">Supported Markets</span>
                <span>{ex.code === 'shark' ? 'SPOT, FUTURES (Reduce-Only)' : ex.code === 'delta_india' ? 'USD perpetual futures · client only' : 'Pending Verification'}</span>
              </div>
              {ex.is_enabled && (
                <div className="pt-2 flex justify-end">
                  <Button
                    size="sm"
                    variant={ex.is_paused ? 'success' : 'outline'}
                    onClick={() => togglePause(ex.code, !ex.is_paused)}
                  >
                    {ex.is_paused ? <PlayCircle className="h-3.5 w-3.5" /> : <PauseCircle className="h-3.5 w-3.5" />}
                    {ex.is_paused ? 'Resume Adapter' : 'Pause Adapter'}
                  </Button>
                </div>
              )}
            </CardContent>
          </Card>
        ))}
      </div>

      {connectOpen && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4">
          <Card className="w-full max-w-md">
            <CardHeader>
              <CardTitle className="flex items-center gap-2">
                <ShieldCheck className="h-4 w-4 text-emerald-500" /> Connect Shark Exchange API
              </CardTitle>
            </CardHeader>
            <CardContent>
              <form onSubmit={handleSaveCredentials} className="space-y-3">
                <p className="text-xs text-muted-foreground">
                  Never enter your exchange login password. Provide an API key with Read + Trade permissions only (Withdrawals disabled). Credentials are verified against the exchange server-side before saving.
                </p>
                {connectError && (
                  <div className="rounded-lg border border-rose-500/40 bg-rose-500/10 p-2.5 text-xs text-rose-500" role="alert">
                    {connectError}
                  </div>
                )}
                {!isDemoToken && accounts.length > 0 && (
                  <div>
                    <label className="mb-1 block text-xs font-medium">Target Account</label>
                    <select
                      value={selectedAccountId || accounts[0]?.id || ''}
                      onChange={(e) => setSelectedAccountId(e.target.value)}
                      className="h-9 w-full rounded-lg border border-border bg-background px-3 text-xs"
                    >
                      {accounts.map((a) => (
                        <option key={a.id} value={a.id}>
                          {a.client_name} ({a.exchange_code.toUpperCase()})
                        </option>
                      ))}
                    </select>
                  </div>
                )}
                <div>
                  <label className="mb-1 block text-xs font-medium">API Key</label>
                  <Input value={apiKey} onChange={(e) => setApiKey(e.target.value)} placeholder="Exchange API Key" />
                </div>
                <div>
                  <label className="mb-1 block text-xs font-medium">API Secret</label>
                  <Input type="password" value={apiSecret} onChange={(e) => setApiSecret(e.target.value)} placeholder="••••••••" />
                </div>
                <div>
                  <label className="mb-1 block text-xs font-medium">Passphrase (OKX only)</label>
                  <Input type="password" value={passphrase} onChange={(e) => setPassphrase(e.target.value)} placeholder="Optional" />
                </div>
                <div className="flex justify-end gap-2 pt-2">
                  <Button type="button" variant="outline" onClick={() => setConnectOpen(false)}>Cancel</Button>
                  <Button type="submit" disabled={submitting}>{submitting ? 'Validating...' : 'Validate & Connect'}</Button>
                </div>
              </form>
            </CardContent>
          </Card>
        </div>
      )}
    </div>
  );
};
