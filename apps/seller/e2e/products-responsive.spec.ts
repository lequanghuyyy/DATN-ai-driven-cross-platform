import { expect, test } from '@playwright/test';

test('product catalog remains usable without document overflow', async ({ page }, testInfo) => {
  await page.goto('/products');

  await expect(page.getByRole('heading', { name: 'Quản lý sản phẩm' })).toBeVisible();
  // The catalogue now reads GET /api/v1/products, so the assertion names the source rather
  // than a prototype product that the API never had.
  await expect(page.getByText('Product catalog từ Go API')).toBeVisible();
  await expect(page.locator('strong:visible').first()).toBeVisible();
  await expect(page.getByLabel('Tìm kiếm catalog')).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);

  if (testInfo.project.name === 'mobile-390x844') {
    await expect(page.getByRole('table')).toBeHidden();
    await expect(page.getByRole('button', { name: 'Xem dạng lưới' })).toBeHidden();
  } else {
    await expect(page.getByRole('table')).toBeVisible();
  }
});
