// Node 22+, local demo only. The default is read-only apart from an auth session.
// --exercise-demo provisions three unused SKUs and creates six simulated orders.
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { setTimeout as wait } from 'node:timers/promises';

const base = 'http://127.0.0.1:15179';
const exercise = process.argv[2] === '--exercise-demo';
assert(process.argv.length === (exercise ? 3 : 2));
const sql = (query) => execFileSync('docker', ['exec', '-i', 'hm-unified-db-1',
  'psql', '-X', '-qAt', '-v', 'ON_ERROR_STOP=1', '-U', 'hm_demo', '-d', 'hm_demo'],
  { input: `BEGIN READ ONLY;\n${query};\nCOMMIT;\n`, encoding: 'utf8' }).trim();
assert.equal(sql(`SELECT count(*) FROM hm_demo_scope WHERE ready AND current_database()='hm_demo'
  AND (SELECT count(*) FROM channels WHERE environment='simulated' AND code IN ('hm-demo-a','hm-demo-b'))=2
  AND NOT EXISTS (SELECT FROM channels WHERE environment <> 'simulated')`), '1');
const env = readFileSync(new URL('../../.hm-demo/runtime.env', import.meta.url), 'utf8');
const password = env.match(/^HM_ADMIN_PASSWORD=([a-f0-9]+)\r?$/m)?.[1];
assert(password);
const auth = await fetch(base + '/api/v1/auth/login', {
  method: 'POST', redirect: 'error', headers: { 'Content-Type': 'application/json', Origin: base },
  body: JSON.stringify({ email: 'admin@hm.example', password }),
});
assert(auth.ok, 'Local demo login failed');
const cookie = auth.headers.getSetCookie().map(s => s.split(';')[0]).join('; ');
const csrf = (await auth.json()).csrf_token;
async function call(path, body, expected) {
  const response = await fetch(base + '/api/v1/' + path, {
    redirect: 'error', method: body ? 'POST' : 'GET',
    headers: { Cookie: cookie, 'X-CSRF-Token': csrf, Origin: base, 'Content-Type': 'application/json' },
    body: body && JSON.stringify(body),
  });
  assert(expected ? response.status === expected : response.ok, `${path} HTTP ${response.status}`);
  return response.json();
}

const catalog = await call('ai/hm-demo');
const ids = catalog.items.map(x => x.variant_id).sort();
assert.equal(ids.length, 183);
assert.equal(new Set(ids).size, 183);
assert.equal(sql('SELECT count(DISTINCT product_id) FROM hm_catalog_items'), '120');
assert.equal(sql("SELECT count(*) FROM orders o JOIN order_data_origin d ON o.id=d.order_id WHERE d.source='LIVE' OR d.batch_id IS NULL OR (o.reference LIKE 'hmhist:%' AND d.source<>'HM_HISTORICAL')"), '0');
for (const endpoint of ['sku-forecasts', 'stock-mode']) {
  const data = await call(`ai/${endpoint}?limit=500`);
  assert.deepEqual(data.items.map(i => i.variant_id).sort(), ids);
  if (endpoint === 'stock-mode') {
    assert.equal(data.setting.selected, 'suggest');
    assert.equal(data.setting.coefficient, 5);
    for (const item of data.items.filter(i => i.channels.length < 2)) {
      assert.equal(item.current_mode, item.recommended_mode);
    }
  }
}
for (const [path, key, count] of [['inventory','items',183], ['products','products',120]]) {
  let cursor = '', total = 0;
  do {
    const page = await call(path + (cursor ? '?cursor=' + encodeURIComponent(cursor) : ''));
    total += page[key].length;
    assert(total <= count);
    cursor = page.next_cursor;
  } while (cursor);
  assert.equal(total, count);
}
const imported = await call('orders?q=hmhist%3A');
assert(imported.total_count > 0 && imported.orders.every(i => i.data_origin === 'HM_HISTORICAL' && i.data_batch));
const historical = await call('orders/' + imported.orders[0].id);
assert.equal(historical.data_origin, 'HM_HISTORICAL');
assert.equal(historical.data_batch, imported.orders[0].data_batch);
assert.equal((await call('ai/channel-profiles')).channels.length, 2);
assert.equal((await call('ai/recommendations')).observations.length, 183);
assert.equal((await call('ai/llm/settings')).ready, false);
assert.equal((await call('reports/summary')).source, 'core-database');
console.log('Verified 120 products, 183 SKUs, inventory, both AI reports, provenance and local services.');

if (exercise) {
  const chosen = catalog.items.filter(i => !i.channels && !i.batch).slice(0, 3);
  assert.equal(chosen.length, 3);
  for (const sku of chosen) {
    const body = { variant_id: sku.variant_id, previous_batch: sku.batch, version: sku.version,
      period: catalog.period, from: catalog.earliest, stock: 30, channels: 2,
      share_a: 60, daily: 4, flash: 2, delay: 120 };
    const result = await call('ai/hm-demo', body);
    assert.equal(result.source, 'SIMULATED');
    assert.equal(result.method, 'lgbm_nb');
    assert.equal((await call('ai/hm-demo', body, 409)).error.code, 'HM_DEMO_CONFLICT');
    const history = await call(`ai/sku-forecasts/history?variant_id=${sku.variant_id}&date=${catalog.period}`);
    assert.equal(history.demo_batch, result.batch);
    assert.equal(history.points.at(-2).sold, 8);
    assert.equal(history.points.at(-1).forecast.model_version, 'hm_x22_last_walk_f0');
    for (const n of [1, 2]) {
      const key = `hm-smoke-${result.batch}-${n}`;
      const evt = {
        shop_id: '10000000-0000-4000-8000-0000000000f1',
        channel_id: '30000000-0000-4000-8000-00000000a10' + n,
        event_type: 'created', event_id: key, external_order_id: key,
        external_status: 'open', source: 'simulator', event_timestamp: new Date().toISOString(),
        currency: 'VND', lines: [{ external_line_id: '1', external_variant_id: sku.variant_id, external_sku: sku.sku, quantity: 1 }],
      };
      const first = await call('channels/simulator/orders', evt);
      assert.equal(first.status, 'processed');
      assert(first.order_id);
      const order = await call('orders/' + first.order_id);
      assert.equal(order.data_origin, 'SIMULATED');
      assert(order.data_batch);
      assert.equal(order.items[0].sku, sku.sku);
      assert.equal((await call('channels/simulator/orders', evt)).order_id, first.order_id);
    }
    assert.equal((await call('inventory/' + encodeURIComponent(sku.sku))).on_hand, 28);
  }
  const articles = chosen.map(i => { assert(/^0[0-9]{9}$/.test(i.article_id)); return `'${i.article_id}'`; });
  const until = Date.now() + 240000;
  while (sql(`SELECT count(*) FROM hm_catalog_items h JOIN inventory_balances b USING(variant_id)
      JOIN channel_listings l USING(variant_id) JOIN simulated_channel_inventory s ON s.listing_id=l.id
      WHERE h.article_id IN (${articles.join(',')}) AND b.on_hand=28 AND l.target_quantity=28
        AND l.target_version=b.version AND l.pushed_quantity=28 AND l.reported_quantity=28 AND s.actual_quantity=28
        AND l.external_variant_id=h.variant_id::text AND l.external_sku=h.sku AND l.external_verified_at IS NOT NULL`) !== '6') {
    assert(Date.now() < until, 'Timed out waiting for all six simulator listings to reconcile');
    await wait(3000);
  }
  console.log('Reconciled 3 SKUs × 2 channels, six duplicate deliveries, six stock deductions.');
}
