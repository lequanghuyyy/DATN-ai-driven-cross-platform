import { readFileSync, writeFileSync } from 'node:fs';

export const DEFAULT_API = 'http://127.0.0.1:8080';

/** Accepts an HTTPS origin, or HTTP on this computer only. Returns the normalised origin. */
export function parseApiOrigin(raw) {
  let url;
  try { url = new URL(String(raw).trim()); } catch { throw new Error('Địa chỉ máy chủ không hợp lệ.'); }
  if (url.username || url.password || url.search || url.hash || url.pathname !== '/') {
    throw new Error('Chỉ nhập địa chỉ gốc, ví dụ https://api.example.com.');
  }
  const loopback = ['localhost', '127.0.0.1', '[::1]'].includes(url.hostname);
  if (url.protocol !== 'https:' && !(url.protocol === 'http:' && loopback)) {
    throw new Error('Máy chủ ở máy khác phải dùng HTTPS.');
  }
  return url.origin;
}

export function loadApiOrigin(file, override) {
  if (override) return parseApiOrigin(override);
  try { return parseApiOrigin(JSON.parse(readFileSync(file, 'utf8')).apiOrigin); }
  catch { return DEFAULT_API; }
}

export function saveApiOrigin(file, raw) {
  const apiOrigin = parseApiOrigin(raw);
  writeFileSync(file, JSON.stringify({ apiOrigin }, null, 2));
  return apiOrigin;
}
