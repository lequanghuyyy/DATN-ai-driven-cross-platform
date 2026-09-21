import { expect, test } from '@playwright/test';

test('foundation shows actual API and database state, not fake inventory', async ({ page }, info) => {
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Nền tảng dự án', exact: true })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Backend và database đã kết nối' })).toBeVisible();
  await expect(page.getByText('Chưa triển khai', { exact: true })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  await page.getByRole('button', { name: 'Kiểm tra lại kết nối' }).click();
  await expect(page.getByRole('heading', { name: 'Backend và database đã kết nối' })).toBeVisible();
  await page.screenshot({ path: info.outputPath('foundation.png'), fullPage: true });
});

test('connection errors are visible and stale success is not shown', async ({ page }) => {
  await page.route('**/health/ready', route => route.abort());
  await page.goto('/');
  await expect(page.getByText('Chưa kết nối được backend.', { exact: false })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Backend và database đã kết nối' })).toHaveCount(0);
});
