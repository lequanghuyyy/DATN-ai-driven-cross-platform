import { expect, test } from '@playwright/test';

function mockHealthySystem(page: import('@playwright/test').Page) {
  const headers = { 'content-type': 'application/json' };
  return Promise.all([
    page.route('**/health/live', route => route.fulfill({ headers, json: { status: 'ok', service: 'datt-api', version: 'test' } })),
    page.route('**/health/ready', route => route.fulfill({ headers, json: { status: 'ready', service: 'datt-api', version: 'test', database: 'up' } })),
    page.route('**/api/v1/system', route => route.fulfill({ headers, json: { stage: 'foundation', service: 'datt-api', version: 'test', inventory_ready: false, marketplace_connected: false, ai_ready: false } })),
  ]);
}

test('foundation shows actual API and database state, not fake inventory', async ({ page }, info) => {
  await mockHealthySystem(page);
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Không gian bán hàng', exact: true })).toBeVisible({ timeout: 10_000 });
  await expect(page.getByRole('heading', { name: 'Backend và database đã kết nối' })).toBeVisible();
  await expect(page.getByText('test', { exact: true })).toBeVisible();
  await expect(page.getByText(/^Kiểm tra lúc /)).toBeVisible();
  await expect(page.getByText('Không hiển thị dữ liệu kết nối giả', { exact: true })).toHaveCount(0);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  await page.getByRole('button', { name: 'Kiểm tra lại' }).click();
  await expect(page.getByRole('heading', { name: 'Backend và database đã kết nối' })).toBeVisible();
  await page.screenshot({ path: info.outputPath('foundation.png'), fullPage: true });
});

test('connection errors are visible and stale success is not shown', async ({ page }) => {
  await page.route('**/health/ready', route => route.abort());
  await page.goto('/');
  await expect(page.getByText('Chưa kết nối được backend.', { exact: false })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Backend và database đã kết nối' })).toHaveCount(0);
});
