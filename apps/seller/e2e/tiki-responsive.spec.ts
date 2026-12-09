import { expect, test, type Page } from '@playwright/test';

const id = '11111111-1111-4111-8111-111111111111';
const productId = '22222222-2222-4222-8222-222222222222';
const variantId = '33333333-3333-4333-8333-333333333333';
const channel = { id, code: 'tiki', name: 'Tiki fixture', type: 'marketplace', environment: 'production', status: 'connected', mapping_count: 0 };
const blocked = { supported_by_platform: true, implemented_in_connector: false, enabled_by_config: false, allowed_by_scope: false, connection_ready: true, live_verified: false, can_execute: false, reason_code: 'WAREHOUSE_SCOPE_AND_QUANTITY_SEMANTICS_UNVERIFIED' };
const settings = { channel, shop_currency: 'VND', connection_state: 'connected', granted_scopes: [], connector_identity: { seller_name: 'Synthetic seller' }, capabilities: { inventory_read: blocked, inventory_write: blocked, order_import: blocked, product_write: blocked }, mapping_count: 0 };

async function fixtureAPI(page: Page, statusFailure = { enabled: false }) {
  await page.route('**/api/v1/**', async (route) => {
    const path = new URL(route.request().url()).pathname;
    let data: unknown;
    if (path === '/api/v1/auth/session') data = { user: { id, email: 'fixture@example.test', role: 'ADMIN' }, csrf_token: 'fixture' };
    else if (path === `/api/v1/products/${productId}`) data = { id: productId, product_version: 1, name: 'Tiki product fixture', category: '', currency: 'VND', status: 'active', variant_count: 1, on_hand: 10, reserved: 0, safety_buffer: 0, available_to_sell: 10, variants: [{ id: variantId, sku: 'CORE-A', price_minor: 100, is_active: true, variant_is_active: true, on_hand: 10, reserved: 0, safety_buffer: 0, available_to_sell: 10 }] };
    else if (path.endsWith('/publications')) data = { product_id: productId, product_version: 1, channels: [{ channel_id: id, channel_code: 'tiki', channel_name: channel.name, environment: 'production', connection_state: 'connected', publication_state: 'not_exported', mapping_state: 'unmapped', catalog_sync_state: 'not_synced', inventory_sync_state: 'not_synced', allocation_states: [], product_version: 1, can_create_draft: false, can_publish: false, can_unpublish: false }] };
    else if (path.endsWith('/publication-options')) {
      const resource = new URL(route.request().url()).searchParams.get('resource');
      data = resource === 'setup' ? { models: ['backorder'], warehouses: [{ id: '42', name: 'Kho fixture' }] }
        : resource === 'categories' ? { choices: [{ id: '9988', name: 'Danh mục fixture' }], has_more: false }
        : resource === 'attributes' ? { category_name: 'Danh mục fixture', attributes: [] }
        : resource === 'brand' ? { brand: { name: 'OEM', is_active: true, is_document_required: false } }
        : { documents: [], documents_status: 'verified', brand_required: false, has_more: false };
    }
    else if (path.endsWith('/prices')) data = { product_id: productId, prices: ['tiki', 'lazada'].map((code) => ({ channel_id: code === 'tiki' ? id : 'lazada-fixture', channel_code: code, channel_name: code === 'tiki' ? 'octoflow' : 'Lazada VN', variant_id: variantId, sku: 'CORE-A', core_currency: 'VND', currency: 'VND', core_price_minor: 790000, desired_amount: '', revision: 0, sync_state: 'unconfigured', write_enabled: false })) };
    else if (path === '/api/v1/inventory/CORE-A') data = { sku: 'CORE-A', on_hand: 10, reserved: 0, safety_buffer: 0, available_to_sell: 10, version: 1, pos_mode: 'shared', desired_pos_mode: 'shared', desired_pos_quota: 0, active_pos_quota: 0, pos_remaining: 10, pos_revision: 1, pos_transition_state: 'stable', pos_sellable: 10, online_budget: 10 };
    else if (path.endsWith(`/products/${productId}/inventory`)) data = { items: [] };
    else if (path === '/api/v1/channels') data = { channels: [channel] };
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

for (const width of [390, 768, 1440]) {
  test(`Tiki create tracking and warehouse recovery at ${width}px with synthetic API`, async ({ page }, testInfo) => {
    await page.setViewportSize({ width, height: 900 });
    await fixtureAPI(page);
    let queued = false;
    let scopeCalls = 0;
    const listingId = '44444444-4444-4444-8444-444444444444';
    const spec = { category_id: '9', brand_id: '', attributes: { bulky: '0' }, certificates: [], image_urls: ['https://media.example.org/product.png'], operation_model: 'backorder', warehouse_ids: ['42'], option_attributes: [], initial_state: 'inactive' };
    await page.route(`**/api/v1/products/${productId}/publications**`, async (route) => {
      if (route.request().url().endsWith('/preview')) return route.fulfill({ json: { product_id: productId, channel_id: id, product_version: 1, operation: 'draft', ready: true, supported: true, issues: [] } });
      if (route.request().method() === 'POST') {
        expect(route.request().postDataJSON()).not.toHaveProperty('quantity');
        queued = true;
        return route.fulfill({ status: 202, json: { id: listingId, state: 'queued' } });
      }
      await route.fulfill({ json: { product_id: productId, product_version: 1, channels: [{ channel_id: id, channel_code: 'tiki', channel_name: 'Tiki fixture', connection_state: 'connected', product_version: 1, tiki_spec: spec, can_create_draft: !queued,
        ...(queued ? { tiki_delivery: { request_id: listingId, correlation_id: listingId, operation: 'draft', state: 'tracking', track_id: 'a'.repeat(32), tracking_state: 'awaiting_approve', safe_error_code: '', updated_at: '2026-11-30T12:00:00Z' } } : {}) }] } });
    });
    await page.route(`**/api/v1/channels/${id}/products/${productId}/inventory`, (route) => route.fulfill({ json: { items: [{ listing_id: listingId, sku: 'CORE-A', allocation_state: 'excluded', mapping_status: 'verified', reported_quantity: null, reported_at: '' }] } }));
    await page.route(`**/api/v1/channels/${id}/tiki/listings/${listingId}/verify-inventory`, (route) => {
      scopeCalls++;
      return route.fulfill(scopeCalls === 1 ? { status: 409, json: { error: { code: 'TIKI_MAPPING_CONFLICT', message: 'Kho fixture đang có hàng giữ; cần kiểm tra lại.' } } } : { json: { status: 'verified', source: 'tiki_live' } });
    });
    await page.goto(`/products/${productId}?tab=operations`);
    await page.locator('summary').filter({ hasText: 'Giá và hiện diện trên kênh' }).click();
    await page.locator('summary').filter({ hasText: /^Tiki/ }).click();
    const panel = page.getByRole('region', { name: 'Quản lý sản phẩm Tiki' });
    const send = panel.getByRole('button', { name: 'Tạo bản nháp Tiki' });
    await expect(send).toBeDisabled();
    await panel.getByRole('button', { name: 'Kiểm tra điều kiện' }).click();
    await expect(panel.getByText(/Thông tin đã sẵn sàng/)).toBeVisible();
    await expect(send).toBeDisabled();
    await panel.getByRole('checkbox', { name: /Tôi xác nhận nội dung/ }).check();
    await send.focus(); await page.keyboard.press('Enter');
    await expect(panel.getByText('Đang theo dõi duyệt')).toBeVisible();
    await panel.getByRole('button', { name: 'Làm mới tracking Tiki' }).click();
    await expect(panel.getByText('Đang theo dõi duyệt')).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    await panel.screenshot({ path: testInfo.outputPath(`tiki-tracking-${width}.png`) });
    await page.locator('summary').filter({ hasText: /^Phân bổ tồn đa kênh/ }).click();
    const scope = page.getByRole('region', { name: 'Xác minh phạm vi tồn Tiki' });
    await scope.getByLabel('Warehouse ID cho CORE-A').fill('42');
    await scope.getByRole('checkbox').check();
    const verify = scope.getByRole('button', { name: 'Đọc và xác minh kho CORE-A' });
    await verify.click();
    await expect(scope.getByText('Kho fixture đang có hàng giữ; cần kiểm tra lại.')).toBeVisible();
    await expect(scope.getByText(/Quan sát remote: Chưa xác minh/)).toBeVisible();
    await verify.click();
    await expect(scope.getByText(/Đã đọc Tiki và xác minh kho/)).toBeVisible();
    expect(scopeCalls).toBe(2);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });

  test(`Tiki product operations at ${width}px with synthetic API`, async ({ page }, testInfo) => {
    await page.setViewportSize({ width, height: 900 });
    await fixtureAPI(page);
    let priceReads = 0;
    const pageErrors: string[] = [];
    page.on('request', (request) => { if (new URL(request.url()).pathname.endsWith('/prices')) priceReads++; });
    page.on('pageerror', (error) => pageErrors.push(error.message));
    await page.goto(`/products/${productId}?tab=operations`);
    await page.locator('summary').filter({ hasText: 'Giá và hiện diện trên kênh' }).click();
    await page.locator('summary').filter({ hasText: /^Tiki/ }).click();
    const panel = page.getByRole('region', { name: 'Quản lý sản phẩm Tiki' });
    await expect(panel.getByLabel('Danh mục Tiki', { exact: true })).toBeVisible();
    await expect(panel.getByRole('tablist')).toHaveCount(0);
    await expect(panel.getByRole('heading', { name: 'Đăng và đồng bộ' })).toBeVisible();
    await panel.getByLabel('Tìm danh mục Tiki').fill('Danh mục fixture');
    await expect(panel.getByLabel('Danh mục Tiki', { exact: true })).toHaveValue('9988');
    const price = page.locator('article').filter({ hasText: 'Tiki · Core VND' });
    await expect(price.getByText('Gian hàng: octoflow')).toBeVisible();
    await price.getByLabel('Giá kênh').fill('800000');
    await price.getByLabel('Lý do thay đổi').fill('Giá nháp Tiki');
    await expect(price.getByRole('button', { name: 'Lưu giá riêng' })).toBeEnabled();
    const inputs = await Promise.all(['Giá kênh', 'Currency', 'Lý do thay đổi'].map((label) => price.getByLabel(label).boundingBox()));
    if (width >= 1024) expect(new Set(inputs.map((box) => Math.round(box!.y))).size).toBe(1);
    else expect(inputs.every((box) => box!.width > 0 && box!.x + box!.width <= width)).toBe(true);
    await price.screenshot({ path: testInfo.outputPath(`channel-price-${width}.png`) });
    await page.locator('summary').filter({ hasText: /^Tiki/ }).click();
    await page.locator('summary').filter({ hasText: /^Tiki/ }).click();
    await expect(panel.getByLabel('Danh mục Tiki', { exact: true })).toHaveValue('9988');
    await page.getByRole('tab', { name: 'Thông tin sản phẩm', exact: true }).click();
    await expect(price).toBeHidden();
    await page.getByRole('tab', { name: 'Kênh bán & quản lý', exact: true }).click();
    await expect(price.getByLabel('Giá kênh')).toHaveValue('800000');
    await expect(price.getByLabel('Lý do thay đổi')).toHaveValue('Giá nháp Tiki');
    await expect(panel.getByLabel('Danh mục Tiki', { exact: true })).toHaveValue('9988');
    expect(priceReads).toBe(1);
    const pageWidth = await page.evaluate(() => document.documentElement.scrollWidth);
    expect(pageWidth).toBe(width);
    await panel.screenshot({ path: testInfo.outputPath(`tiki-product-${width}.png`) });
    await page.locator('summary').filter({ hasText: /^Phân bổ tồn đa kênh/ }).click();
    const allocation = page.getByRole('region', { name: 'Phân bổ tồn đa kênh', exact: true });
    await expect(allocation.getByRole('heading', { name: 'Quota theo kênh bán' })).toBeVisible();
    await allocation.getByLabel('Chế độ tồn POS mong muốn').selectOption('dedicated');
    await allocation.getByLabel('Quota POS mong muốn').fill('4');
    await page.getByRole('tab', { name: 'Thông tin sản phẩm', exact: true }).click();
    await page.getByRole('button', { name: 'Điều chỉnh tồn theo kênh', exact: true }).click();
    await expect(allocation.getByLabel('Quota POS mong muốn')).toHaveValue('4');
    await expect(allocation.getByRole('region', { name: 'Xác minh phạm vi tồn Tiki' })).toBeVisible();
    expect(pageErrors).toEqual([]);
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
    let productReads = 0;
    page.on('request', (request) => {
      const url = new URL(request.url());
      if (url.pathname === `/api/v1/channels/${id}/products` && url.searchParams.get('limit') === '25') productReads++;
    });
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
    expect(productReads).toBe(1);
  });
}
