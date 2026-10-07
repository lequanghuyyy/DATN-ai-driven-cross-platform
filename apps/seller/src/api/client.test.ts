import { afterEach, expect, it, vi } from 'vitest';

const { native } = vi.hoisted(() => ({ native: { value: true } }));
vi.mock('../features/auth/native-session-storage', () => ({ isNativeSession: () => native.value }));

import { createApiClient } from './client';
import { clearRuntimeAuth, setRuntimeBearer } from '../features/auth/auth-runtime';

afterEach(() => {
  clearRuntimeAuth();
  vi.unstubAllGlobals();
});

it('attaches the opaque bearer for native requests without browser credentials or CSRF', async () => {
  setRuntimeBearer('native-opaque-session');
  const fetchMock = vi.fn<(request: Request) => Promise<Response>>(async () => new Response(JSON.stringify({ items: [] }), { headers: { 'Content-Type': 'application/json' } }));
  vi.stubGlobal('fetch', fetchMock);

  await createApiClient('https://api.example').GET('/api/v1/inventory', { params: { query: {} } });
  const request = fetchMock.mock.calls[0]?.[0];
  expect(request?.headers.get('Authorization')).toBe('Bearer native-opaque-session');
  expect(request?.headers.get('X-CSRF-Token')).toBeNull();
  expect(request?.credentials).toBe('omit');
});
