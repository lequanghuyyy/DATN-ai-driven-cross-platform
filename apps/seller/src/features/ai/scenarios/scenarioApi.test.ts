import { afterEach, expect, it, vi } from 'vitest';
import { loadCatalog } from './scenarioApi';

afterEach(() => vi.unstubAllGlobals());

it('says in Vietnamese that the preview is switched off when the server has no such route', async () => {
  vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({
    error: { code: 'NOT_FOUND', message: 'Endpoint is not implemented', request_id: 'r' },
  }), { status: 404, headers: { 'Content-Type': 'application/json' } })));
  await expect(loadCatalog(new AbortController().signal)).rejects.toThrow('Kiểm thử AI chưa được bật');
});
