// Loopback gateway: serves the bundled web app and forwards /api and /health to the Go API.
// The page therefore stays same-origin and uses the normal web session (HttpOnly cookie + CSRF).
import { createReadStream, statSync } from 'node:fs';
import http from 'node:http';
import https from 'node:https';
import { extname, join, resolve, sep } from 'node:path';

const TYPES = {
  '.html': 'text/html; charset=utf-8', '.js': 'text/javascript; charset=utf-8', '.css': 'text/css; charset=utf-8',
  '.json': 'application/json', '.svg': 'image/svg+xml', '.png': 'image/png', '.jpg': 'image/jpeg', '.jpeg': 'image/jpeg',
  '.webp': 'image/webp', '.ico': 'image/x-icon', '.woff2': 'font/woff2', '.woff': 'font/woff', '.mp4': 'video/mp4', '.mp3': 'audio/mpeg',
};
const HOP = ['connection', 'keep-alive', 'proxy-authenticate', 'proxy-authorization', 'te', 'trailer', 'transfer-encoding', 'upgrade'];
const isFile = path => { try { return statSync(path).isFile(); } catch { return false; } };

function fail(res, status, code, message) {
  if (res.headersSent) return res.destroy();
  res.writeHead(status, { 'Content-Type': 'application/json' });
  res.end(JSON.stringify({ error: { code, message } }));
}

function proxy(req, res, target, self) {
  const headers = { ...req.headers, host: target.host };
  for (const name of HOP) delete headers[name];
  // The API validates Origin. Only this app's own page may be presented as same-origin to it.
  if (headers.origin) {
    if (headers.origin !== self) return fail(res, 403, 'ORIGIN_NOT_ALLOWED', 'Origin is not allowed');
    headers.origin = target.origin;
  }
  delete headers.referer;
  const upstream = (target.protocol === 'https:' ? https : http).request(new URL(req.url, target), { method: req.method, headers }, reply => {
    const out = { ...reply.headers };
    for (const name of HOP) delete out[name];
    // This hop is plain HTTP on loopback; HttpOnly and SameSite are kept.
    if (out['set-cookie']) out['set-cookie'] = out['set-cookie'].map(cookie => cookie.replace(/;\s*(secure|domain=[^;]*)(?=;|$)/gi, ''));
    res.writeHead(reply.statusCode, out);
    res.flushHeaders(); // Server-sent events must reach the page before the first event.
    reply.pipe(res);
    reply.on('error', () => res.destroy());
  });
  upstream.on('error', () => fail(res, 502, 'API_UNREACHABLE', 'Không kết nối được máy chủ OctoFlow.'));
  res.on('close', () => upstream.destroy());
  req.pipe(upstream);
}

function serve(req, res, root) {
  if (req.method !== 'GET' && req.method !== 'HEAD') return fail(res, 405, 'METHOD_NOT_ALLOWED', 'Method not allowed');
  let path;
  try { path = decodeURIComponent(new URL(req.url, 'http://local').pathname); } catch { return fail(res, 400, 'BAD_REQUEST', 'Bad request'); }
  let file = resolve(join(root, path));
  if (path.includes('\0') || (file !== root && !file.startsWith(root + sep))) return fail(res, 403, 'FORBIDDEN', 'Forbidden');
  if (!isFile(file)) {
    if (path.startsWith('/assets/')) return fail(res, 404, 'NOT_FOUND', 'Not found');
    file = join(root, 'index.html');
  }
  res.writeHead(200, {
    'Content-Type': TYPES[extname(file).toLowerCase()] ?? 'application/octet-stream',
    'Cache-Control': path.startsWith('/assets/') ? 'public, max-age=31536000, immutable' : 'no-cache',
    'X-Content-Type-Options': 'nosniff', 'Referrer-Policy': 'no-referrer', 'X-Frame-Options': 'DENY',
  });
  if (req.method === 'HEAD') return res.end();
  createReadStream(file).on('error', () => res.destroy()).pipe(res);
}

/** getTarget is read per request, so changing the server address needs no restart. */
export async function startGateway({ root, getTarget, port }) {
  root = resolve(root);
  let self = '';
  const server = http.createServer((req, res) => {
    // Reject DNS rebinding: only the exact loopback address is served.
    if (`http://${req.headers.host}` !== self) return fail(res, 421, 'MISDIRECTED', 'Misdirected request');
    if (!req.url.startsWith('/')) return fail(res, 400, 'BAD_REQUEST', 'Bad request');
    if (/^\/(api|health)(\/|\?|$)/.test(req.url)) proxy(req, res, new URL(getTarget()), self);
    else serve(req, res, root);
  });
  const listen = wanted => new Promise((done, reject) => {
    server.once('error', reject);
    server.listen(wanted, '127.0.0.1', () => { server.off('error', reject); done(); });
  });
  // A stable port keeps localStorage (tied to the origin) between launches.
  try { await listen(port); } catch (error) { if (error.code !== 'EADDRINUSE' && error.code !== 'EACCES') throw error; await listen(0); }
  self = `http://127.0.0.1:${server.address().port}`;
  return { origin: self, close: () => { server.closeAllConnections(); server.close(); } };
}
