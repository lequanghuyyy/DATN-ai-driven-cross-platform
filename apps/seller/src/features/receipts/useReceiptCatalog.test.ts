import { cleanup, renderHook, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { useReceiptCatalog } from './useReceiptCatalog';

const list = vi.hoisted(() => vi.fn());
vi.mock('../../api/inventory', () => ({ listInventory: list }));
afterEach(() => { cleanup(); list.mockReset(); });

it('loads all 183 variants without duplicating a row repeated across pages', async () => {
  const items = Array.from({ length: 183 }, (_, i) => ({ variant_id: String(i), sku: 'HM-' + i }));
  list.mockResolvedValueOnce({ items: items.slice(0, 100), nextCursor: 'next' })
    .mockResolvedValueOnce({ items: items.slice(99), nextCursor: null });
  const { result } = renderHook(useReceiptCatalog);
  await waitFor(() => expect(result.current.catalogLoading).toBe(false));
  expect(list.mock.calls[1]?.[0]).toEqual({ limit: 100, cursor: 'next' });
  expect(result.current.skuCatalog).toEqual(items);
});

it('aborts loading when leaving the receipt', () => {
  list.mockReturnValue(new Promise(() => {}));
  const { unmount } = renderHook(useReceiptCatalog);
  const signal = list.mock.calls[0]?.[1] as AbortSignal;
  unmount();
  expect(signal.aborted).toBe(true);
});
