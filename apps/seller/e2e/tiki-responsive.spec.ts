import { expect, test, type Page } from '@playwright/test';

const id = '11111111-1111-4111-8111-111111111111';
const channel = { id, code: 'tiki', name: 'Tiki fixture', type: 'marketplace', environment: 'production', status: 'connected', mapping_count: 0 };
const blocked = { supported_by_platform: true, implemented_in_connector: false, enabled_by_config: false, allowed_by_scope: false, connection_ready: true, live_verified: false, can_execute: false, reason_code: 'WAREHOUSE_SCOPE_AND_QUANTITY_SEMANTICS_UNVERIFIED' };
const settings = { channel, shop_currency: 'VND', connection_state: 'connected', granted_scopes: [], connector_identity: { seller_name: 'Synthetic seller' }, capabilities: { inventory_read: blocked, inventory_write: blocked, order_import: blocked, product_write: blocked }, mapping_count: 0 };

async function fixtureAPI(page: Page, statusFailure = { enabled: false }) {
  await page.route('**/api/v1/**', async (route) => {
    const path = new URL(route.request().url()).pathname;
    let data: unknown;
    if (path === '/api/v1/auth/session') data = { user: { id, email: 'fixture@example.test', role: 'ADMIN' }, csrf_token: 'fixture' };
    else if (path === `/api/v1/channels/${id}`) data = channel;
    else if (path.endsWith('/mappings')) data = { mappings: [], issues: [], issue_count: 0, total_count: 0 };
    else if (path.endsWith('/settings')) data = settings;
    else if (path.endsWith('/integrations/tiki/status')) {
      if (statusFailure.enabled) return route.fulfill({ status: 503, json: { code: 'FIXTURE_UNAVAILABLE' } });
      data = { enabled: true, configured: true, environment: 'production', connection: { channel_id: id, seller_id: '123', sid: '', seller_name: 'Synthetic seller', operation_models: [], status: 'connected' }, capabilities: { product_write: { state: 'unsupported', reason: 'TIKI_SAFE_CREATE_UNVERIFIED' }, publication_preflight: { state: 'supported', reason: 'LOCAL_CONFIGURATION_ONLY' } }, write_enabled: false, product_write_enabled: false, inventory_write_enabled: false, order_write_enabled: false, order_import_enabled: false };
    }
    else if (path.endsWith('/tiki/orders')) data = { queue: null, credential_generation: '', current_generation: false, order_import_enabled: true, queue_consume_enabled: true, pending: 0, quarantined: 0, ack_unknown: 0, receipts: [], backfills: [] };
    else if (path.endsWith('/orders/ingestion')) data = { summary: { imported: 0, pending: 0, quarantined: 0, failed: 0, other: 0, total: 0 }, receipts: [] };
    else if (path.endsWith('/activity')) data = { activities: [] };
    else if (path.endsWith('/products') && path.includes('/channels/')) data = { products: [], total_count: 0, limit: 25 };
    else if (path === '/api/v1/products') data = { products: [], total_count: 0 };
    else if (path === '/api/v1/orders') data = { orders: [], total_count: 0, status_counts: {} };
    else return route.fulfill({ status: 404, json: { code: 'FIXTURE_NOT_PROVIDED' } });
    await route.fulfill({ status: 200, json: data });
  });
}

test('recovers after a Tiki status error with synthetic API', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const statusFailure = { enabled: true };
  await fixtureAPI(page, statusFailure);
  await page.goto(`/channels/${id}?tab=settings`);
  await expect(page.getByRole('alert')).toBeVisible();
  statusFailure.enabled = false;
  await page.getByRole('button', { name: 'Đọc lại trạng thái' }).click();
  await expect(page.getByRole('heading', { name: 'Gian hàng Tiki · In-house App' })).toBeVisible();
});

for (const width of [390, 768, 1440]) {
  test(`Tiki workspace at ${width}px with synthetic API`, async ({ page }, testInfo) => {
    await page.setViewportSize({ width, height: 900 });
    await fixtureAPI(page);
    await page.goto(`/channels/${id}`);
    const tabs = page.getByRole('tablist', { name: 'Mục quản lý kênh' }).filter({ visible: true });
    await expect(tabs.getByRole('tab', { name: 'Tổng quan' })).toHaveAttribute('aria-selected', 'true');
    const sections = [
      ['Sản phẩm', 'Catalog thật và liên kết SKU Tiki'],
      ['Tồn kho', 'Tồn kho trên kênh'],
      ['Đơn hàng', 'Queue & phục hồi intake Tiki'],
      ['Lịch sử', 'Lịch sử kênh'],
      ['Cài đặt', 'Gian hàng Tiki · In-house App'],
    ];
    for (const [tab, heading] of sections) {
      await tabs.getByRole('tab', { name: tab }).click();
      await expect(page.getByRole('heading', { name: heading })).toBeVisible();
      if (tab === 'Đơn hàng') {
        const approve = page.getByRole('button', { name: 'Phê duyệt / xác minh queue' });
        await expect(approve).toBeDisabled();
        await page.getByLabel('Queue code đã provision (UUID)').fill('invalid');
        await page.getByRole('checkbox', { name: /Tôi xác nhận đúng queue/ }).check();
        await expect(approve).toBeDisabled();
        await page.getByLabel('Queue code đã provision (UUID)').fill(id);
        await expect(approve).toBeDisabled();
        await page.getByRole('checkbox', { name: /Tôi xác nhận đúng queue/ }).check();
        await expect(approve).toBeEnabled();
        await page.screenshot({ path: testInfo.outputPath(`orders-${width}.png`) });
      }
      const overflow = await page.evaluate(() => ({ width: window.innerWidth, page: document.documentElement.scrollWidth,
        elements: Array.from(document.querySelectorAll('body *')).filter((element) => element.getBoundingClientRect().right > window.innerWidth + 1).slice(0, 8).map((element) => `${element.tagName}.${element.className}`) }));
      expect(overflow, `${tab}: ${JSON.stringify(overflow)}`).toMatchObject({ width, page: width });
    }
    await tabs.getByRole('tab', { name: 'Cài đặt' }).focus();
    await page.keyboard.press('Home');
    await expect(tabs.getByRole('tab', { name: 'Tổng quan' })).toBeFocused();
    await page.keyboard.press('ArrowRight');
    await expect(tabs.getByRole('tab', { name: 'Sản phẩm' })).toBeFocused();
    await expect(tabs.getByRole('tab', { name: 'Sản phẩm' })).toHaveAttribute('aria-selected', 'true');
  });
}
