// Structural checks, not a substitute for full OpenAPI conformance validation.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
const root = new URL('../', import.meta.url);
const live = JSON.parse(readFileSync(new URL('apps/api/internal/transport/openapi.json', root), 'utf8'));
const proposed = JSON.parse(readFileSync(new URL('docs/contracts/reservations.proposed.openapi.json', root), 'utf8'));
const sellerProposed = JSON.parse(readFileSync(new URL('docs/contracts/seller-app.proposed.openapi.json', root), 'utf8'));
for (const doc of [live, proposed, sellerProposed]) {
  assert.equal(doc.openapi, '3.0.3');
  const ids = new Set();
  function resolve(value) {
    if (!value?.$ref) return value;
    assert.ok(value.$ref.startsWith('#/'));
    let target = doc;
    for (const key of value.$ref.slice(2).split('/')) target = target?.[key];
    assert.ok(target, `Unresolved ref ${value.$ref}`);
    return target;
  }
  function walk(value) {
    if (!value || typeof value !== 'object') return;
    const target = resolve(value);
    for (const child of Object.values(target)) walk(child);
  }
  walk(doc);
  for (const [path, operations] of Object.entries(doc.paths)) {
    for (const [method, operation] of Object.entries(operations)) {
      assert.ok(operation.operationId && !ids.has(operation.operationId), 'missing or duplicate operationId');
      ids.add(operation.operationId);
      assert.ok(Object.keys(operation.responses).length);
      for (const match of path.matchAll(/\{([^}]+)\}/g)) {
        assert.ok(operation.parameters?.some(parameter => {
          const resolved = resolve(parameter);
          return resolved.in === 'path' && resolved.name === match[1] && resolved.required;
        }));
      }
      if (doc === live) {
        // Keyed by `method path`, not by path alone, because a path can carry more than one
        // verb: /api/v1/orders/{orderId} serves a deployed GET and a deployed PATCH, and a
        // path-only key could not tell those apart from a hypothetical POST on the same path.
        const deployedWrites = new Set([
          'POST /api/v1/auth/login', 'POST /api/v1/auth/mobile/login', 'POST /api/v1/auth/logout',
          'POST /api/v1/inventory/reserve', 'POST /api/v1/inventory/sell',
          'POST /api/v1/inventory/release', 'POST /api/v1/inventory/cancel',
          'POST /api/v1/inventory/expire', 'POST /api/v1/inventory/adjust',
          'POST /api/v1/orders', 'PATCH /api/v1/orders/{orderId}',
          'PATCH /api/v1/products/{productId}',
          // Catalogue writes that ARE deployed. All three sit behind the ADMIN guard in
          // production and none is development-only, so they belong in this list and must keep
          // failing the assertion below if anyone adds the flag.
          //
          // POST /api/v1/products was missing while the route, the handler and the OpenAPI
          // operation (createProduct) had all shipped, which made this check fail on a
          // deployment that was in fact complete. The route is registered at
          // router.go:172 behind Authenticate + adminOnly + CSRF; a write that creates
          // catalogue rows must not be reachable by a staff session.
          'POST /api/v1/products', 'POST /api/v1/products/{productId}/variants',
          'PATCH /api/v1/products/{productId}/variants/{variantId}', 'POST /api/v1/products/import',
          'POST /api/v1/receipts', 'POST /api/v1/receipts/{receiptId}/receive', 'POST /api/v1/receipts/{receiptId}/cancel',
          'POST /api/v1/sync-events/{eventId}/retry',
        ]);
        // The simulator control surface is the one exception that REMAINS development-only:
        // cmd/server attaches the simulator outside production only, so a route that can make
        // a deployment's delivery behaviour look worse than it is never reachable from one.
        const developmentOnlyWrites = new Set([
          'POST /api/v1/channels/simulator/fault', 'POST /api/v1/channels/simulator/report',
          'POST /api/v1/channels/simulator/orders',
          'POST /api/v1/channels/simulator/orders/{eventId}/reprocess',
          'POST /api/v1/dev/order-load-runs', 'POST /api/v1/dev/order-load-runs/{runId}/stop',
        ]);
        const key = `${method.toUpperCase()} ${path}`;
        assert.ok(method === 'get' || deployedWrites.has(key) || developmentOnlyWrites.has(key), 'undeployed operation leaked into runtime contract');
        assert.equal(operation['x-development-only'], developmentOnlyWrites.has(key) ? true : undefined,
          `${key} declares the wrong x-development-only: a runtime write must not claim to be development-only after server RBAC, and a development-only route must say so`);
      }
    }
  }
}
assert.ok(live.paths['/api/v1/inventory/{sku}'].get);
assert.equal(proposed['x-status'], 'superseded-by-runtime');
assert.equal(sellerProposed['x-status'], 'proposed-partially-deployed');
assert.ok(live.paths['/api/v1/inventory/reserve']?.post);
assert.ok(live.paths['/api/v1/inventory/sell']?.post);
for (const path of ['/api/v1/inventory/release', '/api/v1/inventory/cancel', '/api/v1/inventory/expire']) assert.ok(live.paths[path]?.post);
// Positive asserts for the routes promoted in this round. Removing any of these from the
// runtime spec is a contract regression that no other check here would notice: the
// must-be-absent list below only proves the OTHER paths are still missing.
for (const path of [
  '/api/v1/auth/login', '/api/v1/auth/mobile/login', '/api/v1/auth/session', '/api/v1/auth/logout',
  '/api/v1/inventory', '/api/v1/inventory/adjust',
  '/api/v1/products', '/api/v1/products/{productId}',
  '/api/v1/reservations', '/api/v1/reservations/{reservationId}',
  '/api/v1/orders', '/api/v1/orders/{orderId}',
  '/api/v1/channels', '/api/v1/channels/{channelId}', '/api/v1/channels/{channelId}/mappings',
  '/api/v1/sync-events', '/api/v1/sync-events/{eventId}', '/api/v1/sync-jobs', '/api/v1/sync/metrics',
  '/api/v1/reports/summary', '/api/v1/products/{productId}/variants/{variantId}', '/api/v1/products/import',
  '/api/v1/channels/simulator/orders', '/api/v1/channels/simulator/orders/{eventId}/reprocess',
  '/api/v1/receipts', '/api/v1/receipts/{receiptId}', '/api/v1/receipts/{receiptId}/receive', '/api/v1/receipts/{receiptId}/cancel',
]) assert.ok(live.paths[path], `${path} is missing from the runtime contract`);
assert.ok(live.paths['/api/v1/inventory'].get);
assert.ok(live.paths['/api/v1/products'].get);
assert.ok(live.paths['/api/v1/products'].post);
assert.ok(live.paths['/api/v1/reservations'].get);
assert.ok(live.paths['/api/v1/reservations/{reservationId}'].get);
assert.ok(live.paths['/api/v1/products/{productId}'].get);
assert.ok(live.paths['/api/v1/products/{productId}'].patch);
assert.equal(live.paths['/api/v1/products/{productId}'].patch.operationId, 'transitionProduct');
assert.ok(live.paths['/api/v1/orders'].post);
assert.ok(live.paths['/api/v1/orders'].get);
assert.ok(live.paths['/api/v1/orders/{orderId}'].get);
assert.ok(live.paths['/api/v1/orders/{orderId}'].patch);
assert.equal(live.paths['/api/v1/orders/{orderId}'].patch.operationId, 'transitionOrder');
// Neither AI nor channels is on this list any more, and the reason is the same for both: what
// each serves is real, and what it cannot serve is withheld at RUNTIME rather than by leaving
// the route out.
//
// AI returns the core's own record of observed demand for every active variant. A forecast is
// present only when a provider is configured and answered; with none attached the same route
// returns ready=false and an empty forecasts array. The history is fact and the prediction is
// withheld, so there is no route to remove — and a route that existed and said so is more
// honest than a 404 a client would have to guess about.
//
// Channels is the shop's topology and the reconciliation ledger over rows the core itself
// writes. It contains NO marketplace credential and makes NO outbound call: the only adapter
// that runs refuses any channel whose environment is not 'simulated'.
//
// Both facts about deployment live in /api/v1/system instead — ai_ready, ai_available,
// channels_available, marketplace_connected — and the runtime contract test asserts the router
// and this document agree route for route.
assert.ok(sellerProposed.paths['/api/v1/products'].get);
assert.ok(sellerProposed.paths['/api/v1/inventory'].get);
assert.ok(sellerProposed.components.schemas.Error.properties.error.properties.details);
// A promoted operation must exist in the RUNTIME contract under the same operationId, or
// "deployed-by-runtime" is a claim with nothing behind it. Checking operationIds rather than
// paths is what makes this meaningful: the same route can be declared at two paths.
const promoted = [];
for (const [path, operations] of Object.entries(sellerProposed.paths)) {
  for (const [method, operation] of Object.entries(operations)) {
    if (operation['x-status'] !== 'deployed-by-runtime') continue;
    promoted.push(operation.operationId);
    const runtime = live.paths[path]?.[method];
    assert.ok(runtime, `${method.toUpperCase()} ${path} claims deployed-by-runtime but is absent from the runtime contract`);
    assert.equal(runtime.operationId, operation.operationId, `operationId drift between the two contracts at ${path}`);
  }
}
// Conversely: anything the runtime actually serves must be accounted for here. Without this,
// deleting a path from the proposed file would leave its promoted operation unlisted and the
// loop above would simply check fewer things.
for (const [path, operations] of Object.entries(live.paths)) {
  for (const [method, operation] of Object.entries(operations)) {
    // Operational routes, not seller-app surfaces: /system reports build state and
    // /openapi.json serves the spec. Neither belongs in an app read contract, and requiring
    // them there would push a build-time concern into the document a client generates from.
    if (!path.startsWith('/api/v1/') || path === '/api/v1/openapi.json' || path === '/api/v1/system' || path.startsWith('/api/v1/auth/')) continue;
    if (operation['x-development-only']) continue;
    // The single-SKU read predates this file and was always described by the runtime spec and
    // reservations.proposed.openapi.json, which supersede it. This doc is the Seller App
    // LISTING surface, so requiring the detail route here would be asking the wrong file.
    if (path === '/api/v1/inventory/{sku}' || path === '/api/v1/inventory/{sku}/ledger' || path === '/api/v1/inventory/adjust' || path.startsWith('/api/v1/receipts')) continue;
    const proposedOperation = sellerProposed.paths[path]?.[method];
    if (method !== 'get' && !proposedOperation) continue;
    if (promoted.length > 0 && proposedOperation?.['x-status'] === 'deployed-by-runtime') continue;
    assert.ok(proposedOperation,
      `${method.toUpperCase()} ${path} is served by the runtime but missing from seller-app.proposed.openapi.json`);
  }
}
// The promoted list is a lower bound on what the runtime serves, and the count is what stops
// it from quietly shrinking. 8 became 9 when the catalogue lifecycle writer shipped — it is
// the only way to take a product off the shelf without editing the database by hand — and 9
// became 19 when the shop topology, the reconciliation ledger, the reporting summary and the
// AI observation endpoints were promoted out of the proposal. The audited retry receipt and
// history routes are now promoted from runtime too.
assert.equal(promoted.length, 27, `expected 27 promoted operations, found ${promoted.length}: ${promoted.join(', ')}`);
// Money is integer minor units everywhere it crosses the contract, and the `_minor` suffix
// is what makes that checkable rather than a matter of taste: a price typed as `number` or
// `string` would let a generated client round a total in a float, which is the failure mode
// D7 exists to rule out. Scoping it to the suffix keeps stock COUNTS out of it — on_hand and
// reserved are unit counts that happen to be int64, and requiring them to talk about currency
// would just be noise.
const walkProperties = (value, where, visit) => {
  if (!value || typeof value !== 'object') return;
  if (value.properties) {
    for (const [property, definition] of Object.entries(value.properties)) visit(property, definition, where);
  }
  if (value.items) walkProperties(value.items, `${where}[]`, visit);
  // A $ref resolves to its target, so the array shape underneath is only reachable by
  // following it. Naming the ref keeps the failure message readable when a schema is
  // renamed and this stops finding it.
  if (value.$ref) walkProperties(live.components.schemas[value.$ref.split('/').pop()], where, visit);
  for (const part of value.allOf ?? []) walkProperties(part, where, visit);
};
const moneyFields = [];
for (const [name, schema] of Object.entries(live.components.schemas)) {
  walkProperties(schema, name, (property, definition, where) => {
    if (!property.endsWith('_minor')) return;
    moneyFields.push(`${where}.${property}`);
    assert.equal(definition.type, 'integer', `${where}.${property} must be an integer, not ${definition.type}`);
    assert.equal(definition.format, 'int64', `${where}.${property} must be int64`);
    assert.match(definition.description ?? '', /[Mm]inor unit/i,
      `${where}.${property} must say in its description that it is integer minor units`);
  });
}
// An empty list would pass the loop above and mean the check had nothing to check at all.
// The count is a lower bound, not an inventory: it exists so that a walker that silently
// resolves nothing fails loudly instead of passing vacuously.
assert.ok(moneyFields.length >= 4, `expected money fields in the runtime contract, found ${moneyFields.length}`);
console.log(`PASS local refs, unique operation IDs, path parameters, ${moneyFields.length} integer-money fields, and runtime/superseded/proposed API separation`);
