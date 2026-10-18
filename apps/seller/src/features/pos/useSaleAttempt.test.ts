import { act, renderHook, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiRequestError } from '../../core/api-error';
import type { Order } from '../../api/orders';
import { useSaleAttempt } from './useSaleAttempt';
import type { CartItem } from './pos.types';

const { createOrder } = vi.hoisted(() => ({ createOrder: vi.fn() }));
vi.mock('../../api/orders', () => ({ createOrder }));

const order: Order = {
  id: '30000000-0000-4000-8000-000000000001',
  reference: 'POS-20261004-0001',
  channel_code: 'pos',
  status: 'confirmed',
  payment_status: 'pending',
  fulfillment_status: 'pending',
  currency: 'VND',
  item_count: 2,
  total_minor: 1980000,
  placed_at: '2026-10-04T09:00:00Z',
  updated_at: '2026-10-04T09:00:00Z',
};

const item = (overrides: Partial<CartItem> = {}): CartItem => ({
  sku: 'SHOE-001-BLK-42',
  name: 'Running Shoe 001',
  variant: 'BLACK / Size 42',
  unitPrice: 990000,
  qty: 2,
  maxQty: 7,
  ...overrides,
});

const apiError = (code: string, message = 'lỗi', status = 500) => new ApiRequestError({ code, message, request_id: 'req-1' }, status);

const keyOf = (call: number) => createOrder.mock.calls[call]?.[1] as string;

afterEach(() => {
  vi.clearAllMocks();
  vi.restoreAllMocks();
  window.localStorage.clear();
  window.sessionStorage.clear();
});

describe('useSaleAttempt', () => {
  it('sends the cart as order lines on the pos channel', async () => {
    createOrder.mockResolvedValue(order);
    const { result } = renderHook(() => useSaleAttempt());

    let outcome: Awaited<ReturnType<typeof result.current.submit>> | undefined;
    await act(async () => { outcome = await result.current.submit([item()]); });

    expect(createOrder).toHaveBeenCalledTimes(1);
    const [input] = createOrder.mock.calls[0] as [{ reference: string; channel_code: string; lines: { sku: string; quantity: number }[] }];
    expect(input.channel_code).toBe('pos');
    expect(input.lines).toEqual([{ sku: 'SHOE-001-BLK-42', quantity: 2 }]);
    expect(outcome?.kind).toBe('sold');
  });

  it('replays the SAME key when the basket has not changed', async () => {
    // This is the whole reason the key is derived from the cart. A timeout may well have
    // committed the order before the response was lost, so the second press must be a REPLAY
    // of the first answer. A key minted per click would sell the same shoes twice.
    createOrder.mockRejectedValue(apiError('INTERNAL_ERROR'));
    const { result } = renderHook(() => useSaleAttempt());
    const cart = [item()];

    await act(async () => { await result.current.submit(cart); });
    await act(async () => { await result.current.submit(cart); });

    expect(createOrder).toHaveBeenCalledTimes(2);
    expect(keyOf(1)).toBe(keyOf(0));
  });

  it('mints a new key when the cart changes', async () => {
    // A different basket is a different sale. Reusing the old key would make the backend
    // answer 409 IDEMPOTENCY_CONFLICT and the cashier would be stuck with a stale ticket.
    createOrder.mockRejectedValue(apiError('INTERNAL_ERROR'));
    const { result } = renderHook(() => useSaleAttempt());

    await act(async () => { await result.current.submit([item()]); });
    await act(async () => { await result.current.submit([item({ qty: 3 })]); });

    expect(keyOf(1)).not.toBe(keyOf(0));
  });

  it('fingerprints the same basket regardless of click order', async () => {
    createOrder.mockRejectedValue(apiError('INTERNAL_ERROR'));
    const { result } = renderHook(() => useSaleAttempt());
    const one = [item({ sku: 'A', qty: 1 }), item({ sku: 'B', qty: 2 })];

    await act(async () => { await result.current.submit(one); });
    await act(async () => { await result.current.submit([item({ sku: 'B', qty: 2 }), item({ sku: 'A', qty: 1 })]); });

    expect(keyOf(1)).toBe(keyOf(0));
  });

  it('releases the key on reset, so a new customer cannot replay the last sale', async () => {
    createOrder.mockResolvedValue(order);
    const { result } = renderHook(() => useSaleAttempt());
    const cart = [item()];

    await act(async () => { await result.current.submit(cart); });
    act(() => { result.current.reset(); });
    await act(async () => { await result.current.submit(cart); });

    // Same basket, cleared till: the second F9 is a second sale, not a replay.
    expect(keyOf(1)).not.toBe(keyOf(0));
  });

  it('reports a 409 stock conflict distinctly from a transport failure', async () => {
    // The two need different reflexes: a conflict means the basket is stale, a network error
    // means press again and it will replay.
    createOrder.mockRejectedValue(apiError('INSUFFICIENT_STOCK', 'không đủ tồn kho', 409));
    const { result } = renderHook(() => useSaleAttempt());

    let outcome: Awaited<ReturnType<typeof result.current.submit>> | undefined;
    await act(async () => { outcome = await result.current.submit([item()]); });

    expect(outcome).toMatchObject({ kind: 'failed', stockConflict: true });
  });

  it('reads the total off the order instead of summing the cart', async () => {
    // The backend's total_minor is the sum of generated line_total_minor columns. A client
    // total that disagreed with the committed one would be a till taking the wrong money.
    createOrder.mockResolvedValue({ ...order, total_minor: 1234 });
    const { result } = renderHook(() => useSaleAttempt());

    let outcome: Awaited<ReturnType<typeof result.current.submit>> | undefined;
    await act(async () => { outcome = await result.current.submit([item({ qty: 5 })]); });

    expect(outcome?.sale?.totalMinor).toBe(1234);
    expect(outcome?.sale?.reference).toBe('POS-20261004-0001');
  });

  it('clears the submitting flag after a failure so the cashier can press again', async () => {
    createOrder.mockRejectedValue(new Error('Không kết nối được API (HTTP 0).'));
    const { result } = renderHook(() => useSaleAttempt());

    await act(async () => { await result.current.submit([item()]); });

    await waitFor(() => expect(result.current.submitting).toBe(false));
  });

  it('mints a key the backend accepts for a many-SKU basket', async () => {
    // The backend validates `^[A-Za-z0-9._:-]{1,128}$`. An early version embedded the raw
    // fingerprint, whose separator was `|` — a character the pattern rejects — so a multi-item
    // basket could never be sold at all. The key must fit the contract and the length bound.
    createOrder.mockRejectedValue(apiError('INTERNAL_ERROR'));
    const { result } = renderHook(() => useSaleAttempt());
    const basket = Array.from({ length: 40 }, (_, index) => item({ sku: `SKU-${String(index).padStart(3, '0')}-BLK-42`, qty: 2 }));

    await act(async () => { await result.current.submit(basket); });

    const key = keyOf(0);
    expect(key).toMatch(/^[A-Za-z0-9._:-]{1,128}$/);
    expect(key.length).toBeLessThanOrEqual(128);
  });

  it('uses a fresh key for a new customer even when the basket is identical', async () => {
    // Two customers, same shoes, same quantity. The first sale is CONFIRMED, so its key is
    // spent: the second basket must be a second order, not a replay of the first customer's.
    createOrder.mockResolvedValue(order);
    const { result } = renderHook(() => useSaleAttempt());
    const cart = [item()];

    await act(async () => { await result.current.submit(cart); });
    await act(async () => { await result.current.submit(cart); });

    expect(createOrder).toHaveBeenCalledTimes(2);
    expect(keyOf(1)).not.toBe(keyOf(0));
  });

  it('reuses the pending key after a remount, so reload cannot sell the same basket twice', async () => {
    // A dropped response leaves the outcome unknown; the till is reloaded (or the WebView
    // resumes) before the cashier knows. The rebuilt identical basket must replay the SAME key.
    createOrder.mockRejectedValue(new Error('Không kết nối được API (HTTP 0).'));
    const first = renderHook(() => useSaleAttempt());
    const cart = [item()];
    await act(async () => { await first.result.current.submit(cart); });
    first.unmount();

    const second = renderHook(() => useSaleAttempt());
    await act(async () => { await second.result.current.submit(cart); });

    expect(createOrder).toHaveBeenCalledTimes(2);
    expect(keyOf(1)).toBe(keyOf(0));
  });

  it('mints distinct references for two sales in the same millisecond', async () => {
    // `orders.reference` is globally unique. A reference built from the same clock second
    // collides and the second customer's sale is refused with DUPLICATE_REFERENCE; the counter
    // and entropy must keep two same-instant receipts apart.
    vi.spyOn(Date, 'now').mockReturnValue(1_759_600_000_000);
    vi.spyOn(Math, 'random').mockReturnValue(0.5);
    createOrder.mockResolvedValue(order);
    const { result } = renderHook(() => useSaleAttempt());

    await act(async () => { await result.current.submit([item()]); });
    await act(async () => { await result.current.submit([item()]); });

    const firstRef = (createOrder.mock.calls[0]?.[0] as { reference: string }).reference;
    const secondRef = (createOrder.mock.calls[1]?.[0] as { reference: string }).reference;
    expect(firstRef).not.toBe(secondRef);
    expect(firstRef).toMatch(/^[A-Za-z0-9._:-]{1,64}$/);
    expect(secondRef).toMatch(/^[A-Za-z0-9._:-]{1,64}$/);
  });

  it('flags an unknown outcome only when the server did not answer', async () => {
    // A transport failure or a 5xx may have committed the order before the reply was lost, so
    // the result is indeterminate. A 4xx is an answer: nothing was sold.
    const transport = new Error('Không kết nối được API (HTTP 0).');
    createOrder.mockRejectedValueOnce(transport);
    const { result } = renderHook(() => useSaleAttempt());
    let outcome: Awaited<ReturnType<typeof result.current.submit>> | undefined;
    await act(async () => { outcome = await result.current.submit([item()]); });
    expect(outcome?.indeterminate).toBe(true);

    createOrder.mockRejectedValueOnce(apiError('ORDERS_UNAVAILABLE', 'lỗi', 503));
    await act(async () => { outcome = await result.current.submit([item({ qty: 3 })]); });
    expect(outcome?.indeterminate).toBe(true);

    createOrder.mockRejectedValueOnce(apiError('VALIDATION_ERROR', 'lỗi', 400));
    await act(async () => { outcome = await result.current.submit([item({ qty: 4 })]); });
    expect(outcome?.indeterminate).toBe(false);
  });

  it('keeps the key for an unknown outcome and releases it for a definitive refusal', async () => {
    // The distinction is the whole safety property: a network failure must replay, an answer
    // that refused the sale must not hold the old key hostage.
    createOrder.mockRejectedValueOnce(new Error('Không kết nối được API (HTTP 0).'));
    const { result } = renderHook(() => useSaleAttempt());
    const cart = [item()];
    await act(async () => { await result.current.submit(cart); });
    await act(async () => { await result.current.submit(cart); });
    expect(keyOf(1)).toBe(keyOf(0));

    // A definitive 400 releases the key; the same basket now mints a new one.
    createOrder.mockRejectedValueOnce(apiError('VALIDATION_ERROR', 'lỗi', 400));
    await act(async () => { await result.current.submit(cart); });
    createOrder.mockRejectedValueOnce(apiError('VALIDATION_ERROR', 'lỗi', 400));
    await act(async () => { await result.current.submit(cart); });
    expect(keyOf(3)).not.toBe(keyOf(2));
  });

  it('does not let two tills replay each other on an identical basket', async () => {
    // Two cashiers, the same basket, two tabs/devices. The per-tab pending store means the
    // second till does not inherit the first till's key, so its sale is an independent
    // transaction rather than a replay of a stranger's order.
    createOrder.mockRejectedValue(new Error('Không kết nối được API (HTTP 0).'));
    const first = renderHook(() => useSaleAttempt());
    await act(async () => { await first.result.current.submit([item()]); });
    first.unmount();

    // A different tab has its own (empty) sessionStorage, so it gets its own till id.
    window.sessionStorage.clear();

    const second = renderHook(() => useSaleAttempt());
    await act(async () => { await second.result.current.submit([item()]); });

    expect(keyOf(1)).not.toBe(keyOf(0));
  });
});