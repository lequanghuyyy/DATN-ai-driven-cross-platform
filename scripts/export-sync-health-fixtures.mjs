#!/usr/bin/env node
import { createHash } from 'node:crypto';
import { mkdir, readFile, writeFile } from 'node:fs/promises';
import path from 'node:path';
import { assertNoInputHashLeakage, inspectRun, readJSONL, serializeFixtures, sourceRecordID, toFixture } from './lib/experiment-evidence.mjs';

function usage() { console.error('Usage: node scripts/export-sync-health-fixtures.mjs --out <directory> <run-directory>...'); }
const args = process.argv.slice(2);
const outAt = args.indexOf('--out');
if (outAt < 0 || !args[outAt + 1]) { usage(); process.exit(2); }
const outDir = path.resolve(args[outAt + 1]);
args.splice(outAt, 2);
if (!args.length) { usage(); process.exit(2); }

const runs = [];
for (const sourceDir of args.map((value) => path.resolve(value))) {
  const run = await inspectRun(sourceDir);
  if (run.errors.length) throw new Error(`${sourceDir} failed evidence validation:\n${run.errors.join('\n')}`);
  const attemptsPath = path.join(sourceDir, 'polling-attempts.jsonl');
  let attempts = [];
  try { attempts = await readJSONL(attemptsPath); } catch (error) { if (error.code !== 'ENOENT') throw error; }
  const failures = attempts.filter((row) => row.status === 'failed');
  for (const [index, row] of attempts.entries()) runs.push({ run, file: 'polling-attempts.jsonl', kind: 'polling', row, index, failures });
  for (const [index, row] of run.orders.entries()) runs.push({ run, file: 'orders.jsonl', kind: 'order', row, index });
}
runs.sort((a, b) => a.run.manifest.run_id.localeCompare(b.run.manifest.run_id) || a.file.localeCompare(b.file) || sourceRecordID(a.file, a.row, a.index) - sourceRecordID(b.file, b.row, b.index));
const fixtures = runs.map(({ run, file, kind, row, index, failures }) => toFixture(run, file, kind, row, index, failures));
const duplicateInputGroups = new Map();
for (const run of [...new Map(runs.map((x) => [x.run.manifest.run_id, x.run])).values()]) {
  const group = duplicateInputGroups.get(run.manifest.input_hash) ?? [];
  group.push(run.manifest.run_id);
  duplicateInputGroups.set(run.manifest.input_hash, group);
}
const sourceRecords = [];
for (const sourceDir of args.map((value) => path.resolve(value))) {
  const run = await inspectRun(sourceDir);
  const files = {};
  for (const name of ['manifest.json', 'config.json', 'input.jsonl', 'orders.jsonl', 'polling-attempts.jsonl', 'inventory-snapshots.jsonl', 'channel-state.jsonl', 'summary.json']) {
    try { files[name] = createHash('sha256').update(await readFile(path.join(sourceDir, name))).digest('hex'); }
    catch (error) { if (error.code !== 'ENOENT') throw error; }
  }
  sourceRecords.push({ run_id: run.manifest.run_id, path: path.relative(process.cwd(), sourceDir).replaceAll('\\', '/'), scenario: run.manifest.scenario, seed: run.manifest.seed, commit: run.manifest.commit, config_hash: run.manifest.config_hash, input_hash: run.manifest.input_hash, files });
}
assertNoInputHashLeakage([
  { split: 'development', input_hashes: sourceRecords.map((record) => record.input_hash) },
  { split: 'final_evaluation', input_hashes: [] },
]);
const manifest = {
  schema_version: 'sync-health-dataset-manifest/v1', dataset_id: 'task2-development-fixtures',
  split: 'development', permitted_use: ['tests', 'research', 'development'],
  prohibited_use: ['final_evaluation'], final_evaluation: { status: 'not_created', reason: 'No independent final-evaluation run is included in the supplied evidence.' },
  leakage_policy: 'Keep runs grouped by input_hash; do not split records or equivalent inputs across development and final evaluation. Group linked failure and recovery events together.',
  duplicate_input_groups: Object.fromEntries([...duplicateInputGroups].filter(([, group]) => group.length > 1)),
  fixture_file: 'sync-health-fixtures.jsonl', fixture_count: fixtures.length, sources: sourceRecords,
};
await mkdir(outDir, { recursive: true });
await writeFile(path.join(outDir, 'sync-health-fixtures.jsonl'), serializeFixtures(fixtures));
await writeFile(path.join(outDir, 'dataset-manifest.json'), `${JSON.stringify(manifest, null, 2)}\n`);
console.log(`Exported ${fixtures.length} source-linked fixture rows to ${outDir}`);
console.log(`Final evaluation: ${manifest.final_evaluation.status}; duplicate development input-hash groups: ${Object.keys(manifest.duplicate_input_groups).length}`);
