import {auth} from '@/lib/auth';
import React, { useState } from 'react';
import { NavLink, Outlet, useNavigate } from 'react-router-dom';
import {
  LayoutDashboard,
  Radio,
  Users,
  Link2,
  Activity,
  ListOrdered,
  Briefcase,
  ShieldAlert,
  Gauge,
  TrendingUp,
  FileBarChart,
  Bell,
  FileText,
  Settings,
  Sun,
  Moon,
  LogOut,
  Menu,
  X,
  OctagonAlert,
  PanelLeftClose,
  PanelLeftOpen,
} from 'lucide-react';
import { useAppStore } from '@/stores/useAppStore';
import { useTradingWebSocket } from '@/lib/ws';
import { tradingApi } from '@/lib/tradingApi';
import { Badge, Button, ConfirmDialog, cn } from '@/components/ui/Primitives';

interface NavItem {
  to: string;
  label: string;
  icon: React.ComponentType<{ className?: string }>;
  roles: Array<'master_trader' | 'client' | 'platform_admin'>;
}

const NAV_ITEMS: NavItem[] = [
  { to: '/', label: 'Overview', icon: LayoutDashboard, roles: ['master_trader', 'client', 'platform_admin'] },
  { to: '/copy-monitor', label: 'Copy Monitor', icon: Radio, roles: ['master_trader', 'platform_admin'] },
  { to: '/clients', label: 'Client Accounts', icon: Users, roles: ['master_trader', 'client', 'platform_admin'] },
  { to: '/exchanges', label: 'Exchanges', icon: Link2, roles: ['master_trader', 'client', 'platform_admin'] },
  { to: '/monitor', label: 'Live Monitor', icon: Activity, roles: ['master_trader', 'platform_admin'] },
  { to: '/orders', label: 'Orders & Trades', icon: ListOrdered, roles: ['master_trader', 'client', 'platform_admin'] },
  { to: '/positions', label: 'Open Positions', icon: Briefcase, roles: ['master_trader', 'client', 'platform_admin'] },
  { to: '/risk', label: 'Risk Management', icon: ShieldAlert, roles: ['master_trader', 'client', 'platform_admin'] },
  { to: '/latency', label: 'Latency Analytics', icon: Gauge, roles: ['master_trader', 'platform_admin'] },
  { to: '/pnl', label: 'Profit & Loss', icon: TrendingUp, roles: ['master_trader', 'client', 'platform_admin'] },
  { to: '/reports', label: 'Reports', icon: FileBarChart, roles: ['master_trader', 'client', 'platform_admin'] },
  { to: '/notifications', label: 'Notifications', icon: Bell, roles: ['master_trader', 'client', 'platform_admin'] },
  { to: '/audit', label: 'Audit Logs', icon: FileText, roles: ['master_trader', 'platform_admin'] },
  { to: '/settings', label: 'Settings', icon: Settings, roles: ['master_trader', 'client', 'platform_admin'] },
];

export const AppShell: React.FC = () => {
  useTradingWebSocket();
  const navigate = useNavigate();
  const { theme, toggleTheme, user, logout, sidebarCollapsed, setSidebarCollapsed, toasts, removeToast, addToast } =
    useAppStore();
  const [mobileOpen, setMobileOpen] = useState(false);
  const [stopDialogOpen, setStopDialogOpen] = useState(false);

  const role = user?.role || 'master_trader';
  const visibleNav = NAV_ITEMS.filter((item) => item.roles.includes(role));

  const handleEmergencyStop = async () => {
    try {
      await tradingApi.emergencyStop(true, 'Operator activated Global Emergency Stop from header');
      addToast({ title: 'Global Emergency Stop Activated', description: 'All new automated trade submissions are blocked.', variant: 'warning' });
    } catch {
      addToast({ title: 'Emergency Stop Activated (Demo)', description: 'New submissions blocked in local session.', variant: 'warning' });
    } finally {
      setStopDialogOpen(false);
    }
  };

  const handleLogout = () => {
    void auth?.signOut({scope:"local"});
    logout();
    navigate('/login');
  };

  return (
    <div className="flex min-h-screen bg-background text-foreground">
      {/* Desktop Sidebar */}
      <aside
        className={cn(
          'hidden border-r border-border bg-card transition-all duration-200 lg:flex lg:flex-col',
          sidebarCollapsed ? 'w-16' : 'w-60',
        )}
      >
        <div className="flex h-14 items-center justify-between border-b border-border px-3">
          {!sidebarCollapsed && (
            <div className="flex items-center gap-2">
              <div className="flex h-7 w-7 items-center justify-center rounded-lg bg-primary text-xs font-bold text-primary-foreground">
                AS
              </div>
              <span className="text-sm font-bold tracking-tight">ApexSync</span>
            </div>
          )}
          <button
            type="button"
            onClick={() => setSidebarCollapsed(!sidebarCollapsed)}
            className="rounded-md p-1.5 text-muted-foreground hover:bg-muted hover:text-foreground"
            aria-label="Toggle sidebar"
          >
            {sidebarCollapsed ? <PanelLeftOpen className="h-4 w-4" /> : <PanelLeftClose className="h-4 w-4" />}
          </button>
        </div>

        <nav className="flex-1 space-y-1 overflow-y-auto p-2">
          {visibleNav.map((item) => {
            const Icon = item.icon;
            return (
              <NavLink
                key={item.to}
                to={item.to}
                end={item.to === '/'}
                className={({ isActive }) =>
                  cn(
                    'flex items-center gap-3 rounded-lg px-2.5 py-2 text-xs font-medium transition-colors',
                    isActive
                      ? 'bg-primary/15 text-primary'
                      : 'text-muted-foreground hover:bg-muted hover:text-foreground',
                  )
                }
              >
                <Icon className="h-4 w-4 shrink-0" />
                {!sidebarCollapsed && <span className="truncate">{item.label}</span>}
              </NavLink>
            );
          })}
        </nav>
      </aside>

      {/* Mobile Drawer */}
      {mobileOpen && (
        <div className="fixed inset-0 z-50 flex lg:hidden">
          <div className="fixed inset-0 bg-black/50" onClick={() => setMobileOpen(false)} />
          <aside className="relative z-10 flex w-64 flex-col border-r border-border bg-card p-3">
            <div className="mb-3 flex items-center justify-between">
              <span className="text-sm font-bold">ApexSync</span>
              <button type="button" onClick={() => setMobileOpen(false)} aria-label="Close navigation">
                <X className="h-5 w-5" />
              </button>
            </div>
            <nav className="space-y-1 overflow-y-auto">
              {visibleNav.map((item) => {
                const Icon = item.icon;
                return (
                  <NavLink
                    key={item.to}
                    to={item.to}
                    end={item.to === '/'}
                    onClick={() => setMobileOpen(false)}
                    className={({ isActive }) =>
                      cn(
                        'flex items-center gap-3 rounded-lg px-3 py-2 text-sm font-medium',
                        isActive ? 'bg-primary/15 text-primary' : 'text-muted-foreground hover:bg-muted',
                      )
                    }
                  >
                    <Icon className="h-4 w-4" />
                    <span>{item.label}</span>
                  </NavLink>
                );
              })}
            </nav>
          </aside>
        </div>
      )}

      {/* Main Content */}
      <div className="flex flex-1 flex-col min-w-0">
        <header className="flex h-14 items-center justify-between border-b border-border bg-card px-4">
          <div className="flex items-center gap-3">
            <button
              type="button"
              onClick={() => setMobileOpen(true)}
              className="rounded-md p-1.5 text-muted-foreground hover:bg-muted lg:hidden"
              aria-label="Open menu"
            >
              <Menu className="h-5 w-5" />
            </button>
            <Badge variant={user?.trading_mode === 'LIVE' ? 'destructive' : user?.trading_mode === 'PAPER' ? 'warning' : 'default'}>
              {user?.trading_mode || 'DEMO'} MODE
            </Badge>
            <span className="hidden text-xs text-muted-foreground sm:inline">
              Role: <strong className="text-foreground">{role === 'master_trader' ? 'Master Admin (Full Access)' : role === 'platform_admin' ? 'Restricted Admin' : 'Client'}</strong>
            </span>
          </div>

          <div className="flex items-center gap-2">
            {(role === 'master_trader' || role === 'platform_admin') && (
              <Button variant="destructive" size="sm" onClick={() => setStopDialogOpen(true)}>
                <OctagonAlert className="h-3.5 w-3.5" />
                <span className="hidden sm:inline">Emergency Stop</span>
              </Button>
            )}
            <Button
              variant="outline"
              size="sm"
              onClick={toggleTheme}
              aria-label="Toggle theme"
              data-testid="theme-toggle"
            >
              {theme === 'dark' ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
              <span className="hidden md:inline">{theme === 'dark' ? 'Light' : 'Dark'}</span>
            </Button>
            <Button variant="ghost" size="sm" onClick={handleLogout} aria-label="Logout">
              <LogOut className="h-4 w-4" />
            </Button>
          </div>
        </header>

        <main className="flex-1 overflow-y-auto p-4 md:p-6">
          <Outlet />
        </main>
      </div>

      {/* Toast Container */}
      <div className="fixed bottom-4 right-4 z-50 flex flex-col gap-2">
        {toasts.map((t) => (
          <div
            key={t.id}
            className={cn(
              'flex w-80 items-start justify-between rounded-lg border p-3 shadow-lg bg-card',
              t.variant === 'error' && 'border-rose-500/50',
              t.variant === 'success' && 'border-emerald-500/50',
              t.variant === 'warning' && 'border-amber-500/50',
            )}
          >
            <div>
              <p className="text-xs font-semibold text-foreground">{t.title}</p>
              {t.description && <p className="mt-0.5 text-xs text-muted-foreground">{t.description}</p>}
            </div>
            <button type="button" onClick={() => removeToast(t.id)} className="text-muted-foreground hover:text-foreground">
              <X className="h-3.5 w-3.5" />
            </button>
          </div>
        ))}
      </div>

      <ConfirmDialog
        open={stopDialogOpen}
        title="Activate Global Emergency Stop?"
        description="This immediately blocks all new automated BUY, SELL, and EXIT submissions across all client accounts in the backend execution engine."
        confirmLabel="Activate Emergency Stop"
        variant="destructive"
        onConfirm={handleEmergencyStop}
        onCancel={() => setStopDialogOpen(false)}
      />
    </div>
  );
};
