import { useAppStore } from '@/stores/useAppStore';

export interface APIEnvelope<T> {
  success: boolean;
  message: string;
  data: T;
  error_code?: string;
  request_id: string;
}

const API_BASE = import.meta.env.VITE_API_BASE_URL || 'http://localhost:8080/api/v1';

export class APIError extends Error {
  constructor(
    message: string,
    public status: number,
    public errorCode?: string,
    public requestId?: string,
  ) {
    super(message);
  }
}

export async function apiRequest<T>(
  path: string,
  options: RequestInit & { timeoutMs?: number } = {},
): Promise<T> {
  const { timeoutMs = 10000, ...init } = options;
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), timeoutMs);

  const token = useAppStore.getState().accessToken;
  const headers = new Headers(init.headers || {});
  if (!headers.has('Content-Type') && init.body) {
    headers.set('Content-Type', 'application/json');
  }
  const user=useAppStore.getState().user;
  if(user && !headers.has('X-Organization')) headers.set('X-Organization',user.org_id);
  if (token && !headers.has('Authorization')) {
    headers.set('Authorization', `Bearer ${token}`);
  }

  try {
    const res = await fetch(`${API_BASE}${path}`, {
      ...init,
      headers,
      signal: controller.signal,
    });
    const json = (await res.json()) as APIEnvelope<T>;
    if(res.status===401 && token && token===useAppStore.getState().accessToken) useAppStore.getState().logout();
    if (!res.ok || !json.success) {
      throw new APIError(
        json.message || `HTTP ${res.status}`,
        res.status,
        json.error_code,
        json.request_id,
      );
    }
    return json.data;
  } finally {
    clearTimeout(timer);
  }
}
