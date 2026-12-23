import { readFileSync } from 'node:fs';
import { expect, test, type Page } from '@playwright/test';
import { testQuery } from '../src/features/orders/unified/unified-orders.test-fixtures';
import { unifiedHref, onboardingHref } from '../src/features/orders/unified/unified-orders.logic';
const calls = (page: Page) =>
  page.evaluate(
    () => (window as unknown as { unifiedTestCalls: { kind: string; input: unknown }[] }).unifiedTestCalls,
  );
test.beforeEach(async ({ page }) => {
  await page.route('**/api/v1/**', (route) => {
    throw new Error(`Unexpected API ${route.request().method()}`);
  });
  await page.route(/\/orders(?:\/[^/?]+)?\?|\/reports\?/, async (route) => {
    if (route.request().isNavigationRequest()) {
      const url = new URL(route.request().url());
      const html = await route.fetch({ url: `${url.origin}/e2e/fixtures/unified-orders.html` });
      return route.fulfill({ status: html.status(), headers: html.headers(), body: await html.body() });
    }
    return route.continue();
  });
});
test('logical list, native/Core filters, cursor pagination, export and report retain one scope', async ({
  page,
}, info) => {
  await page.goto(unifiedHref(testQuery));
  const list = page.getByRole('region', { name: 'Danh sách đơn logic' });
  await expect(list.getByRole('link')).toHaveCount(2);
  await expect(list).toContainText('seller-A');
  await expect(list).toContainText('seller-B');
  await expect(page.getByRole('region', { name: 'Độ đầy đủ và khoảng trống' })).toContainText(
    'Quyền API lịch sử giới hạn',
  );
  await page.screenshot({ path: info.outputPath('orders-list.png'), fullPage: true });
  await page.getByRole('button', { name: 'Trang sau' }).click();
  await expect(list.getByRole('link', { name: 'Đơn POS-EXISTING' })).toBeVisible();
  await page.getByRole('button', { name: 'Trang trước' }).click();
  await expect(list.getByRole('link')).toHaveCount(2);
  await page.getByLabel('SKU Core hoặc SKU nguồn lúc mua').fill('OLD-SKU');
  await page.getByRole('button', { name: 'Áp dụng bộ lọc' }).click();
  await expect(list.getByRole('link')).toHaveCount(2);
  const filtered = { ...testQuery, sku: 'OLD-SKU' };
  await expect(page.getByRole('link', { name: 'Về phiên onboarding' })).toHaveAttribute(
    'href',
    onboardingHref(filtered),
  );
  const downloaded = page.waitForEvent('download');
  await page.getByRole('button', { name: 'Xuất CSV cùng phạm vi' }).click();
  const download = await downloaded;
  expect(download.suggestedFilename()).toBe('orders-unified.csv');
  const path = await download.path();
  const csv = readFileSync(path!, 'utf8');
  const csvRows = csv.trim().split(/\r?\n/);
  expect(csvRows).toHaveLength(3);
  expect(csvRows[0]!.replaceAll('"', '')).toBe(
    'logical_id,reference,external_order_id,channel,source_date,kind,state,status,currency,total_amount,amount_source,dataset_revision',
  );
  expect(csvRows.filter((row) => row.includes('"logical-merged"'))).toHaveLength(1);
  expect(csv).toContain('"999"');
  expect(csv).toContain('"25.75"');
  await page.getByRole('link', { name: 'Báo cáo cùng bộ lọc' }).click();
  await expect(page.getByRole('region', { name: 'Báo cáo đơn thống nhất' })).toBeVisible();
  await expect(page.getByText('Tiền tệ USD · Không quy đổi')).toBeVisible();
  await expect(page.getByText('Tiền tệ VND · Không quy đổi')).toBeVisible();
  await expect(page.getByRole('region', { name: 'Tổng trong phạm vi' })).toContainText('25,75');
  await page.screenshot({ path: info.outputPath('orders-report.png'), fullPage: true });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  expect((await calls(page)).some((row) => row.kind === 'linkHistory')).toBe(false);
});
test('stable detail reload preserves original prices, unresolved lines and read-only history; audited SKU review uses keyboard confirmation', async ({
  page,
}, info) => {
  await page.goto(unifiedHref(testQuery, 'orders', 'logical-history'));
  const detail = page.getByRole('region', { name: 'Chứng cứ đơn hàng' });
  await expect(detail).toContainText('Chỉ xem lịch sử');
  await expect(detail).toContainText('OLD-SKU');
  await expect(detail).toContainText('12,875');
  await page.reload();
  await expect(detail).toContainText('25,75');
  await expect(page.getByRole('button', { name: /Hủy đơn|Hoàn tiền|Nhận hàng|Bán lại/ })).toHaveCount(0);
  await page.getByRole('button', { name: 'Xác minh SKU dòng 9007199254740995001' }).click();
  const dialog = page.getByRole('dialog');
  const save = dialog.getByRole('button', { name: 'Lưu xác minh đã xem' });
  await expect(save).toBeDisabled();
  await expect(dialog.getByRole('button', { name: 'Đóng hộp thoại' })).toBeFocused();
  await page.keyboard.press('Shift+Tab');
  await expect(dialog.getByRole('checkbox')).toBeFocused();
  await page.keyboard.press('Tab');
  await expect(dialog.getByRole('button', { name: 'Đóng hộp thoại' })).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(dialog).not.toBeVisible();
  await expect(page.getByRole('button', { name: 'Xác minh SKU dòng 9007199254740995001' })).toBeFocused();
  await page.getByRole('button', { name: 'Xác minh SKU dòng 9007199254740995001' }).click();
  await dialog.getByLabel('Tìm SKU Core cần xác minh').fill('VERIFIED');
  await dialog.getByRole('button', { name: 'Tìm SKU' }).click();
  await dialog.getByRole('radio').check();
  await dialog.getByLabel('Lý do xác minh (lưu audit)').fill('Đã kiểm tra chứng cứ nguồn');
  await dialog.getByRole('checkbox').check();
  await page.screenshot({ path: info.outputPath('orders-audit-confirm.png') });
  await save.dblclick();
  await expect(dialog).not.toBeVisible();
  await expect(page.getByRole('region', { name: 'Audit xác minh SKU' })).toContainText('Actor kiểm thử');
  expect((await calls(page)).filter((row) => row.kind === 'linkHistory')).toHaveLength(1);
  await page.screenshot({ path: info.outputPath('orders-detail.png'), fullPage: true });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
});
for (const state of ['loading', 'error', 'permission', 'empty', 'unavailable'])
  test(`${state} state is honest and sends no commands`, async ({ page }, info) => {
    await page.goto(unifiedHref(testQuery) + `&testState=${state}`);
    if (state === 'loading') await expect(page.getByRole('status')).toContainText('Đang đọc');
    if (state === 'error' || state === 'permission') await expect(page.getByRole('alert')).toBeVisible();
    if (state === 'empty')
      await expect(page.getByText(/Không có đơn phù hợp trong phần dữ liệu đã đọc/)).toBeVisible();
    if (state === 'unavailable') await expect(page.getByText('Đơn thống nhất chưa sẵn sàng')).toBeVisible();
    await page.screenshot({ path: info.outputPath(`orders-${state}.png`), fullPage: true });
    expect((await calls(page)).some((row) => ['linkHistory', 'export'].includes(row.kind))).toBe(false);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  });
test('OctoFlow token contrast remains readable in the unified views', async ({ page }, info) => {
  await page.goto(unifiedHref(testQuery));
  await expect(page.getByRole('region', { name: 'Tổng trong phạm vi' })).toBeVisible();
  const contrast = await page.evaluate(() => {
    const styles = getComputedStyle(document.documentElement);
    const luminance = (name: string) => {
      const hex = styles.getPropertyValue(name).trim().replace('#', '');
      const rgb = [0, 2, 4]
        .map((offset) => parseInt(hex.slice(offset, offset + 2), 16) / 255)
        .map((value) => (value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4));
      return rgb[0]! * 0.2126 + rgb[1]! * 0.7152 + rgb[2]! * 0.0722;
    };
    const ratio = (a: string, b: string) => {
      const x = luminance(a),
        y = luminance(b);
      return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
    };
    return {
      body: ratio('--color-on-surface', '--color-surface-container-low'),
      muted: ratio('--color-graphite', '--color-surface'),
      warning: ratio('--color-badge-blocked-text', '--color-surface'),
      focus: ratio('--brown', '--color-surface'),
    };
  });
  for (const value of Object.values(contrast)) expect(value).toBeGreaterThanOrEqual(4.5);
  await info.attach('unified-token-contrast', {
    body: JSON.stringify(contrast),
    contentType: 'application/json',
  });
});
