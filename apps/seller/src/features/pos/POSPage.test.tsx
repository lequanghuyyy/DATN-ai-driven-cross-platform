import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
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

const apiError = (code: string) => new Error(code);

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  window.localStorage.clear();
  window.sessionStorage.clear();
  window.history.replaceState({}, '', '/pos');
});

async function renderPOS(mode: 'default' | 'empty' | 'error' = 'default') {
  render(<POSPage mode={mode} />);
  if (mode === 'default') {
    await waitFor(() => expect(screen.getByLabelText('Danh mục sản phẩm POS')).toBeInTheDocument(), { timeout: 3000 });
  }
}

async function renderLive() {
  listInventory.mockResolvedValue({ items: apiRows, nextCursor: null });
  render(<POSPage mode="default" />);
  await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());
}

describe('POSPage', () => {
  it('renders the POS terminal with product catalog and locked checkout', async () => {
    apiOffline();
    await renderPOS();
    expect(screen.getByLabelText('Trạng thái dữ liệu')).toHaveTextContent('typed fixtures');
    expect(screen.getByRole('heading', { name: 'Point of Sale' })).toBeInTheDocument();
    expect(screen.getByLabelText('Danh mục sản phẩm POS')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Xác nhận bán hàng' })).toBeDisabled();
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
    fireEvent.click(screen.getByRole('tab', { name: 'Xung đột tồn kho đồng thời' }));
    expect(screen.getByRole('alert')).toHaveTextContent('SHOE-001-BLK-42');
    expect(screen.getByRole('button', { name: /Tự điều chỉnh/ })).toBeInTheDocument();
  });

  it('simulator switcher shows network outage banner', async () => {
    apiOffline();
    await renderPOS();
    fireEvent.click(screen.getByRole('tab', { name: 'Mất mạng / Khóa' }));
    expect(screen.getByRole('status')).toHaveTextContent('pos_77a9b');
  });

  it('keeps explicit empty and error states', async () => {
    const { unmount } = render(<POSPage mode="empty" />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Chưa có dữ liệu POS' })).toBeInTheDocument());
    unmount();
    render(<POSPage mode="error" />);
    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Không thể tải dữ liệu'));
  });
});

// Kept separate because the sell path is the part that MUST differ between the two sources. A
// test that cannot tell them apart cannot catch a till quietly selling from fixture rows.
describe('POSPage selling through the Go API', () => {
  it('prices the shelf from price_minor and enables checkout only after adding a sellable item', async () => {
    await renderLive();
    const catalog = screen.getByLabelText('Danh mục sản phẩm POS');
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
    createOrder.mockRejectedValue(apiError('INSUFFICIENT_STOCK'));
    await renderLive();
    fireEvent.click(screen.getByRole('button', { name: 'Thêm SHOE-001-BLK-42 vào giỏ' }));
    fireEvent.click(screen.getByRole('button', { name: 'Xác nhận bán hàng' }));

    const alert = await screen.findByRole('alert');
    // A cashier who cleared the basket here would have nothing to press F9 on, and the units
    // are still on the shelf — the basket is the one thing that must survive a 409.
    expect(alert).toHaveTextContent('Giỏ vẫn giữ nguyên');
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
    expect(screen.queryByLabelText('Chỉ số ca bán POS')).not.toBeInTheDocument();
  });

  it('names the API as the source on the data notice', async () => {
    await renderLive();
    expect(screen.getByLabelText('Trạng thái dữ liệu')).toHaveTextContent('Dữ liệu thật');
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

  it('shows a payable total that matches the product price, with no invented discount', async () => {
    // No voucher is applied by the backend, so none may be shown on the till's total.
    await renderLive();
    fireEvent.click(screen.getByRole('button', { name: 'Thêm SHOE-001-BLK-42 vào giỏ' }));
    expect(screen.queryByText('Giảm giá voucher')).toBeNull();
    expect(screen.queryByPlaceholderText('WELCOME-INSTORE')).toBeNull();
    expect(screen.getByLabelText('Tổng thanh toán')).toHaveTextContent('990.000');
  });
});