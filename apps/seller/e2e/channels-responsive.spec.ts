import { expect, test } from '@playwright/test';

test('channel topology and mapping ledger adapt across viewports', async ({ page }, testInfo) => {
  await page.goto('/channels');
  await expect(page.getByRole('heading', { name: 'Kênh bán' })).toBeVisible();
  await expect(page.getByLabel('Configured channel endpoints')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Kết nối kênh' })).toBeDisabled();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);

  await page.getByLabel('Tìm endpoint').fill('Shopee Singapore');
  await expect(page.getByText('1 endpoints phù hợp')).toBeVisible();
  await page.getByRole('button', { name: 'Mở endpoint' }).click();
  await expect(page).toHaveURL(/\/channels\/30000000-0000-4000-8000-000000000003$/);
  await expect(page.getByRole('heading', { name: 'Canonical SKU mappings' })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);

  if (testInfo.project.name === 'mobile-390x844') {
    await expect(page.getByRole('table')).toBeHidden();
    await expect(page.locator('article').filter({ hasText: 'SP-SHOE-BLK-42' }).first()).toBeVisible();
  } else {
    await expect(page.getByRole('table')).toBeVisible();
  }
});
