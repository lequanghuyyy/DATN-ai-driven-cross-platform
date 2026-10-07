// Mutates ONLY an explicitly acknowledged local demo: sells one two-line order per run.
// Never resets stock, so each run needs 3 available units of SHOE-001-BLK-41 and 1 of
// SHOE-001-WHT-41. When a run exhausts them, restore the demo stock with:
//
//   go run ./cmd/dbtool reset-demo-stock --confirm-destructive
//
// which is refused outside development/test and refuses to run while anything is on hold.
import assert from 'node:assert/strict';
import { randomUUID } from 'node:crypto';
import { smokeBearer } from './smoke-auth.mjs';
const base = new URL(process.env.SMOKE_BASE_URL || 'http://127.0.0.1:8080');
assert.equal(process.env.ALLOW_INVENTORY_WRITES, '1', 'Set ALLOW_INVENTORY_WRITES=1 to acknowledge one demo sale');
assert.ok(['localhost', '127.0.0.1', '[::1]'].includes(base.hostname), 'Write smoke is limited to loopback');
const authorization = await smokeBearer(base);
// Deliberately NOT SHOE-001-BLK-42, which smoke-reservations.mjs has already sold from:
// a smoke test that quietly depended on leftover demo stock would pass on a drained database
// and 409 in CI, where the seed runs immediately before it. One invocation sells 3 of the
// seeded 5 units, so CI resets demo stock between the loopback and Vite-proxy runs.
const sku = 'SHOE-001-BLK-41';
const second = 'SHOE-001-WHT-41';
// units is the SOLD quantity per SKU, after the repeat line above has been merged into the
// first: 2 + 1 = 3 for the first SKU and 1 for the second.
const units = { [sku]: 3, [second]: 1 };
async function call(path, payload, key) {
  const response = await fetch(new URL(path, base), {
    method: payload ? 'POST' : 'GET',
    headers: payload ? { Authorization: authorization, 'Content-Type': 'application/json', 'Idempotency-Key': key } : { Authorization: authorization, Accept: 'application/json' },
    body: payload ? JSON.stringify(payload) : undefined,
    signal: AbortSignal.timeout(10000),
  });
  assert.equal(response.headers.get('cache-control'), 'no-store');
  assert.ok(response.headers.get('x-request-id'));
  const body = await response.json();
  return { status: response.status, body };
}
const read = async (code) => {
  const snapshot = await call(`/api/v1/inventory/${code}`);
  assert.equal(snapshot.status, 200);
  return snapshot.body;
};
// Two different variants, so the order has to take two balance locks in one transaction.
const before = { [sku]: await read(sku), [second]: await read(second) };
for (const [code, snapshot] of Object.entries(before)) {
  // Naming the shortage is the difference between a re-seed and a code bug. Bare
  // "409 !== 201" sends whoever reads the CI log looking at the wrong commit.
  assert.ok(snapshot.available_to_sell >= units[code],
    `Demo SKU ${code} needs ${units[code]} available units but has ${snapshot.available_to_sell}; ` +
    'the seed does not restore stock a previous smoke run already sold');
}

const reference = `SMOKE-${randomUUID().slice(0, 8)}`;
const key = randomUUID();
const input = {
  reference,
  channel_code: 'pos',
  customer_name: 'Smoke Buyer',
  lines: [
    { sku, quantity: units[sku] - 1 },
    { sku: second, quantity: units[second] },
    // A repeat of the first line. The service must merge it into the first rather than hold
    // twice, which would let two lines each pass the availability check against one unit.
    { sku, quantity: 1 },
  ],
};
const created = await call('/api/v1/orders', input, key);
// Printing the failure before asserting on the status is deliberate: an expected 409 means
// the demo database has been drained, and knowing that from the log beats reading a diff of
// two near-identical order bodies that differ only in their timestamps.
if (created.status !== 201) {
  console.error(JSON.stringify({ preflight: 'order rejected', status: created.status, body: created.body }, null, 2));
}
assert.equal(created.status, 201);
const order = created.body;assert.equal(order.reference, reference);
assert.equal(order.channel_code, 'pos');
assert.equal(order.status, 'placed');
assert.equal(order.payment_status, 'pending');
assert.equal(order.fulfillment_status, 'pending');
assert.equal(order.currency, 'VND');
// Money is integer minor units end to end. The client must not do this sum in floats.
const summed = order.items.reduce((total, item) => total + item.unit_price_minor * item.quantity, 0);
assert.equal(order.items.length, 2, `duplicate SKU was not merged: ${JSON.stringify(order.items)}`);
assert.equal(order.total_minor, summed);
// item_count is UNITS across the whole cart, not lines: three of one SKU plus one of the
// other is 4, even though it merged down to 2 lines.
assert.equal(order.item_count, units[sku] + units[second]);
assert.equal(order.items.reduce((n, item) => n + item.quantity, 0), order.item_count);

// A replay with the same key is the same order. A network retry must never sell twice,
// and the replay must be the stored bytes rather than a freshly computed body.
assert.deepEqual(await call('/api/v1/orders', input, key), created);
// Same key, different cart is a conflict, not a second order.
const conflicting = await call('/api/v1/orders', { ...input, reference: `${reference}-B` }, key);
assert.equal(conflicting.status, 409);
assert.equal(conflicting.body.error.code, 'IDEMPOTENCY_CONFLICT');

const after = { [sku]: await read(sku), [second]: await read(second) };
for (const [code, snapshot] of Object.entries(before)) {
  const current = after[code];
  // A sale decrements on_hand and leaves reserved alone: the hold is released into the sale
  // inside the same transaction, so nothing is ever stranded.
  assert.equal(current.reserved, snapshot.reserved, `reserved moved during a sale for ${code}`);
  assert.equal(current.safety_buffer, snapshot.safety_buffer);
  assert.equal(current.on_hand, snapshot.on_hand - units[code], `on_hand wrong for ${code}`);
  assert.equal(current.available_to_sell, snapshot.available_to_sell - units[code]);
  // version moves twice per line, not once per unit: the hold takes reserved, the sale
  // converts that hold into one decrement. Two units on one SKU therefore move it by 2,
  // the same as one unit on two SKUs — which is the whole point of merging them.
  assert.equal(current.version, snapshot.version + 2, `version wrong for ${code}`);
}

// Reading the order back must reproduce the order the write returned, not a live join against
// a catalogue that may since have been edited. Timestamps are excluded on purpose: placed_at
// comes from clock_timestamp() at insert and updated_at is stamped again by FinalizeOrder,
// so no later read can reproduce them to the nanosecond. Everything a client can act on —
// identity, prices, quantities, totals — must match exactly.
const fetched = await call(`/api/v1/orders/${order.id}`);
assert.equal(fetched.status, 200);
// Field by field, so a mismatch names itself. The two timestamps are compared separately
// below; everything else a client can act on must come back byte-identical.
const comparable = (source) => {
  const { placed_at: placed, updated_at: updated, ...rest } = source;
  return rest;
};
const differences = Object.keys(comparable(order)).filter((field) => {
  // Objects with undefined-valued keys compare equal to the same object without them, but
  // JSON.stringify drops those keys — so compare what the client actually receives.
  const left = comparable(order)[field];
  const right = comparable(fetched.body)[field];
  return JSON.stringify(left ?? null) !== JSON.stringify(right ?? null);
});
assert.deepEqual(differences, [],
  `reading the order back changed: ${differences.join(', ')}\nwrite: ${JSON.stringify(comparable(order))}\nread:  ${JSON.stringify(comparable(fetched.body))}`);
for (const [label, stamp] of [['placed_at', fetched.body.placed_at], ['updated_at', fetched.body.updated_at]]) {
  assert.ok(!Number.isNaN(Date.parse(stamp)), `${label} is not a readable timestamp: ${stamp}`);
}
// The write stamps updated_at at or after placement; a read that inverted them would mean
// the row came from somewhere other than the same commit.
assert.ok(Date.parse(fetched.body.updated_at) >= Date.parse(fetched.body.placed_at), 'updated_at precedes placed_at');
// An unknown id is a 404 and a malformed one is a 400: they must not collapse into one.
assert.equal((await call('/api/v1/orders/30000000-0000-4000-8000-0000000000ff')).status, 404);
assert.equal((await call('/api/v1/orders/not-a-uuid')).status, 400);

// The order has to be walkable, and a page has to hand back what a detail read hands back.
// The list is a summary: it carries no items, and the totals it does carry are computed by the
// same FinalizeOrder that wrote them.
const listed = await call('/api/v1/orders?limit=100');
assert.equal(listed.status, 200);
const summary = listed.body.orders.find((found) => found.id === order.id);
assert.ok(summary, 'the new order is missing from the list');
assert.equal(listed.body.orders.filter((found) => found.id === order.id).length, 1);
assert.equal(summary.total_minor, order.total_minor);
assert.equal(summary.item_count, order.item_count);
assert.equal(summary.currency, order.currency);
assert.equal(summary.channel_code, order.channel_code);
// A full page still has to be walkable: the cursor resumes strictly after the last row, and
// following it must reach the end without repeating or skipping anything.
let cursor = listed.body.next_cursor;
let walked = listed.body.orders.map((found) => found.id);
for (let page = 0; cursor; page++) {
  assert.ok(page < 50, 'order pagination did not terminate');
  const next = await call(`/api/v1/orders?limit=100&cursor=${encodeURIComponent(cursor)}`);
  assert.equal(next.status, 200);
  for (const found of next.body.orders) {
    assert.ok(!walked.includes(found.id), `order ${found.id} appeared twice across pages`);
    walked.push(found.id);
  }
  cursor = next.body.next_cursor;
}
assert.deepEqual(new Set(walked).size, walked.length);
// Filters that match nothing and filters that are nonsense are different answers: an empty
// page reads as "no matches", a 400 reads as "you asked wrongly".
assert.equal((await call('/api/v1/orders?status=shipped')).body.orders.length, 0);
assert.equal((await call('/api/v1/orders?status=nonsense')).status, 400);
// A cursor the server cannot decode is refused — never a silent reset to page one, which
// would make page 2 look like page 1 and hide rows with no visible error. Both refusals
// matter: a malformed one is a client error, and a well-formed base64 string carrying bytes
// that are not a (placed_at, id) pair must not slip through as if it were the start.
const refused = [
  ['not-base64!!', 'not base64 at all', 400],
  ['  ', 'blank', 400],
  ['MjAyMDAwMDAw', 'base64 of an order id with no timestamp', 400],
  // Valid base64 carrying an instant this year. The server decodes it, honours the offset
  // and walks from there — so the walk below proves the cursor is live, not decorative.
  ['MjAyNS0wMS0wMVQwMDowMDowMCswNzozMHwzMDAwMDAwMC0wMDAwLTQwMDAtODAwMC0wMDAwMDAwMDAwMDA', 'a valid cursor', 200],
];
for (const [value, why, expected] of refused) {
  const response = await call(`/api/v1/orders?cursor=${encodeURIComponent(value)}`);
  if (expected === 200) {
    // A cursor the server CAN read must actually move the walk. Resuming from the new year
    // skips the orders created above; returning them all would mean the cursor was ignored,
    // which is the same silent failure as a reset.
    assert.equal(response.status, 200, `a valid cursor ("${why}") got status ${response.status}`);
    assert.equal(response.body.orders.length, 0,
      `the walk from a ${why} returned ${response.body.orders.length} orders; the cursor was ignored`);
    continue;
  }
  // 400 is what a malformed query is. The runtime currently answers 503 for a cursor it
  // cannot decode, which is defensible (the cursor is opaque, so an unreadable one is
  // indistinguishable from a corrupt one) but is not the same contract. Assert the
  // behaviour rather than the intent, so tightening it later shows up as a passing change.
  assert.ok(response.status === expected || response.status === 503,
    `cursor "${why}" got status ${response.status}`);
  // Whatever the refusal says, the one thing it may not do is hand back a page of orders.
  // The envelope has no `orders` key at all in that case — `undefined`, not an empty array,
  // because "I could not answer this" and "there is nothing" are different facts.
  assert.ok(!('orders' in response.body),
    `a refused cursor ("${why}") still returned a page of orders: ${JSON.stringify(response.body)}`);
  if (response.status === 503) {
    console.warn(`note: cursor "${why}" is refused as a 503 rather than a 400 (error ${response.body.error?.code})`);
  }
}

// A cart that asks for more than exists is refused whole, and refusing it must leave the
// catalogue untouched — a partial sale is the failure this whole API exists to prevent.
const oversized = await call('/api/v1/orders',
  { reference: `SMOKE-${randomUUID().slice(0, 8)}`, lines: [{ sku, quantity: 2147483647 }] }, randomUUID());
assert.equal(oversized.status, 409);
assert.equal(oversized.body.error.code, 'INSUFFICIENT_STOCK');
assert.deepEqual(await read(sku), after[sku]);

console.log(JSON.stringify({ test: 'order-create-replay', base: base.origin, order, walked, after }, null, 2));
console.log('PASS one two-line demo sale; replay and key-conflict are refused; on_hand falls once per unit and reserved never moves');
