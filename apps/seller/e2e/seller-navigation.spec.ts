import { expect, test } from '@playwright/test';

const seededSku = 'SHOE-001-BLK-42';
// The third element is text that must be present on the area. For every screen now backed by
// the Go API it is a heading the API itself supplies, not a fixture record: asserting a
// fixture id here would have kept the navigation test green while the screen went dead.
const sections = [
  ['Sản phẩm', '/products', 'Product catalog từ Go API'],
  ['Kho', '/inventory', null],
  ['Đơn hàng', '/orders', 'Omnichannel order ledger'],
  ['POS', '/pos', 'Point of Sale'],
  ['Kênh bán', '/channels', 'Kênh bán của shop'],
  ['Đồng bộ', '/sync', 'Sync Center'],
  ['Báo cáo', '/reports', 'Tốc độ bán theo ngày'],
  ['AI', '/ai', 'Nhu cầu quan sát'],
  ['Cài đặt', '/settings', 'System evidence'],
] as const;

// Nine areas, each now served by the Go API rather than a checked-in fixture. The default
// 30s budget was set when every one of these screens answered instantly from a module import;
// the click that times out here is the last one, not the slow one.
test.describe.configure({ timeout: 120_000 });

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
      // Settings carries a screen-level notice beside its per-panel ones, so `.first()`
      // rather than a strict match: the point of the assertion is that the screen declares
      // its sources, and the distinct-name requirement is covered by the unit tests.
      await expect(page.getByLabel(/^Trạng thái dữ liệu/).first()).toBeVisible();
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
    await expect(page).toHaveURL(new RegExp(`${path}$`));
    if (path === '/inventory') await expectSeededInventory(page);
    else {
      await expect(page.locator('main')).toContainText(content);
      // Settings carries a screen-level notice beside its per-panel ones, so `.first()`
      // rather than a strict match: the point of the assertion is that the screen declares
      // its sources, and the distinct-name requirement is covered by the unit tests.
      await expect(page.getByLabel(/^Trạng thái dữ liệu/).first()).toBeVisible();
    }
    await page.goto('/');
  }
  await expectNoHorizontalOverflow(page);
});

test('shows explicit API not-found and error states', async ({ page }) => {
  // A 404 must be reported as itself. Falling back to the fixture on a client error would put
  // a DIFFERENT record on screen under the SKU that was asked for, with nothing saying so.
  await page.goto('/inventory');
  await submitInventoryLookup(page, 'UNKNOWN', 404);
  await expect(page.getByText('Không tìm thấy SKU', { exact: true })).toBeVisible();

  // The order screen reads the API first, so the way to exercise its failure is to break the
  // transport rather than to ask the fixture layer for an error it will never be handed.
  await page.route('**/api/v1/orders**', route => route.abort('failed'));
  await page.goto('/orders');
  await expect(page.getByLabel('Trạng thái dữ liệu')).toContainText('Dữ liệu mẫu');
  // A 5xx or a dead transport falls back rather than blanking the screen, so the assertion is
  // that the fallback is LABELLED — not that the ledger vanishes.
  await expect(page.getByRole('heading', { name: 'Omnichannel order ledger' })).toBeVisible();
});

test('keeps inventory cards within the viewport', async ({ page }) => {
  await page.goto('/inventory');
  await expectSeededInventory(page);
  await expectNoHorizontalOverflow(page);
});
