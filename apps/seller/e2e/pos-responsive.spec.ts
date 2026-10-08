import { expect, test } from '@playwright/test';

test('POS terminal catalog and cart work without checkout', async ({ page }) => {
  await page.goto('/pos');
  await expect(page.getByRole('heading', { name: 'Point of Sale' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Xác nhận bán hàng' })).toBeDisabled();

  // The API-backed till must refuse an empty basket, then allow a valid nonempty basket.
  // Do not click confirm in this UI test: the Compose order smoke covers a real sale.
  await page.getByRole('button', { name: 'Thêm SHOE-001-BLK-42 vào giỏ' }).click();
  await expect(page.getByLabel('Danh sách sản phẩm trong giỏ')).toContainText('SHOE-001-BLK-42');
  await expect(page.getByRole('button', { name: 'Xác nhận bán hàng' })).toBeEnabled();

  await page.getByRole('tab', { name: 'Xung đột tồn kho đồng thời' }).click();
  await expect(page.getByRole('alert')).toContainText('SHOE-001-BLK-42');

  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});
