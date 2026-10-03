import { expect, test } from '@playwright/test';

const seededSku = 'SHOE-001-BLK-42';
const sections = [
  ['Sản phẩm', '/products', 'Pro Lightweight Runner 001'],
  ['Kho', '/inventory', null],
  ['Đơn hàng', '/orders', 'ORD-DEMO-001'],
  ['POS', '/pos', 'Point of Sale'],
  ['Kênh bán', '/channels', 'TikTok Shop'],
  ['Đồng bộ', '/sync', 'EV-90241'],
  ['Báo cáo', '/reports', '2,840'],
  ['AI', '/ai', 'Safety buffer review'],
  ['Cài đặt', '/settings', 'Apex Store Official'],
] as const;

async function expectNoHorizontalOverflow(page: import('@playwright/test').Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
}

async function submitInventoryLookup(page: import('@playwright/test').Page, sku: string, status: number) {
  const response = page.waitForResponse(candidate => new URL(candidate.url()).pathname === `/api/v1/inventory/${sku}` && candidate.status() === status);
  await page.getByRole('textbox', { name: 'Canonical SKU', exact: true }).fill(sku);
  await page.getByRole('button', { name: 'Tra cứu tồn' }).click();
  await response;
}

async function expectSeededInventory(page: import('@playwright/test').Page) {
  await expect(page.getByRole('heading', { name: 'Nhập SKU để tra cứu' })).toBeVisible();
  await submitInventoryLookup(page, seededSku, 200);
  await expect(page.getByTestId(`inventory-${seededSku}`)).toContainText('available_to_sell');
}

test('navigates among the Seller App areas on desktop', async ({ page }, testInfo) => {
  test.skip(testInfo.project.name !== 'desktop-1440x900', 'desktop navigation coverage');
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Không gian bán hàng' })).toBeVisible();
  const sidebar = page.getByRole('complementary', { name: 'Điều hướng Seller App' });
  for (const [label, path, content] of sections) {
    await sidebar.getByRole('button', { name: label, exact: true }).click();
    await expect(page).toHaveURL(new RegExp(`${path}$`));
    if (path === '/inventory') await expectSeededInventory(page);
    else {
      await expect(page.locator('main')).toContainText(content);
      await expect(page.getByLabel('Trạng thái dữ liệu')).toBeVisible();
    }
    await page.goto('/');
  }
  await expectNoHorizontalOverflow(page);
});

test('mobile bottom navigation and More menu reach every area', async ({ page }, testInfo) => {
  test.skip(testInfo.project.name !== 'mobile-390x844', 'mobile navigation coverage');
  await page.goto('/');
  const quickNavigation = page.getByRole('navigation', { name: 'Điều hướng nhanh' });
  for (const [label, path, content] of sections.slice(0, 3)) {
    await quickNavigation.getByRole('button', { name: label, exact: true }).click();
    await expect(page).toHaveURL(new RegExp(`${path}$`));
    if (path === '/inventory') await expectSeededInventory(page);
    else await expect(page.locator('main')).toContainText(content);
  }

  for (const [label, path, content] of sections.slice(3)) {
    await quickNavigation.getByRole('button', { name: 'Thêm', exact: true }).click();
    await quickNavigation.getByRole('menuitem', { name: label, exact: true }).click();
    await expect(page).toHaveURL(new RegExp(`${path}import { expect, test } from '@playwright/test';

const seededSku = 'SHOE-001-BLK-42';
const sections = [
  ['Sản phẩm', '/products', 'Pro Lightweight Runner 001'],
  ['Kho', '/inventory', null],
  ['Đơn hàng', '/orders', 'ORD-DEMO-001'],
  ['POS', '/pos', 'Point of Sale'],
  ['Kênh bán', '/channels', 'TikTok Shop'],
  ['Đồng bộ', '/sync', 'EV-90241'],
  ['Báo cáo', '/reports', '2,840'],
  ['AI', '/ai', 'Safety buffer review'],
  ['Cài đặt', '/settings', 'Apex Store Official'],
] as const;

async function expectNoHorizontalOverflow(page: import('@playwright/test').Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
}

async function submitInventoryLookup(page: import('@playwright/test').Page, sku: string, status: number) {
  const response = page.waitForResponse(candidate => new URL(candidate.url()).pathname === `/api/v1/inventory/${sku}` && candidate.status() === status);
  await page.getByRole('textbox', { name: 'Canonical SKU', exact: true }).fill(sku);
  await page.getByRole('button', { name: 'Tra cứu tồn' }).click();
  await response;
}

async function expectSeededInventory(page: import('@playwright/test').Page) {
  await expect(page.getByRole('heading', { name: 'Nhập SKU để tra cứu' })).toBeVisible();
  await submitInventoryLookup(page, seededSku, 200);
  await expect(page.getByTestId(`inventory-${seededSku}`)).toContainText('available_to_sell');
}

test('navigates among the Seller App areas on desktop', async ({ page }, testInfo) => {
  test.skip(testInfo.project.name !== 'desktop-1440x900', 'desktop navigation coverage');
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Không gian bán hàng' })).toBeVisible();
  const sidebar = page.getByRole('complementary', { name: 'Điều hướng Seller App' });
  for (const [label, path, content] of sections) {
    await sidebar.getByRole('button', { name: label, exact: true }).click();
    await expect(page).toHaveURL(new RegExp(`${path}$`));
    if (path === '/inventory') await expectSeededInventory(page);
    else {
      await expect(page.locator('main')).toContainText(content);
      await expect(page.getByLabel('Trạng thái dữ liệu')).toBeVisible();
    }
    await page.goto('/');
  }
  await expectNoHorizontalOverflow(page);
});

test('mobile bottom navigation and More menu reach every area', async ({ page }, testInfo) => {
  test.skip(testInfo.project.name !== 'mobile-390x844', 'mobile navigation coverage');
  await page.goto('/');
  const quickNavigation = page.getByRole('navigation', { name: 'Điều hướng nhanh' });
  for (const [label, path, content] of sections.slice(0, 3)) {
    await quickNavigation.getByRole('button', { name: label, exact: true }).click();
    await expect(page).toHaveURL(new RegExp(`${path}$`));
    if (path === '/inventory') await expectSeededInventory(page);
    else await expect(page.locator('main')).toContainText(content);
  }

  for (const [label, path, content] of sections.slice(3)) {
    await quickNavigation.getByRole('button', { name: 'Thêm', exact: true }).click();
    ));
    await expect(page.locator('main')).toContainText(content);
  }
  await expectNoHorizontalOverflow(page);
});

test('shows explicit API not-found and mock error states', async ({ page }) => {
  await page.goto('/inventory');
  await submitInventoryLookup(page, 'UNKNOWN', 404);
  await expect(page.getByText('Không tìm thấy SKU', { exact: true })).toBeVisible();
  await page.goto('/orders?demo=error');
  await expect(page.getByText('Không thể tải dữ liệu', { exact: true })).toBeVisible();
});

test('keeps inventory cards within the viewport', async ({ page }) => {
  await page.goto('/inventory');
  await expectSeededInventory(page);
  await expectNoHorizontalOverflow(page);
});
