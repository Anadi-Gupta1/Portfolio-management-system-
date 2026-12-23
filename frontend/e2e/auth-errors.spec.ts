import { test, expect } from '@playwright/test';

test('private routes require sign-in and rejected login stays on the login page', async ({ page }) => {
  await page.route('**/auth/v1/**', (route) =>
    route.fulfill({ status: 400, json: { message: 'Invalid login credentials' } }),
  );
  await page.goto('/clients');
  await expect(page).toHaveURL(/\/login$/);
  await page.locator('[name=email]').fill('test@example.invalid');
  await page.locator('[name=password]').fill('fixture-only');
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page.getByRole('status')).toContainText('Invalid login credentials');
  await expect(page.locator('[name=code]')).toHaveCount(0);
});

test('recovery email request uses the local login redirect', async ({ page }) => {
  await page.route('**/auth/v1/**', (route) => route.fulfill({ json: {} }));
  await page.goto('/login');
  await page.getByText('Forgot password?').click();
  await page.locator('[name=email]').fill('recover@example.invalid');
  const pending = page.waitForRequest('**/auth/v1/recover**');
  await page.getByRole('button', { name: 'Send recovery link' }).click();
  const request = await pending;
  expect(request.postDataJSON().email).toBe('recover@example.invalid');
  expect(new URL(request.url()).searchParams.get('redirect_to')).toBe(page.url());
  await expect(page.getByRole('status')).toContainText('Check your email');
});

test('first enrollment displays a QR code and invalid TOTP cannot open a session', async ({ page }) => {
  const user = { id: 'fixture', role: 'authenticated', email: 'test@example.invalid', factors: [] };
  let activated = false;
  await page.route('**/api/v1/**', (route) => {
    activated = true;
    return route.abort();
  });
  await page.route('**/auth/v1/**', async (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path.endsWith('/token'))
      return route.fulfill({
        json: {
          access_token: 'fixture',
          refresh_token: 'fixture',
          expires_in: 3600,
          token_type: 'bearer',
          user,
        },
      });
    if (path.endsWith('/user')) return route.fulfill({ json: user });
    if (path.endsWith('/factors'))
      return route.fulfill({
        json: {
          id: 'factor-a',
          type: 'totp',
          totp: { qr_code: '<svg xmlns="http://www.w3.org/2000/svg" width="48" height="48"></svg>' },
        },
      });
    if (path.endsWith('/challenge')) return route.fulfill({ json: { id: 'challenge', type: 'totp' } });
    if (path.endsWith('/verify'))
      return route.fulfill({ status: 400, json: { message: 'Incorrect code' } });
    return route.abort();
  });
  await page.goto('/login');
  await page.locator('[name=email]').fill(user.email);
  await page.locator('[name=password]').fill('fixture-only');
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page.getByAltText('Authenticator enrollment')).toBeVisible();
  await page.locator('[name=code]').fill('000000');
  await page.getByRole('button', { name: 'Verify and continue' }).click();
  await expect(page.getByRole('status')).toContainText('Incorrect code');
  expect(activated).toBe(false);
  await expect(page).toHaveURL(/\/login$/);
});
