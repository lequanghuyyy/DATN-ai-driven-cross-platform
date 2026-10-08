import { expect, test } from '@playwright/test';

// This test owns its session so logout cannot revoke the authenticated state shared by the
// workspace E2E suite. It still talks to the real Compose API through the React login form.
test.use({ storageState: { cookies: [], origins: [] } });

test('logs in, restores the cookie session, logs out, and can log in again', async ({ page }) => {
  const email = process.env.E2E_AUTH_EMAIL;
  const password = process.env.E2E_AUTH_PASSWORD;
  if (!email || !password) throw new Error('E2E_AUTH_EMAIL and E2E_AUTH_PASSWORD are required.');

  await page.goto('/inventory');
  await expect(page.getByRole('heading', { name: 'Đăng nhập workspace' })).toBeVisible();

  await page.getByLabel('Email').fill(email);
  await page.getByLabel('Mật khẩu').fill('not-the-correct-password');
  await page.getByRole('button', { name: 'Đăng nhập' }).click();
  await expect(page.getByRole('alert')).toContainText('Thông tin đăng nhập không hợp lệ');

  await page.getByLabel('Mật khẩu').fill(password);
  await page.getByRole('button', { name: 'Đăng nhập' }).click();
  await expect(page).toHaveURL(/\/inventory$/);
  await expect(page.getByRole('button', { name: 'Đăng xuất' })).toBeVisible();

  await page.reload();
  await expect(page.getByRole('button', { name: 'Đăng xuất' })).toBeVisible();

  await page.getByRole('button', { name: 'Đăng xuất' }).click();
  await expect(page.getByRole('heading', { name: 'Đăng nhập workspace' })).toBeVisible();

  await page.reload();
  await expect(page.getByRole('heading', { name: 'Đăng nhập workspace' })).toBeVisible();

  await page.getByLabel('Email').fill(email);
  await page.getByLabel('Mật khẩu').fill(password);
  await page.getByRole('button', { name: 'Đăng nhập' }).click();
  await expect(page).toHaveURL(/\/inventory$/);
  await expect(page.getByRole('button', { name: 'Đăng xuất' })).toBeVisible();

  await page.getByRole('button', { name: 'Đăng xuất' }).click();
  await expect(page.getByRole('heading', { name: 'Đăng nhập workspace' })).toBeVisible();
});
