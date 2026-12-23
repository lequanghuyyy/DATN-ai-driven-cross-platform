import { readFileSync } from 'node:fs';
import { expect, test } from '@playwright/test';
type Live = { url: string; shopId: string; sessionId: string; cookie: string; csrf: string };
const servers = JSON.parse(
  readFileSync('test-results/ai03-26-live/wizard.private.json', 'utf8').replace(/^\uFEFF/, ''),
) as Record<string, Live>;
test('26 isolated Go/DB wizard counts50→47, confirms once and remains BLOCKED without native provider', async ({
  page,
}, info) => {
  const live = servers[info.project.name]!;
  expect(new URL(live.url).hostname).toBe('127.0.0.1');
  const calls: { path: string; method: string; status: number; window_from?:string; window_to?:string }[] = [];
  let readExecution: unknown;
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
  await page.route('**/api/v1/**', async (route) => {
    const req = route.request(),
      u = new URL(req.url());
    if (
      u.pathname === '/api/v1/auth/session' ||
      u.pathname.startsWith('/api/v1/onboarding/') ||
      u.pathname === '/api/v1/orders/unified' ||
      u.pathname === '/api/v1/reports/orders/unified' ||
      /\/channels\/[^/]+\/settings$/.test(u.pathname)
    ) {
      const res = await route.fetch({
        url: live.url + u.pathname + u.search,
        headers: { ...req.headers(), Origin: 'http://127.0.0.1:5186' },
      });
      const window = req.method()==='POST'&&u.pathname.endsWith('/cutover/confirm')? req.postDataJSON() : {};
      calls.push({ path: u.pathname, method: req.method(), status: res.status(), ...(window.window_from?{window_from:window.window_from,window_to:window.window_to}:{}) });
      if(req.method()==='GET'&&u.pathname.includes('/cutover/executions/')) {const e=await res.json();readExecution={id:e.id,status:e.status,phase:e.phase,core_applied:e.core_applied};}
      return route.fulfill({
        status: res.status(),
        headers: res.headers(),
        body: await res.body(),
      });
    }
    return route.fulfill({
      status: 503,
      json: { error: { code: 'ISOLATED_UNRELATED_SERVICE', message: 'Test only', request_id: '' } },
    });
  });
  const headers = {
    Cookie: `datt_session=${live.cookie}`,
    Origin: 'http://127.0.0.1:5186',
    'X-CSRF-Token': live.csrf,
  };
  try {
    await page.goto(
      `/ai?section=listing-review&reviewShop=${live.shopId}&reviewSession=${live.sessionId}`,
      { waitUntil: 'domcontentloaded' },
    );
    const wizard = page.getByRole('region', { name: 'Nhập đơn và chuyển giao' });
    await expect(wizard.getByRole('checkbox', { name: 'Chọn SKU CORE-OLD-20' })).toBeVisible();
    expect(calls.every((c) => c.method === 'GET')).toBe(true);
    await wizard.getByRole('checkbox', { name: 'Chọn SKU CORE-OLD-20' }).check();
    await wizard.getByLabel('Số đếm CORE-OLD-20').fill('50');
    await wizard.getByLabel(/Quota đề xuất woocommerce/).fill('47');
    await wizard.getByRole('button', { name: 'Xem trước kiểm kê và quota' }).click();
    const plan = wizard.getByRole('region', { name: 'Kế hoạch trước sau' });
    await expect(plan).toContainText('Tồn trước 0 → sau 47');
    await expect(plan).toContainText('Nghĩa vụ chưa phản ánh 3');
    await page.screenshot({ path: info.outputPath('go-wizard26-count.png'), fullPage: true });
    await plan.getByLabel('Bắt đầu cửa sổ chuyển giao (giờ VN)').fill(new Date(Date.now()+7*3600000).toISOString().slice(0,19));
    await plan.getByRole('checkbox', { name: /Tôi đã xem phạm vi/ }).check();
    await plan.getByRole('button', { name: 'Xem xác nhận chuyển giao riêng' }).click();
    const dialog = page.getByRole('dialog');
    await expect(dialog.getByRole('button', { name: 'Đóng hộp thoại' })).toBeFocused();
    await page.screenshot({ path: info.outputPath('go-wizard26-confirm.png') });
    const reviewedDialog=await dialog.innerText();
    await dialog.getByRole('button', { name: 'Xác nhận tác động đã xem' }).dblclick();
    await expect(dialog).not.toBeVisible();
    await wizard.getByRole('button', { name: 'Đọc lại execution' }).click();
    await expect(wizard.getByRole('heading', { name: 'BLOCKED' })).toBeVisible();
    await expect(wizard).toContainText('CHECKOUT_CONTROL_UNAVAILABLE');
    expect(
      calls.filter((c) => c.path.endsWith('/cutover/confirm') && c.method === 'POST'),
    ).toHaveLength(1);
    const command=calls.find(c=>c.path.endsWith('/cutover/confirm')&&c.method==='POST')!;
    expect(command.status).toBe(202);
    expect(reviewedDialog).toContain(command.window_from!);expect(reviewedDialog).toContain(command.window_to!);
    await page.reload();
    await expect(wizard.getByRole('heading', { name: 'BLOCKED' })).toBeVisible();
    await page.screenshot({
      path: info.outputPath('go-wizard26-blocked-reload.png'),
      fullPage: true,
    });
    const a = await page.request.get(`${live.url}/api/v1/__test/assert`, { headers });
    const ledger=await a.json();
    expect(ledger).toEqual({ operational_unchanged: true, core_applied: 0,on_hand_before:0,on_hand_after:0 });
    await info.attach('Go-DB-safe-evidence',{body:JSON.stringify({confirm_count:1,confirm_status:command.status,window_from:command.window_from,window_to:command.window_to,execution:readExecution,ledger}),contentType:'application/json'});
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
      true,
    );
  } catch (e) {
    console.log('wizard26 diagnostic', calls, await page.locator('body').innerText());
    await page.screenshot({ path: info.outputPath('go-wizard26-error.png'), fullPage: true });
    throw e;
  } finally {
    await page.request
      .post(`${live.url}/api/v1/__test/finish`, { headers, timeout: 5000 })
      .catch(() => {});
  }
});
