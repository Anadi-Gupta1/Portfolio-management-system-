import React, { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ShieldAlert, ShieldCheck, KeyRound, Users, Trash2, AlertTriangle } from 'lucide-react';
import { apiRequest } from '@/lib/api';
import { useAppStore } from '@/stores/useAppStore';
import { Badge, Button, Card, CardContent, CardHeader, CardTitle, Input } from '@/components/ui/Primitives';

interface TradingModeStatus {
  trading_mode: 'DEMO' | 'PAPER' | 'LIVE';
  live_trading_enabled: boolean;
  delta_india_live_enabled: boolean;
  delta_approval_file_ready: boolean;
  active_delta_approved_keys: number;
  encryption_key_configured: boolean;
  supabase_auth_configured: boolean;
  database_connected: boolean;
}

interface DeltaApproval {
  fingerprint: string;
  expires_unix: number;
  expires_at: string;
  active: boolean;
}

interface OrgMember {
  user_id: string;
  email: string;
  full_name: string;
  role: 'master_trader' | 'platform_admin' | 'client';
  active: boolean;
  created_at: string;
}

const ROLE_LABELS: Record<OrgMember['role'], string> = {
  master_trader: 'Master Admin (Full Access)',
  platform_admin: 'Restricted Admin',
  client: 'Client',
};

export const MasterAdminControls: React.FC = () => {
  const { user, setTradingMode, addToast } = useAppStore();
  const queryClient = useQueryClient();

  const [confirmOpen, setConfirmOpen] = useState(false);
  const [confirmPhrase, setConfirmPhrase] = useState('');
  const [reason, setReason] = useState('');
  const [switching, setSwitching] = useState(false);

  const [deltaKey, setDeltaKey] = useState('');
  const [deltaHours, setDeltaHours] = useState('24');
  const [savingKey, setSavingKey] = useState(false);

  const [memberEmail, setMemberEmail] = useState('');
  const [memberName, setMemberName] = useState('');
  const [memberRole, setMemberRole] = useState<'platform_admin' | 'client'>('platform_admin');
  const [savingMember, setSavingMember] = useState(false);

  const modeQuery = useQuery({
    queryKey: ['admin-trading-mode'],
    queryFn: () => apiRequest<TradingModeStatus>('/admin/trading-mode'),
  });

  const approvalsQuery = useQuery({
    queryKey: ['admin-delta-approvals'],
    queryFn: () => apiRequest<DeltaApproval[]>('/admin/delta-approvals'),
  });

  const membersQuery = useQuery({
    queryKey: ['admin-members'],
    queryFn: () => apiRequest<OrgMember[]>('/admin/members'),
  });

  const mode = modeQuery.data?.trading_mode || user?.trading_mode || 'PAPER';
  const isLive = mode === 'LIVE';

  const switchMode = async (target: 'PAPER' | 'LIVE') => {
    setSwitching(true);
    try {
      const res = await apiRequest<{ trading_mode: 'PAPER' | 'LIVE' }>('/admin/trading-mode', {
        method: 'POST',
        body: JSON.stringify({
          mode: target,
          confirm_phrase: target === 'LIVE' ? confirmPhrase.trim() : '',
          reason: reason.trim() || `Master admin switched mode to ${target} from Settings`,
        }),
      });
      setTradingMode(res.trading_mode);
      setConfirmOpen(false);
      setConfirmPhrase('');
      setReason('');
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['admin-trading-mode'] }),
        queryClient.invalidateQueries({ queryKey: ['dashboard'] }),
        queryClient.invalidateQueries({ queryKey: ['exchanges'] }),
        queryClient.invalidateQueries({ queryKey: ['audit'] }),
      ]);
      addToast({
        title: `Switched to ${res.trading_mode} Mode`,
        description: res.trading_mode === 'LIVE' ? 'Real exchange adapters are now active.' : 'Simulated paper adapters restored.',
        variant: res.trading_mode === 'LIVE' ? 'warning' : 'success',
      });
    } catch (e) {
      addToast({
        title: 'Mode Switch Failed',
        description: e instanceof Error ? e.message : 'Check prerequisites and confirmation phrase.',
        variant: 'error',
      });
    } finally {
      setSwitching(false);
    }
  };

  const approveDeltaKey = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!deltaKey.trim()) return;
    setSavingKey(true);
    try {
      await apiRequest('/admin/delta-approvals', {
        method: 'POST',
        body: JSON.stringify({ api_key: deltaKey.trim(), ttl_hours: Number(deltaHours) || 24 }),
      });
      setDeltaKey('');
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['admin-delta-approvals'] }),
        queryClient.invalidateQueries({ queryKey: ['admin-trading-mode'] }),
      ]);
      addToast({ title: 'Delta Key Fingerprint Approved', description: 'Raw API key was hashed and discarded.', variant: 'success' });
    } catch (err) {
      addToast({ title: 'Approval Failed', description: err instanceof Error ? err.message : 'Unable to approve key', variant: 'error' });
    } finally {
      setSavingKey(false);
    }
  };

  const revokeDeltaKey = async (fingerprint: string) => {
    try {
      await apiRequest(`/admin/delta-approvals/${fingerprint}`, { method: 'DELETE' });
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['admin-delta-approvals'] }),
        queryClient.invalidateQueries({ queryKey: ['admin-trading-mode'] }),
      ]);
      addToast({ title: 'Approval Revoked', variant: 'warning' });
    } catch (err) {
      addToast({ title: 'Revoke Failed', description: err instanceof Error ? err.message : 'Unable to revoke key', variant: 'error' });
    }
  };

  const addMember = async (e: React.FormEvent) => {
    e.preventDefault();
    setSavingMember(true);
    try {
      await apiRequest('/admin/members', {
        method: 'POST',
        body: JSON.stringify({ email: memberEmail.trim(), full_name: memberName.trim(), role: memberRole }),
      });
      setMemberEmail('');
      setMemberName('');
      await queryClient.invalidateQueries({ queryKey: ['admin-members'] });
      addToast({ title: 'Team Member Linked', description: `${ROLE_LABELS[memberRole]} access granted.`, variant: 'success' });
    } catch (err) {
      addToast({ title: 'Could Not Link Member', description: err instanceof Error ? err.message : 'Create user in Supabase Auth first.', variant: 'error' });
    } finally {
      setSavingMember(false);
    }
  };

  const toggleMember = async (m: OrgMember) => {
    try {
      await apiRequest(`/admin/members/${m.user_id}`, {
        method: 'PATCH',
        body: JSON.stringify({ active: !m.active }),
      });
      await queryClient.invalidateQueries({ queryKey: ['admin-members'] });
      addToast({ title: m.active ? 'Member Deactivated' : 'Member Reactivated', variant: m.active ? 'warning' : 'success' });
    } catch (err) {
      addToast({ title: 'Update Failed', description: err instanceof Error ? err.message : 'Unable to update member', variant: 'error' });
    }
  };

  return (
    <div className="space-y-4">
      <Card className={isLive ? 'border-rose-500/60' : 'border-amber-500/40'}>
        <CardHeader>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <CardTitle className="flex items-center gap-2">
              {isLive ? <ShieldAlert className="h-4 w-4 text-rose-500" /> : <ShieldCheck className="h-4 w-4 text-emerald-500" />}
              Master Admin · Trading Mode Control
            </CardTitle>
            <Badge variant={isLive ? 'destructive' : 'warning'}>{mode} MODE</Badge>
          </div>
        </CardHeader>
        <CardContent className="space-y-4 text-xs">
          <p className="text-muted-foreground">
            Only <strong>Master Admin (master_trader)</strong> can switch between simulated <strong>PAPER</strong> mode and real-money <strong>LIVE</strong> execution. Changes persist in Supabase and swap backend exchange adapters immediately with an immutable audit entry.
          </p>

          {modeQuery.data && (
            <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-4">
              <div className="rounded-lg border border-border p-2.5">
                <span className="text-muted-foreground">Database</span>
                <p className="font-semibold">{modeQuery.data.database_connected ? 'Connected' : 'Missing'}</p>
              </div>
              <div className="rounded-lg border border-border p-2.5">
                <span className="text-muted-foreground">Encryption Key</span>
                <p className="font-semibold">{modeQuery.data.encryption_key_configured ? 'Configured' : 'Missing'}</p>
              </div>
              <div className="rounded-lg border border-border p-2.5">
                <span className="text-muted-foreground">Delta Live Gate</span>
                <p className="font-semibold">{modeQuery.data.delta_india_live_enabled ? 'Enabled' : 'Standby'}</p>
              </div>
              <div className="rounded-lg border border-border p-2.5">
                <span className="text-muted-foreground">Approved Delta Keys</span>
                <p className="font-semibold">{modeQuery.data.active_delta_approved_keys}</p>
              </div>
            </div>
          )}

          {!isLive ? (
            !confirmOpen ? (
              <div className="flex flex-wrap items-center gap-3">
                <Button variant="destructive" onClick={() => setConfirmOpen(true)}>
                  <AlertTriangle className="h-4 w-4" /> Switch to Live Trading
                </Button>
                <span className="text-muted-foreground">Requires typing confirmation phrase. Delta orders stay blocked until a key fingerprint is approved below.</span>
              </div>
            ) : (
              <div className="space-y-3 rounded-lg border border-rose-500/50 bg-rose-500/5 p-4">
                <p className="font-semibold text-rose-500">Confirm Real-Money LIVE Trading Activation</p>
                <p className="text-muted-foreground">
                  Confirm exchange keys have Trading ON, Withdrawals OFF, backend IP allowlisted, and your encryption key backed up. Type <strong>ENABLE LIVE TRADING</strong> below.
                </p>
                <div className="grid gap-2 sm:grid-cols-2">
                  <Input
                    value={confirmPhrase}
                    onChange={(e) => setConfirmPhrase(e.target.value)}
                    placeholder="ENABLE LIVE TRADING"
                  />
                  <Input
                    value={reason}
                    onChange={(e) => setReason(e.target.value)}
                    placeholder="Optional audit note (e.g. Small pilot launch)"
                  />
                </div>
                <div className="flex gap-2">
                  <Button
                    variant="destructive"
                    disabled={switching || confirmPhrase.trim() !== 'ENABLE LIVE TRADING'}
                    onClick={() => switchMode('LIVE')}
                  >
                    {switching ? 'Switching...' : 'Confirm & Enable LIVE Trading'}
                  </Button>
                  <Button variant="outline" onClick={() => { setConfirmOpen(false); setConfirmPhrase(''); }}>
                    Cancel
                  </Button>
                </div>
              </div>
            )
          ) : (
            <div className="flex flex-wrap items-center gap-3">
              <Button variant="outline" disabled={switching} onClick={() => switchMode('PAPER')}>
                {switching ? 'Switching...' : 'Switch Back to Paper Mode'}
              </Button>
              <span className="text-muted-foreground">Immediately reverts all backend adapters to simulated execution.</span>
            </div>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <KeyRound className="h-4 w-4" /> Delta India Live Key Approvals
          </CardTitle>
        </CardHeader>
        <CardContent className="space-y-4 text-xs">
          <p className="text-muted-foreground">
            Paste a client&apos;s Delta India API key (key only, never the secret). Only its SHA-256 fingerprint and expiry are stored server-side.
          </p>
          <form onSubmit={approveDeltaKey} className="flex flex-wrap items-end gap-2">
            <div className="min-w-[240px] flex-1">
              <label className="mb-1 block text-muted-foreground">Delta API Key (hashed immediately)</label>
              <Input type="password" value={deltaKey} onChange={(e) => setDeltaKey(e.target.value)} placeholder="Enter API key to approve fingerprint" />
            </div>
            <div className="w-28">
              <label className="mb-1 block text-muted-foreground">Valid (hours)</label>
              <Input type="number" min={1} max={720} value={deltaHours} onChange={(e) => setDeltaHours(e.target.value)} />
            </div>
            <Button type="submit" disabled={savingKey || !deltaKey.trim()}>
              {savingKey ? 'Saving...' : 'Approve Key'}
            </Button>
          </form>

          <div className="space-y-2">
            {(approvalsQuery.data || []).length === 0 ? (
              <p className="text-muted-foreground">No Delta India keys approved yet (fail-closed — live Delta orders are blocked).</p>
            ) : (
              (approvalsQuery.data || []).map((a) => (
                <div key={a.fingerprint} className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border p-2.5">
                  <div className="font-mono">
                    <span>{a.fingerprint.slice(0, 16)}…{a.fingerprint.slice(-8)}</span>
                    <span className="ml-3 text-muted-foreground">Expires {new Date(a.expires_at).toLocaleString()}</span>
                  </div>
                  <div className="flex items-center gap-2">
                    <Badge variant={a.active ? 'success' : 'default'}>{a.active ? 'ACTIVE' : 'EXPIRED'}</Badge>
                    <Button size="sm" variant="outline" onClick={() => revokeDeltaKey(a.fingerprint)}>
                      <Trash2 className="h-3.5 w-3.5" /> Revoke
                    </Button>
                  </div>
                </div>
              ))
            )}
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <Users className="h-4 w-4" /> Team Access & Roles
          </CardTitle>
        </CardHeader>
        <CardContent className="space-y-4 text-xs">
          <p className="text-muted-foreground">
            <strong>Master Admin</strong> has full control. <strong>Restricted Admin</strong> can monitor, pause exchanges, add clients, and activate Emergency Stop — but cannot switch to LIVE mode, touch Master API keys, approve Delta keys, release Emergency Stop, or manage roles.
          </p>

          <form onSubmit={addMember} className="grid gap-2 sm:grid-cols-4">
            <Input value={memberEmail} onChange={(e) => setMemberEmail(e.target.value)} type="email" placeholder="User email (in Supabase Auth)" required />
            <Input value={memberName} onChange={(e) => setMemberName(e.target.value)} placeholder="Full name" required />
            <select
              value={memberRole}
              onChange={(e) => setMemberRole(e.target.value as 'platform_admin' | 'client')}
              className="h-9 rounded-lg border border-border bg-background px-3 text-xs"
            >
              <option value="platform_admin">Restricted Admin (platform_admin)</option>
              <option value="client">Client Portal (client)</option>
            </select>
            <Button type="submit" disabled={savingMember}>{savingMember ? 'Linking...' : 'Add Member'}</Button>
          </form>

          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead>
                <tr className="border-b border-border text-muted-foreground">
                  <th className="py-2 pr-4">Name</th>
                  <th className="py-2 pr-4">Email</th>
                  <th className="py-2 pr-4">Role</th>
                  <th className="py-2 pr-4">Status</th>
                  <th className="py-2 text-right">Action</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-border">
                {(membersQuery.data || []).map((m) => (
                  <tr key={m.user_id}>
                    <td className="py-2.5 pr-4 font-medium">{m.full_name}</td>
                    <td className="py-2.5 pr-4">{m.email}</td>
                    <td className="py-2.5 pr-4">
                      <Badge variant={m.role === 'master_trader' ? 'success' : m.role === 'platform_admin' ? 'warning' : 'outline'}>
                        {ROLE_LABELS[m.role] || m.role}
                      </Badge>
                    </td>
                    <td className="py-2.5 pr-4">{m.active ? 'Active' : 'Disabled'}</td>
                    <td className="py-2.5 text-right">
                      {m.role !== 'master_trader' && (
                        <Button size="sm" variant="outline" onClick={() => toggleMember(m)}>
                          {m.active ? 'Disable' : 'Enable'}
                        </Button>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </CardContent>
      </Card>
    </div>
  );
};
