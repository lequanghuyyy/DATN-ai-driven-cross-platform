import { readFileSync } from 'node:fs';
import { expect, test } from '@playwright/test';

// Go httptest servers and PostgreSQL schemas are created by the read-only Go overlay.
// Credentials below are authored test credentials, never operational sessions.
type Live = { url: string; shopId: string; sessionId: string; cookie: string; csrf: string };
const servers = JSON.parse(
  readFileSync('test-results/ai03-16-live/server.private.json', 'utf8').replace(/^\uFEFF/, ''),
) as Record<string, Live>;
test('real Go HTTP and isolated DB preserve metadata, require confirmation and revoke UI writes', async ({
  page,
}, info) => {
  const live = servers[info.project.name]!;
  expect(new URL(live.url).hostname).toBe('127.0.0.1');
  await page
    .context()
    .addCookies([
      { name: 'datt_session', value: live.cookie, url: 'http://127.0.0.1:5186', httpOnly: true, sameSite: 'Lax' },
    ]);
  const calls: { path: string; method: string; status: number }[] = [];
  await page.route('**/api/v1/**', async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    if (
      url.pathname === '/api/v1/auth/session' ||
      url.pathname.startsWith('/api/v1/onboarding/') ||
      /\/channels\/[^/]+\/settings$/.test(url.pathname)
    ) {
      const response = await route.fetch({
        url: live.url + url.pathname + url.search,
        headers: { ...request.headers(), Origin: 'http://127.0.0.1:5186' },
      });
      calls.push({ path: url.pathname, method: request.method(), status: response.status() });
      return route.fulfill({ status: response.status(), headers: response.headers(), body: await response.body() });
    }
    return route.fulfill({
      status: 503,
      json: { error: { code: 'ISOLATED_UNRELATED_SERVICE', message: 'Isolated test', request_id: '' } },
    });
  });
  // Real CSRF middleware rejects the missing token before any review operation.
  const denied = await page.request.post(`${live.url}/api/v1/onboarding/sessions/${live.sessionId}/review/decisions`, {
    headers: { Origin: 'http://127.0.0.1:5186' },
    data: {},
  });
  expect(denied.status()).toBe(403);
  await page.goto(`/ai?section=listing-review&reviewShop=${live.shopId}&reviewSession=${live.sessionId}`);
  await expect(page.getByRole('region', { name: 'Nhóm biến thể' })).toBeVisible();
  expect(calls.every((call) => call.method === 'GET')).toBe(true);
  expect(calls.filter((call) => call.status >= 400)).toEqual([]);
  await page
    .getByRole('button', { name: /^Xem và đối chiếu/ })
    .last()
    .click();
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel('Quyết định nhóm 1').selectOption('create');
  const name = `Sản phẩm kế hoạch HTTP ${info.project.name}`;
  const sku = `UI-LIVE-${info.project.name.toUpperCase()}`;
  await dialog.getByLabel('Tên nội bộ nhóm 1').fill(name);
  await dialog.getByLabel('SKU nội bộ nhóm 1').fill(sku);
  await dialog.getByLabel('Khóa nhóm sản phẩm nội bộ 1').fill(`browser-${info.project.name}`);
  await dialog.getByRole('checkbox', { name: /mỗi listing tương ứng một đơn vị SKU/ }).check();
  await expect(dialog.getByRole('button', { name: 'Lưu quyết định đã xác nhận' })).toBeDisabled();
  await dialog.getByRole('checkbox', { name: /Tôi đã xem toàn bộ listing/ }).check();
  await page.screenshot({ path: info.outputPath('live-proposal.png') });
  await dialog.getByRole('button', { name: 'Lưu quyết định đã xác nhận' }).click();
  await expect(dialog).not.toBeVisible();
  const select = page.locator('input[aria-label^="Chọn nhóm"]:enabled');
  await expect(select).toHaveCount(1);
  await select.check();
  await page.getByRole('button', { name: 'Xem trước lô duyệt (1)' }).click();
  await expect(dialog).toContainText(name);
  await expect(dialog).toContainText(sku);
  await dialog.getByRole('checkbox').check();
  await page.screenshot({ path: info.outputPath('live-preview.png') });
  await dialog.getByRole('button', { name: 'Xác nhận duyệt quyết định' }).click();
  await expect(dialog).not.toBeVisible();
  await expect(page.getByText(/create · APPROVED/)).toBeVisible();
  const invariant = await page.request.get(`${live.url}/api/v1/__test/assert`);
  expect(invariant.status()).toBe(200);
  expect(await invariant.json()).toEqual({ business_unchanged: true, approved: 1 });
  expect(calls.filter((call) => call.method === 'POST').map((call) => call.path.split('/review/')[1])).toEqual([
    'decisions',
    'preview',
    'approve',
  ]);
  const revoked = await page.request.post(`${live.url}/api/v1/__test/revoke`, {
    headers: { Origin: 'http://127.0.0.1:5186', 'X-CSRF-Token': live.csrf },
    data: {},
  });
  expect(revoked.status()).toBe(204);
  await page.getByRole('button', { name: 'Cập nhật tiến độ' }).click();
  await expect(page.getByRole('button', { name: 'Hủy phiên' })).toBeDisabled();
  await expect(page.getByText('Quyền: Chỉ xem', { exact: false })).toBeVisible();
  await page.screenshot({ path: info.outputPath('live-revoked.png'), fullPage: true });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  expect(calls.some((call) => call.path.endsWith('/cancel'))).toBe(false);
  await page.unrouteAll({ behavior: 'wait' });
});
test.afterAll(async ({ request }, info) => {
  const live = servers[info.project.name]!;
  await request.post(`${live.url}/api/v1/__test/finish`, {
    headers: { Cookie: `datt_session=${live.cookie}`, Origin: 'http://127.0.0.1:5186', 'X-CSRF-Token': live.csrf },
    data: {},
  });
});
