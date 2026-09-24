// Requires explicit pristine demo seed. Does not insert, reset or modify data.
import assert from 'node:assert/strict';
const base = (process.env.SMOKE_BASE_URL || 'http://127.0.0.1:8080').replace(/\/$/, '');
for (const [sku, stock] of [['SHOE-001-BLK-41', 5], ['SHOE-001-BLK-42', 10], ['SHOE-001-WHT-41', 7], ['SHOE-001-WHT-42', 3]]) {
  const response = await fetch(`${base}/api/v1/inventory/${sku}`, { signal: AbortSignal.timeout(5000) });
  assert.equal(response.status, 200, sku);
  assert.equal(response.headers.get('cache-control'), 'no-store');
  assert.ok(response.headers.get('x-request-id'));
  const row = await response.json();
  assert.equal(row.sku, sku); assert.equal(row.on_hand, stock);
  assert.equal(row.reserved, 0); assert.equal(row.safety_buffer, 0);
  assert.equal(row.available_to_sell, stock); assert.ok(row.variant_id);
  console.log(JSON.stringify({ test: 'seed/read', ...row }));
}
for (const [sku, status, code] of [['UNKNOWN', 404, 'SKU_NOT_FOUND'], ['bad', 400, 'INVALID_SKU']]) {
  const response = await fetch(`${base}/api/v1/inventory/${sku}`, { signal: AbortSignal.timeout(5000) });
  assert.equal(response.status, status);
  const body = await response.json();
  assert.equal(body.error.code, code); assert.ok(body.error.request_id);
  console.log(`PASS ${status} ${code}`);
}
const response = await fetch(`${base}/api/v1/inventory/reserve`, { method: 'POST', signal: AbortSignal.timeout(5000) });
assert.ok([404, 405].includes(response.status));
console.log('PASS no reservation write endpoint is exposed');
