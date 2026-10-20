import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiRequestError } from '../../core/api-error';
import { POSPage } from './POSPage';

const { listInventory, createOrder } = vi.hoisted(() => ({ listInventory: vi.fn(), createOrder: vi.fn() }));
vi.mock('../../api/inventory', () => ({ listInventory }));
vi.mock('../../api/orders', () => ({ createOrder }));

const inventoryRow = (overrides: Record<string, unknown> = {}) => ({
  variant_id: '20000000-0000-4000-8000-000000000001',
  product_id: '10000000-0000-4000-8000-000000000001',
  sku: 'SHOE-001-BLK-42',
  product_name: 'Running Shoe 001',
  category: 'FOOTWEAR',
  color: 'BLACK',
  size: '42',
  price_minor: 990000,
  currency: 'VND',
  on_hand: 12,
  reserved: 3,
  safety_buffer: 2,
  available_to_sell: 7,
  version: 4,
  ...overrides,
});

// The seeded catalogue and the POS fixture are different lists wearing similar labels: the
// fixture has "AeroGlide Runner 001" at 1.850.000₫, the seed has "Running Shoe 001" at
// 990.000₫. Every assertion below can therefore say which source it is looking at.
const apiRows = [
  inventoryRow(),
  inventoryRow({ variant_id: '20000000-0000-4000-8000-000000000002', sku: 'SOCK-002-WHT-M', product_name: 'Performance Grip Socks', category: 'ACCESSORIES', color: 'WHITE', size: 'M', price_minor: 120000, available_to_sell: 0, on_hand: 0 }),
];

const apiOffline = () => listInventory.mockRejectedValue(new Error('Không kết nối được API (HTTP 0).'));

const soldOrder = {
  id: '30000000-0000-4000-8000-000000000001',
  reference: 'POS-20261004-0001',
  channel_code: 'pos',
  status: 'confirmed',
  payment_status: 'pending',
  fulfillment_status: 'pending',
  currency: 'VND',
  item_count: 1,
  total_minor: 990000,
  placed_at: '2026-10-04T09:00:00Z',
  updated_at: '2026-10-04T09:00:00Z',
};

const apiError = (code: string, status = 500) => new ApiRequestError({ code, message: code, request_id: 'req-pos' }, status);

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((yes) => { resolve = yes; });
  return { promise, resolve };
}

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  window.localStorage.clear();
  window.sessionStorage.clear();
  window.history.replaceState({}, '', '/pos');
});

async function renderPOS(mode: 'default' | 'empty' | 'error' = 'default') {
  render(<POSPage mode={mode} userId="user-1" />);
  if (mode === 'default') {
    await waitFor(() => expect(screen.getByLabelText('Danh mục sản phẩm')).toBeInTheDocument(), { timeout: 3000 });
  }
}

async function renderLive(rows = apiRows) {
  listInventory.mockResolvedValue({ items: rows, nextCursor: null });
  render(<POSPage mode="default" userId="user-1" />);
  // The live shelf is identified by what it renders: the seeded product name and the seeded
  // price. The fixture shelf has neither.
  await waitFor(() => expect(screen.getByLabelText('Danh mục sản phẩm')).toHaveTextContent('Running Shoe 001'));
}

describe('POSPage', () => {
  it('renders the POS terminal with product catalog and locked checkout', async () => {
    apiOffline();
    await renderPOS();
    expect(screen.getByRole('heading', { level: 1, name: 'Bán tại quầy' })).toBeInTheDocument();
    expect(screen.getByLabelText('Danh mục sản phẩm')).toBeInTheDocument();
    // A fixture shelf may not sell: the button stays disabled until a real order can be sent.
    expect(screen.getByRole('button', { name: 'Xác nhận bán hàng' })).toBeDisabled();
    // The till explains why it cannot sell, rather than offering a button that does nothing.
    expect(screen.getByText(/Chưa thể bán/)).toBeInTheDocument();
  });

  it('adds in-stock products to cart and updates subtotal', async () => {
    apiOffline();
    await renderPOS();
    fireEvent.click(screen.getByRole('button', { name: 'Thêm SHOE-001-BLK-42 vào giỏ' }));
    expect(screen.getByLabelText('Danh sách sản phẩm trong giỏ')).toHaveTextContent('AeroGlide Runner 001');
    expect(screen.getByLabelText('Tổng thanh toán')).toHaveTextContent('1.850.000');
  });

  it('out-of-stock products have disabled add button', async () => {
    apiOffline();
    await renderPOS();
    expect(screen.getByRole('button', { name: 'Hết hàng SHOE-OXF-BRN-41' })).toBeDisabled();
  });

  it('simulator switcher shows conflict banner', async () => {
    apiOffline();
    await renderPOS();
    fireEvent.click(screen.getByRole('tab', { name: 'Xung đột tồn kho' }));
    expect(screen.getByRole('alert')).toHaveTextContent('SHOE-001-BLK-42');
    expect(screen.getByRole('button', { name: /Tự điều chỉnh/ })).toBeInTheDocument();
  });

  it('simulator switcher shows network outage banner', async () => {
    apiOffline();
    await renderPOS();
    fireEvent.click(screen.getByRole('tab', { name: 'Mất mạng / Khoá' }));
    expect(screen.getByRole('status')).toHaveTextContent('pos_77a9b');
  });

  it('keeps explicit empty and error states', async () => {
    const { unmount } = render(<POSPage mode="empty" userId="user-1" />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Chưa có sản phẩm để bán' })).toBeInTheDocument());
    unmount();
    render(<POSPage mode="error" userId="user-1" />);
    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Không thể tải dữ liệu'));
  });
});

// Kept separate because the sell path is the part that MUST differ between the two sources. A
// test that cannot tell them apart cannot catch a till quietly selling from fixture rows.
describe('POSPage selling through the Go API', () => {
  it('prices the shelf from price_minor and enables checkout only after adding a sellable item', async () => {
    await renderLive();
    const catalog = screen.getByLabelText('Danh mục sản phẩm');
    expect(catalog).toHaveTextContent('990.000');
    // The prototype's fixture says 1.850.000 for this SKU. Whichever source won, the price on
    // the shelf is the one the order endpoint will charge.
    expect(catalog).not.toHaveTextContent('1.850.000');

    // A live catalogue does not make an empty basket a valid order.
    const confirm = screen.getByRole('button', { name: 'Xác nhận bán hàng' });
    expect(confirm).toBeDisabled();
    fireEvent.click(screen.getByRole('button', { name: 'Thêm SHOE-001-BLK-42 vào giỏ' }));
    expect(screen.getByLabelText('Danh sách sản phẩm trong giỏ')).toHaveTextContent('SHOE-001-BLK-42');
    expect(confirm).toBeEnabled();
    // Merely checking button state must not submit a real order.
    expect(createOrder).not.toHaveBeenCalled();
  });

  it('never posts a sale in fixture mode', async () => {
    apiOffline();
    await renderPOS();
    fireEvent.click(screen.getByRole('button', { name: 'Thêm SHOE-001-BLK-42 vào giỏ' }));
    expect(createOrder).not.toHaveBeenCalled();
  });

  it('posts the cart and shows a receipt built from the server total', async () => {
    createOrder.mockResolvedValue(soldOrder);
    await renderLive();
    fireEvent.click(screen.getByRole('button', { name: 'Thêm SHOE-001-BLK-42 vào giỏ' }));
    fireEvent.click(screen.getByRole('button', { name: 'Xác nhận bán hàng' }));

    await waitFor(() => expect(createOrder).toHaveBeenCalledTimes(1));
    const [input, key] = createOrder.mock.calls[0] as [{ lines: { sku: string; quantity: number }[] }, string];
    expect(input.lines).toEqual([{ sku: 'SHOE-001-BLK-42', quantity: 1 }]);
    // The key must be a real header value the backend accepts, not empty and not carrying a
    // character the Idempotency-Key pattern rejects.
    expect(key).toMatch(/^[A-Za-z0-9._:-]{1,128}$/);

    const receipt = await screen.findByRole('status');
    expect(receipt).toHaveTextContent('POS-20261004-0001');
    expect(receipt).toHaveTextContent('990.000');
    expect(receipt).toHaveTextContent('Thanh toán: chưa được xác nhận');
    // The basket is emptied only after the server confirmed the sale.
    await waitFor(() => expect(screen.getByLabelText('Danh sách sản phẩm trong giỏ')).toHaveTextContent('Giỏ hàng đang trống'));
  });

  it('re-sends the SAME idempotency key after a failed sale', async () => {
    // The failure modes that matter (a 503, a dropped socket) may have committed the order
    // before the answer was lost. Pressing F9 again must replay, not sell a second time.
    createOrder.mockRejectedValue(apiError('INTERNAL_ERROR'));
    await renderLive();
    fireEvent.click(screen.getByRole('button', { name: 'Thêm SHOE-001-BLK-42 vào giỏ' }));

    fireEvent.click(screen.getByRole('button', { name: 'Xác nhận bán hàng' }));
    await waitFor(() => expect(createOrder).toHaveBeenCalledTimes(1));
    await screen.findByRole('alert');

    fireEvent.click(screen.getByRole('button', { name: 'Xác nhận bán hàng' }));
    await waitFor(() => expect(createOrder).toHaveBeenCalledTimes(2));

    const keys = createOrder.mock.calls.map((call) => call[1] as string);
    expect(keys[1]).toBe(keys[0]);
  });

  it('keeps the cart and explains the replay after a stock conflict', async () => {
    createOrder.mockRejectedValue(apiError('INSUFFICIENT_STOCK', 409));
    await renderLive();
    fireEvent.click(screen.getByRole('button', { name: 'Thêm SHOE-001-BLK-42 vào giỏ' }));
    fireEvent.click(screen.getByRole('button', { name: 'Xác nhận bán hàng' }));

    const alert = await screen.findByRole('alert');
    // A cashier who cleared the basket here would have nothing to press F9 on, and the units
    // are still on the shelf — the basket is the one thing that must survive a 409.
    expect(alert).toHaveTextContent('Giao dịch bị từ chối');
    expect(screen.getByLabelText('Danh sách sản phẩm trong giỏ')).toHaveTextContent('Running Shoe 001');
  });

  it('caps a basket that exceeds what the live row still allows', async () => {
    // available_to_sell is 7; the counter taps 12 times. What is sent is 7, because the
    // backend is about to reject anything above it.
    createOrder.mockResolvedValue(soldOrder);
    await renderLive();
    const add = screen.getByRole('button', { name: 'Thêm SHOE-001-BLK-42 vào giỏ' });
    for (let tap = 0; tap < 12; tap += 1) fireEvent.click(add);
    fireEvent.click(screen.getByRole('button', { name: 'Xác nhận bán hàng' }));

    await waitFor(() => expect(createOrder).toHaveBeenCalled());
    const [input] = createOrder.mock.calls[0] as [{ lines: { quantity: number }[] }];
    expect(input.lines[0]?.quantity).toBe(7);
  });

  it('re-reads the shelf after a sale so the next customer is not offered sold stock', async () => {
    createOrder.mockResolvedValue(soldOrder);
    await renderLive();
    fireEvent.click(screen.getByRole('button', { name: 'Thêm SHOE-001-BLK-42 vào giỏ' }));
    fireEvent.click(screen.getByRole('button', { name: 'Xác nhận bán hàng' }));
    await waitFor(() => expect(createOrder).toHaveBeenCalledTimes(1));

    await waitFor(() => expect(listInventory).toHaveBeenCalledTimes(2));
  });

  it('withdraws the shift metric cards, which no endpoint feeds', async () => {
    await renderLive();
    // "₫ 12.4M" was the prototype's own figure for a shelf of six. With no orders read
    // endpoint there is nothing honest to put there, and three em-dashes are worse than none.
    expect(screen.queryByLabelText('Chỉ số ca bán')).not.toBeInTheDocument();
  });

  it('sells two identical baskets as two distinct orders', async () => {
    // The same shoes, twice, in one shift. The first sale is confirmed, so its key is spent:
    // the second must be a new key, or the backend replays the first order to the wrong customer.
    createOrder.mockResolvedValue(soldOrder);
    await renderLive();
    const add = () => fireEvent.click(screen.getByRole('button', { name: 'Thêm SHOE-001-BLK-42 vào giỏ' }));
    const confirm = () => fireEvent.click(screen.getByRole('button', { name: 'Xác nhận bán hàng' }));

    add();
    confirm();
    await waitFor(() => expect(createOrder).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(screen.getByLabelText('Danh sách sản phẩm trong giỏ')).toHaveTextContent('Giỏ hàng đang trống'));

    add();
    confirm();
    await waitFor(() => expect(createOrder).toHaveBeenCalledTimes(2));

    const keys = createOrder.mock.calls.map((call) => call[1] as string);
    expect(keys[1]).not.toBe(keys[0]);
  });

  it('blocks a new sale while the device is offline', async () => {
    await renderLive();
    fireEvent.click(screen.getByRole('button', { name: 'Thêm SHOE-001-BLK-42 vào giỏ' }));
    expect(screen.getByRole('button', { name: 'Xác nhận bán hàng' })).toBeEnabled();

    act(() => { window.dispatchEvent(new Event('offline')); });

    expect(screen.getByText('Mất kết nối mạng.')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Xác nhận bán hàng' })).toBeDisabled();
  });

  it('says the outcome is unknown when the response is lost, and replays the same key', async () => {
    // A dropped socket may have committed the order. The till must NOT claim it sold, must NOT
    // claim it did not, and must replay the SAME key on the next press.
    createOrder.mockRejectedValue(new Error('Không kết nối được API (HTTP 0).'));
    await renderLive();
    fireEvent.click(screen.getByRole('button', { name: 'Thêm SHOE-001-BLK-42 vào giỏ' }));

    fireEvent.click(screen.getByRole('button', { name: 'Xác nhận bán hàng' }));
    await waitFor(() => expect(createOrder).toHaveBeenCalledTimes(1));
    expect(await screen.findByText('Chưa xác định được kết quả giao dịch.')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Xác nhận bán hàng' }));
    await waitFor(() => expect(createOrder).toHaveBeenCalledTimes(2));
    const keys = createOrder.mock.calls.map((call) => call[1] as string);
    expect(keys[1]).toBe(keys[0]);
  });

  it('cannot clear an indeterminate cart and lose its transaction identity', async () => {
    createOrder.mockRejectedValue(new Error('Không kết nối được API (HTTP 0).'));
    await renderLive();
    fireEvent.click(screen.getByRole('button', { name: 'Thêm SHOE-001-BLK-42 vào giỏ' }));
    fireEvent.click(screen.getByRole('button', { name: 'Xác nhận bán hàng' }));
    await screen.findByText('Chưa xác định được kết quả giao dịch.');

    const clear = screen.getByRole('button', { name: 'Xóa giỏ' });
    const cancel = screen.getByRole('button', { name: 'Hủy đơn' });
    expect(clear).toBeDisabled();
    expect(cancel).toBeDisabled();
    fireEvent.click(clear);
    fireEvent.click(cancel);

    expect(screen.getByLabelText('Danh sách sản phẩm trong giỏ')).toHaveTextContent('SHOE-001-BLK-42');
    expect(createOrder).toHaveBeenCalledTimes(1);
  });

  it('restores and replays the same pending transaction after a page reload', async () => {
    createOrder.mockRejectedValue(new Error('Không kết nối được API (HTTP 0).'));
    await renderLive();
    fireEvent.click(screen.getByRole('button', { name: 'Thêm SHOE-001-BLK-42 vào giỏ' }));
    fireEvent.click(screen.getByRole('button', { name: 'Xác nhận bán hàng' }));
    await waitFor(() => expect(createOrder).toHaveBeenCalledTimes(1));
    const firstInput = createOrder.mock.calls[0]?.[0];
    const firstKey = createOrder.mock.calls[0]?.[1];

    cleanup();
    await renderLive();
    expect(await screen.findByText('Chưa xác định được kết quả giao dịch.')).toBeInTheDocument();
    expect(screen.getByLabelText('Danh sách sản phẩm trong giỏ')).toHaveTextContent('SHOE-001-BLK-42');
    fireEvent.click(screen.getByRole('button', { name: 'Xác nhận bán hàng' }));
    await waitFor(() => expect(createOrder).toHaveBeenCalledTimes(2));

    expect(createOrder.mock.calls[1]?.[0]).toEqual(firstInput);
    expect(createOrder.mock.calls[1]?.[1]).toBe(firstKey);
  });

  it('locks every cart mutation while the order request is in flight', async () => {
    const pending = deferred<typeof soldOrder>();
    createOrder.mockReturnValue(pending.promise);
    await renderLive();
    const add = screen.getByRole('button', { name: 'Thêm SHOE-001-BLK-42 vào giỏ' });
    fireEvent.click(add);
    fireEvent.click(add);
    fireEvent.click(screen.getByRole('button', { name: 'Xác nhận bán hàng' }));
    await waitFor(() => expect(createOrder).toHaveBeenCalledTimes(1));

    expect(add).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Xóa SHOE-001-BLK-42 khỏi giỏ' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Giảm số lượng SHOE-001-BLK-42' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Tăng số lượng SHOE-001-BLK-42' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Xóa giỏ' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Hủy đơn' })).toBeDisabled();
    expect((createOrder.mock.calls[0]?.[0] as { lines: { quantity: number }[] }).lines[0]?.quantity).toBe(2);

    await act(async () => { pending.resolve({ ...soldOrder, item_count: 2, total_minor: 1980000 }); await pending.promise; });
  });

  it('formats a USD cart from the selected product rather than the first catalogue row', async () => {
    const usd = inventoryRow({
      variant_id: '20000000-0000-4000-8000-000000000009', sku: 'USD-SHOE-42', product_name: 'USD Shoe',
      price_minor: 12900, currency: 'USD', available_to_sell: 3, on_hand: 3, reserved: 0, safety_buffer: 0,
    });
    await renderLive([inventoryRow(), usd]);
    fireEvent.click(screen.getByRole('button', { name: 'Thêm USD-SHOE-42 vào giỏ' }));

    const total = screen.getByLabelText('Tổng thanh toán');
    expect(total).toHaveTextContent('129');
    expect(total).toHaveTextContent('US$');
    expect(total).not.toHaveTextContent('12.900');
  });

  it('refuses to add a second currency to the current cart', async () => {
    const usd = inventoryRow({
      variant_id: '20000000-0000-4000-8000-000000000009', sku: 'USD-SHOE-42', product_name: 'USD Shoe',
      price_minor: 12900, currency: 'USD', available_to_sell: 3, on_hand: 3, reserved: 0, safety_buffer: 0,
    });
    await renderLive([inventoryRow(), usd]);
    fireEvent.click(screen.getByRole('button', { name: 'Thêm SHOE-001-BLK-42 vào giỏ' }));
    fireEvent.click(screen.getByRole('button', { name: 'Thêm USD-SHOE-42 vào giỏ' }));

    expect(screen.getByRole('alert')).toHaveTextContent('Một giỏ hàng chỉ dùng một loại tiền');
    expect(screen.getByLabelText('Danh sách sản phẩm trong giỏ')).not.toHaveTextContent('USD-SHOE-42');
    expect(screen.getByLabelText('Tổng thanh toán')).toHaveTextContent('990.000');
    expect(createOrder).not.toHaveBeenCalled();
  });

  it('shows a payable total that matches the product price, with no invented discount', async () => {
    // No voucher is applied by the backend, so none may be shown on the till's total.
    await renderLive();
    fireEvent.click(screen.getByRole('button', { name: 'Thêm SHOE-001-BLK-42 vào giỏ' }));
    expect(screen.queryByText('Giảm giá voucher')).toBeNull();
    expect(screen.queryByPlaceholderText('WELCOME-INSTORE')).toBeNull();
    expect(screen.getByLabelText('Tổng thanh toán')).toHaveTextContent('990.000');
  });
});
