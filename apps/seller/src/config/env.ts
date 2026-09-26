export function apiBase(raw: string = import.meta.env.VITE_API_URL ?? ''): string {
  if (!raw) return '';

  const url = new URL(raw);
  if (!['http:', 'https:'].includes(url.protocol) || url.username || url.password ||
      url.search || url.hash || (url.pathname !== '/' && url.pathname !== '')) {
    throw new Error('VITE_API_URL phải là origin HTTP(S), không có đường dẫn hoặc thông tin đăng nhập.');
  }
  return url.origin;
}
