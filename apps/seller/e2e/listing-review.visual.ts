import { expect, test } from '@playwright/test';
import {
  wireServer,
  wireId,
  wireSession,
  wireShop,
} from '../src/features/ai/listing-review/listing-review.wire-fixtures';

const fixtureURL = '/e2e/fixtures/listing-review.html?reviewShop=test-shop&reviewSession=session-test';
const wireURL = `/e2e/fixtures/listing-review.html?transport=wire&reviewShop=${wireShop.id}&reviewSession=${wireSession.id}`;

test('typed HTTP UI stages only confirmed choices and approves the exact frozen decision set', async ({
  page,
}, info) => {
  const server = wireServer();
  server.state.built = true;
  await page.route('**/api/v1/**', async (route) => {
    const request = route.request();
    const path = new URL(request.url()).pathname;
    if (path === '/api/v1/auth/session')
      return route.fulfill({
        json: { user: { id: wireId(3), email: 'fixture@example.test', role: 'ADMIN' }, csrf_token: 'fixture-csrf' },
      });
    if (!path.startsWith('/api/v1/onboarding/') && !path.endsWith('/settings'))
      return route.fulfill({
        status: 503,
        json: { error: { code: 'TEST_UNAVAILABLE', message: 'Test only', request_id: '' } },
      });
    const response = await server.handle(
      new Request(request.url(), {
        method: request.method(),
        headers: request.headers(),
        ...(request.postData() ? { body: request.postData() } : {}),
      }),
    );
    await route.fulfill({ status: response.status, contentType: 'application/json', body: await response.text() });
  });
  await page.goto(`/ai?section=listing-review&reviewShop=${wireShop.id}&reviewSession=${wireSession.id}`);
  const open = page.getByRole('button', { name: /^Xem và đối chiếu/ });
  await expect(open).toBeVisible();
  expect(server.state.calls.every((call) => call.method === 'GET')).toBe(true);
  await open.click();
  const dialog = page.getByRole('dialog');
  await expect(dialog).toBeVisible();
  await page.screenshot({ path: info.outputPath('wire-evidence.png') });
  await expect(dialog.getByRole('button', { name: 'Đóng hộp thoại' })).toBeFocused();
  await page.keyboard.press('Shift+Tab');
  await expect(dialog.getByRole('button', { name: 'Đóng', exact: true })).toBeFocused();
  await page.keyboard.press('Tab');
  await expect(dialog.getByRole('button', { name: 'Đóng hộp thoại' })).toBeFocused();
  await expect(dialog.getByRole('button', { name: 'Lưu quyết định đã xác nhận' })).toBeDisabled();
  await dialog.getByRole('radio').check();
  await dialog.getByRole('checkbox', { name: /mỗi listing tương ứng một đơn vị SKU/ }).check();
  await expect(dialog.getByRole('button', { name: 'Lưu quyết định đã xác nhận' })).toBeDisabled();
  await dialog.getByRole('checkbox', { name: /Tôi đã xem toàn bộ listing/ }).check();
  await page.screenshot({ path: info.outputPath('wire-confirmation.png') });
  await dialog.getByRole('button', { name: 'Lưu quyết định đã xác nhận' }).click();
  await expect(dialog).not.toBeVisible();
  const pick = page.getByRole('checkbox', { name: /^Chọn nhóm/ });
  await expect(pick).toBeEnabled();
  await pick.check();
  await page.getByRole('button', { name: 'Xem trước lô duyệt (1)' }).click();
  await expect(dialog).toContainText(wireId(31));
  await expect(dialog.getByRole('button', { name: 'Xác nhận duyệt quyết định' })).toBeDisabled();
  await dialog.getByRole('checkbox').check();
  await page.screenshot({ path: info.outputPath('wire-preview.png') });
  await dialog.getByRole('button', { name: 'Xác nhận duyệt quyết định' }).click();
  await expect(dialog).not.toBeVisible();
  expect(server.state.calls.filter((call) => call.path.endsWith('/review/approve'))[0]?.body).toMatchObject({
    decision_ids: [wireId(60)],
    review_revision: '2',
    confirm_catalog_only: true,
  });
  expect(server.state.calls.filter((call) => call.method === 'POST')).toHaveLength(3);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
});

test('typed HTTP UI handles feature-off without pretending there is an empty catalogue', async ({ page }, info) => {
  const server = wireServer();
  server.state.fail = 'FEATURE_OFF';
  await page.route('**/api/v1/**', async (route) => {
    const response = await server.handle(new Request(route.request().url()));
    await route.fulfill({ status: response.status, contentType: 'application/json', body: await response.text() });
  });
  await page.goto(wireURL);
  await expect(page.getByRole('alert')).toContainText('Chức năng onboarding đang tắt');
  await expect(page.getByRole('region', { name: 'Nhóm biến thể' })).not.toBeVisible();
  expect(server.state.calls.every((call) => call.method === 'GET')).toBe(true);
  await page.screenshot({ path: info.outputPath('wire-feature-off.png'), fullPage: true });
});
test.beforeEach(async ({ page }) => {
  // Any accidental backend traffic fails locally; the fixture uses only an in-memory test port.
  await page.route('**/api/v1/**', (route) => route.abort('blockedbyclient'));
});
test('comparison, keyboard focus, confirmation, reload and responsive layout', async ({ page }, info) => {
  await page.goto(fixtureURL);
  await expect(page.getByRole('region', { name: 'Nhóm biến thể' })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  await page.screenshot({
    path: info.outputPath('overview.png'),
    fullPage: true,
  });
  const open = page.getByRole('button', {
    name: 'Xem và đối chiếu Áo navy size M',
  });
  await open.click();
  const dialog = page.getByRole('dialog');
  await expect(dialog).toBeVisible();
  await page.screenshot({ path: info.outputPath('comparison-top.png') });
  const firstControl = dialog.getByRole('button', { name: 'Đóng hộp thoại' });
  const lastControl = dialog.getByRole('button', { name: 'Đóng', exact: true });
  await expect(firstControl).toBeFocused();
  await page.keyboard.press('Shift+Tab');
  await expect(lastControl).toBeFocused();
  await page.keyboard.press('Tab');
  await expect(firstControl).toBeFocused();
  const focusedInside = await dialog.evaluate((element) => element.contains(document.activeElement));
  expect(focusedInside).toBe(true);
  await page.keyboard.press('Tab');
  expect(await dialog.evaluate((element) => element.contains(document.activeElement))).toBe(true);
  await expect(dialog.getByRole('radio', { name: /Core áo navy L/ })).toBeDisabled();
  await dialog.getByRole('radio', { name: /Core áo navy M/ }).check();
  await expect(dialog.getByRole('button', { name: 'Lưu quyết định đã xác nhận' })).toBeDisabled();
  await dialog.getByRole('checkbox', { name: /Tôi đã kiểm tra/ }).check();
  await expect(dialog.getByRole('button', { name: 'Lưu quyết định đã xác nhận' })).toBeEnabled();
  expect(await dialog.evaluate((element) => element.scrollWidth <= element.clientWidth)).toBe(true);
  await page.screenshot({ path: info.outputPath('comparison-confirmation.png') });
  await page.keyboard.press('Escape');
  await expect(dialog).not.toBeVisible();
  await expect(open).toBeFocused();
  await open.click();
  await dialog.getByRole('radio', { name: /Core áo navy M/ }).check();
  await dialog.getByRole('checkbox', { name: /Tôi đã kiểm tra/ }).check();
  await dialog.getByRole('button', { name: 'Lưu quyết định đã xác nhận' }).click();
  await expect(dialog).not.toBeVisible();
  await expect(page.getByRole('region', { name: 'Nhóm biến thể' })).toBeVisible();
  await page.reload();
  await expect(page.getByRole('region', { name: 'Nhóm biến thể' })).toBeVisible();
  await page.getByRole('checkbox', { name: 'Chọn nhóm Áo navy size M' }).check();
  await page.getByRole('button', { name: 'Xem trước lô duyệt (1)' }).click();
  await expect(page.getByRole('dialog')).toContainText('group-test');
  await page.getByRole('dialog').getByRole('checkbox').check();
  await page.getByRole('button', { name: 'Xác nhận duyệt quyết định' }).click();
  await expect(page.getByRole('dialog')).not.toBeVisible();
});

test('brand text and focus colors retain contrast', async ({ page }, info) => {
  await page.goto(fixtureURL);
  const contrast = await page.evaluate(() => {
    const styles = getComputedStyle(document.documentElement);
    const luminance = (name: string) => {
      const hex = styles.getPropertyValue(name).trim().replace('#', '');
      const rgb = [0, 2, 4]
        .map((offset) => parseInt(hex.slice(offset, offset + 2), 16) / 255)
        .map((value) => (value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4));
      return rgb[0]! * 0.2126 + rgb[1]! * 0.7152 + rgb[2]! * 0.0722;
    };
    const ratio = (foreground: string, background: string) => {
      const first = luminance(foreground);
      const second = luminance(background);
      return (Math.max(first, second) + 0.05) / (Math.min(first, second) + 0.05);
    };
    return {
      muted: ratio('--color-graphite', '--color-surface'),
      body: ratio('--color-on-surface', '--color-surface-container-low'),
      warning: ratio('--color-badge-blocked-text', '--color-surface'),
      focus: ratio('--brown', '--color-surface'),
    };
  });
  for (const ratio of Object.values(contrast)) expect(ratio).toBeGreaterThanOrEqual(4.5);
  await info.attach('sampled-token-contrast', { body: JSON.stringify(contrast), contentType: 'application/json' });
});

test('actual AI route discovers feature-off without scanning', async ({ page }, info) => {
  const onboardingRequests: string[] = [];
  page.on('request', (request) => {
    if (request.url().includes('/onboarding/')) onboardingRequests.push(request.url());
  });
  await page.route('**/api/v1/**', async (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path === '/api/v1/auth/session')
      return route.fulfill({
        json: { user: { id: 'test-user', email: 'ui@example.test', role: 'ADMIN' }, csrf_token: 'test-csrf' },
      });
    if (path === '/api/v1/onboarding/shops')
      return route.fulfill({
        status: 404,
        json: { error: { code: 'FEATURE_OFF', message: 'Test only', request_id: '' } },
      });
    return route.fulfill({
      status: 503,
      json: { error: { code: 'TEST_SERVICE_UNAVAILABLE', message: 'Test fixture unavailable' } },
    });
  });
  await page.goto('/ai?section=listing-review', { waitUntil: 'domcontentloaded' });
  await expect(page.getByRole('tab', { name: 'Đối chiếu sản phẩm' })).toHaveAttribute('aria-selected', 'true');
  await expect(page.getByRole('alert')).toContainText('Chức năng onboarding đang tắt');
  await expect(page.getByRole('button', { name: 'Quét các kênh' })).not.toBeVisible();
  expect(onboardingRequests.every((url) => new URL(url).pathname === '/api/v1/onboarding/shops')).toBe(true);
  await page.screenshot({ path: info.outputPath('actual-ai-route.png'), fullPage: true });
});
test('selects a source and starts only after explicit submit', async ({ page }, info) => {
  await page.goto('/e2e/fixtures/listing-review.html');
  await page.getByLabel('Shop Core').selectOption('test-shop');
  await page.getByRole('checkbox', { name: /Lazada B/ }).check();
  await page.getByLabel('Đọc đơn từ (giờ Việt Nam)').fill('2026-12-01T00:00');
  await page.getByLabel('Đến trước (giờ Việt Nam)').fill('2026-12-02T00:00');
  await expect(page.getByRole('button', { name: 'Quét các kênh' })).toBeEnabled();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await page.screenshot({
    path: info.outputPath('source-selection.png'),
    fullPage: true,
  });
  await page.getByRole('button', { name: 'Quét các kênh' }).click();
  await expect(page.getByRole('region', { name: 'Tiến độ từng kênh' })).toBeVisible();
});
for (const state of ['loading', 'error', 'permission', 'unavailable']) {
  test(`${state} state stays readable`, async ({ page }, info) => {
    await page.goto(`${fixtureURL}&state=${state}`);
    if (state === 'loading') await expect(page.getByRole('status')).toContainText('Đang tải');
    if (state === 'error') await expect(page.getByRole('alert')).toContainText('Không tải được dữ liệu');
    if (state === 'permission') await expect(page.getByRole('button', { name: 'Hủy phiên' })).toBeDisabled();
    if (state === 'unavailable') await expect(page.getByRole('button', { name: 'Quét các kênh' })).toBeDisabled();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    await page.screenshot({
      path: info.outputPath(`${state}.png`),
      fullPage: true,
    });
  });
}
