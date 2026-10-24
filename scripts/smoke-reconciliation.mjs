// Runtime acceptance for periodic inventory reconciliation. Run against a local API with
// RECONCILIATION_ENABLED=true and a migrated PostgreSQL/Simulator deployment.
import assert from 'node:assert/strict';
import { smokeBearer } from './smoke-auth.mjs';

const base = new URL(process.env.SMOKE_BASE_URL || 'http://127.0.0.1:8080');
assert.ok(['localhost', '127.0.0.1', '[::1]'].includes(base.hostname), 'reconciliation smoke is limited to loopback');
const authorization = await smokeBearer(base);
const call = async (path, payload) => {
  const response = await fetch(new URL(path, base), {
    method: payload ? 'POST' : 'GET',
    headers: payload
      ? { Authorization: authorization, 'Content-Type': 'application/json', 'Idempotency-Key': `reconcile-smoke-${Date.now()}` }
      : { Authorization: authorization, Accept: 'application/json' },
    body: payload ? JSON.stringify(payload) : undefined,
    signal: AbortSignal.timeout(10000),
  });
  return { status: response.status, body: await response.json() };
};

const channels = await call('/api/v1/channels');
assert.equal(channels.status, 200);
let selected;
let listing;
for (const channel of channels.body.channels.filter((item) => item.environment === 'simulated')) {
  const mappings = await call(`/api/v1/channels/${channel.id}/mappings`);
  assert.equal(mappings.status, 200);
  const candidate = mappings.body.mappings.find((item) => item.listed && item.variant_is_active);
  if (candidate) { selected = channel; listing = candidate; break; }
}
assert.ok(selected && listing, 'no active listing exists on a simulated channel');

// Demo imports begin on the legacy basis. Make one valid Core adjustment so the existing EDA
// worker publishes an ATS target before fault injection; reconciliation itself is then checked
// against an unchanged Core snapshot.
if (listing.quantity_basis !== 'ats') {
  const initialized = await call('/api/v1/inventory/adjust', {
    sku: listing.canonical_sku,
    delta: 1,
    reason: 'periodic reconciliation smoke setup',
  });
  assert.equal(initialized.status, 200, `could not initialize ATS publication: ${JSON.stringify(initialized.body)}`);
  const initializeBy = Date.now() + 20000;
  while (Date.now() < initializeBy && listing.quantity_basis !== 'ats') {
    await new Promise((resolve) => setTimeout(resolve, 250));
    const mappings = await call(`/api/v1/channels/${selected.id}/mappings`);
    listing = mappings.body.mappings.find((item) => item.id === listing.id);
  }
}
assert.equal(listing.quantity_basis, 'ats', 'EDA did not publish an ATS target for the smoke listing');
assert.ok(Number.isSafeInteger(listing.target_quantity));
const beforeInventory = await call(`/api/v1/inventory/${encodeURIComponent(listing.canonical_sku)}`);
assert.equal(beforeInventory.status, 200);
const injectedQuantity = listing.target_quantity === 0 ? 1 : listing.target_quantity + 1;
const injected = await call('/api/v1/channels/simulator/report', {
  channel_id: selected.id,
  variant_sku: listing.canonical_sku,
  on_hand: injectedQuantity,
});
assert.equal(injected.status, 200, `external simulator adjustment failed: ${JSON.stringify(injected.body)}`);

const deadline = Date.now() + Number(process.env.RECONCILIATION_SMOKE_TIMEOUT_MS || 90000);
let repaired;
while (Date.now() < deadline) {
  await new Promise((resolve) => setTimeout(resolve, 500));
  const mappings = await call(`/api/v1/channels/${selected.id}/mappings`);
  assert.equal(mappings.status, 200);
  repaired = mappings.body.mappings.find((item) => item.id === listing.id);
  if (repaired?.reported_quantity === listing.target_quantity && repaired?.drifted === false) break;
}
assert.equal(repaired?.reported_quantity, listing.target_quantity,
  'simulator actual inventory did not recover; enable RECONCILIATION_ENABLED');
assert.equal(repaired.drifted, false, 'mapping still reports drift after reconciliation');
assert.equal(repaired.target_version, repaired.pushed_version, 'listing did not converge to the current snapshot version');

const afterInventory = await call(`/api/v1/inventory/${encodeURIComponent(listing.canonical_sku)}`);
assert.equal(afterInventory.status, 200);
for (const field of ['on_hand', 'reserved', 'safety_buffer', 'version']) {
  assert.equal(afterInventory.body[field], beforeInventory.body[field], `reconciliation changed Core ${field}`);
}
console.log(JSON.stringify({
  test: 'periodic-inventory-reconciliation',
  channel: selected.code,
  sku: listing.canonical_sku,
  expected_target: listing.target_quantity,
  observed_before: injectedQuantity,
  observed_after: repaired.reported_quantity,
  core_before: Object.fromEntries(['on_hand', 'reserved', 'safety_buffer', 'version'].map((field) => [field, beforeInventory.body[field]])),
  core_after: Object.fromEntries(['on_hand', 'reserved', 'safety_buffer', 'version'].map((field) => [field, afterInventory.body[field]])),
}, null, 2));
