import { describe, it, expect, beforeEach } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { AppRoutes } from '@/App';
import { useAppStore } from '@/stores/useAppStore';
import { computeOrderValue, formatUSDT } from '@/lib/decimal';

function renderWithRouter(initialPath = '/') {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[initialPath]}>
        <AppRoutes />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe('ApexSync Frontend', () => {
  beforeEach(() => {
    localStorage.clear();
    useAppStore.getState().logout();
    useAppStore.getState().setTheme('dark');
  });

  it('redirects unauthenticated users to /login', () => {
    renderWithRouter('/copy-monitor');
    expect(screen.getByText('ApexSync Trading Platform')).toBeInTheDocument();
  });

  it('toggles theme and persists in localStorage', () => {
    renderWithRouter('/login');
    expect(document.documentElement.classList.contains('dark')).toBe(true);
    const toggleBtn = screen.getByRole('button', { name: /toggle theme/i });
    fireEvent.click(toggleBtn);
    expect(document.documentElement.classList.contains('dark')).toBe(false);
    expect(localStorage.getItem('apexsync_theme')).toBe('light');
  });

  it('enters DEMO mode as Master Trader and navigates to Copy Monitor without manual order ticket', () => {
    renderWithRouter('/login');
    fireEvent.click(screen.getByRole('button', { name: /Demo: Master Trader/i }));
    expect(screen.getByText('Operations Overview')).toBeInTheDocument();
    expect(screen.queryByText('Master Terminal')).not.toBeInTheDocument();
    fireEvent.click(screen.getByText('Copy Monitor'));
    expect(screen.getByText('Master Copy-Trading Monitor')).toBeInTheDocument();
    expect(screen.getByText(/Master Exchange Connection \(SharkExchange\)/i)).toBeInTheDocument();
  });

  it('computes decimal-safe financial values without IEEE-754 drift', () => {
    expect(computeOrderValue('0.1', '0.2')).toBe('0.02');
    expect(formatUSDT('94250.5')).toBe('$94250.50');
  });
});
