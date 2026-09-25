// Mutates ONLY an explicitly acknowledged local demo: sells one unit per run.
// Never resets stock. Use after read-only smoke tests, not on a real shop.
import assert from 'node:assert/strict';
import { randomUUID } from 'node:crypto';
const base = new URL(process.env.SMOKE_BASE_URL || 'http://127.0.0.1:8080');
assert.equal(process.env.ALLOW_INVENTORY_WRITES, '1', 'Set ALLOW_INVENTORY_WRITES=1 to acknowledge one demo sale');
assert.ok(['localhost', '127.0.0.1', '[::1]'].includes(base.hostname), 'Write smoke is limited to loopback');
const sku = 'SHOE-001-WHT-42';
async function call(path, payload, key) {
  const response = await fetch(new URL(path, base), {
    method: payload ? 'POST' : 'GET',
    headers: payload ? { 'Content-Type': 'application/json', 'Idempotency-Key': key } : { Accept: 'application/json' },
    body: payload ? JSON.stringify(payload) : undefined,
    signal: AbortSignal.timeout(10000),
  });
  assert.equal(response.headers.get('cache-control'), 'no-store');
  assert.ok(response.headers.get('x-request-id'));
  const body = await response.json();
  return { status: response.status, body };
}
const before = await call(`/api/v1/inventory/${sku}`);
assert.equal(before.status, 200); assert.ok(before.body.available_to_sell >= 1, 'Demo SKU needs one available unit; seed does not reset sold stock');
const reserveKey = randomUUID(); const sellKey = randomUUID();
const input = { sku, order_id: randomUUID(), quantity: 1 };
const held = await call('/api/v1/inventory/reserve', input, reserveKey);
assert.equal(held.status, 200); assert.equal(held.body.status, 'ACTIVE');
assert.deepEqual(await call('/api/v1/inventory/reserve', input, reserveKey), held);
const afterHold = (await call(`/api/v1/inventory/${sku}`)).body;
assert.equal(afterHold.on_hand, before.body.on_hand);
assert.equal(afterHold.reserved, before.body.reserved + 1);
assert.equal(afterHold.available_to_sell, before.body.available_to_sell - 1);
assert.equal(afterHold.version, before.body.version + 1);
const command = { reservation_id: held.body.id };
const sold = await call('/api/v1/inventory/sell', command, sellKey);
assert.equal(sold.status, 200); assert.equal(sold.body.status, 'CONFIRMED');
assert.deepEqual(await call('/api/v1/inventory/sell', command, sellKey), sold);
assert.deepEqual(await call('/api/v1/inventory/sell', command, randomUUID()), sold);
const after = (await call(`/api/v1/inventory/${sku}`)).body;
assert.equal(after.on_hand, before.body.on_hand - 1);
assert.equal(after.reserved, before.body.reserved);
assert.equal(after.safety_buffer, before.body.safety_buffer);
assert.equal(after.available_to_sell, before.body.available_to_sell - 1);
assert.equal(after.version, before.body.version + 2);
const unavailable = await call('/api/v1/inventory/reserve', { ...input, quantity: 2147483647 }, randomUUID());
assert.equal(unavailable.status, 409); assert.equal(unavailable.body.error.code, 'INSUFFICIENT_STOCK');
assert.deepEqual((await call(`/api/v1/inventory/${sku}`)).body, after);
console.log(JSON.stringify({ test: 'reserve-confirm-replay', base: base.origin, before: before.body, held: held.body, confirmed: sold.body, after }, null, 2));
console.log('PASS one demo sale; retries, different-key confirm and insufficient-stock rejection do not mutate stock again');
