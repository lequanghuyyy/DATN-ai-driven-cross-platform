import { expect, test } from '@playwright/test';

test('inventory detail preserves source boundaries and responsive layout', async ({ page }, testInfo) => {
  await page.goto('/inventory/SHOE-001-BLK-42');

  await expect(page.getByRole('heading', { name: 'Pro Lightweight Runner 001' })).toBeVisible();
  await expect(page.getByLabel('Stock snapshot')).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Inventory level & velocity history' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Inventory movement timeline' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Channel inventory' })).toBeVisible();
  await expect(page.getByText('PostgreSQL row locking', { exact: false })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Điều chỉnh tồn' })).toBeDisabled();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);

  if (testInfo.project.name === 'mobile-390x844') {
    await expect(page.getByRole('table')).toBeHidden();
    await expect(page.locator('article').filter({ hasText: 'Order #ORD-8921' }).first()).toBeVisible();
  } else {
    await expect(page.getByRole('table')).toBeVisible();
  }
});
