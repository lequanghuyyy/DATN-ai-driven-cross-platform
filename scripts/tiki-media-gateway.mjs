import http from 'node:http';
import assert from 'node:assert/strict';

// The tunnel exposes only expiring Tiki image capabilities, never the application API.
const imagePath = /^\/api\/v1\/integrations\/tiki\/product-media\/[0-9a-f-]{36}\/[0-9a-f-]{36}\/[0-9]{10,11}\/[0-9a-f]{64}\.(?:png|jpg)$/;
assert.match('/api/v1/integrations/tiki/product-media/11111111-1111-4111-8111-111111111111/22222222-2222-4222-8222-222222222222/1999999999/' + 'a'.repeat(64) + '.png', imagePath);
for (const path of ['/api/v1/auth/login', '/api/v1/products', '/health', '/api/v1/integrations/tiki/product-media/../auth', '/']) assert.doesNotMatch(path, imagePath);

http.createServer((request, response) => {
  if (request.method !== 'GET' || !imagePath.test(request.url ?? '')) {
    response.writeHead(404, { 'Cache-Control': 'no-store' }).end();
    return;
  }
  const upstream = http.get({ hostname: '127.0.0.1', port: 8080, path: request.url, headers: { Accept: 'image/png,image/jpeg' }, timeout: 15000 }, (image) => {
    const headers = { 'X-Content-Type-Options': 'nosniff', 'Referrer-Policy': 'no-referrer', 'Cache-Control': 'private, no-store' };
    for (const key of ['content-type', 'content-length']) if (image.headers[key]) headers[key] = image.headers[key];
    response.writeHead(image.statusCode ?? 502, headers);
    image.pipe(response);
  });
  upstream.on('timeout', () => upstream.destroy());
  upstream.on('error', () => { if (!response.headersSent) response.writeHead(502); response.end(); });
  response.on('close', () => upstream.destroy());
}).listen(5187, '127.0.0.1', () => console.log('Tiki image-only gateway listening on 127.0.0.1:5187'));
