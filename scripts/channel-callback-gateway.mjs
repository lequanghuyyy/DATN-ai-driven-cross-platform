import http from 'node:http';
import assert from 'node:assert/strict';

const allowed = (method, path) =>
  (method === 'POST' && /^\/api\/v1\/webhooks\/(?:shopify|lazada|woocommerce(?:\/[0-9a-f-]{36})?)$/.test(path)) ||
  (method === 'GET' && /^\/api\/v1\/integrations\/(?:lazada|ebay)\/oauth\/callback$/.test(path)) ||
  (method === 'GET' && /^\/api\/v1\/integrations\/woocommerce\/product-media\/[0-9a-f-]{36}\/[0-9a-f-]{36}\.(?:png|jpg)$/.test(path));

function upstreamHeaders(request, path) {
  const headers = { ...request.headers };
  // Lazada uses Authorization for a webhook HMAC, not an OctoFlow login token.
  if (!(request.method === 'POST' && path === '/api/v1/webhooks/lazada' &&
    typeof headers.authorization === 'string' && /^[0-9a-f]{64}$/i.test(headers.authorization.trim()))) {
    delete headers.authorization;
  }
  delete headers.cookie;
  headers.host = '127.0.0.1:8080';
  return headers;
}

assert(allowed('POST', '/api/v1/webhooks/lazada'));
assert(allowed('GET', '/api/v1/integrations/lazada/oauth/callback'));
for (const path of ['/', '/health/live', '/api/v1/auth/login', '/api/v1/products', '/api/v1/webhooks/shopify/../auth']) assert(!allowed('GET', path));
const signature = 'a'.repeat(64);
assert.equal(upstreamHeaders({ method: 'POST', headers: { authorization: signature } }, '/api/v1/webhooks/lazada').authorization, signature);
assert.equal(upstreamHeaders({ method: 'POST', headers: { authorization: 'Bearer session' } }, '/api/v1/webhooks/lazada').authorization, undefined);
assert.equal(upstreamHeaders({ method: 'POST', headers: { authorization: signature } }, '/api/v1/webhooks/shopify').authorization, undefined);
assert.equal(upstreamHeaders({ method: 'POST', headers: { cookie: 'session=private' } }, '/api/v1/webhooks/lazada').cookie, undefined);

const lazadaOnly = process.argv.includes('--lazada-only');
const lazadaShopify = process.argv.includes('--lazada-shopify');
assert(!(lazadaOnly && lazadaShopify), 'Choose one callback gateway mode');
function exposed(method, path) {
  if (!allowed(method, path)) return false;
  const lazadaPath = path === '/api/v1/webhooks/lazada' ||
    path === '/api/v1/integrations/lazada/oauth/callback';
  if (lazadaOnly) return lazadaPath;
  if (lazadaShopify) return lazadaPath || path === '/api/v1/webhooks/shopify';
  return true;
}
if (lazadaShopify) {
  assert(exposed('POST', '/api/v1/webhooks/shopify'));
  assert(exposed('POST', '/api/v1/webhooks/lazada'));
  assert(exposed('GET', '/api/v1/integrations/lazada/oauth/callback'));
  for (const path of ['/api/v1/webhooks/woocommerce', '/api/v1/integrations/ebay/oauth/callback', '/api/v1/auth/me', '/api/v1/products']) {
    assert(!exposed('GET', path));
    assert(!exposed('POST', path));
  }
  assert(!exposed('GET', '/api/v1/webhooks/shopify'));
}
http.createServer((request, response) => {
  const path = (request.url || '').split('?')[0];
  if (!exposed(request.method, path)) {
    response.writeHead(404, { 'Cache-Control': 'no-store' }).end();
    return;
  }
  const upstream = http.request({ hostname: '127.0.0.1', port: 8080, method: request.method, path: request.url,
    headers: upstreamHeaders(request, path), timeout: 30000 }, (incoming) => {
    const outgoing = { ...incoming.headers };
    delete outgoing['set-cookie'];
    response.writeHead(incoming.statusCode, outgoing);
    incoming.pipe(response);
  });
  upstream.on('timeout', () => upstream.destroy());
  upstream.on('error', () => { if (!response.headersSent) response.writeHead(502); response.end(); });
  response.on('close', () => upstream.destroy());
  request.pipe(upstream);
}).listen(5188, '127.0.0.1', () => console.log('Callback gateway listening on 127.0.0.1:5188'));
