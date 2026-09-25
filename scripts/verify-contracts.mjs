// Structural checks, not a substitute for full OpenAPI conformance validation.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
const root = new URL('../', import.meta.url);
const live = JSON.parse(readFileSync(new URL('apps/api/internal/transport/openapi.json', root), 'utf8'));
const proposed = JSON.parse(readFileSync(new URL('docs/contracts/reservations.proposed.openapi.json', root), 'utf8'));
for (const doc of [live, proposed]) {
  assert.equal(doc.openapi, '3.0.3');
  const ids = new Set();
  function walk(value) {
    if (!value || typeof value !== 'object') return;
    if (value.$ref) {
      assert.ok(value.$ref.startsWith('#/'));
      let target = doc;
      for (const key of value.$ref.slice(2).split('/')) target = target?.[key];
      assert.ok(target, `Unresolved ref ${value.$ref}`);
    }
    for (const child of Object.values(value)) walk(child);
  }
  walk(doc);
  for (const [path, operations] of Object.entries(doc.paths)) {
    for (const [method, operation] of Object.entries(operations)) {
      assert.ok(operation.operationId && !ids.has(operation.operationId), 'missing or duplicate operationId');
      ids.add(operation.operationId);
      assert.ok(Object.keys(operation.responses).length);
      for (const match of path.matchAll(/\{([^}]+)\}/g)) assert.ok(operation.parameters?.some(p => p.in === 'path' && p.name === match[1] && p.required));
      if (doc === live && method === 'post') assert.ok(['/api/v1/inventory/reserve','/api/v1/inventory/sell'].includes(path), 'unimplemented write leaked into live contract');
    }
  }
}
assert.ok(live.paths['/api/v1/inventory/{sku}'].get);
assert.equal(proposed['x-status'], 'proposed-not-deployed');
for (const path of ['/api/v1/inventory/reserve', '/api/v1/inventory/sell']) {
  assert.ok(live.paths[path].post);
  assert.ok(live.paths[path].post.parameters.some(p => p.name === 'Idempotency-Key' && p.required));
}
for (const path of Object.keys(proposed.paths)) assert.equal(live.paths[path], undefined, 'future lifecycle endpoint advertised as deployed');
console.log('PASS local refs, unique operation IDs, path parameters and deployed/proposed API separation');
