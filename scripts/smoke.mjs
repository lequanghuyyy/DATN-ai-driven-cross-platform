import assert from 'node:assert/strict';
const base = (process.env.SMOKE_BASE_URL || 'http://127.0.0.1:8080').replace(/\/$/, '');
for (const [path, status] of [['/health/live', 'ok'], ['/health/ready', 'ready']]) {
  const response = await fetch(`${base}${path}`, { signal: AbortSignal.timeout(5000) });
  assert.equal(response.status, 200, `${path}: HTTP ${response.status}`);
  assert.equal((await response.json()).status, status);
  assert.ok(response.headers.get('x-request-id'));
  console.log(`PASS ${path}`);
}
const response = await fetch(`${base}/api/v1/system`, { signal: AbortSignal.timeout(5000) });
assert.equal(response.status, 200);
const body = await response.json();
assert.equal(body.stage, 'foundation');
assert.equal(body.inventory_ready, false);
console.log('PASS system metadata (no false claim of inventory implementation)');
