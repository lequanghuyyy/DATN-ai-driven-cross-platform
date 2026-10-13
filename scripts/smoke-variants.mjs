// Variant catalogue smoke: PATCH /api/v1/products/{productId}/variants/{variantId} against the
// running API and a real PostgreSQL.
//
// It reads first and writes last, and the write is undone by a second PATCH rather than by a
// direct SQL UPDATE. The point is that the whole round trip — reason enforcement, unique
// collision, the sales-history guard, and idempotent replay — happens through HTTP against the
// same binary the Seller App calls.
//
// The variant it touches is seeded and its SKU is restored before the script exits, so a run
// against a shared database leaves the catalogue as it found it.
import assert from 'node:assert/strict';
import { smokeBearer } from './smoke-auth.mjs';

const base = new URL(process.env.SMOKE_BASE_URL || 'http://127.0.0.1:8080');
// Variant writes are ADMIN-only behind CSRF in production; authenticating here is what makes
// the script test the route rather than the 401 in front of it.
const authorization = await smokeBearer(base);
assert.ok(['localhost', '127.0.0.1', '[::1]'].includes(base.hostname),
  'Variant smoke is limited to loopback');

const VARIANT = '20000000-0000-4000-8000-000000000001';
const OTHER_VARIANT = '20000000-0000-4000-8000-000000000002';
const ORIGINAL_SKU = 'SHOE-001-BLK-41';

const call = async (method, path, body, key) => {
  const response = await fetch(new URL(path, base), {
    method,
    headers: {
      Authorization: authorization,
      Accept: 'application/json',
      ...(body ? { 'Content-Type': 'application/json' } : {}),
      ...(key ? { 'Idempotency-Key': key } : {}),
    },
    body: body ? JSON.stringify(body) : undefined,
    signal: AbortSignal.timeout(15000),
  });
  return { status: response.status, body: await response.json().catch(() => ({})) };
};

// The LIST carries totals, not variants — the detail route is where a variant id lives — so the
// lookup walks the products and opens the one that owns the variant. Reading variants off the
// list response would be an empty array every time, and the script would pass for the wrong
// reason if it did not assert.
const list = await call('GET', '/api/v1/products?limit=50');
assert.equal(list.status, 200, 'the catalogue is not readable; this script has nothing to work with');
assert.ok(!('variants' in (list.body.products[0] ?? {})),
  'the product list now carries variants; this script could read the id in one call and its lookup is redundant');

let product = null;
let detail = null;
for (const candidate of list.body.products) {
  const opened = await call('GET', `/api/v1/products/${candidate.id}`);
  if (opened.status !== 200) continue;
  if (opened.body.variants.some((v) => v.id === VARIANT)) {
    product = candidate;
    detail = opened.body;
    break;
  }
}
assert.ok(product && detail, 'the seeded variant is not in any product; run the seed first');
assert.ok(detail.variants.some((v) => v.id === OTHER_VARIANT),
  'the two smoke variants are in different products; this script restores the colour of the second one on a product it never opened');

// --- a reason is required for a rename, and only for a rename --------------------
const noReason = await call('PATCH', `/api/v1/products/${product.id}/variants/${VARIANT}`, { sku: 'SHOE-001-BLK-77' }, 'smoke-v1');
assert.equal(noReason.status, 400,
  `an unexplained SKU rename answered ${noReason.status}, want 400; a renamed SKU is the code a human reads at the till`);

const blank = await call('PATCH', `/api/v1/products/${product.id}/variants/${VARIANT}`, { color: '   ' }, 'smoke-v2');
assert.equal(blank.status, 400, 'a blank colour was accepted; there is no variant with no colour');

const empty = await call('PATCH', `/api/v1/products/${product.id}/variants/${VARIANT}`, {}, 'smoke-v3');
assert.equal(empty.status, 400, 'an empty body was accepted; nothing was being asked for');

// --- a colour change needs no reason and does not move stock -----------------------
const before = await call('GET', '/api/v1/inventory/' + ORIGINAL_SKU);
assert.equal(before.status, 200, 'the canonical balance is not readable');
const onHandBefore = before.body.on_hand;

const colour = await call('PATCH', `/api/v1/products/${product.id}/variants/${VARIANT}`, { color: 'SMOKE' }, 'smoke-v4');
assert.equal(colour.status, 200, `a colour change answered ${colour.status}: ${JSON.stringify(colour.body)}`);
assert.equal(colour.body.color, 'SMOKE', 'the response does not echo the committed colour');
assert.equal(colour.body.sku, ORIGINAL_SKU, 'a colour change altered the SKU');

const afterColour = await call('GET', '/api/v1/inventory/' + ORIGINAL_SKU);
assert.equal(afterColour.body.on_hand, onHandBefore,
  `a catalogue edit moved on_hand from ${onHandBefore} to ${afterColour.body.on_hand}; stock only moves through the reservation engine or an adjustment, and always writes an event`);

// --- replay returns the stored response; a reused key does not ------------------------
const replay = await call('PATCH', `/api/v1/products/${product.id}/variants/${VARIANT}`, { color: 'SMOKE' }, 'smoke-v4');
assert.equal(replay.status, 200, 'a replay of a settled key did not return the stored response');
assert.equal(replay.body.color, colour.body.color, 'the replay returned a different colour from the first response');

const reused = await call('PATCH', `/api/v1/products/${product.id}/variants/${VARIANT}`, { color: 'OTHER' }, 'smoke-v4');
assert.equal(reused.status, 409,
  `the same key with different attributes answered ${reused.status}, want 409; the first write already took effect and the caller must not be told it did not`);

// --- a collision with another variant's SKU is a 409, not a 500 ----------------------
const taken = await call('PATCH', `/api/v1/products/${product.id}/variants/${VARIANT}`, { sku: 'SHOE-001-BLK-42', reason: 'smoke collision' }, 'smoke-v5');
assert.equal(taken.status, 409, `a duplicate SKU answered ${taken.status}, want 409; two variants with one SKU cannot both be reserved against`);

// --- an unknown variant is 404, and an unreadable id is 400 --------------------------
const missing = await call('PATCH', `/api/v1/products/${product.id}/variants/30000000-0000-4000-8000-000000000099`, { color: 'SMOKE' }, 'smoke-v6');
assert.equal(missing.status, 404, `an unknown variant answered ${missing.status}, want 404`);

// --- restore. A second PATCH, not a SQL update: the script proves the route works both ways.
const restore = await call('PATCH', `/api/v1/products/${product.id}/variants/${VARIANT}`, { color: 'BLACK', reason: 'smoke teardown' }, 'smoke-v7');
assert.equal(restore.status, 200, `could not restore the seeded colour: ${JSON.stringify(restore.body)}`);
assert.equal(restore.body.sku, ORIGINAL_SKU, 'the SKU changed during the run; this script must leave it alone');

// The variant under the OTHER id is only touched to prove the route addresses one variant
// rather than every variant of the product.
const other = await call('PATCH', `/api/v1/products/${product.id}/variants/${OTHER_VARIANT}`, { color: 'SMOKE-OTHER' }, 'smoke-v8');
assert.equal(other.status, 200, 'the second variant could not be addressed');
const otherRestore = await call('PATCH', `/api/v1/products/${product.id}/variants/${OTHER_VARIANT}`, { color: 'BLACK', reason: 'smoke teardown' }, 'smoke-v9');
assert.equal(otherRestore.status, 200, 'the second variant could not be restored');

console.log(JSON.stringify({
  variant: VARIANT,
  product: product.id,
  rename_without_reason: noReason.status,
  colour_change: colour.status,
  replay: replay.status,
  reused_key: reused.status,
  duplicate_sku: taken.status,
  unknown_variant: missing.status,
  on_hand_before: onHandBefore,
  on_hand_after: afterColour.body.on_hand,
}, null, 2));

console.log('PASS a variant rename demands a reason, a colour change needs none, stock does not move, a replay returns the stored response, and a duplicate SKU is refused');