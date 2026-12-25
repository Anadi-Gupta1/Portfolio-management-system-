import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { apiRequest } from './api';
import { tradingApi } from './tradingApi';
import { useAppStore } from '@/stores/useAppStore';

const user = {
  id: 'owner',
  org_id: 'org',
  role: 'client' as const,
  email: 'test@example.invalid',
  trading_mode: 'PAPER' as const,
};
const fakeFetch = vi.fn<typeof fetch>();
beforeEach(() => {
  vi.stubGlobal('fetch', fakeFetch);
  useAppStore.getState().setSession(user, 'fixture');
});
afterEach(() => {
  useAppStore.getState().logout();
  vi.unstubAllGlobals();
  fakeFetch.mockReset();
});

test.each([401, 403, 409, 429, 503])(
  'HTTP %i preserves error context and handles session expiry',
  async (status) => {
    fakeFetch.mockResolvedValue(
      new Response(
        JSON.stringify({
          success: false,
          message: 'Unavailable',
          error_code: 'DENIED',
          request_id: 'r1',
        }),
        { status },
      ),
    );
    await expect(apiRequest('/accounts')).rejects.toMatchObject({
      status,
      errorCode: 'DENIED',
      requestId: 'r1',
    });
    expect(useAppStore.getState().accessToken).toBe(status === 401 ? null : 'fixture');
    expect(fakeFetch).toHaveBeenCalledTimes(1);
  },
);

test('late 401 cannot clear a refreshed session', async () => {
  fakeFetch.mockImplementation(async () => {
    useAppStore.getState().setSession(user, 'new');
    return new Response('{"success":false}', { status: 401 });
  });
  await expect(apiRequest('/accounts')).rejects.toMatchObject({ status: 401 });
  expect(useAppStore.getState().accessToken).toBe('new');
});

test.each([true, false])(
  'account request sends credentials only in the body, rotate=%s',
  async (rotate) => {
    fakeFetch.mockResolvedValue(new Response('{"success":true,"data":{}}'));
    const payload = { exchange_code: 'shark', api_key: 'fake-key', api_secret: 'dummy-only' };
    await tradingApi.connectAccountAPI('account', payload, rotate);
    const [url, opts] = fakeFetch.mock.calls[0];
    expect(String(url)).toMatch(
      new RegExp('/accounts/account/' + (rotate ? 'rotate-credentials' : 'connect') + '$'),
    );
    expect(String(url)).not.toContain(payload.api_secret);
    expect(opts?.method).toBe('POST');
    const headers = new Headers(opts?.headers);
    expect(headers.get('X-Organization')).toBe('org');
    expect(headers.get('Authorization')).toBe('Bearer fixture');
    expect(JSON.parse(String(opts?.body))).toEqual(payload);
  },
);

test('timeout aborts a request without replaying it', async () => {
  fakeFetch.mockImplementation(
    (_url, opts) =>
      new Promise((_resolve, reject) => {
        opts?.signal?.addEventListener('abort', () => reject(new Error('aborted')));
      }),
  );
  await expect(apiRequest('/accounts/account/sync', { method: 'POST', timeoutMs: 5 })).rejects.toThrow(
    'aborted',
  );
  expect(fakeFetch).toHaveBeenCalledTimes(1);
});
