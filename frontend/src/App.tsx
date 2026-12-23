import {auth} from '@/lib/auth';
import {SecureLogin} from '@/pages/SecureLogin';
import React from 'react';
import { BrowserRouter, Navigate, Route, Routes } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { useAppStore } from '@/stores/useAppStore';
import { AppShell } from '@/components/layout/AppShell';
import { LoginPage } from '@/pages/LoginPage';
import { DashboardPage } from '@/pages/DashboardPage';
import { MasterCopyMonitorPage } from '@/pages/MasterCopyMonitorPage';
import { ClientsPage } from '@/pages/ClientsPage';
import { ExchangesPage } from '@/pages/ExchangesPage';
import { LiveMonitorPage, OrdersTradesPage, OpenPositionsPage } from '@/pages/MonitorOrdersPositionsPage';
import { RiskManagementPage } from '@/pages/RiskManagementPage';
import { LatencyAnalyticsPage } from '@/pages/LatencyAnalyticsPage';
import { ProfitLossPage } from '@/pages/ProfitLossPage';
import { ReportsPage, NotificationsPage, AuditLogsPage, SettingsPage } from '@/pages/OperationsPages';

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 10000,
      retry: 1,
    },
  },
});

useAppStore.subscribe((current,previous)=>{
  if(current.user?.id!==previous.user?.id || current.user?.org_id!==previous.user?.org_id) queryClient.clear();
});

const ProtectedRoute: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const accessToken = useAppStore((s) => s.accessToken);
  if (!accessToken) {
    return <Navigate to="/login" replace />;
  }
  return <>{children}</>;
};

export function AppRoutes() {
  return (
    <Routes>
      <Route path="/login" element={auth?<SecureLogin/>:<LoginPage />} />
      <Route
        path="/"
        element={
          <ProtectedRoute>
            <AppShell />
          </ProtectedRoute>
        }
      >
        <Route index element={<DashboardPage />} />
        <Route path="copy-monitor" element={<MasterCopyMonitorPage />} />
        <Route path="clients" element={<ClientsPage />} />
        <Route path="exchanges" element={<ExchangesPage />} />
        <Route path="monitor" element={<LiveMonitorPage />} />
        <Route path="orders" element={<OrdersTradesPage />} />
        <Route path="positions" element={<OpenPositionsPage />} />
        <Route path="risk" element={<RiskManagementPage />} />
        <Route path="latency" element={<LatencyAnalyticsPage />} />
        <Route path="pnl" element={<ProfitLossPage />} />
        <Route path="reports" element={<ReportsPage />} />
        <Route path="notifications" element={<NotificationsPage />} />
        <Route path="audit" element={<AuditLogsPage />} />
        <Route path="settings" element={<SettingsPage />} />
      </Route>
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  );
}

export default function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <BrowserRouter>
        <AppRoutes />
      </BrowserRouter>
    </QueryClientProvider>
  );
}
