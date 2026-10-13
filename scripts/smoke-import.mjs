// CSV catalogue import smoke: dry run, whole-file rejection, draft-only landing, and the
// guarantee that an import creates no stock.
//
// It writes to the API under a unique master SKU prefix and removes nothing afterwards — the
// rows stay as 'draft' because that is the correct resting state for imported data, and a
// catalogue that can be reproduced is worth more than one that has been scrubbed for tidiness.
// Re-running is safe: the same file is then all "unchanged".
import assert from 'node:assert/strict';
import { smokeBearer } from './smoke-auth.mjs';

const base = new URL(process.env.SMOKE_BASE_URL || 'http://127.0.0.1:8080');
const authorization = await smokeBearer(base);
assert.ok(['localhost', '127.0.0.1', '[::1]'].includes(base.hostname),
  'Import smoke is limited to loopback');

// A short random suffix so two runs never collide on the SKU unique index.
const suffix = Math.random().toString(36).slice(2, 7).toUpperCase();
const MASTER = `SMOKE${suffix}`;
const header = 'master_sku,variant_sku,name,category,brand,color,size,currency\n';
const file = header +
  `${MASTER},${MASTER}-41,Smoke Running Shoe,FOOTWEAR,Northline,BLACK,41,VND\n` +
  `${MASTER},${MASTER}-42,Smoke Running Shoe,FOOTWEAR,Northline,BLACK,42,VND\n`;

const upload = async (body, dryRun) => {
  const response = await fetch(new URL(`/api/v1/products/import?dry_run=${dryRun}`, base), {
    method: 'POST',
    headers: { Authorization: authorization, 'Content-Type': 'text/csv', Accept: 'application/json' },
    body,
    signal: AbortSignal.timeout(20000),
  });
  return { status: response.status, body: await response.json().catch(() => ({})) };
};

// --- the dry run writes nothing -------------------------------------------------------
const productsBefore = await fetch(new URL('/api/v1/products?limit=100', base), { headers: { Authorization: authorization, Accept: 'application/json' }, signal: AbortSignal.timeout(15000) })
  .then((r) => r.json());

const preview = await upload(file, true);
assert.equal(preview.status, 200, `dry run answered ${preview.status}: ${JSON.stringify(preview.body)}`);
assert.equal(preview.body.dry_run, true, 'dry_run was not honoured');
// One product, two colourways. Line 1 creates the product (and its variant with it); line 2
// attaches a colourway to a product this file already accounted for. Reporting two products
// would be the dry run disagreeing with its own commit.
assert.equal(preview.body.created, 1, 'one product with two colourways is ONE product, not two');
assert.equal(preview.body.attached, 1, `attached = ${preview.body.attached}, want the second colourway`);
assert.equal(preview.body.rejected, 0, `dry run rejected: ${JSON.stringify(preview.body.problems)}`);
assert.ok(preview.body.batch_id, 'the dry run returned no batch id to quote when reporting the failure');

const afterPreview = await fetch(new URL('/api/v1/products?limit=100', base), { headers: { Authorization: authorization, Accept: 'application/json' }, signal: AbortSignal.timeout(15000) })
  .then((r) => r.json());
assert.equal(afterPreview.products.length, productsBefore.products.length,
  'the dry run changed the catalogue');

// --- one bad line rejects the whole file -----------------------------------------------
const broken = header +
  `${MASTER}-X,${MASTER}-43,Fine,FOOTWEAR,Northline,BLACK,43,VND\n` +
  `${MASTER}-Y,,Missing SKU,FOOTWEAR,Northline,BLACK,44,VND\n`;
const rejected = await upload(broken, false);
assert.equal(rejected.status, 400, `a file with an empty SKU answered ${rejected.status}, want 400`);
assert.ok(/line 3/i.test(rejected.body?.error?.message ?? ''),
  `the refusal does not name the offending line: ${JSON.stringify(rejected.body)}`);

// The good line above it must NOT have been written. A half-applied file is the outcome this
// route refuses to produce.
const afterReject = await fetch(new URL('/api/v1/products?limit=100', base), { headers: { Authorization: authorization, Accept: 'application/json' }, signal: AbortSignal.timeout(15000) })
  .then((r) => r.json());
assert.equal(afterReject.products.length, productsBefore.products.length,
  'a rejected file still wrote a product; the file is supposed to be all-or-nothing');

// --- commit ------------------------------------------------------------------------------
const committed = await upload(file, false);
assert.equal(committed.status, 200, `commit answered ${committed.status}: ${JSON.stringify(committed.body)}`);
assert.equal(committed.body.created, 1, 'commit did not create the product');
// The dry run and the commit must agree line for line, or the review it offers is worthless.
assert.equal(committed.body.created, preview.body.created, 'the commit created a different count than the dry run promised');
assert.equal(committed.body.attached, preview.body.attached, 'the commit attached a different count than the dry run promised');
assert.equal(committed.body.attached, 1, 'commit did not attach the second colourway');

const list = await fetch(new URL('/api/v1/products?limit=100', base), { headers: { Authorization: authorization, Accept: 'application/json' }, signal: AbortSignal.timeout(15000) })
  .then((r) => r.json());
const created = list.products.find((p) => p.master_sku === MASTER);
assert.ok(created, 'the committed product is not in the catalogue');
// The single most important property of this route: a spreadsheet must never put a sellable
// product on the shelf that nobody reviewed.
assert.equal(created.status, 'draft', `the imported product landed as '${created.status}', want 'draft'`);
assert.equal(created.variant_count, 2, `the product has ${created.variant_count} variants, want 2`);

// --- an import invents no stock ---------------------------------------------------------
// A balance row would make the variant reservable, and no event would exist for a stock
// movement that never happened.
assert.equal(created.on_hand, 0, `the imported product reports on_hand=${created.on_hand}; an import is not a stock count`);
assert.equal(created.reserved, 0, 'the imported product reports reserved stock');

// --- re-running the same file is safe -----------------------------------------------------
const rerun = await upload(file, false);
assert.equal(rerun.status, 200, 're-running the same file failed');
assert.equal(rerun.body.created, 0, 're-running created a second product');
assert.equal(rerun.body.attached, 0, 're-running attached more variants');
assert.equal(rerun.body.unchanged, 2, `unchanged = ${rerun.body.unchanged}, want 2`);

console.log(JSON.stringify({
  master_sku: MASTER,
  dry_run: { created: preview.body.created, attached: preview.body.attached, rejected: preview.body.rejected },
  rejected_file_status: rejected.status,
  commit: { created: committed.body.created, attached: committed.body.attached },
  landed_status: created.status,
  on_hand_after_import: created.on_hand,
  rerun_unchanged: rerun.body.unchanged,
}, null, 2));

console.log('PASS a dry run predicts without writing, one bad line rejects the whole file, imported products land in draft with no stock, and re-running is safe');
