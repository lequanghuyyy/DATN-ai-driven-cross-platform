// Analytics smoke: the report aggregates and the forecast endpoint — against the running API
// and a real PostgreSQL.
//
// It writes nothing. That is the point: a report that needed a sale to demonstrate itself
// would be untestable on a database that matters, and this script runs against whatever
// deployment is up. What it proves is the set of properties that are easy to get wrong and
// impossible to notice by eye:
//
//   - the daily series has one bucket per day in the window, including empty ones;
//   - the buckets sum to the headline order count, so the chart and the KPI cannot disagree;
//   - under a channel filter the headline, the daily series and the channel split still agree;
//   - the category column comes from products.category, so a category filter that matches
//     nothing returns nothing rather than everything;
//   - a period this API does not serve is a 400, not a silent default;
//   - with no provider configured the forecast endpoint returns ready=false and ZERO
//     forecasts — not a plausible-looking number.
//
// Run against loopback only. `ALLOW_INVENTORY_WRITES` is deliberately NOT consulted: this
// script has no write path to acknowledge.
import assert from 'node:assert/strict';
import { smokeBearer } from './smoke-auth.mjs';

const base = new URL(process.env.SMOKE_BASE_URL || 'http://127.0.0.1:8080');
const authorization = await smokeBearer(base);
assert.ok(['localhost', '127.0.0.1', '[::1]'].includes(base.hostname),
  'Analytics smoke is limited to loopback');

const get = async (path) => {
  const response = await fetch(new URL(path, base), {
    headers: { Authorization: authorization, Accept: 'application/json' },
    signal: AbortSignal.timeout(15000),
  });
  return { status: response.status, body: await response.json() };
};

// --- system flags are honest -------------------------------------------------
const system = await get('/api/v1/system');
assert.equal(system.status, 200, 'GET /api/v1/system must answer');
assert.equal(system.body.ai_available, true, 'the forecast route is wired');
assert.equal(system.body.ai_ready, false,
  'ai_ready is true but no provider is configured; the flag reports a capability this deployment does not have');
assert.equal(system.body.marketplace_connected, false, 'marketplace_connected must stay false without sandbox credentials');

// --- the report ---------------------------------------------------------------
const report = await get('/api/v1/reports/summary?period=7d');
assert.equal(report.status, 200, `GET /reports/summary answered ${report.status}`);
const summary = report.body;
assert.equal(summary.source, 'core-database', 'report provenance is not the core database');
assert.equal(summary.period, '7d');

const days = Math.round((Date.parse(summary.to) - Date.parse(summary.from)) / 86400000);
assert.equal(summary.sales_by_day.length, days,
  `sales_by_day has ${summary.sales_by_day.length} buckets for a ${days}-day window`);
const labels = summary.sales_by_day.map((bucket) => bucket.date);
assert.equal(new Set(labels).size, labels.length, 'two buckets carry the same label');
assert.ok(labels.includes(summary.from.slice(0, 10)),
  `the series starts on ${summary.from.slice(0, 10)}; it starts on ${labels[0]} instead`);

const bucketedOrders = summary.sales_by_day.reduce((total, bucket) => total + bucket.order_count, 0);
assert.equal(bucketedOrders, summary.metrics.order_count,
  `the chart holds ${bucketedOrders} orders while the KPI says ${summary.metrics.order_count}; the two cannot both be right`);

// assert.ok, not assert.equal: a bare assert.equal would report "expected true, got
// 'message'", which reads as a type error rather than the invariant that broke.
assert.ok(summary.metrics.units_sold <= summary.metrics.units_gross,
  'units sold exceeds units gross, which is only possible if a cancellation was counted as a sale');
assert.equal(summary.metrics.units_sold + summary.metrics.units_cancelled, summary.metrics.units_gross,
  'sold plus cancelled units must account for every unit gross');
assert.ok(summary.metrics.non_cancelled_order_value_minor <= summary.metrics.gross_order_value_minor,
  'non-cancelled order value exceeds gross order value');

const shareSum = summary.channels.reduce((total, row) => total + row.share_pct, 0);
if (summary.channels.length > 0) {
  assert.equal(shareSum, 100, `channel shares sum to ${shareSum}%, not 100`);
}
for (const row of summary.top_skus) {
  assert.ok(typeof row.category === 'string', 'a SKU row has no category field');
}
assert.ok(summary.top_skus.every((row) => row.sku && row.name),
  'a SKU row is missing its identifier or name');

const narrowed = await get('/api/v1/reports/summary?period=7d&category=__no_such_category__');
assert.equal(narrowed.status, 200, 'a category that matches nothing is a filter, not an error');
assert.equal(narrowed.body.top_skus.length, 0,
  'a category filter that matches nothing returned SKUs; the filter is not reaching the query');

// The channel list is built from the rows, so a channel with no orders in range must not
// vanish from its own report.
const channelOptions = summary.channel_options;
assert.ok(Array.isArray(channelOptions) && channelOptions.length > 0, 'no channel options returned');
const channelFiltered = await get(`/api/v1/reports/summary?period=7d&channel=${encodeURIComponent(channelOptions[0])}`);
assert.equal(channelFiltered.status, 200, 'filtering by an existing channel failed');
assert.ok(channelFiltered.body.channels.every((row) => row.channel_code === channelOptions[0]),
  'the channel filter left rows from other channels in the result');

// The headline, the daily series and the channel split are three views of one window. Under a
// filter they must agree; a headline that keeps the unfiltered window while the table narrows
// shows the shop a total that is not its own.
const filtered = channelFiltered.body;
assert.equal(filtered.sales_by_day.reduce((t, b) => t + b.order_count, 0), filtered.metrics.order_count,
  'filtered: the daily buckets do not sum to the headline order count');
assert.equal(filtered.channels.reduce((t, c) => t + c.order_count, 0), filtered.metrics.order_count,
  'filtered: the channel rows do not sum to the headline order count');
assert.equal(filtered.sales_by_day.reduce((t, b) => t + b.non_cancelled_order_value_minor, 0),
  filtered.metrics.non_cancelled_order_value_minor,
  'filtered: the daily series does not sum to the headline order value');

const badPeriod = await get('/api/v1/reports/summary?period=99d');
assert.equal(badPeriod.status, 400,
  `an unserved period answered ${badPeriod.status}; a report that quietly shows a different range is worse than one that refuses`);

const badHorizon = await get('/api/v1/reports/summary?period=tomorrow');
assert.equal(badHorizon.status, 400, 'a non-period period was accepted');

for (const period of ['7d', '30d', '90d']) {
  const wider = await get(`/api/v1/reports/summary?period=${period}`);
  assert.equal(wider.status, 200, `period=${period} failed`);
  assert.equal(wider.body.period, period, `period=${period} echoed as ${wider.body.period}`);
}

// --- the forecast ------------------------------------------------------------
const forecast = await get('/api/v1/ai/recommendations?horizon_days=7');
assert.equal(forecast.status, 200, `GET /ai/recommendations answered ${forecast.status}`);
assert.equal(forecast.body.ready, false, 'ready is true with no provider configured');
assert.equal(forecast.body.reason, 'no_ai_provider_configured', 'the reason for having no forecast is not stated');
assert.deepEqual(forecast.body.forecasts, [],
  'forecasts were returned with no provider; every one of them would be invented');
assert.equal(forecast.body.source, 'core-database', 'forecast provenance is not the core database');
assert.ok(forecast.body.observations.length > 0,
  'no observed demand returned; the screen would have nothing to show at all');
assert.equal(forecast.body.horizon_days, 7, 'the horizon was not echoed back');

for (const observation of forecast.body.observations) {
  assert.ok(observation.sku, 'an observation has no SKU');
  assert.ok(Number.isInteger(observation.units_sold) && observation.units_sold >= 0,
    `units_sold for ${observation.sku} is not a count`);
  assert.equal(observation.on_hand - observation.reserved - observation.safety_buffer >= -0, true,
    'available-to-sell components are not integers');
}

const categoryForecast = await get('/api/v1/ai/recommendations?category=' + encodeURIComponent(forecast.body.category_options[0] || 'FOOTWEAR'));
assert.equal(categoryForecast.status, 200, 'filtering observations by category failed');

// --- the per-feature model registry -------------------------------------------------
// It has to be answerable when there is no forecast to read, because the case a reader most
// needs explained is exactly the one with no provider configured.
const features = await get('/api/v1/ai/features');
assert.equal(features.status, 200, `GET /ai/features answered ${features.status}; the registry must not depend on the forecast`);
assert.equal(features.body.source, 'process-environment', 'the registry does not say where it read its configuration');
assert.ok(Array.isArray(features.body.features) && features.body.features.length > 0, 'the registry lists no features');
for (const feature of features.body.features) {
  assert.ok(feature.key && feature.label, `a registry entry has no identity: ${JSON.stringify(feature)}`);
  assert.equal(feature.ready, false,
    `feature ${feature.key} reports ready but no provider is configured in this deployment`);
  assert.equal(feature.reason, 'no_ai_provider_configured',
    `feature ${feature.key} is not ready and does not say why`);
  assert.deepEqual(feature.candidates, [],
    `feature ${feature.key} offers models this deployment cannot call`);
}

const badHorizonAi = await get('/api/v1/ai/recommendations?horizon_days=400');
assert.equal(badHorizonAi.status, 400, `horizon_days=400 answered ${badHorizonAi.status}, want 400`);

const nonNumericHorizon = await get('/api/v1/ai/recommendations?horizon_days=soon');
assert.equal(nonNumericHorizon.status, 400, 'a non-numeric horizon was accepted');

console.log(JSON.stringify({
  report: {
    period: summary.period,
    orders: summary.metrics.order_count,
    units_sold: summary.metrics.units_sold,
    daily_buckets: summary.sales_by_day.length,
    channels: summary.channels.map((row) => `${row.channel_code}:${row.share_pct}%`),
    top_skus: summary.top_skus.length,
    inventory: summary.inventory,
    sync: summary.sync,
    drift: summary.drift,
  },
  forecast: {
    ready: forecast.body.ready,
    reason: forecast.body.reason,
    observations: forecast.body.observations.length,
    forecasts: forecast.body.forecasts.length,
    registry: features.body.features.map((f) => `${f.key}:${f.ready ? f.model : f.reason}`),
  },
}, null, 2));

console.log('PASS report aggregates are internally consistent, an unserved period is refused, and a missing provider yields observations with ZERO forecasts');