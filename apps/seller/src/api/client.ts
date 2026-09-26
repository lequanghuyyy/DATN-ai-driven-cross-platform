import createClient from 'openapi-fetch';
import type { paths } from './generated/openapi';
import { apiBase } from '../config/env';

function resolvedBaseUrl(baseUrl: string): string {
  if (baseUrl) return baseUrl;
  if (typeof window !== 'undefined') return window.location.origin;
  return 'http://vite-proxy.invalid';
}

export function createApiClient(baseUrl: string = apiBase()) {
  return createClient<paths>({
    baseUrl: resolvedBaseUrl(baseUrl),
    fetch: globalThis.fetch,
    headers: { Accept: 'application/json' },
  });
}
