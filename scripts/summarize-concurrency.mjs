// Summarize actual raw test logs. Missing evidence fails, rather than assuming PASS.
import assert from 'node:assert/strict';
import { readFileSync, writeFileSync } from 'node:fs';
import { resolve } from 'node:path';
const dir = process.env.EVIDENCE_DIR || 'evidence';
function check(name, expectedRaces, expectedRollbacks) {
  const text = readFileSync(resolve(dir, name), 'utf8');
  assert.ok(!/--- FAIL:|^FAIL\s/m.test(text), `${name}: test failure`);
  const races = text.split('\n').filter(line => line.includes('LAST_UNIT round='));
  const rollbacks = text.split('\n').filter(line => line.includes('ROLLBACK deferred_commit='));
  assert.equal(races.length, expectedRaces, `${name}: race count`);
  assert.equal(rollbacks.length, expectedRollbacks, `${name}: rollback count`);
  for (const line of races) {
    const pids = line.match(/pid_a=(\d+) pid_b=(\d+)/);
    assert.ok(pids && pids[1] !== pids[2], 'independent PostgreSQL sessions required');
    assert.match(line, /blocked=2 status_a=(200 status_b=409|409 status_b=200)/);
    assert.match(line, /reserved=1 ats=0 reservations=1 commands=1/);
  }
  for (const line of rollbacks) {
    assert.match(line, /observed_b_waits_for_a=true status_a=503 status_b=200 failed_key_absent=true final_h=0 final_r=0 final_ats=0/);
  }
  return { lastUnitRaces: races.length, rollbackRaces: rollbacks.length, passesIncludingSubtests: (text.match(/--- PASS:/g) || []).length };
}
const summary = {
  commit: process.env.GITHUB_SHA || 'local-unidentified',
  generatedAt: new Date().toISOString(),
  allGoTests: check('go-tests.txt', 50, 2),
  repeatedContention: check('concurrency-repeat.txt', 250, 10),
  scope: 'Two HTTP servers, two distinct PostgreSQL backend PIDs, real simultaneous lock waits. Not a marketplace oversell benchmark.',
};
writeFileSync(resolve(dir, 'concurrency-summary.json'), JSON.stringify(summary, null, 2) + '\n');
console.log(JSON.stringify(summary, null, 2));
