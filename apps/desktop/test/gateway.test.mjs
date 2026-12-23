import assert from 'node:assert/strict';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import http from 'node:http';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { after, before, test } from 'node:test';
import { startGateway } from '../src/gateway.mjs';
import { DEFAULT_API, loadApiOrigin, parseApiOrigin, saveApiOrigin } from '../src/settings.mjs';

const dir = mkdtempSync(join(tmpdir(), 'octoflow-'));
const root = join(dir, 'renderer');
let api; let target; let gateway; let seen;

before(async () => {
  mkdirSync(join(root, 'assets'), { recursive: true });
  writeFileSync(join(root, 'index.html'), 'APP');
  writeFileSync(join(root, 'assets', 'a.js'), 'JS');
  writeFileSync(join(dir, 'secret.txt'), 'SECRET');
  api = http.createServer((req, res) => {
    seen = req.headers;
    if (req.url === '/api/stream') { res.writeHead(200, { 'Content-Type': 'text/event-stream' }); return void res.write('data: 1\n\n'); }
    res.setHeader('Set-Cookie', 'sid=1; Path=/; HttpOnly; Secure; SameSite=Lax');
    req.pipe(res);
  });
  await new Promise(done => api.listen(0, '127.0.0.1', done));
  target = `http://127.0.0.1:${api.address().port}`;
  gateway = await startGateway({ root, getTarget: () => target, port: 0 });
});
after(() => { gateway.close(); api.closeAllConnections(); api.close(); rmSync(dir, { recursive: true, force: true }); });

const raw = (path, headers = {}) => new Promise((done, reject) => {
  const url = new URL(gateway.origin);
  http.get({ host: url.hostname, port: url.port, path, headers }, res => {
    let body = ''; res.on('data', chunk => { body += chunk; }).on('end', () => done({ status: res.statusCode, body }));
  }).on('error', reject);
});

test('serves assets and falls back to index.html for app routes', async () => {
  assert.equal((await raw('/assets/a.js')).body, 'JS');
  assert.equal((await raw('/orders/1')).body, 'APP');
  assert.equal((await raw('/assets/missing.js')).status, 404);
});
test('never leaves the renderer folder', async () => {
  for (const path of ['/../secret.txt', '/%2e%2e/secret.txt', '/..%5csecret.txt', '/..%2fsecret.txt']) {
    assert.doesNotMatch((await raw(path)).body, /SECRET/);
  }
});
test('forwards API calls as same-origin and keeps the cookie HttpOnly', async () => {
  const reply = await fetch(`${gateway.origin}/api/echo`, { method: 'POST', body: 'hello', headers: { Origin: gateway.origin } });
  assert.equal(await reply.text(), 'hello');
  assert.equal(seen.origin, target);
  assert.equal(reply.headers.get('set-cookie'), 'sid=1; Path=/; HttpOnly; SameSite=Lax');
});
test('rejects foreign origins and foreign hosts', async () => {
  assert.equal((await raw('/api/echo', { Origin: 'https://evil.example' })).status, 403);
  assert.equal((await raw('/', { Host: 'evil.example' })).status, 421);
});
test('streams server-sent events without buffering', { timeout: 5000 }, async () => {
  const reader = (await fetch(`${gateway.origin}/api/stream`)).body.getReader();
  assert.match(new TextDecoder().decode((await reader.read()).value), /data: 1/);
  await reader.cancel();
});
test('reports an unreachable API', async () => {
  const good = target; target = 'http://127.0.0.1:1';
  try { assert.equal((await raw('/api/x')).status, 502); } finally { target = good; }
});
test('server address must be HTTPS unless it is this computer', () => {
  assert.equal(parseApiOrigin(' https://api.example.com/ '), 'https://api.example.com');
  assert.equal(parseApiOrigin('http://localhost:8080'), 'http://localhost:8080');
  for (const bad of ['http://192.168.1.5:8080', 'https://a.b/path', 'https://u:p@a.b', 'file:///x', 'abc']) assert.throws(() => parseApiOrigin(bad));
  const file = join(dir, 'settings.json');
  assert.equal(loadApiOrigin(file), DEFAULT_API);
  saveApiOrigin(file, 'https://shop.example');
  assert.equal(loadApiOrigin(file), 'https://shop.example');
});
