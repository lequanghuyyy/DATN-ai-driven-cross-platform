import { expect, test } from '@playwright/test';

test('product detail keeps variants and mappings responsive', async ({ page }, testInfo) => {
  await page.goto('/products/product-runner-001');

  await expect(page.getByRole('heading', { name: 'Pro Lightweight Runner 001' })).toBeVisible();
  await expect(page.locator('code:visible', { hasText: 'SHOE-001-BLK-42' }).first()).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Channel mapping preview' })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);

  if (testInfo.project.name === 'mobile-390x844') {
    await expect(page.getByRole('table')).toBeHidden();
    await expect(page.getByRole('button', { name: 'Sao chép SKU' }).first()).toBeVisible();
  } else {
    await expect(page.getByRole('table')).toBeVisible();
  }
});
