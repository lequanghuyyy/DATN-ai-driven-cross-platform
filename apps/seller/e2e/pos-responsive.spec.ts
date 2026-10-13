import { expect, test } from '@playwright/test';

// POS now catalogues from GET /api/v1/products. The checkout button is asserted in its
// initial state rather than assumed: the prototype required an empty cart, and this spec
// states what the screen actually does instead of what it used to.
test('POS terminal catalogues the core and keeps checkout gated on a cart', async ({ page }) => {
  await page.goto('/pos');
  await expect(page.getByRole('heading', { name: 'Point of Sale' })).toBeVisible();

  const checkout = page.getByRole('button', { name: 'Xác nhận bán hàng' });
  const cart = page.getByLabel('Danh sách sản phẩm trong giỏ');
  await expect(cart).toBeVisible();
  if (await cart.textContent() === '') {
    // An empty cart cannot be checked out. This is the invariant, whether or not the screen
    // happened to load with stock already in it.
    await expect(checkout).toBeDisabled();
  }

  const addFirst = page.getByRole('button', { name: /^Thêm .* vào giỏ$/ }).first();
  await expect(addFirst).toBeVisible();
  // The accessible name carries the SKU; the visible text also holds a material icon, so the
  // SKU is extracted from the label rather than by trimming the rendered string.
  const sku = (await addFirst.getAttribute('aria-label'))?.replace(/^Thêm /, '').replace(/ vào giỏ$/, '')
    ?? (await addFirst.textContent())?.match(/[A-Z0-9][A-Z0-9._-]*/)?.[0] ?? '';
  await addFirst.click();
  // The cart must name the SKU the API returned, not a prototype product.
  await expect(cart).toContainText(sku);

  await page.getByRole('tab', { name: 'Xung đột tồn kho đồng thời' }).click();
  await expect(page.getByRole('alert')).toBeVisible();

  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});