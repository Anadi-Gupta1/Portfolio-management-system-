import { useEffect } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { useAppStore } from '@/stores/useAppStore';

const WS_URL = import.meta.env.VITE_WS_URL || 'ws://localhost:8080/ws';

export function useTradingWebSocket() {
  const token = useAppStore((s) => s.accessToken);
  const addToast = useAppStore((s) => s.addToast);
  const queryClient = useQueryClient();

  useEffect(() => {
    if (!token || token.startsWith('demo-local-token-')) {
      return;
    }

    let ws: WebSocket | null = null;
    let reconnectTimer: ReturnType<typeof setTimeout> | null = null;
    let stopped = false;

    const connect = () => {
      if (stopped) return;
      try {
        ws = new WebSocket(WS_URL);
        ws.onopen = () => ws?.send(JSON.stringify({token,organization:useAppStore.getState().user?.org_id}));
        ws.onmessage = (evt) => {
          try {
            const msg = JSON.parse(evt.data);
            if (msg.type === 'EXECUTION_UPDATE' || msg.type === 'MASTER_TRADE_DISPATCHED') {
              queryClient.invalidateQueries({ queryKey: ['executions'] });
              queryClient.invalidateQueries({ queryKey: ['confirmations'] });
              queryClient.invalidateQueries({ queryKey: ['accounts'] });
              queryClient.invalidateQueries({ queryKey: ['positions'] });
              queryClient.invalidateQueries({ queryKey: ['dashboard'] });
              queryClient.invalidateQueries({ queryKey: ['master-events'] });
            } else if (msg.type === 'MASTER_EVENT_DETECTED' || msg.type === 'MASTER_CONNECTION_UPDATED') {
              queryClient.invalidateQueries({ queryKey: ['master-connection'] });
              queryClient.invalidateQueries({ queryKey: ['master-events'] });
            } else if (msg.type === 'TRADING_MODE_CHANGED') {
              const nextMode = msg.payload?.trading_mode;
              if (nextMode === 'DEMO' || nextMode === 'PAPER' || nextMode === 'LIVE') {
                useAppStore.getState().setTradingMode(nextMode);
              }
              queryClient.invalidateQueries({ queryKey: ['dashboard'] });
              queryClient.invalidateQueries({ queryKey: ['exchanges'] });
              queryClient.invalidateQueries({ queryKey: ['admin-trading-mode'] });
              addToast({
                title: `Trading Mode: ${nextMode}`,
                description: nextMode === 'LIVE' ? 'Real-money exchange adapters are now active.' : 'Switched to simulated paper adapters.',
                variant: nextMode === 'LIVE' ? 'error' : 'warning',
              });
            } else if (msg.type === 'EMERGENCY_STOP') {
              queryClient.invalidateQueries({ queryKey: ['dashboard'] });
              addToast({
                title: 'Emergency Stop Updated',
                description: msg.payload?.reason || 'Global trading state changed',
                variant: 'warning',
              });
            }
          } catch {
            // ignore malformed ws frame
          }
        };
        ws.onclose = () => {
          if (!stopped) {
            reconnectTimer = setTimeout(connect, 3000);
          }
        };
      } catch {
        // ignore ws connection errors in offline demo mode
      }
    };

    connect();
    return () => {
      stopped = true;
      if (reconnectTimer) clearTimeout(reconnectTimer);
      if (ws) ws.close();
    };
  }, [token, queryClient, addToast]);
}
