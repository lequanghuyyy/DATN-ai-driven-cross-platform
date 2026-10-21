#!/usr/bin/env node
import { mkdir, writeFile } from 'node:fs/promises';
import path from 'node:path';
import { compareRuns, inspectRun } from './lib/experiment-evidence.mjs';

function usage() {
  console.error('Usage: node scripts/verify-experiment-runs.mjs <run-directory-1> <run-directory-2> [--out <directory>]');
}

const args = process.argv.slice(2);
let out = 'evidence/experiments/task2-reports';
const outAt = args.indexOf('--out');
if (outAt >= 0) { out = args[outAt + 1]; args.splice(outAt, 2); }
if (args.length !== 2 || !args.every((arg) => arg)) { usage(); process.exit(2); }

const left = await inspectRun(path.resolve(args[0]));
const right = await inspectRun(path.resolve(args[1]));
const report = compareRuns(left, right);
report.config_hash_match = left.manifest?.config_hash === right.manifest?.config_hash;
report.input_hash_match = left.manifest?.input_hash === right.manifest?.input_hash;
report.count_differences = report.counts[0] && report.counts[1]
  ? Object.fromEntries(['input_events', 'channel_orders', 'accepted', 'refused', 'core_confirmed', 'core_rejected'].filter((key) => report.counts[0][key] !== report.counts[1][key]).map((key) => [key, [report.counts[0][key], report.counts[1][key]]])) : {};
const markdown = [
  '# Experiment reproducibility report', '',
  `- Valid evidence: **${report.valid ? 'yes' : 'no'}**`,
  `- Reproducibility criteria: **${report.reproducibility_pass ? 'pass' : 'fail'}**`,
  `- Same logical input: **${report.reproducible_input ? 'yes' : 'no'}**`,
  `- Config hash match: **${report.config_hash_match ? 'yes' : 'no'}**`,
  `- Input hash match: **${report.input_hash_match ? 'yes' : 'no'}**`,
  '', '## Counts', '',
  '| Run | Events | Channel accepted | Channel refused | Core confirmed | Core rejected |', '| --- | ---: | ---: | ---: | ---: | ---: |',
  ...report.counts.map((x, i) => `| ${path.basename(report.runs[i])} | ${x.input_events ?? 'n/a'} | ${x.accepted ?? 'n/a'} | ${x.refused ?? 'n/a'} | ${x.core_confirmed ?? 'n/a'} | ${x.core_rejected ?? 'n/a'} |`),
  '', '## Hashes', '',
  '| Run | Config hash | Input hash |', '| --- | --- | --- |',
  ...report.logical_identity.map((x, i) => `| ${path.basename(report.runs[i])} | ${x.config_hash ?? 'missing'} | ${x.input_hash ?? 'missing'} |`),
  '', '## Decision and publication differences', '',
  `- Decision or scheduling-linked decision differences: ${report.decision_differences.filter((x) => x.type !== 'publication_state_difference').length}`,
  `- Publication state differences without changed decisions: ${report.decision_differences.filter((x) => x.type === 'publication_state_difference').length}`,
  ...(report.decision_differences.some((x) => x.type !== 'publication_state_difference') ? ['', '### Decision differences'] : []),
  ...report.decision_differences.filter((x) => x.type !== 'publication_state_difference').slice(0, 10).map((x) => `- Sequence ${x.sequence} (${x.type}): ${x.changed_fields?.join(', ') ?? 'record missing'}\n  - Run 1: ${JSON.stringify(x.left)}\n  - Run 2: ${JSON.stringify(x.right)}`),
  ...(report.decision_differences.filter((x) => x.type !== 'publication_state_difference').length > 10 ? [`- … ${report.decision_differences.filter((x) => x.type !== 'publication_state_difference').length - 10} more decision differences are in the JSON report.`] : []),
  ...(report.decision_differences.some((x) => x.type === 'publication_state_difference') ? ['', '### Publication-only examples (first 5)'] : []),
  ...report.decision_differences.filter((x) => x.type === 'publication_state_difference').slice(0, 5).map((x) => `- Sequence ${x.sequence}: ${x.changed_fields?.join(', ')}; Run 1 ${JSON.stringify({ channel_published: x.left?.channel_published, channel_available_before: x.left?.channel_available_before })}; Run 2 ${JSON.stringify({ channel_published: x.right?.channel_published, channel_available_before: x.right?.channel_available_before })}`),
  '', '## Timing and scheduling noise', '',
  'Execution timestamps, elapsed duration, polling steps and Core latency are reported as measurements. Timing values are not used to claim deterministic order decisions.', '',
  '```json', JSON.stringify(report.timing_noise, null, 2), '```',
  '', '## Validation errors', '',
  ...(report.validation_errors.length ? report.validation_errors.map((x) => `- ${x}`) : ['- None.']), '',
].join('\n');
await mkdir(path.resolve(out), { recursive: true });
await writeFile(path.join(path.resolve(out), 'reproducibility.json'), `${JSON.stringify(report, null, 2)}\n`);
await writeFile(path.join(path.resolve(out), 'reproducibility.md'), markdown);
console.log(markdown);
console.log(`Reports written to ${path.resolve(out)}`);
if (!report.valid || !report.reproducibility_pass) process.exit(1);
