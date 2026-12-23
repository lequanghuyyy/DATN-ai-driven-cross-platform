import { readFileSync } from 'node:fs';
import { expect, test } from '@playwright/test';

type Live = {
  url: string;
  shopId: string;
  sessionId: string;
  decisionId: string;
  cookie: string;
  csrf: string;
};
// Owned loopback httptest servers + isolated PostgreSQL only; recreated by the Go overlay runner.
const servers = JSON.parse(
  readFileSync('test-results/ai03-17-live/server.private.json', 'utf8').replace(/^\uFEFF/, ''),
) as Record<string, Live>;
test('real catalog preview and commit create one variant and four inactive mappings without operational effects', async ({
  page,
}, info) => {
  page.on('pageerror', (error) => console.log('isolated page error:', error.message));
  const live = servers[info.project.name]!;
  expect(new URL(live.url).hostname).toBe('127.0.0.1');
  await page.context().addCookies([
    {
      name: 'datt_session',
      value: live.cookie,
      url: 'http://127.0.0.1:5186',
      httpOnly: true,
      sameSite: 'Lax',
    },
  ]);
  const calls: { path: string; method: string; body: unknown; key: string | undefined; status: number }[] =
    [];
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
      calls.push({
        path: url.pathname,
        method: request.method(),
        body: request.method() === 'POST' ? request.postDataJSON() : undefined,
        key: request.headers()['idempotency-key'],
        status: response.status(),
      });
      return route.fulfill({
        status: response.status(),
        headers: response.headers(),
        body: await response.body(),
      });
    }
    return route.fulfill({
      status: 503,
      json: { error: { code: 'ISOLATED_UNRELATED_SERVICE', message: 'Isolated test', request_id: '' } },
    });
  });
  const denied = await page.request.post(
    `${live.url}/api/v1/onboarding/sessions/${live.sessionId}/catalog/commit`,
    { headers: { Origin: 'http://127.0.0.1:5186' }, data: {} },
  );
  expect(denied.status()).toBe(403);
  await page.goto(`/ai?section=listing-review&reviewShop=${live.shopId}&reviewSession=${live.sessionId}`);
  const panel = page.getByRole('region', { name: 'Nhập danh mục' });
  try {
    await expect(panel.getByRole('checkbox')).toHaveCount(1);
  } catch (cause) {
    console.log(
      'isolated page diagnostic:',
      await page.locator('body').innerText(),
      calls.map(({ path, status }) => ({ path, status })),
    );
    await page.screenshot({ path: info.outputPath('live-catalogue-initial-failure.png'), fullPage: true });
    throw cause;
  }
  expect(calls.every((call) => call.method === 'GET')).toBe(true);
  await panel.getByRole('checkbox').check();
  await panel.getByRole('button', { name: 'Xem trước nhập danh mục (1)' }).click();
  const dialog = page.getByRole('dialog');
  await expect(dialog).toContainText('Reviewed shirt');
  await expect(dialog).toContainText('CORE-NEW');
  await expect(dialog).toContainText('4 liên kết ngoài');
  await expect(dialog).not.toContainText('authored-sid');
  await expect(dialog).toContainText('Tồn ban đầu của biến thể mới: 0');
  const commit = dialog.getByRole('button', { name: 'Nhập danh mục đã xem' });
  await expect(commit).toBeDisabled();
  expect(calls.filter((call) => call.path.endsWith('/commit'))).toHaveLength(0);
  await dialog.getByRole('checkbox').check();
  await page.screenshot({ path: info.outputPath('live-catalogue-preview.png') });
  await commit.dblclick();
  await expect(page.getByRole('region', { name: 'Kết quả nhập danh mục' })).toBeVisible();
  await page.screenshot({ path: info.outputPath('live-catalogue-receipt.png'), fullPage: true });
  const writes = calls.filter((call) => call.method === 'POST');
  expect(writes.map((call) => call.path.split('/catalog/')[1])).toEqual(['preview', 'commit']);
  expect(writes.every((call) => call.status === 200 && Boolean(call.key))).toBe(true);
  expect(writes[1]!.body).toMatchObject({
    shop_id: live.shopId,
    decision_ids: [live.decisionId],
    confirm_catalog_only: true,
    preview_id: expect.any(String),
    digest: expect.any(String),
    session_revision: '1',
  });
  const invariant = await page.request.get(`${live.url}/api/v1/__test/assert`);
  expect(invariant.status()).toBe(200);
  expect(await invariant.json()).toEqual({
    products: 1,
    variants: 1,
    links: 4,
    active_or_allocated: 0,
    choices: 1,
    new_stock_zero: true,
    writable: 0,
    operational_unchanged: true,
  });
  // Retry the exact committed command to exercise real idempotent receipt recovery.
  const replay = await page.request.post(`${live.url}${writes[1]!.path}`, {
    headers: {
      Origin: 'http://127.0.0.1:5186',
      'X-CSRF-Token': live.csrf,
      'Idempotency-Key': writes[1]!.key!,
    },
    data: writes[1]!.body,
  });
  expect(replay.status()).toBe(200);
  expect((await replay.json()).repeated).toBe(true);
  expect(await (await page.request.get(`${live.url}/api/v1/__test/assert`)).json()).toEqual(
    await invariant.json(),
  );
  await page.reload();
  const checkpoints = page.getByRole('region', { name: 'Các lô danh mục đã nhập' });
  await expect(checkpoints).toContainText('Lịch sử nhập danh mục · 1 lô đã nhập');
  await expect(panel.getByRole('checkbox')).toBeDisabled();
  await checkpoints.locator('summary').first().click();
  await expect(checkpoints).toContainText('CORE-NEW');
  await expect(checkpoints).toContainText('4 liên kết ngoài');
  await expect(checkpoints).not.toContainText('authored-sid');
  expect(calls.filter((call) => call.method === 'POST')).toHaveLength(2);
  await page.screenshot({ path: info.outputPath('live-catalogue-reloaded.png'), fullPage: true });
  const revoked = await page.request.post(`${live.url}/api/v1/__test/revoke`, {
    headers: { Origin: 'http://127.0.0.1:5186', 'X-CSRF-Token': live.csrf },
    data: {},
  });
  expect(revoked.status()).toBe(204);
  await page.getByRole('button', { name: 'Cập nhật tiến độ' }).click();
  await expect(page.getByText('Quyền: Chỉ xem', { exact: false })).toBeVisible();
  await expect(panel.getByRole('button', { name: /Xem trước nhập danh mục/ })).toBeDisabled();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await page.unrouteAll({ behavior: 'wait' });
});
test.afterAll(async ({ request }, info) => {
  const live = servers[info.project.name]!;
  await request.post(`${live.url}/api/v1/__test/finish`, {
    headers: {
      Cookie: `datt_session=${live.cookie}`,
      Origin: 'http://127.0.0.1:5186',
      'X-CSRF-Token': live.csrf,
    },
    data: {},
  });
});
