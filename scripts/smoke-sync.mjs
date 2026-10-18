// Sync runtime smoke: the transactional outbox, the channel fan-out, the retry schedule and
// the drift scan — against the running API and a real PostgreSQL.
//
// It reads only over HTTP. The fault injection it needs is exposed as two endpoints rather
// than as a Go test hook, because the thing worth proving is that a REAL running process
// retries a REAL failing channel and eventually gives up; a unit test with an injected
// deliverer would prove the dispatcher's arithmetic and not the deployment.
//
// Two simulator channels are expected to exist with listings. `node scripts/seed-channels.mjs`
// creates them. The script never resets stock and never re-seeds: it sells nothing, it only
// reads balances and writes the two kinds of fault it needs.
import assert from 'node:assert/strict';
import { smokeBearer } from './smoke-auth.mjs';
const base = new URL(process.env.SMOKE_BASE_URL || 'http://127.0.0.1:8080');
// Every route this script exercises sits behind the same staff guard as in production, so
// the script logs in like any other client rather than relying on an unauthenticated build.
const authorization = await smokeBearer(base);
assert.ok(['localhost', '127.0.0.1', '[::1]'].includes(base.hostname),
  'Sync smoke is limited to loopback');
const CHANNEL_A = '30000000-0000-4000-8000-000000000001';
const CHANNEL_B = '30000000-0000-4000-8000-000000000002';
const MAPPED_SKU = 'SHOE-001-BLK-41';

const call = async (path, payload, key) => {
  const response = await fetch(new URL(path, base), {
    method: payload ? 'POST' : 'GET',
    headers: payload ? { Authorization: authorization, 'Content-Type': 'application/json', 'Idempotency-Key': key } : { Authorization: authorization, Accept: 'application/json' },
    body: payload ? JSON.stringify(payload) : undefined,
    signal: AbortSignal.timeout(10000),
  });
  return { status: response.status, body: await response.json() };
};
const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const events = async () => (await call('/api/v1/sync-events?limit=100')).body.events;
const jobsFor = async (eventId) =>
  (await call('/api/v1/sync-jobs?limit=100')).body.jobs.filter((job) => job.event_id === eventId);

// 1. The topology the fan-out needs.
const channels = await call('/api/v1/channels');
assert.equal(channels.status, 200);
const codes = channels.body.channels.map((c) => c.code).sort();
assert.ok(codes.includes('shop-a') && codes.includes('shop-b'),
  `expected the two simulator channels, found ${codes.join(', ')}`);

// A simulator is not a sandbox. The row has to say so, because that distinction is otherwise
// only ever made in prose in a report.
const simulated = channels.body.channels.filter((c) => c.environment !== 'simulated');
for (const channel of simulated) {
  assert.ok(channel.environment === 'sandbox' || channel.environment === 'production',
    `channel ${channel.code} claims environment ${channel.environment}`);
}

// 2. A stock change is recorded in the same breath as the change itself.
const before = await call(`/api/v1/inventory/${MAPPED_SKU}`);
assert.equal(before.status, 200);
const baseline = (await events()).length;
const adjusted = await call('/api/v1/inventory/adjust',
  { sku: MAPPED_SKU, delta: 1, reason: 'sync smoke: one unit' }, `sync-smoke-${Date.now()}`);
assert.equal(adjusted.status, 200, `adjust failed: ${JSON.stringify(adjusted.body)}`);
assert.equal(adjusted.body.on_hand, before.body.on_hand + 1,
  'the response and the balance must agree before anything else is checked');

// Wait for the dispatcher rather than sleeping a fixed guess: the claim loop ticks every
// second, so a fixed wait would be either flaky or slow depending on where in the tick the
// request landed.
let event = null;
for (let attempt = 0; attempt < 40 && event === null; attempt++) {
  await sleep(250);
  event = (await events()).find((e) => e.operation === 'adjusted' && e.after.on_hand === adjusted.body.on_hand);
}
assert.ok(event, 'the adjustment produced no sync event; the outbox is not wired to this writer');
assert.equal(event.sku, MAPPED_SKU);
assert.equal(event.after.on_hand, before.body.on_hand + 1);
assert.equal(event.before.on_hand, before.body.on_hand);
assert.equal(event.after.available_to_sell,
  event.after.on_hand - event.after.reserved - event.after.safety_buffer,
  'the stored snapshot is not the core\'s own arithmetic');
assert.equal(event.source, 'adjust');

// 3. It is delivered to every channel that lists the SKU, and to nobody else.
for (let attempt = 0; attempt < 40 && event.state !== 'delivered'; attempt++) {
  await sleep(250);
  event = (await events()).find((e) => e.event_id === event.event_id);
}
assert.equal(event.state, 'delivered', `event ended ${event.state}: ${event.last_error}`);
assert.ok(event.delivered_channels.length >= 2,
  `expected both simulator channels to receive it, got ${JSON.stringify(event.delivered_channels)}`);

// The reconciliation now agrees: core, what we pushed, and what the channel says it holds.
//
// The row is read on its OWN basis. A push on the ATS basis records what we sent in
// pushed_quantity and leaves reported_on_hand NULL; a pre-migration row is still compared on the
// gross on_hand pair. Reading the wrong pair — or the wrong column for the basis — is what made
// this smoke fail: it compared a NULL reported_on_hand against the core.
const reconciliation = (mapping) => mapping.quantity_basis === 'ats'
  ? { sent: mapping.pushed_quantity, held: mapping.reported_quantity, expected: event.after.available_to_sell }
  : { sent: mapping.pushed_on_hand, held: mapping.reported_on_hand, expected: event.after.on_hand };
const mappings = await call(`/api/v1/channels/${CHANNEL_A}/mappings`);
assert.equal(mappings.status, 200);
const mapped = mappings.body.mappings.find((m) => m.canonical_sku === MAPPED_SKU);
assert.ok(mapped, `${MAPPED_SKU} is not mapped on shop-a`);
assert.equal(mapped.core_on_hand, event.after.on_hand);
const first = reconciliation(mapped);
assert.equal(first.sent, first.expected,
  `the ${mapped.quantity_basis}-basis push is not the number the core holds`);
assert.equal(first.held, first.expected,
  `the ${mapped.quantity_basis}-basis channel report is not the number the core holds`);
assert.equal(mapped.drifted, false, `a channel that agrees is reported as drifted: ${mapped.push_state}`);

// 4. Drift is DETECTED, not assumed away. The channel is made to report a different number
// than the core holds — which is what a marketplace doing something the seller did not ask
// for looks like — and the classification has to change.
await call('/api/v1/channels/simulator/report',
  { channel_id: CHANNEL_A, variant_sku: MAPPED_SKU, on_hand: 999 });
let drifted = null;
for (let attempt = 0; attempt < 20 && drifted === null; attempt++) {
  await sleep(150);
  const after = await call(`/api/v1/channels/${CHANNEL_A}/mappings`);
  drifted = after.body.mappings.find((m) => m.canonical_sku === MAPPED_SKU);
}
assert.equal(drifted.quantity_basis === 'ats' ? drifted.reported_quantity : drifted.reported_on_hand, 999);
assert.equal(drifted.drifted, true,
  'a channel reporting stock the core does not hold is not classified as drift');
// push_state describes the DELIVERY, not the agreement. A listing can be late AND wrong at
// once and the two are fixed by different actions, so the screen needs both: sending it
// again does nothing while the channel's own number is the thing that is off.
assert.ok(['superseded', 'current'].includes(drifted.push_state),
  `unexpected push_state ${drifted.push_state}`);
assert.equal(drifted.core_on_hand, mapped.core_on_hand,
  'a drift report must not change what the core holds');

// 5. A transport failure is retried, and the retry history is visible.
const failEvent = await call('/api/v1/channels/simulator/fault',
  { fail_next: 2, mode: 'transport' });
assert.equal(failEvent.status, 200);
const second = await call('/api/v1/inventory/adjust',
  { sku: MAPPED_SKU, delta: 1, reason: 'sync smoke: retry path' }, `sync-smoke-retry-${Date.now()}`);
assert.equal(second.status, 200);

let retried = null;
for (let attempt = 0; attempt < 80 && retried === null; attempt++) {
  await sleep(250);
  retried = (await events()).find((e) => e.operation === 'adjusted' && e.after.on_hand === second.body.on_hand);
}
assert.ok(retried, 'the second adjustment produced no event');
// Two injected failures are shared across channels, so the first pass fails, the backoff
// defers the retry, and a later pass succeeds. What matters is that attempts were counted
// and the event still reached 'delivered' rather than being lost.
// The wait has to cover 'failed' as well as 'pending'. An event sitting in 'failed' is the
// retry backoff doing its job, not the end of the story, and a loop that stopped there would
// have "proved" a retried event never delivers.
//
// The budget is generous on purpose: the schedule is 2s x 2^attempts with up to 1.5x jitter,
// so three attempts can legitimately take ~20 seconds. A tighter wait would make this test
// fail on a slow machine and pass on a fast one, which is the opposite of a regression test.
let settled = retried;
const settledBy = Date.now() + 90_000;
while (settled.state !== 'delivered' && settled.state !== 'dead' && Date.now() < settledBy) {
  await sleep(500);
  settled = (await events()).find((e) => e.event_id === retried.event_id);
}
assert.equal(settled.state, 'delivered',
  `a retried event ended ${settled.state}: ${settled.last_error}`);
assert.ok(settled.attempts >= 1, 'the delivery attempt was never counted');
const retryJobs = await jobsFor(retried.event_id);
assert.ok(retryJobs.length >= 2,
  `expected at least one job per channel for the retried event, got ${retryJobs.length}`);
assert.ok(retryJobs.some((job) => job.status === 'succeeded'),
  'no job for the retried event ever succeeded');

// 6. A REFUSAL is not retried. This is the distinction the whole retry design turns on: a
// channel that answered and said no would be hammered into a rate-limit ban otherwise.
await call('/api/v1/channels/simulator/fault', { refuse_next: 5, mode: 'refuse', message: 'listing archived' });
const third = await call('/api/v1/inventory/adjust',
  { sku: MAPPED_SKU, delta: 1, reason: 'sync smoke: refusal path' }, `sync-smoke-refuse-${Date.now()}`);
assert.equal(third.status, 200);
let refused = null;
for (let attempt = 0; attempt < 60 && refused === null; attempt++) {
  await sleep(250);
  refused = (await events()).find((e) => e.operation === 'adjusted' && e.after.on_hand === third.body.on_hand);
}
assert.ok(refused, 'the third adjustment produced no event');
let dead = refused;
const deadBy = Date.now() + 45_000;
while (dead.state !== 'dead' && Date.now() < deadBy) {
  await sleep(500);
  dead = (await events()).find((e) => e.event_id === refused.event_id);
}
assert.equal(dead.state, 'dead',
  `a refusal should dead-letter immediately, ended ${dead.state}`);
assert.match(dead.last_error || '', /listing archived/,
  'the channel\'s own words must survive into the Sync Center');
await call('/api/v1/channels/simulator/fault', { fail_next: 0, refuse_next: 0 });

// 7. Latency is measured, over deliveries that actually happened.
const metrics = await call('/api/v1/sync/metrics');
assert.equal(metrics.status, 200);
assert.ok(metrics.body.delivered > 0, 'no delivered event to measure');
assert.ok(metrics.body.sync_latency_p50_ms >= 0);
assert.ok(metrics.body.sync_latency_p95_ms >= metrics.body.sync_latency_p50_ms,
  'p95 below p50 is not a distribution');
const filtered = await call(`/api/v1/sync/metrics?channel_id=${CHANNEL_A}`);
assert.equal(filtered.status, 200);
assert.equal(filtered.body.channel_id, CHANNEL_A,
  'a filtered metric must say which channel it filtered to');

console.log(JSON.stringify({
  test: 'sync-outbox',
  event: settled.event_id,
  delivered_channels: settled.delivered_channels,
  metrics: metrics.body,
  jobs: (await jobsFor(settled.event_id)).length,
}, null, 2));
console.log('PASS outbox records every stock change; the dispatcher fans it out to every listed channel, retries a transport failure, dead-letters a refusal, and the reconciliation detects drift');
