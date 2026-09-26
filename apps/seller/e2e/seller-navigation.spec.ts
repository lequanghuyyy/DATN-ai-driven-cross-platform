import { expect, test } from '@playwright/test';

const sections = [
  ['Sản phẩm', '/products', 'Áo khoác Urban'],
  ['Kho', '/inventory', 'JACKET-URBAN-BLK-M'],
  ['Đơn hàng', '/orders', 'ORD-DEMO-001'],
  ['Kênh bán', '/channels', 'TikTok Shop'],
  ['AI', '/ai', 'Safety buffer review'],
] as const;

async function expectNoHorizontalOverflow(page: import('@playwright/test').Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
}

test('navigates among the five Seller App skeleton areas on desktop', async ({ page }, testInfo) => {
  test.skip(testInfo.project.name !== 'desktop-1440x900', 'desktop navigation coverage');
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Không gian bán hàng' })).toBeVisible();
  const sidebar = page.getByRole('complementary', { name: 'Điều hướng Seller App' });
  for (const [label, path, content] of sections) {
    await sidebar.getByRole('button', { name: label, exact: true }).click();
    await expect(page).toHaveURL(new RegExp(`${path}$`));
    await expect(page.getByText(content, { exact: false })).toBeVisible();
    await expect(page.getByLabel('Trạng thái dữ liệu')).toContainText('Chưa kết nối API runtime.');
    await page.goto('/');
  }
  await expectNoHorizontalOverflow(page);
});

test('mobile bottom navigation and More menu reach every area', async ({ page }, testInfo) => {
  test.skip(testInfo.project.name !== 'mobile-390x844', 'mobile navigation coverage');
  await page.goto('/');
  const quickNavigation = page.getByRole('navigation', { name: 'Điều hướng nhanh' });
  // Only products, inventory and orders are direct tabs. Channels and AI live in More.
  for (const [label, path, content] of sections.slice(0, 3)) {
    await quickNavigation.getByRole('button', { name: label, exact: true }).click();
    await expect(page).toHaveURL(new RegExp(`${path}$`));
    await expect(page.getByText(content, { exact: false })).toBeVisible();
  }
  await quickNavigation.getByRole('button', { name: 'Thêm', exact: true }).click();
  await quickNavigation.getByRole('button', { name: 'Kênh bán', exact: true }).click();
  await expect(page).toHaveURL(/\/channels$/);
  await expect(page.getByText('TikTok Shop', { exact: false })).toBeVisible();
  await quickNavigation.getByRole('button', { name: 'Thêm', exact: true }).click();
  await quickNavigation.getByRole('button', { name: 'AI', exact: true }).click();
  await expect(page).toHaveURL(/\/ai$/);
  await expect(page.getByText('Safety buffer review', { exact: false })).toBeVisible();
  await expectNoHorizontalOverflow(page);
});

test('shows explicit empty and error mock states', async ({ page }) => {
  await page.goto('/inventory?demo=empty');
  await expect(page.getByText('Không tìm thấy SKU', { exact: true })).toBeVisible();
  await page.goto('/orders?demo=error');
  await expect(page.getByText('Không thể tải dữ liệu', { exact: true })).toBeVisible();
});

test('keeps inventory cards within the viewport', async ({ page }) => {
  await page.goto('/inventory');
  await expect(page.getByTestId('inventory-JACKET-URBAN-BLK-M')).toContainText('available_to_sell');
  await expectNoHorizontalOverflow(page);
});
