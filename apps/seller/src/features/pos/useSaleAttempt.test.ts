import { act, renderHook, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiRequestError } from '../../core/api-error';
import type { Order } from '../../api/orders';
import { useSaleAttempt } from './useSaleAttempt';
import type { CartItem } from './pos.types';

const { createOrder } = vi.hoisted(() => ({ createOrder: vi.fn() }));
vi.mock('../../api/orders', () => ({ createOrder }));

const owner = '70000000-0000-4000-8000-000000000001';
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
  currency: 'VND',
  qty: 2,
  maxQty: 7,
  ...overrides,
});

const apiError = (code: string, status: number, message = 'lỗi') => new ApiRequestError({ code, message, request_id: 'req-1' }, status);
const keyOf = (call: number) => createOrder.mock.calls[call]?.[1] as string;
const inputOf = (call: number) => createOrder.mock.calls[call]?.[0] as { reference: string; channel_code: string; lines: { sku: string; quantity: number }[] };

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason: unknown) => void;
  const promise = new Promise<T>((yes, no) => { resolve = yes; reject = no; });
  return { promise, resolve, reject };
}

afterEach(() => {
  vi.clearAllMocks();
  vi.restoreAllMocks();
  window.localStorage.clear();
  window.sessionStorage.clear();
});

describe('useSaleAttempt', () => {
  it('persists and sends one immutable POS order request', async () => {
    createOrder.mockResolvedValue(order);
    const { result } = renderHook(() => useSaleAttempt(owner));

    let outcome: Awaited<ReturnType<typeof result.current.submit>> | undefined;
    await act(async () => { outcome = await result.current.submit([item()]); });

    expect(createOrder).toHaveBeenCalledTimes(1);
    expect(inputOf(0)).toMatchObject({
      channel_code: 'pos',
      lines: [{ sku: 'SHOE-001-BLK-42', quantity: 2 }],
    });
    expect(outcome?.kind).toBe('sold');
    expect(outcome?.sale).toMatchObject({ totalMinor: 1980000, currency: 'VND', paymentStatus: 'pending' });
    expect(result.current.status).toBe('confirmed');
  });

  it('replays the exact key and payload after repeated network failures', async () => {
    createOrder.mockRejectedValue(new Error('Không kết nối được API (HTTP 0).'));
    const { result } = renderHook(() => useSaleAttempt(owner));
    const cart = [item()];

    await act(async () => { await result.current.submit(cart); });
    await act(async () => { await result.current.submit(cart); });
    await act(async () => { await result.current.submit(cart); });

    expect(createOrder).toHaveBeenCalledTimes(3);
    expect(keyOf(1)).toBe(keyOf(0));
    expect(keyOf(2)).toBe(keyOf(0));
    expect(inputOf(1)).toEqual(inputOf(0));
    expect(inputOf(2)).toEqual(inputOf(0));
    expect(result.current.status).toBe('indeterminate');
  });

  it('does not replace an indeterminate transaction with a changed basket', async () => {
    createOrder.mockRejectedValue(new Error('timeout'));
    const { result } = renderHook(() => useSaleAttempt(owner));
    await act(async () => { await result.current.submit([item()]); });

    let outcome: Awaited<ReturnType<typeof result.current.submit>> | undefined;
    await act(async () => { outcome = await result.current.submit([item({ qty: 3 })]); });

    expect(createOrder).toHaveBeenCalledTimes(1);
    expect(outcome).toMatchObject({ kind: 'failed', indeterminate: true, blocked: true });
    expect(result.current.status).toBe('indeterminate');
  });

  it('does not rebuild a retry payload in a different line order', async () => {
    createOrder.mockRejectedValue(new Error('timeout'));
    const { result } = renderHook(() => useSaleAttempt(owner));
    const original = [item({ sku: 'A', qty: 1 }), item({ sku: 'B', qty: 2 })];
    await act(async () => { await result.current.submit(original); });

    await act(async () => { await result.current.submit([item({ sku: 'B', qty: 2 }), item({ sku: 'A', qty: 1 })]); });

    expect(createOrder).toHaveBeenCalledTimes(1);
    expect(inputOf(0).lines).toEqual([{ sku: 'A', quantity: 1 }, { sku: 'B', quantity: 2 }]);
  });

  it('refuses to reset an indeterminate transaction', async () => {
    createOrder.mockRejectedValue(new Error('response lost'));
    const { result } = renderHook(() => useSaleAttempt(owner));
    await act(async () => { await result.current.submit([item()]); });

    let reset = true;
    act(() => { reset = result.current.reset(); });

    expect(reset).toBe(false);
    expect(result.current.status).toBe('indeterminate');
    expect(result.current.pendingCart).toEqual([item()]);
  });

  it('uses a fresh key and reference for the next confirmed customer with the same basket', async () => {
    createOrder.mockResolvedValue(order);
    const { result } = renderHook(() => useSaleAttempt(owner));
    const cart = [item()];

    await act(async () => { await result.current.submit(cart); });
    await act(async () => { await result.current.submit(cart); });

    expect(createOrder).toHaveBeenCalledTimes(2);
    expect(keyOf(1)).not.toBe(keyOf(0));
    expect(inputOf(1).reference).not.toBe(inputOf(0).reference);
  });

  it('uses a synchronous mutex for a double confirm', async () => {
    const pending = deferred<Order>();
    createOrder.mockReturnValue(pending.promise);
    const { result } = renderHook(() => useSaleAttempt(owner));
    const cart = [item()];
    let first!: Promise<unknown>;
    let second!: Promise<unknown>;

    act(() => {
      first = result.current.submit(cart);
      second = result.current.submit(cart);
    });

    expect(second).toBe(first);
    expect(createOrder).toHaveBeenCalledTimes(1);
    expect(result.current.status).toBe('submitting');
    await act(async () => { pending.resolve(order); await first; });
    expect(result.current.status).toBe('confirmed');
  });

  it('does not POST when durable storage cannot save the attempt', async () => {
    window.sessionStorage.setItem('datt.pos.till.v1', 'till-storage-failure');
    const original = Storage.prototype.setItem;
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(function (this: Storage, key, value) {
      if (this === window.localStorage) throw new Error('storage denied');
      return original.call(this, key, value);
    });
    const { result } = renderHook(() => useSaleAttempt(owner));

    let outcome: Awaited<ReturnType<typeof result.current.submit>> | undefined;
    await act(async () => { outcome = await result.current.submit([item()]); });

    expect(createOrder).not.toHaveBeenCalled();
    expect(outcome).toMatchObject({ kind: 'failed', blocked: true });
    expect(result.current.status).toBe('blocked');
  });

  it('restores the full pending cart and exact operation after reload', async () => {
    createOrder.mockRejectedValue(new Error('response lost'));
    const cart = [item({ sku: 'A', qty: 1 }), item({ sku: 'B', qty: 2 })];
    const first = renderHook(() => useSaleAttempt(owner));
    await act(async () => { await first.result.current.submit(cart); });
    const firstInput = inputOf(0);
    const firstKey = keyOf(0);
    first.unmount();

    const second = renderHook(() => useSaleAttempt(owner));
    expect(second.result.current.status).toBe('indeterminate');
    expect(second.result.current.pendingCart).toEqual(cart);
    await act(async () => { await second.result.current.submit(second.result.current.pendingCart!); });

    expect(createOrder).toHaveBeenCalledTimes(2);
    expect(keyOf(1)).toBe(firstKey);
    expect(inputOf(1)).toEqual(firstInput);
  });

  it('blocks another account from replaying or replacing the pending transaction', async () => {
    createOrder.mockRejectedValue(new Error('response lost'));
    const first = renderHook(() => useSaleAttempt(owner));
    await act(async () => { await first.result.current.submit([item()]); });
    first.unmount();

    const second = renderHook(() => useSaleAttempt('70000000-0000-4000-8000-000000000002'));
    expect(second.result.current.status).toBe('blocked');
    expect(second.result.current.pendingCart).toBeNull();
    await act(async () => { await second.result.current.submit([item()]); });
    expect(createOrder).toHaveBeenCalledTimes(1);
  });

  it('mints a backend-valid key for a many-SKU basket', async () => {
    createOrder.mockRejectedValue(new Error('timeout'));
    const { result } = renderHook(() => useSaleAttempt(owner));
    const basket = Array.from({ length: 40 }, (_, index) => item({ sku: `SKU-${String(index).padStart(3, '0')}-BLK-42`, qty: 2 }));
    await act(async () => { await result.current.submit(basket); });

    expect(keyOf(0)).toMatch(/^[A-Za-z0-9._:-]{1,128}$/);
  });

  it('mints distinct references for confirmed sales in the same millisecond', async () => {
    vi.spyOn(Date, 'now').mockReturnValue(1_759_600_000_000);
    vi.spyOn(Math, 'random').mockReturnValue(0.5);
    createOrder.mockResolvedValue(order);
    const { result } = renderHook(() => useSaleAttempt(owner));
    await act(async () => { await result.current.submit([item()]); });
    await act(async () => { await result.current.submit([item()]); });

    expect(inputOf(1).reference).not.toBe(inputOf(0).reference);
    expect(inputOf(0).reference).toMatch(/^[A-Za-z0-9._:-]{1,64}$/);
  });

  it('classifies stock conflict as a definitive rejection', async () => {
    createOrder.mockRejectedValue(apiError('INSUFFICIENT_STOCK', 409, 'không đủ tồn kho'));
    const { result } = renderHook(() => useSaleAttempt(owner));
    let outcome: Awaited<ReturnType<typeof result.current.submit>> | undefined;
    await act(async () => { outcome = await result.current.submit([item()]); });

    expect(outcome).toMatchObject({ kind: 'failed', stockConflict: true, indeterminate: false });
    expect(result.current.status).toBe('rejected');
  });

  it('releases a definitive 4xx attempt and mints a new identity for the next try', async () => {
    createOrder.mockRejectedValue(apiError('VALIDATION_ERROR', 400));
    const { result } = renderHook(() => useSaleAttempt(owner));
    const cart = [item()];
    await act(async () => { await result.current.submit(cart); });
    await waitFor(() => expect(result.current.status).toBe('rejected'));
    await act(async () => { await result.current.submit(cart); });

    expect(createOrder).toHaveBeenCalledTimes(2);
    expect(keyOf(1)).not.toBe(keyOf(0));
  });

  it('blocks an idempotency conflict instead of minting a dangerous replacement key', async () => {
    createOrder.mockRejectedValue(apiError('IDEMPOTENCY_CONFLICT', 409));
    const { result } = renderHook(() => useSaleAttempt(owner));
    let outcome: Awaited<ReturnType<typeof result.current.submit>> | undefined;
    await act(async () => { outcome = await result.current.submit([item()]); });

    expect(outcome).toMatchObject({ kind: 'failed', indeterminate: true, blocked: true });
    expect(result.current.status).toBe('blocked');
    await act(async () => { await result.current.submit([item()]); });
    expect(createOrder).toHaveBeenCalledTimes(1);
  });

  it('keeps separate identities for two independent tills with the same basket', async () => {
    createOrder.mockRejectedValue(new Error('timeout'));
    const first = renderHook(() => useSaleAttempt(owner));
    await act(async () => { await first.result.current.submit([item()]); });
    first.unmount();
    window.sessionStorage.clear();

    const second = renderHook(() => useSaleAttempt(owner));
    await act(async () => { await second.result.current.submit([item()]); });

    expect(createOrder).toHaveBeenCalledTimes(2);
    expect(keyOf(1)).not.toBe(keyOf(0));
  });
});
