import { create } from 'zustand';

export type ThemeMode = 'dark' | 'light';
export type UserRole = 'master_trader' | 'client' | 'platform_admin';

export interface AuthUser {
  id: string;
  email: string;
  role: UserRole;
  org_id: string;
  client_id?: string;
  trading_mode: 'DEMO' | 'PAPER' | 'LIVE';
}

export interface ToastItem {
  id: string;
  title: string;
  description?: string;
  variant: 'default' | 'success' | 'error' | 'warning';
}

interface AppState {
  theme: ThemeMode;
  setTheme: (theme: ThemeMode) => void;
  toggleTheme: () => void;

  user: AuthUser | null;
  accessToken: string | null;
  setSession: (user: AuthUser, token: string) => void;
  setTradingMode: (mode: 'DEMO' | 'PAPER' | 'LIVE') => void;
  logout: () => void;

  sidebarCollapsed: boolean;
  setSidebarCollapsed: (collapsed: boolean) => void;

  toasts: ToastItem[];
  addToast: (toast: Omit<ToastItem, 'id'>) => void;
  removeToast: (id: string) => void;
}

function getInitialTheme(): ThemeMode {
  if (typeof window === 'undefined' || typeof window.localStorage?.getItem !== 'function') return 'dark';
  const stored = window.localStorage.getItem('apexsync_theme');
  if (stored === 'light' || stored === 'dark') {
    return stored;
  }
  if (window.matchMedia && window.matchMedia('(prefers-color-scheme: light)').matches) {
    return 'light';
  }
  return 'dark';
}

export function applyThemeToDOM(theme: ThemeMode) {
  if (typeof document === 'undefined') return;
  const root = document.documentElement;
  if (theme === 'dark') {
    root.classList.add('dark');
    root.classList.remove('light');
  } else {
    root.classList.remove('dark');
    root.classList.add('light');
  }
}

const initialTheme = getInitialTheme();
applyThemeToDOM(initialTheme);

export const useAppStore = create<AppState>((set) => ({
  theme: initialTheme,
  setTheme: (theme) => {
    if (typeof window !== 'undefined' && typeof window.localStorage?.setItem === 'function') {
      window.localStorage.setItem('apexsync_theme', theme);
    }
    applyThemeToDOM(theme);
    set({ theme });
  },
  toggleTheme: () =>
    set((state) => {
      const next: ThemeMode = state.theme === 'dark' ? 'light' : 'dark';
      if (typeof window !== 'undefined' && typeof window.localStorage?.setItem === 'function') {
        window.localStorage.setItem('apexsync_theme', next);
      }
      applyThemeToDOM(next);
      return { theme: next };
    }),

  user: null,
  accessToken: null,
  setSession: (user, token) => set({ user, accessToken: token }),
  setTradingMode: (trading_mode) =>
    set((state) => (state.user ? { user: { ...state.user, trading_mode } } : state)),
  logout: () => set({ user: null, accessToken: null }),

  sidebarCollapsed: false,
  setSidebarCollapsed: (sidebarCollapsed) => set({ sidebarCollapsed }),

  toasts: [],
  addToast: (toast) => {
    const id = `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
    set((s) => ({ toasts: [...s.toasts, { ...toast, id }] }));
    setTimeout(() => {
      set((s) => ({ toasts: s.toasts.filter((t) => t.id !== id) }));
    }, 4500);
  },
  removeToast: (id) => set((s) => ({ toasts: s.toasts.filter((t) => t.id !== id) })),
}));
