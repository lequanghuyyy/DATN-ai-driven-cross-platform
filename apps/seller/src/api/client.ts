import createClient from 'openapi-fetch';
import type { paths } from './generated/openapi';
import { apiBase } from '../config/env';
import { isNativeSession } from '../features/auth/native-session-storage';
import { notifyUnauthorized, runtimeBearer, runtimeCSRF } from '../features/auth/auth-runtime';

function resolvedBaseUrl(baseUrl: string): string {
  if (isNativeSession()) {
    // A packaged Capacitor page runs at https://localhost (Android) or
    // capacitor://localhost (iOS). Neither is the Go backend.
    if (!baseUrl) {
      throw new Error('Thiếu VITE_API_URL: bản build Android/iOS cần HTTPS origin của Go API có thể truy cập từ thiết bị.');
    }
    let origin: URL;
    try {
      origin = new URL(baseUrl);
    } catch {
      throw new Error('VITE_API_URL không hợp lệ: cần HTTPS origin của Go API.');
    }
    if (origin.protocol !== 'https:' ||
        origin.username || origin.password || origin.search || origin.hash ||
        (origin.pathname !== '/' && origin.pathname !== '') ||
        ['localhost', '127.0.0.1', '[::1]', '::1'].includes(origin.hostname.toLowerCase())) {
      throw new Error('VITE_API_URL cho Android/iOS phải là HTTPS origin của Go API, không phải localhost/WebView hoặc HTTP.');
    }
    return origin.origin;
  }
  if (baseUrl) return baseUrl;
  if (typeof window !== 'undefined') return window.location.origin;
  return 'http://vite-proxy.invalid';
}

export function createApiClient(baseUrl: string = apiBase()) {
  return createClient<paths>({
    baseUrl: resolvedBaseUrl(baseUrl),
    fetch: async (input) => {
      const original = input instanceof Request ? input : new Request(input);
      const headers = new Headers(original.headers);
      if (isNativeSession()) {
        const token = runtimeBearer();
        if (token) headers.set('Authorization', `Bearer ${token}`);
      } else {
        const csrf = runtimeCSRF();
        if (csrf && !['GET', 'HEAD', 'OPTIONS'].includes(original.method.toUpperCase())) headers.set('X-CSRF-Token', csrf);
      }
      const request = new Request(original, { headers, credentials: isNativeSession() ? 'omit' : 'include' });
      const response = await globalThis.fetch(request);
      if (response.status === 401) notifyUnauthorized();
      return response;
    },
    headers: { Accept: 'application/json' },
  });
}
