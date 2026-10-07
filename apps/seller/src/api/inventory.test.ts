import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiRequestError } from '../core/api-error';
import { adjustInventory, getInventoryAdjustmentLedger, getInventoryBySku } from './inventory';
import { clearRuntimeAuth, setRuntimeCSRF } from '../features/auth/auth-runtime';

const snapshot = {
  variant_id: '20000000-0000-4000-8000-000000000002',
  product_id: '10000000-0000-4000-8000-000000000001',
  sku: 'SHOE-001-BLK-42',
  color: 'BLACK',
  size: '42',
  on_hand: 10,
  reserved: 2,
  safety_buffer: 1,
  available_to_sell: 7,
  version: 2,
};

afterEach(() => {
  clearRuntimeAuth();
  vi.unstubAllGlobals();
});

describe('inventory OpenAPI client', () => {
  it('calls the deployed GET endpoint through the Vite proxy and returns the server snapshot', async () => {
    const fetchMock = vi.fn<(request: Request, init?: RequestInit) => Promise<Response>>(async () => new Response(JSON.stringify(snapshot), { headers: { 'Content-Type': 'application/json' } }));
    vi.stubGlobal('fetch', fetchMock);

    await expect(getInventoryBySku(snapshot.sku)).resolves.toEqual(snapshot);
    const request = fetchMock.mock.calls[0]?.[0];
    expect(request).toBeInstanceOf(Request);
    if (!request) throw new Error('Expected the OpenAPI client to call fetch.');
    expect(request.url).toBe('http://localhost:3000/api/v1/inventory/SHOE-001-BLK-42');
    expect(request.method).toBe('GET');
    expect(request.cache).toBe('no-store');
  });

  it('preserves structured non-2xx errors', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ error: { code: 'SKU_NOT_FOUND', message: 'Canonical SKU was not found', request_id: 'req-123' } }), { status: 404, headers: { 'Content-Type': 'application/json' } })));

    await expect(getInventoryBySku('MISSING')).rejects.toMatchObject({ code: 'SKU_NOT_FOUND', requestId: 'req-123' } satisfies Partial<ApiRequestError>);
  });

  it('rejects a non-JSON HTTP error rather than treating it as an API response', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('upstream failure', { status: 502, headers: { 'Content-Type': 'text/plain' } })));

    await expect(getInventoryBySku('SHOE-001-BLK-42')).rejects.toThrow('HTTP 502');
  });

  it('reads the server-owned adjustment ledger', async () => {
    const ledger = { items: [{ id: 1, variant_id: snapshot.variant_id, sku: snapshot.sku, event: 'adjustment', delta: 2, on_hand_before: 10, on_hand_after: 12, reserved: 2, safety_buffer: 1, available_to_sell: 9, reason: 'Stocktake', created_at: '2026-10-06T08:00:00Z' }] };
    const fetchMock = vi.fn<(request: Request, init?: RequestInit) => Promise<Response>>(async () => new Response(JSON.stringify(ledger), { headers: { 'Content-Type': 'application/json' } }));
    vi.stubGlobal('fetch', fetchMock);

    await expect(getInventoryAdjustmentLedger(snapshot.sku)).resolves.toEqual(ledger.items);
    const request = fetchMock.mock.calls[0]?.[0];
    expect(request).toBeInstanceOf(Request);
    if (!request) throw new Error('Expected the ledger request.');
    expect(request.url).toBe('http://localhost:3000/api/v1/inventory/SHOE-001-BLK-42/ledger?limit=100');
  });

  it('posts an adjustment with the required idempotency key', async () => {
    const fetchMock = vi.fn<(request: Request, init?: RequestInit) => Promise<Response>>(async () => new Response(JSON.stringify(snapshot), { headers: { 'Content-Type': 'application/json' } }));
    vi.stubGlobal('fetch', fetchMock);

    setRuntimeCSRF('runtime-csrf-token');
    await expect(adjustInventory({ sku: snapshot.sku, delta: -2, reason: 'Damaged' }, 'adjust-test-1')).resolves.toEqual(snapshot);
    const request = fetchMock.mock.calls[0]?.[0];
    if (!(request instanceof Request)) throw new Error('Expected the adjustment request.');
    expect(request.method).toBe('POST');
    expect(request.headers.get('Idempotency-Key')).toBe('adjust-test-1');
    expect(request.headers.get('X-CSRF-Token')).toBe('runtime-csrf-token');
    expect(request.credentials).toBe('include');
    await expect(request.json()).resolves.toEqual({ sku: snapshot.sku, delta: -2, reason: 'Damaged' });
  });

  it('preserves a structured forbidden response for permission UI', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ error: { code: 'FORBIDDEN', message: 'No permission', request_id: 'req-forbidden' } }), { status: 403, headers: { 'Content-Type': 'application/json' } })));

    await expect(adjustInventory({ sku: snapshot.sku, delta: 1, reason: 'Stocktake' }, 'adjust-forbidden')).rejects.toMatchObject({ code: 'FORBIDDEN', requestId: 'req-forbidden' } satisfies Partial<ApiRequestError>);
  });
});
