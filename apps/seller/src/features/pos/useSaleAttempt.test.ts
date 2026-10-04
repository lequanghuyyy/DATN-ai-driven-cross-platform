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
  fulfillment_status: 'unfulfilled',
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

const apiError = (code: string, message = 'lỗi') => new ApiRequestError({ code, message, request_id: 'req-1' });

const keyOf = (call: number) => createOrder.mock.calls[call]?.[1] as string;

afterEach(() => {
  vi.clearAllMocks();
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
    createOrder.mockRejectedValue(apiError('INSUFFICIENT_STOCK', 'không đủ tồn kho'));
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
});