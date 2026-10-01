import { expect, test } from '@playwright/test';

test('product catalog remains usable without document overflow', async ({ page }, testInfo) => {
  await page.goto('/products');

  await expect(page.getByRole('heading', { name: 'Quản lý sản phẩm' })).toBeVisible();
  await expect(page.locator('strong:visible', { hasText: 'Pro Lightweight Runner 001' })).toBeVisible();
  await expect(page.getByLabel('Tìm kiếm catalog')).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);

  if (testInfo.project.name === 'mobile-390x844') {
    await expect(page.getByRole('table')).toBeHidden();
    await expect(page.getByRole('button', { name: 'Xem dạng lưới' })).toBeHidden();
  } else {
    await expect(page.getByRole('table')).toBeVisible();
  }
});
