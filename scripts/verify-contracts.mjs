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
        const deployedWritePaths = new Set(['/api/v1/inventory/reserve', '/api/v1/inventory/sell', '/api/v1/inventory/release', '/api/v1/inventory/cancel', '/api/v1/inventory/expire']);
        assert.ok(method === 'get' || (method === 'post' && deployedWritePaths.has(path)), 'undeployed operation leaked into runtime contract');
      }
    }
  }
}
assert.ok(live.paths['/api/v1/inventory/{sku}'].get);
assert.equal(proposed['x-status'], 'superseded-by-runtime');
assert.equal(sellerProposed['x-status'], 'proposed-not-deployed');
assert.ok(live.paths['/api/v1/inventory/reserve']?.post);
assert.ok(live.paths['/api/v1/inventory/sell']?.post);
for (const path of ['/api/v1/inventory/release', '/api/v1/inventory/cancel', '/api/v1/inventory/expire']) assert.ok(live.paths[path]?.post);
for (const path of ['/api/v1/products', '/api/v1/orders', '/api/v1/channels', '/api/v1/ai/recommendations']) assert.equal(live.paths[path], undefined);
assert.ok(sellerProposed.paths['/api/v1/products'].get);
assert.ok(sellerProposed.paths['/api/v1/inventory'].get);
assert.ok(sellerProposed.components.schemas.Error.properties.error.properties.details);
console.log('PASS local refs, unique operation IDs, path parameters and runtime/superseded/proposed API separation');
