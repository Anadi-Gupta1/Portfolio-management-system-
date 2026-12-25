import { expect, test } from '@playwright/test';

for (const role of ['master_trader', 'client']) {
  test('Supabase password and existing TOTP fixture · ' + role, async ({ page }) => {
    if (role === 'client') await page.setViewportSize({ width: 390, height: 844 });
    const user = {
      id: '11111111-1111-4111-8111-111111111111',
      email: 'fixture@example.invalid',
      role: 'authenticated',
      factors: [{ id: 'factor-1', factor_type: 'totp', status: 'verified' }],
    };
    const session = (aal: string) => {
      const expires = Math.floor(Date.now() / 1000) + 3600;
      const payload = Buffer.from(JSON.stringify({ sub: user.id, aal, exp: expires })).toString(
        'base64url',
      );
      return {
        access_token: 'eyJhbGciOiJIUzI1NiJ9.' + payload + '.YWJj',
        refresh_token: 'fixture',
        expires_at: expires,
        expires_in: 3600,
        token_type: 'bearer',
        user,
      };
    };
    let verified = false;
    await page.routeWebSocket('**/ws', (socket) => socket.onMessage(() => {}));
    await page.route('**/auth/v1/**', async (route) => {
      const path = new URL(route.request().url()).pathname;
      if (path.endsWith('/token')) return route.fulfill({ json: session('aal1') });
      if (path.endsWith('/user')) return route.fulfill({ json: user });
      if (path.endsWith('/challenge'))
        return route.fulfill({ json: { id: 'fixture-challenge', type: 'totp' } });
      if (path.endsWith('/verify')) {
        verified = route.request().postDataJSON().code === '123456';
        return route.fulfill({ json: session('aal2') });
      }
      await route.abort();
    });
    await page.route('**/api/v1/**', async (route) => {
      const path = new URL(route.request().url()).pathname;
      if (path.endsWith('/accounts/account-1/test-delta'))
        return route.fulfill({ json: { success: true, data: { available_usd: '25' } } });
      if (path.endsWith('/accounts'))
        return route.fulfill({
          json: {
            success: true,
            data: [
              {
                id: 'account-1',
                client_name: 'Test Client',
                client_id: 'client-1',
                exchange_code: role === 'client' ? 'delta_india' : 'shark',
                connection_status: 'CONNECTED',
                account_label: 'fixture',
                api_key_masked: 'masked',
                sync_state: 'SYNCED',
                available_balance: '50',
                daily_realized_pnl: '0',
                permission_status: 'READ_TRADE',
                withdrawal_disabled: true,
                balance_available: true,
                last_sync_at: new Date().toISOString(),
              },
            ],
          },
        });
      if (path.endsWith('/latency/percentiles'))
        return route.fulfill({
          json: { success: true, data: { samples: [], percentiles: {}, p99_9_ms: null } },
        });
      if (path.endsWith('/reports/confirmations'))
        return route.fulfill({
          json: {
            success: true,
            data: [
              {
                period: '2026-01-01 00:00',
                master_trade_id: 'event-42',
                symbol: 'BTC/USDT',
                market: 'FUTURES',
                volume: '2',
                gross: '17',
                fee_asset: 'USDT',
                fees: '1',
                confirmations: 1,
              },
            ],
          },
        });
      if (path.endsWith('/auth/me')) {
        expect(verified).toBe(true);
        const token = route.request().headers().authorization.split('.')[1];
        expect(JSON.parse(Buffer.from(token, 'base64url').toString()).aal).toBe('aal2');
        return route.fulfill({
          json: {
            success: true,
            data: {
              user_id: user.id,
              email: user.email,
              role,
              org_id: 'fixture',
              client_id: role === 'client' ? 'client-1' : '',
              trading_mode: 'PAPER',
            },
          },
        });
      }
      await route.fulfill({ json: { success: true, data: [] } });
    });
    await page.goto('/login');
    await page.locator('[name=email]').fill(user.email);
    await page.locator('[name=password]').fill('fixture-only');
    await page.getByRole('button', { name: 'Sign in' }).click();
    await page.locator('[name=code]').fill('123456');
    await page.getByRole('button', { name: 'Verify and continue' }).click();
    await expect(page).toHaveURL('http://127.0.0.1:43820/');
    expect(verified).toBe(true);
    if (role === 'client') await expect(page.locator('a[href="/copy-monitor"]')).toHaveCount(0);
    else await expect(page.locator('a[href="/copy-monitor"]:visible')).toHaveCount(1);
    if (role === 'client') {
      await page.setViewportSize({ width: 1280, height: 850 });
      await page.locator('a[href="/clients"]:visible').first().click();
      await page.getByRole('button', { name: 'Rotate key' }).click();
      await page.getByLabel('API Key', { exact: true }).fill('fixture-key');
      await page.getByLabel('API Secret', { exact: true }).fill('fixture-secret');
      const setup = page.getByRole('button', { name: 'Set up paper client' });
      await expect(setup).toBeDisabled();
      const check = page.waitForRequest('**/accounts/account-1/test-delta');
      await page.getByRole('button', { name: 'Test wallet access' }).click();
      expect((await check).postDataJSON().exchange_code).toBe('delta_india');
      await expect(page.getByLabel('API Secret', { exact: true })).toHaveValue('');
      await expect(setup).toBeEnabled();
      const rotation = page.waitForRequest('**/accounts/account-1/rotate-credentials');
      await setup.click();
      expect((await rotation).postDataJSON().api_secret).toBe('simulated-only');
    }
    if (role === 'master_trader') {
      await page.locator('a[href="/clients"]:visible').first().click();
      await expect(page.getByRole('button', { name: 'Rotate key' })).toHaveCount(0);
      const sync = page.waitForRequest('**/accounts/account-1/sync');
      await page.getByRole('button', { name: 'Refresh', exact: true }).click();
      expect((await sync).method()).toBe('POST');
      await page.locator('a[href="/latency"]:visible').first().click();
      await expect(page.getByText('P99.9', { exact: true })).toBeVisible();
      const latency = page.waitForRequest(
        (req) => req.url().includes('/latency/percentiles?') && req.url().includes('symbol=BTC'),
      );
      await page.getByLabel('Pair', { exact: true }).fill('BTC');
      await latency;
      await page.locator('a[href="/pnl"]:visible').first().click();
      await page.getByLabel('Group by').selectOption('master');
      const report = page.waitForRequest(
        (req) => req.url().includes('group=master') && req.url().includes('period=week'),
      );
      await page.getByLabel('Period', { exact: true }).selectOption('week');
      await report;
      await expect(page.getByText('event-42')).toBeVisible();
      const download = page.waitForEvent('download');
      await page.getByRole('button', { name: 'CSV' }).click();
      const csv = await download;
      expect(csv.suggestedFilename()).toMatch(/^confirmations-.*\.csv$/);
      const text = await (await import('node:fs/promises')).readFile(await csv.path(), 'utf8');
      expect(text).toContain('event-42');
      expect(text).toContain('BTC/USDT');
      await page.getByLabel('From UTC').fill('2026-05-02');
      await page.getByLabel('Through UTC').fill('2026-05-01');
      await expect(page.getByText('Choose a valid date range.')).toBeVisible();
      await expect(page.getByRole('button', { name: 'CSV' })).toBeDisabled();
    }
    expect(await page.evaluate(() => Object.values(localStorage).join(''))).not.toContain(
      'access_token',
    );
  });
}
