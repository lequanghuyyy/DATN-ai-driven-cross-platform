// Requires explicit pristine demo seed. Does not insert, reset or modify data.
import assert from 'node:assert/strict';
import { smokeBearer } from './smoke-auth.mjs';
const base = (process.env.SMOKE_BASE_URL || 'http://127.0.0.1:8080').replace(/\/$/, '');
const authorization = await smokeBearer(base);
for (const [sku, stock] of [['SHOE-001-BLK-41', 5], ['SHOE-001-BLK-42', 10], ['SHOE-001-WHT-41', 7], ['SHOE-001-WHT-42', 3]]) {
  const response = await fetch(`${base}/api/v1/inventory/${sku}`, { headers: { Authorization: authorization }, signal: AbortSignal.timeout(5000) });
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
  const response = await fetch(`${base}/api/v1/inventory/${sku}`, { headers: { Authorization: authorization }, signal: AbortSignal.timeout(5000) });
  assert.equal(response.status, status);
  const body = await response.json();
  assert.equal(body.error.code, code); assert.ok(body.error.request_id);
  console.log(`PASS ${status} ${code}`);
}
console.log('PASS read-only inventory smoke; write behavior is tested separately');
