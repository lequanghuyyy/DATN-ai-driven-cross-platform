import { expect, test } from '@playwright/test';

// Opt in with an active test product without live listings.
const productId = process.env.E2E_SALES_PRODUCT_ID;
const liveId = process.env.E2E_WOO_PRODUCT_ID;

test('cancel withdrawal, pause, reload, resume and open channel controls', async ({ page }) => {
  test.skip(!productId, 'Requires a disposable sales lifecycle fixture');
  await page.goto('/products/' + productId);
  const panel = page.getByRole('region', { name: 'Vòng đời sản phẩm' });
  const dialog = page.getByRole('dialog');
  const click = (name: string) => panel.getByRole('button', { name, exact: true }).click();
  await click('Rút bán vĩnh viễn');
  await dialog.getByRole('button', { name: 'Hủy' }).click();
  await click('Tạm ngừng bán');
  await dialog.getByRole('button', { name: 'Xác nhận' }).click();
  await expect(panel.getByRole('heading')).toHaveText('Tạm ngừng bán');
  await page.reload();
  await click('Bán lại');
  await dialog.getByRole('button', { name: 'Xác nhận' }).click();
  await expect(panel.getByRole('heading')).toHaveText('Đang bán');
  await click('Ẩn khỏi kênh bán');
  await expect(page.getByRole('tab', { name: 'Hiện diện trên kênh' })).toHaveAttribute('aria-selected', 'true');
});

test('a live WooCommerce listing blocks pause and links to a cancellable hide action', async ({ page }) => {
  test.skip(!liveId, 'Requires a published WooCommerce fixture');
  await page.goto('/products/' + liveId);
  const dialog = page.getByRole('dialog');
  await page.getByRole('button', { name: 'Tạm ngừng bán', exact: true }).click();
  await dialog.getByRole('button', { name: 'Xác nhận' }).click();
  await expect(dialog.getByRole('alert')).toContainText('WooCommerce');
  await dialog.getByRole('button', { name: 'Kiểm tra kênh bán' }).click();
  await page.getByRole('button', { name: 'Ẩn khỏi WooCommerce', exact: true }).click();
  await expect(dialog).toContainText('thu hồi hạn mức');
  await dialog.getByRole('button', { name: 'Hủy' }).click();
  await expect(dialog).toBeHidden();
});
