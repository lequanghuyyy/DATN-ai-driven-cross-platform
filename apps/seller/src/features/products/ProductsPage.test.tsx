import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { listProducts, type ProductSummary } from '../../api/products';
import { RealtimeContext } from '../realtime/RealtimeProvider';
import type { RealtimeSignal } from '../realtime/manager';
import { ProductsPage } from './ProductsPage';

vi.mock('../../api/products', async (original) => ({
  ...await original<typeof import('../../api/products')>(), listProducts: vi.fn(),
}));
vi.mock('../shared/useSystemSnapshot', () => ({ useSystemSnapshot: () => ({ snapshot: null }) }));

afterEach(() => { cleanup(); vi.restoreAllMocks(); vi.mocked(listProducts).mockReset(); window.history.replaceState({}, '', '/'); });

function product(id: number, name = 'Item ' + id): ProductSummary {
  return { id: String(id), name, category: 'Shoes', currency: 'VND', status: 'active', variant_count: 1,
    on_hand: 2, reserved: 0, safety_buffer: 0, available_to_sell: 2 };
}

function returnToTab() {
  const visibility = vi.spyOn(document, 'visibilityState', 'get');
  visibility.mockReturnValue('hidden');
  fireEvent(document, new Event('visibilitychange'));
  visibility.mockReturnValue('visible');
  fireEvent(document, new Event('visibilitychange'));
  visibility.mockRestore();
}

it('shows only mapped channel logos in the catalogue and omits the two stock details', async () => {
  vi.mocked(listProducts).mockResolvedValue({
    items: [{ ...product(1), channel_codes: ['lazada', 'shopify', 'tiki', 'woocommerce'] }, product(2), { ...product(3), channel_codes: ['tiki'] }],
    nextCursor: null,
  });
  render(<ProductsPage mode="default" />);
  const table = within(await screen.findByRole('table'));
  expect(table.getByRole('columnheader', { name: 'Kênh' })).toBeVisible();
  expect(table.queryByRole('columnheader', { name: /Đang giữ|Tồn đệm/ })).toBeNull();
  const channels = within(table.getByRole('row', { name: /Item 1/ }));
  for (const name of ['Lazada', 'Shopify', 'Tiki', 'WooCommerce']) {
    expect(channels.getByRole('img', { name })).toBeVisible();
    expect(channels.getByRole('link', { name: `Mở ${name} của Item 1` }))
      .toHaveAttribute('href', `/products/1?tab=operations&channel=${name.toLowerCase()}`);
  }
  expect(table.getByText('Chưa liên kết kênh')).toBeInTheDocument();
  fireEvent.click(table.getByRole('link', { name: 'Mở Tiki của Item 3' }));
  expect(location.pathname + location.search).toBe('/products/3?tab=operations&channel=tiki');
  expect(listProducts).toHaveBeenCalledTimes(1);
});

it('leaves product controls untouched when focus triggers a live resync with identical data', async () => {
  const api = vi.mocked(listProducts).mockImplementation(async () => ({ items: [{ ...product(1), channel_codes: ['tiki'] }], nextCursor: null }));
  const subscribeChange = (listener: (signal: RealtimeSignal) => void) => {
    const resume = () => listener({ type: 'resync', reason: 'resume', at: new Date().toISOString() });
    window.addEventListener('focus', resume);
    return () => window.removeEventListener('focus', resume);
  };
  render(<RealtimeContext.Provider value={{
    available: true, status: 'live', lastReadyAt: null, lastEventAt: null, lastError: null,
    nextRetryAt: null, droppedFrames: 0, reconnectAttempt: 0, subscribeChange, resync: () => {},
  }}><ProductsPage mode="default" /></RealtimeContext.Provider>);
  const table = await screen.findByRole('table');
  const changed = vi.fn();
  const observer = new MutationObserver(changed);
  observer.observe(table, { subtree: true, attributes: true, childList: true });
  try {
    fireEvent(window, new Event('focus'));
    await waitFor(() => expect(api).toHaveBeenCalledTimes(2));
    expect(table.isConnected).toBe(true);
    expect(changed).not.toHaveBeenCalled();
  } finally {
    observer.disconnect();
  }
});

it('keeps page two mounted across tab switches, including a slow refresh and a failed retry', async () => {
  const first = { items: Array.from({ length: 20 }, (_, i) => product(i + 1)), nextCursor: 'old' };
  const second = { items: [product(21)], nextCursor: null };
  let finish!: (page: typeof second) => void;
  const api = vi.mocked(listProducts).mockResolvedValueOnce(first).mockResolvedValueOnce(second)
    .mockResolvedValueOnce({ ...first, nextCursor: 'new' })
    .mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }))
    .mockResolvedValueOnce(first).mockRejectedValueOnce(new Error('offline'));
  render(<RealtimeContext.Provider value={{
    available: true, status: 'degraded', lastReadyAt: null, lastEventAt: null, lastError: null,
    nextRetryAt: null, droppedFrames: 0, reconnectAttempt: 0, subscribeChange: () => () => {}, resync: () => {},
  }}><ProductsPage mode="default" /></RealtimeContext.Provider>);
  fireEvent.click(await screen.findByRole('button', { name: 'Trang sau' }));
  const row = (await screen.findAllByText('Item 21'))[0];
  if (!row) throw new Error('Missing second page row');
  returnToTab();
  await waitFor(() => expect(api).toHaveBeenCalledTimes(4));
  expect(api.mock.calls[3]?.[0]?.cursor).toBe('new');
  expect(row.isConnected).toBe(true);
  finish({ ...second, items: [product(21, 'Updated')] });
  expect((await screen.findAllByText('Updated'))[0]).toBe(row);
  returnToTab();
  await screen.findByText(/Chưa cập nhật được danh sách/);
  expect(row.isConnected).toBe(true);
  expect(screen.getByText('Trang 2 / 2')).toBeTruthy();
});
