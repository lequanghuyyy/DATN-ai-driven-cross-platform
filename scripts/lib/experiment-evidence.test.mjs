import test from 'node:test';
import assert from 'node:assert/strict';
import { mkdtemp, rm, writeFile } from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import {
  assertNoInputHashLeakage, classifyFixture, compareRuns, inputHash, readJSONL, serializeFixtures, toFixture, validateCounts, validateInputRecords,
} from './experiment-evidence.mjs';

const input = (sequence = 0, eventID = `event-${sequence}`) => ({ sequence, seed: 42, payload: { event_id: eventID, lines: [{ quantity: 1 }] } });
const summary = {
  channel_orders: 1, core_orders: 0, accepted_by_channel: 1, refused_by_channel: 0,
  core_confirmed: 0, core_rejected: 1, core_quarantined: 0, core_latency_ms: { count: 1 },
  final_core_balances: { v1: { OnHand: 0, Reserved: 0, SafetyBuffer: 0, GlobalATS: 0 } }, invariant_violations: null,
  oversell: { status: 'not_measured', orders: 0, units: 0 },
};
const order = (overrides = {}) => ({ sequence: 0, source: 'channel', quantity: 1, channel_accepted: true, core_status: 'insufficient_stock', core_reason: 'no stock', latency_ms: 12, ...overrides });
const run = (orders = [order()], inputs = [input()], overrides = {}) => ({
  dir: 'run', manifest: { run_id: 'r1', input_hash: 'h', config_hash: 'c', started_at: 't1' }, config: {}, inputs, orders,
  summary: { ...summary, ...overrides }, errors: [],
});

test('validates identical input records and detects changed logical content', () => {
  assert.deepEqual(validateInputRecords([input()], { input_hash: inputHash([input()]) }), []);
  assert.equal(validateInputRecords([input()], { input_hash: 'unused' }).some((x) => x.includes('incomplete')), false);
  const same = compareRuns(run(), run());
  assert.equal(same.input_equal, true);
  assert.equal(compareRuns(run(), run([order()], [input(0, 'changed')])).input_equal, false);
});

test('reports malformed JSONL and duplicate or discontinuous sequence numbers', async () => {
  const dir = await mkdtemp(path.join(os.tmpdir(), 'task2-jsonl-'));
  const file = path.join(dir, 'broken.jsonl');
  try {
    await writeFile(file, '{bad json}\n');
    await assert.rejects(readJSONL(file), /invalid JSONL/);
  } finally { await rm(dir, { recursive: true, force: true }); }
  assert.match(validateInputRecords([input(), input()], { input_hash: 'x' }).join('\n'), /duplicate input sequence/);
  assert.match(validateInputRecords([input(2)], { input_hash: 'x' }).join('\n'), /not contiguous/);
});

test('detects mismatched counts and Core inventory invariants', () => {
  const badSummary = { ...summary, accepted_by_channel: 2, final_core_balances: { v1: { OnHand: -1, Reserved: 0, SafetyBuffer: 0, GlobalATS: 0 } } };
  const errors = validateCounts([order()], badSummary).join('\n');
  assert.match(errors, /accepted_by_channel/);
  assert.match(errors, /negative or missing inventory balance/);
});

test('reports scheduling-linked decision differences with evidence from both runs', () => {
  const left = run([order({ channel_available_before: 1, core_status: 'confirmed', core_reason: '' })]);
  const right = run([order({ channel_available_before: 0, channel_accepted: false, core_status: 'not_submitted', core_reason: '' })]);
  const report = compareRuns(left, right);
  assert.equal(report.decision_differences[0].type, 'scheduling_variance');
  assert.ok(report.decision_differences[0].left);
  assert.ok(report.decision_differences[0].right);
});

test('classifies failure, recovery, skipped snapshot and stale inventory conflict explicitly', () => {
  const failure = { id: 9, channel_code: 'exp-shop-a', snapshot_version: 4, status: 'failed', error: 'simulated transport failure' };
  const prior = [failure];
  assert.equal(classifyFixture('polling', failure).label, 'fault');
  assert.equal(classifyFixture('polling', { channel_code: 'exp-shop-a', snapshot_version: 4, status: 'succeeded' }, prior).label, 'recovery');
  assert.equal(classifyFixture('polling', { status: 'skipped', error: 'snapshot was superseded before publish' }).label, 'non_fault');
  assert.equal(classifyFixture('order', order()).label, 'stale_inventory_conflict');
});

test('leaves missing latency absent and keeps sync latency separate from Core order latency', () => {
  const metadata = { manifest: { run_id: 'r', scenario: 'traffic', seed: 42, commit: 'c', config_hash: 'cfg', input_hash: 'in', simulated_only: true } };
  const missing = toFixture(metadata, 'polling-attempts.jsonl', 'polling', { status: 'skipped' }, 0);
  const sync = toFixture(metadata, 'polling-attempts.jsonl', 'polling', { status: 'succeeded', latency_ms: 5 }, 0);
  const core = toFixture(metadata, 'orders.jsonl', 'order', { core_status: 'confirmed', latency_ms: 6 }, 0);
  assert.equal('latency_ms' in missing, false);
  assert.equal(sync.latency_kind, 'sync');
  assert.equal(core.latency_kind, 'core_order_processing');
});

test('blocks identical input hashes from development and final evaluation', () => {
  assert.throws(() => assertNoInputHashLeakage([{ split: 'development', input_hashes: ['same'] }, { split: 'final_evaluation', input_hashes: ['same'] }]), /appears in both/);
  assert.equal(assertNoInputHashLeakage([{ split: 'development', input_hashes: ['same'] }, { split: 'development', input_hashes: ['same'] }]), true);
});

test('fixture conversion is deterministic for the same source record', () => {
  const metadata = { manifest: { run_id: 'r', scenario: 'traffic', seed: 42, commit: 'c', config_hash: 'cfg', input_hash: 'in', simulated_only: true } };
  const source = { status: 'succeeded', channel_code: 'exp-shop-a', snapshot_version: 4, latency_ms: 5 };
  const first = toFixture(metadata, 'polling-attempts.jsonl', 'polling', source, 0);
  const second = toFixture(metadata, 'polling-attempts.jsonl', 'polling', source, 0);
  assert.equal(serializeFixtures([first]), serializeFixtures([second]));
});
