import { readFileSync } from 'node:fs';
import { expect, test } from '@playwright/test';
type Live = {
  url: string;
  shopId: string;
  sessionId: string;
  logicalId: string;
  coreId: string;
  variantId: string;
  cookie: string;
  csrf: string;
};
const servers = JSON.parse(
  readFileSync('test-results/ai03-20-live/server.private.json', 'utf8').replace(/^\uFEFF/, ''),
) as Record<string, Live>;
test('typed Seller reads real Go orders, source detail, CSV/report and explicit historical label without operational changes', async ({
  page,
}, info) => {
  page.setDefaultTimeout(10000);
  page.setDefaultNavigationTimeout(60000);
  const live = servers[info.project.name]!;
  expect(new URL(live.url).hostname).toBe('127.0.0.1');
  await page
    .context()
    .addCookies([
      {
        name: 'datt_session',
        value: live.cookie,
        url: 'http://127.0.0.1:5186',
        httpOnly: true,
        sameSite: 'Lax',
      },
    ]);
  const calls: { path: string; method: string; status: number; body: unknown }[] = [];
  await page.route('**/api/v1/**', async (route) => {
    const req = route.request(),
      url = new URL(req.url());
    if (
      url.pathname === '/api/v1/auth/session' ||
      url.pathname.startsWith('/api/v1/onboarding/') ||
      /\/channels\/[^/]+\/settings$/.test(url.pathname) ||
      url.pathname.startsWith('/api/v1/orders/unified') ||
      url.pathname === '/api/v1/reports/orders/unified' ||
      url.pathname.startsWith('/api/v1/products')
    ) {
      const res = await route.fetch({
        url: live.url + url.pathname + url.search,
        headers: { ...req.headers(), Origin: 'http://127.0.0.1:5186' },
      });
      calls.push({
        path: url.pathname,
        method: req.method(),
        status: res.status(),
        body: req.method() === 'POST' ? req.postDataJSON() : null,
      });
      return route.fulfill({
        status: res.status(),
        headers: res.headers(),
        body: await res.body(),
      });
    }
    return route.fulfill({
      status: 503,
      json: {
        error: { code: 'ISOLATED_UNRELATED_SERVICE', message: 'Isolated test', request_id: '' },
      },
    });
  });
  const headers = {
    Cookie: `datt_session=${live.cookie}`,
    Origin: 'http://127.0.0.1:5186',
    'X-CSRF-Token': live.csrf,
  };
  const query = `view=unified&shop=${live.shopId}&session=${live.sessionId}`;
  try {
    await page.goto(`/orders?${query}`);
    const list = page.getByRole('region', { name: 'Danh sách đơn logic' });
    await expect(list.getByRole('link')).toHaveCount(2);
    await expect(page.getByRole('region', { name: 'Tổng trong phạm vi' })).toContainText('1.998');
    await expect(page.getByRole('region', { name: 'Độ đầy đủ và khoảng trống' })).toContainText(
      'Khả năng đọc nguồn',
    );
    await page.getByLabel('SKU Core hoặc SKU nguồn lúc mua').fill('historical-same');
    await page.getByRole('button', { name: 'Áp dụng bộ lọc' }).click();
    await expect(list.getByRole('link')).toHaveCount(2);
    const downloaded = page.waitForEvent('download');
    await page.getByRole('button', { name: 'Xuất CSV cùng phạm vi' }).click();
    const path = await (await downloaded).path();
    const rows = readFileSync(path!, 'utf8')
      .trim()
      .split(/\r?\n/)
      .map((row) => row.split(','));
    expect(rows).toHaveLength(3);
    expect(rows[0]).toHaveLength(12);
    expect(new Set(rows.slice(1).map((row) => row[0])).size).toBe(2);
    expect(rows.slice(1).every((row) => row[9] === '999')).toBe(true);
    expect(new Set(rows.slice(1).map((row) => row[11])).size).toBe(1);
    await page.getByRole('link', { name: 'Báo cáo cùng bộ lọc' }).click();
    await expect(page.getByRole('region', { name: 'Báo cáo đơn thống nhất' })).toBeVisible();
    await expect(page.getByRole('region', { name: 'Tổng trong phạm vi' })).toContainText('1.998');
    await page.screenshot({ path: info.outputPath('go-orders-report.png'), fullPage: true });
    await page.goto(`/orders/${live.logicalId}?${query}`);
    const evidence = page.getByRole('region', { name: 'Chứng cứ đơn hàng' });
    await expect(evidence).toContainText('2 dòng đã đọc');
    await expect(evidence).toContainText('historical-same');
    await expect(evidence.getByText('100 VND', { exact: true })).toBeVisible();
    await expect(evidence.getByText('250 VND', { exact: true })).toBeVisible();
    await expect(evidence.getByText('999 VND', { exact: true })).toHaveCount(2);
    await page.reload();
    await expect(evidence).toContainText('2 dòng đã đọc');
    expect(calls.every((call) => call.method === 'GET')).toBe(true);
    await page.screenshot({ path: info.outputPath('go-orders-detail.png'), fullPage: true });
    await page.getByRole('button', { name: 'Xác minh SKU dòng 1', exact: true }).click();
    const dialog = page.getByRole('dialog');
    await expect(dialog.getByRole('button', { name: 'Lưu xác minh đã xem' })).toBeDisabled();
    await dialog.getByLabel('Tìm SKU Core cần xác minh').fill('CORE-OLD-20');
    await dialog.getByRole('button', { name: 'Tìm SKU', exact: true }).click();
    await dialog.getByRole('radio').check();
    await dialog.getByLabel('Lý do xác minh (lưu audit)').fill('Kiểm tra chứng cứ Go DB cô lập');
    await dialog.getByRole('checkbox').check();
    await page.screenshot({ path: info.outputPath('go-orders-confirm.png') });
    await dialog.getByRole('button', { name: 'Lưu xác minh đã xem' }).dblclick();
    await expect(dialog).not.toBeVisible();
    expect(calls.filter((call) => call.method === 'POST')).toHaveLength(1);
    expect(calls.find((call) => call.method === 'POST')!.status).toBe(200);
    expect(calls.find((call) => call.method === 'POST')!.body).toMatchObject({ variant_id: live.variantId, line_key: 'native:1', confirmed: true });
    await expect(evidence).toContainText('CORE-OLD-20');
    await expect(page.getByRole('button', { name: 'Xác minh SKU dòng 1', exact: true })).toHaveCount(0);
    await page.getByRole('button', { name: 'Xác minh SKU dòng 2', exact: true }).click();
    await dialog.getByLabel('Tìm SKU Core cần xác minh').fill('CORE-OLD-20');
    await dialog.getByRole('button', { name: 'Tìm SKU', exact: true }).click();
    await dialog.getByRole('radio').check();
    await dialog.getByLabel('Lý do xác minh (lưu audit)').fill('Quyền thu hồi trong dialog');
    await dialog.getByRole('checkbox').check();
    expect(
      (await page.request.post(`${live.url}/api/v1/__test/revoke`, { headers })).status(),
    ).toBe(204);
    await dialog.getByRole('button', { name: 'Lưu xác minh đã xem' }).click();
    await expect(dialog.getByRole('alert')).toBeVisible();
    expect(calls.filter((call) => call.method === 'POST')).toHaveLength(1);
    const assertion = await page.request.get(`${live.url}/api/v1/__test/assert`, { headers });
    expect(await assertion.json()).toEqual({ operational_unchanged: true, links: 1 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
      true,
    );
  } catch (cause) {
    console.log(
      'isolated unified diagnostic',
      calls.map(({ path, method, status }) => ({ path, method, status })),
      await page.locator('body').innerText(),
    );
    await page.screenshot({ path: info.outputPath('go-orders-failure.png'), fullPage: true });
    throw cause;
  } finally {
    await page.request.post(`${live.url}/api/v1/__test/finish`, { headers, timeout: 5000 }).catch(() => {});
  }
});
