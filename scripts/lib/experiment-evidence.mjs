import { createHash } from 'node:crypto';
import { readFile } from 'node:fs/promises';
import path from 'node:path';
import { isDeepStrictEqual } from 'node:util';

export const REQUIRED_FILES = ['manifest.json', 'config.json', 'input.jsonl', 'orders.jsonl', 'summary.json'];

const sha256 = (value) => createHash('sha256').update(value).digest('hex');
const stable = (value) => {
  if (Array.isArray(value)) return value.map(stable);
  if (value && typeof value === 'object') return Object.fromEntries(Object.keys(value).sort().map((key) => [key, stable(value[key])]));
  return value;
};
const equal = (a, b) => isDeepStrictEqual(stable(a), stable(b));
const nonEmpty = (value) => value !== undefined && value !== null && value !== '';
const statusCount = (orders, statuses) => orders.filter((row) => statuses.includes(row.core_status)).length;

export async function readJSONL(file) {
  const text = await readFile(file, 'utf8');
  const rows = [];
  for (const [index, line] of text.split(/\r?\n/).entries()) {
    if (!line.trim()) continue;
    try { rows.push(JSON.parse(line)); }
    catch (error) { throw new Error(`${file}:${index + 1}: invalid JSONL: ${error.message}`); }
  }
  return rows;
}

async function readJSON(file) {
  try { return JSON.parse(await readFile(file, 'utf8')); }
  catch (error) { throw new Error(`${file}: invalid or unreadable JSON: ${error.message}`); }
}

export function inputHash(records) {
  return sha256(records.map((record) => {
    const { run_id: _runID, ...hashRecord } = record;
    return `${JSON.stringify(hashRecord)}\n`;
  }).join(''));
}

function configHash(config) {
  const cfg = {
    Scenario: config.Scenario, Seed: config.Seed, Mode: config.Mode, Rate: config.Rate,
    BurstRate: config.Mode === 'burst' ? config.BurstRate : 0,
    BurstAfterMS: config.Mode === 'burst' ? config.BurstAfter / 1e6 : 0,
    BurstDurMS: config.Mode === 'burst' ? config.BurstDuration / 1e6 : 0,
    DurationMS: config.Duration / 1e6, MaxEvents: config.MaxEvents,
    PollIntervalMS: config.PollInterval / 1e6, Weights: config.Weights ?? null,
    InitialOnHand: config.InitialOnHand, SafetyBuffer: config.SafetyBuffer,
    ShopID: '10000000-0000-4000-8000-00000000e001',
    ChannelAID: '30000000-0000-4000-8000-00000000e0a1',
    ChannelBID: '30000000-0000-4000-8000-00000000e0b1',
    LogicalStart: '2026-01-01T00:00:00Z',
  };
  const hashObject = {
    scenario: cfg.Scenario, seed: cfg.Seed, mode: cfg.Mode, rate: cfg.Rate,
    ...(cfg.Mode === 'burst' ? { burst_rate: cfg.BurstRate, burst_after_ms: cfg.BurstAfterMS, burst_duration_ms: cfg.BurstDurMS } : {}),
    duration_ms: cfg.DurationMS, max_events: cfg.MaxEvents, poll_interval_ms: cfg.PollIntervalMS,
    ...(cfg.Weights ? { allocation_weights: cfg.Weights } : {}),
    initial_on_hand: cfg.InitialOnHand, safety_buffer: cfg.SafetyBuffer,
    shop_id: cfg.ShopID, channel_a_id: cfg.ChannelAID, channel_b_id: cfg.ChannelBID,
    logical_start_at: cfg.LogicalStart,
  };
  return sha256(JSON.stringify(hashObject));
}

function invariantViolations(snapshot, label) {
  const errors = [];
  for (const [variant, balance] of Object.entries(snapshot ?? {})) {
    const prefix = `${label} ${variant}`;
    const onHand = balance.OnHand ?? balance.on_hand;
    const reserved = balance.Reserved ?? balance.reserved;
    const buffer = balance.SafetyBuffer ?? balance.safety_buffer;
    const globalATS = balance.GlobalATS ?? balance.global_ats;
    if ([onHand, reserved, buffer].some((x) => typeof x !== 'number' || x < 0)) errors.push(`${prefix}: negative or missing inventory balance`);
    if (reserved > onHand || buffer > onHand - reserved) errors.push(`${prefix}: on_hand < reserved + safety_buffer`);
    const expected = Math.max(0, onHand - reserved - buffer);
    if (typeof globalATS === 'number' && globalATS !== expected) errors.push(`${prefix}: GlobalATS ${globalATS} != ${expected}`);
  }
  return errors;
}

export function validateCounts(orders, summary) {
  const errors = [];
  const sum = (condition) => orders.filter(condition).length;
  const checks = [
    ['channel_orders', sum((r) => r.source === 'channel')], ['core_orders', sum((r) => r.source !== 'channel')],
    ['accepted_by_channel', sum((r) => r.channel_accepted === true)], ['refused_by_channel', sum((r) => r.channel_accepted === false)],
    ['core_confirmed', statusCount(orders, ['confirmed'])], ['core_rejected', statusCount(orders, ['rejected', 'insufficient_stock'])],
    ['core_quarantined', statusCount(orders, ['quarantined'])],
  ];
  for (const [field, actual] of checks) if (summary[field] !== actual) errors.push(`summary.${field}=${summary[field]} but orders.jsonl derives ${actual}`);
  const unique = new Set();
  for (const row of orders) {
    const key = `${row.sequence}`;
    if (!Number.isInteger(row.sequence)) errors.push(`order has missing or invalid sequence: ${JSON.stringify(row)}`);
    if (unique.has(key)) errors.push(`duplicate order sequence ${key}`);
    unique.add(key);
    if (!nonEmpty(row.source) || !nonEmpty(row.core_status)) errors.push(`order ${key} is missing source or Core status`);
    if (typeof row.quantity !== 'number' || row.quantity <= 0) errors.push(`order ${key} has invalid quantity`);
    if (row.oversell_quantity > 0 && row.core_status === 'confirmed') errors.push(`order ${key} reports oversell quantity despite Core confirmation`);
  }
  if (summary.channel_orders + summary.core_orders !== orders.length) errors.push(`order total mismatch: summary has ${summary.channel_orders + summary.core_orders}, file has ${orders.length}`);
  if (summary.accepted_by_channel + summary.refused_by_channel !== summary.channel_orders) errors.push('accepted_by_channel + refused_by_channel does not equal channel_orders');
  const latencies = orders.filter((r) => typeof r.latency_ms === 'number').length;
  if (summary.core_latency_ms?.count !== latencies) errors.push(`summary.core_latency_ms.count=${summary.core_latency_ms?.count} but orders derive ${latencies}`);
  const violations = invariantViolations(summary.final_core_balances, 'final_core_balances');
  errors.push(...violations);
  if (Array.isArray(summary.invariant_violations) && summary.invariant_violations.length) errors.push(...summary.invariant_violations.map((x) => `summary invariant violation: ${x}`));
  if (summary.oversell?.status === 'not_measured' && (summary.oversell.orders !== 0 || summary.oversell.units !== 0)) errors.push('oversell is not_measured but includes measured counts');
  if (summary.oversell?.status === 'measured') {
    const oversellOrders = orders.filter((row) => (row.oversell_quantity ?? 0) > 0).length;
    const oversellUnits = orders.reduce((total, row) => total + (row.oversell_quantity ?? 0), 0);
    if (summary.oversell.orders !== oversellOrders || summary.oversell.units !== oversellUnits) errors.push('measured oversell summary does not reconcile with order rows');
  }
  return errors;
}

export function validateInputRecords(inputs, manifest) {
  const errors = [];
  const sequences = new Set();
  inputs.forEach((row) => {
    if (!Number.isInteger(row.sequence)) errors.push('input record has missing or invalid sequence');
    else if (sequences.has(row.sequence)) errors.push(`duplicate input sequence ${row.sequence}`);
    else sequences.add(row.sequence);
    if (!row.payload || !nonEmpty(row.payload.event_id) || !Array.isArray(row.payload.lines) || !row.payload.lines.length) errors.push(`input sequence ${row.sequence} is incomplete`);
  });
  const sorted = [...sequences].sort((a, b) => a - b);
  const first = sorted[0];
  if (sorted.some((sequence, index) => sequence !== first + index) || (first !== 0 && first !== 1)) errors.push('input sequences are not contiguous from zero or one');
  if (inputs.length) {
    const actualHash = inputHash(inputs);
    if (actualHash !== manifest.input_hash) errors.push(`input_hash mismatch: manifest=${manifest.input_hash}, computed=${actualHash}`);
  }
  return errors;
}

export async function inspectRun(dir) {
  const errors = [];
  const jsonFiles = ['manifest.json', 'config.json', 'summary.json'];
  const files = Object.fromEntries(await Promise.all(jsonFiles.map(async (name) => {
    try { return [name, await readJSON(path.join(dir, name))]; }
    catch (error) { errors.push(error.message); return [name, null]; }
  })));
  let inputs = [], orders = [];
  for (const [name, assign] of [['input.jsonl', (x) => inputs = x], ['orders.jsonl', (x) => orders = x]]) {
    try { assign(await readJSONL(path.join(dir, name))); } catch (error) { errors.push(error.message); }
  }
  let snapshots = [], channelStates = [];
  for (const [name, assign] of [['inventory-snapshots.jsonl', (x) => snapshots = x], ['channel-state.jsonl', (x) => channelStates = x]]) {
    try { assign(await readJSONL(path.join(dir, name))); }
    catch (error) { if (error.code !== 'ENOENT') errors.push(error.message); }
  }
  const { manifest, config, summary } = { manifest: files['manifest.json'], config: files['config.json'], summary: files['summary.json'] };
  if (manifest && summary && manifest.run_id !== summary.run_id) errors.push('manifest.run_id does not match summary.run_id');
  if (manifest && summary && manifest.scenario !== summary.scenario) errors.push('manifest.scenario does not match summary.scenario');
  if (manifest && config && manifest.scenario !== config.Scenario) errors.push('manifest.scenario does not match config.json');
  if (manifest && manifest.seed !== config?.Seed) errors.push('manifest.seed does not match config.json');
  if (manifest && config) {
    const actualConfigHash = configHash(config);
    if (actualConfigHash !== manifest.config_hash) errors.push(`config_hash mismatch: manifest=${manifest.config_hash}, computed=${actualConfigHash}`);
  }
  if (manifest?.scenario === 'traffic' && inputs.length === 0) errors.push('traffic run has no input events');
  if (manifest && inputs.length) {
    errors.push(...validateInputRecords(inputs, manifest));
  }
  if (summary && orders.length) errors.push(...validateCounts(orders, summary));
  if (snapshots.length) errors.push(...invariantViolations(Object.fromEntries(snapshots.map((row, index) => [`${row.variant_id ?? 'variant'}@${row.observed_at ?? index}`, row])), 'inventory-snapshot'));
  for (const row of channelStates) {
    if (typeof row.published_quantity === 'number' && typeof row.accepted_since_publish === 'number' && row.available_quantity !== row.published_quantity - row.accepted_since_publish) errors.push(`channel-state ${row.channel_code}/${row.external_sku}: available quantity does not reconcile`);
  }
  return { dir, manifest, config, summary, inputs, orders, snapshots, channelStates, errors };
}

export function compareRuns(left, right) {
  const differences = [];
  const bySequence = (rows) => new Map(rows.map((row) => [row.sequence, row]));
  const a = bySequence(left.orders), b = bySequence(right.orders);
  const fields = ['channel_accepted', 'core_status', 'core_reason'];
  const schedulingFields = ['channel_published', 'channel_available_before'];
  for (const sequence of [...new Set([...a.keys(), ...b.keys()])].sort((x, y) => x - y)) {
    const x = a.get(sequence), y = b.get(sequence);
    if (!x || !y) { differences.push({ sequence, type: 'missing_order', left: x ?? null, right: y ?? null }); continue; }
    const changed = fields.filter((field) => !equal(x[field] ?? null, y[field] ?? null));
    const schedulingChanged = schedulingFields.filter((field) => !equal(x[field] ?? null, y[field] ?? null));
    if (changed.length || schedulingChanged.length) {
      const schedulingExplainable = schedulingChanged.length > 0 && changed.length > 0 &&
        x.channel_code === y.channel_code && x.variant_id === y.variant_id;
      differences.push({ sequence, type: schedulingExplainable ? 'scheduling_variance' : changed.length ? 'decision_difference' : 'publication_state_difference', changed_fields: [...changed, ...schedulingChanged], left: x, right: y });
    }
  }
  const logicalInput = (records) => records.map(({ sequence, seed, scheduled_offset_ms, generator_version, payload }) => ({ sequence, seed, scheduled_offset_ms, generator_version, payload }));
  const inputSame = equal(logicalInput(left.inputs), logicalInput(right.inputs));
  const logical = (run) => ({ config_hash: run.manifest?.config_hash, input_hash: run.manifest?.input_hash, input_count: run.inputs.length, config: run.config });
  const timingNoise = {
    started_at: [left.manifest?.started_at ?? null, right.manifest?.started_at ?? null],
    finished_at: [left.manifest?.finished_at ?? null, right.manifest?.finished_at ?? null],
    duration_seconds: [left.summary?.duration_seconds ?? null, right.summary?.duration_seconds ?? null],
    poll_steps: [left.summary?.poll_steps ?? null, right.summary?.poll_steps ?? null],
    core_latency_ms: [left.summary?.core_latency_ms ?? null, right.summary?.core_latency_ms ?? null],
  };
  return {
    schema_version: 'task2-reproducibility/v1',
    runs: [left.dir, right.dir],
    reproducible_input: inputSame && left.manifest?.input_hash === right.manifest?.input_hash,
    input_equal: inputSame,
    logical_identity: [logical(left), logical(right)],
    counts: [left.summary, right.summary].map((s) => ({ input_events: s?.channel_orders + s?.core_orders, channel_orders: s?.channel_orders, accepted: s?.accepted_by_channel, refused: s?.refused_by_channel, core_confirmed: s?.core_confirmed, core_rejected: s?.core_rejected })),
    decision_differences: differences,
    timing_noise: timingNoise,
    validation_errors: [left.errors, right.errors].flat(),
    valid: left.errors.length === 0 && right.errors.length === 0,
    reproducibility_pass: left.errors.length === 0 && right.errors.length === 0 && inputSame && left.manifest?.input_hash === right.manifest?.input_hash && left.manifest?.config_hash === right.manifest?.config_hash,
  };
}

export function classifyFixture(sourceKind, row, priorFailures = []) {
  if (sourceKind === 'polling') {
    if (row.status === 'failed') return { event_type: 'simulated_transport_failure', label: 'fault', label_method: 'explicit source status=failed and source error field' };
    if (row.status === 'succeeded') {
      const recovered = priorFailures.some((failure) => failure.channel_code === row.channel_code && failure.snapshot_version === row.snapshot_version);
      return recovered
        ? { event_type: 'sync_recovered_after_failure', label: 'recovery', label_method: 'succeeded attempt matches a prior failed channel and snapshot_version' }
        : { event_type: 'sync_success', label: 'normal', label_method: 'explicit source status=succeeded' };
    }
    if (row.status === 'skipped') return { event_type: 'snapshot_skipped_superseded', label: 'non_fault', label_method: 'explicit skipped status; source error says snapshot superseded before publish' };
    return { event_type: 'sync_status_unclassified', label: 'unknown', label_method: 'source status has no configured rule' };
  }
  if (sourceKind === 'order') {
    if (row.channel_accepted === true && row.core_status === 'insufficient_stock') return { event_type: 'channel_accepted_core_rejected_insufficient_stock', label: 'stale_inventory_conflict', label_method: 'channel accepted and Core status explicitly reports insufficient_stock; evidence-level conflict, not negative Core stock' };
    if (row.core_status === 'confirmed') return { event_type: 'order_confirmed', label: 'normal_activity_no_error', label_method: 'explicit Core status=confirmed' };
    if (row.channel_accepted === false) return { event_type: 'channel_refused_order', label: 'normal_activity_no_error', label_method: 'explicit channel_accepted=false; no Core submission' };
    return { event_type: 'order_outcome_unclassified', label: 'unknown', label_method: 'no explicit status rule matched' };
  }
  return { event_type: 'event_unclassified', label: 'unknown', label_method: 'source kind has no configured rule' };
}

export function toFixture(run, sourceFile, sourceKind, row, index, priorFailures = []) {
  const label = classifyFixture(sourceKind, row, priorFailures);
  const sourceId = row.id ?? row.sequence ?? index + 1;
  const fixture = {
    schema_version: 'sync-health-fixture/v1', run_id: run.manifest.run_id,
    scenario: run.manifest.scenario, seed: run.manifest.seed, commit: run.manifest.commit,
    config_hash: run.manifest.config_hash, input_hash: run.manifest.input_hash,
    simulated_only: run.manifest.simulated_only === true,
    source: { file: sourceFile, record_id: sourceId, record_index: index },
    event_type: label.event_type, label: label.label, label_method: label.label_method,
  };
  for (const key of ['channel_code', 'channel_accepted', 'channel_published', 'channel_available_before', 'snapshot_version', 'status', 'core_status', 'core_reason', 'error', 'quantity', 'oversell_quantity', 'started_at', 'finished_at', 'accepted_at', 'core_decided_at']) if (row[key] !== undefined) fixture[key] = row[key];
  if (row.status === 'failed') { fixture.error_code = 'simulated_transport_failure'; fixture.error_category = 'transport'; }
  if (row.latency_ms !== undefined && row.latency_ms !== null) {
    fixture.latency_ms = row.latency_ms;
    fixture.latency_kind = sourceKind === 'polling' ? 'sync' : 'core_order_processing';
  }
  if (row.target_quantity !== undefined) fixture.target_quantity = row.target_quantity;
  if (row.pushed_quantity !== undefined) fixture.pushed_quantity = row.pushed_quantity;
  if (row.reported_quantity !== undefined) fixture.reported_quantity = row.reported_quantity;
  return fixture;
}

export function sourceRecordID(file, row, index) { return row.id ?? row.sequence ?? index + 1; }

export function serializeFixtures(fixtures) { return `${fixtures.map((row) => JSON.stringify(row)).join('\n')}\n`; }

export function assertNoInputHashLeakage(groups) {
  const owners = new Map();
  for (const group of groups) {
    for (const hash of group.input_hashes ?? []) {
      const prior = owners.get(hash);
      if (prior && prior !== group.split) throw new Error(`input_hash ${hash} appears in both ${prior} and ${group.split}`);
      owners.set(hash, group.split);
    }
  }
  return true;
}
