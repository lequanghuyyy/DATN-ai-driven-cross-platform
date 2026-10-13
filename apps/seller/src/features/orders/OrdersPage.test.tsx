import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { OrdersPage } from './OrdersPage';

const { listOrders } = vi.hoisted(() => ({ listOrders: vi.fn() }));
vi.mock('../../api/orders', () => ({ listOrders }));

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  window.history.replaceState({}, '', '/orders');
});

// Each test states its own API behaviour rather than inheriting one from a beforeEach. The
// fixture-mode tests above render the prototype baseline because nothing has been mocked, so
// the loader rejects on a missing response and the fallback path is genuinely exercised;
// the tests below say explicitly what the API answers. A default "the API is down" would
// make the offline case the implicit one, and a test that meant to assert live data would
// quietly assert the fallback instead.

async function renderOrders() {
  listOrders.mockImplementation(() => Promise.reject(new Error('Không kết nối được API (HTTP 0).')));
  render(<OrdersPage mode="default" />);
  await waitFor(() => expect(screen.getByRole('heading', { name: 'Omnichannel order ledger' })).toBeInTheDocument(), { timeout: 3000 });
}

describe('OrdersPage', () => {
  it('renders management metrics and a reusable selected-order preview', async () => {
    await renderOrders();
    expect(screen.getByLabelText('Chỉ số đơn hàng mẫu')).toHaveTextContent('186 units');
    expect(screen.getByRole('table')).toHaveTextContent('ORD-DEMO-001');
    expect(screen.getByLabelText('Chi tiết ORD-DEMO-001')).toHaveTextContent('Sarah Jenkins');
    expect(screen.getByRole('button', { name: 'Batch fulfill' })).toBeDisabled();
  });

  it('combines SKU search and status tabs', async () => {
    await renderOrders();
    fireEvent.change(screen.getByLabelText('Tìm kiếm order ledger'), { target: { value: 'JKT-APX-CHR-M' } });
    await waitFor(() => expect(screen.getByRole('table')).toHaveTextContent('ORD-DEMO-003'));
    expect(screen.getByRole('table')).not.toHaveTextContent('ORD-DEMO-001');

    fireEvent.click(screen.getByRole('tab', { name: /Confirmed/ }));
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Không có order phù hợp' })).toBeInTheDocument());
  });

  it('updates the preview and navigates to the existing detail route', async () => {
    await renderOrders();
    const secondRow = within(screen.getByRole('table')).getByText('ORD-DEMO-002').closest('tr');
    expect(secondRow).not.toBeNull();
    fireEvent.click(within(secondRow as HTMLTableRowElement).getByRole('button', { name: 'Preview ORD-DEMO-002' }));
    expect(screen.getByLabelText('Chi tiết ORD-DEMO-002')).toHaveTextContent('Kenji Tan');

    fireEvent.click(within(secondRow as HTMLTableRowElement).getByRole('button', { name: 'Chi tiết' }));
    expect(window.location.pathname).toBe('/orders/20000000-0000-4000-8000-000000000002');
  });

  it('tracks visible order selection', async () => {
    await renderOrders();
    fireEvent.click(within(screen.getByRole('table')).getByLabelText('Chọn tất cả order đang hiển thị'));
    expect(screen.getByRole('button', { name: '6 order đã chọn' })).toBeDisabled();
  });

  it('keeps explicit empty and error states', async () => {
    const { unmount } = render(<OrdersPage mode="empty" />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Chưa có đơn hàng' })).toBeInTheDocument());
    unmount();
    render(<OrdersPage mode="error" />);
    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Không thể kết nối API'));
  });
});

// ---------------------------------------------------------------------------
// Live API mode.
//
// Everything above renders the prototype baseline. The API rows below are a genuinely
// different list — "ORD-LIVE-001" exists only here — so each assertion can say which source
// it is looking at rather than inferring it from a badge.
// ---------------------------------------------------------------------------

function apiOrder(overrides: Record<string, unknown> = {}) {
  return {
    id: '00000000-0000-4000-8000-00000000000a',
    reference: 'ORD-LIVE-001',
    channel_code: 'pos',
    status: 'confirmed',
    payment_status: 'pending',
    fulfillment_status: 'pending',
    currency: 'VND',
    item_count: 2,
    total_minor: 1980000,
    placed_at: '2026-10-13T02:00:00Z',
    updated_at: '2026-10-13T02:05:00Z',
    ...overrides,
  };
}

const apiPage = (orders: unknown[], nextCursor: string | null = null) => ({ items: orders, nextCursor });
const apiOffline = () => listOrders.mockImplementation(() => Promise.reject(new Error('Không kết nối được API (HTTP 0).')));
const apiResolves = (rows: unknown[], nextCursor: string | null = null) =>
  listOrders.mockImplementation(() => Promise.resolve(apiPage(rows, nextCursor)));

describe('OrdersPage · live API', () => {
  it('renders API rows and labels the source, with no prototype columns', async () => {
    apiResolves([
      apiOrder(),
      apiOrder({ id: '00000000-0000-4000-8000-00000000000b', reference: 'ORD-LIVE-002', status: 'cancelled', cancelled_reason: 'Khách đổi ý', total_minor: 990000, item_count: 1 }),
    ]);
    render(<OrdersPage mode="default" />);

    await waitFor(() => expect(screen.getByRole('heading', { name: 'Omnichannel order ledger' })).toBeInTheDocument());
    expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument();
    expect(screen.getByRole('table')).toHaveTextContent('ORD-LIVE-001');
    expect(screen.getByRole('table')).not.toHaveTextContent('ORD-DEMO-001');
    // A cancellation reason is real data the API returns, and it is shown.
    expect(screen.getByRole('table')).toHaveTextContent('Khách đổi ý');
  });

  it('never prints a fixture figure next to a live id', async () => {
    apiResolves([apiOrder()]);
    render(<OrdersPage mode="default" />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Omnichannel order ledger' })).toBeInTheDocument());

    // The prototype metrics card and its hardcoded numbers must be gone. "186 units" was a
    // fixture constant that would sit under live ids and read as a real one.
    expect(screen.queryByLabelText('Chỉ số đơn hàng mẫu')).toBeNull();
    expect(screen.getByLabelText('Chỉ số đơn hàng tính từ Go API')).toHaveTextContent('2');
    expect(screen.queryByText(/186 units/)).toBeNull();
    expect(screen.queryByText(/34\.812,50/)).toBeNull();
  });

  it('counts metrics from the loaded rows and says the page is not the whole shop', async () => {
    apiResolves([apiOrder(), apiOrder({ id: 'x', total_minor: 990000, item_count: 1 })]);
    render(<OrdersPage mode="default" />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Omnichannel order ledger' })).toBeInTheDocument());

    const metrics = screen.getByLabelText('Chỉ số đơn hàng tính từ Go API');
    // 1980000 + 990000 minor units of VND, formatted by formatMinor and nowhere else.
    expect(metrics).toHaveTextContent('2.970.000');
    expect(metrics).toHaveTextContent('3 đơn vị');
    expect(metrics).toHaveTextContent('API không trả tổng toàn cửa hàng');
  });

  it('offers the API lifecycle vocabulary, not the prototype one', async () => {
    apiResolves([apiOrder()]);
    render(<OrdersPage mode="default" />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Omnichannel order ledger' })).toBeInTheDocument());

    // "Packed" and "Shipped" exist in the API and not in the prototype; "Completed" and
    // "Reserved" exist in the prototype and not in the API. Offering the wrong set would
    // let a reader click a tab that can never match.
    expect(screen.getByRole('tab', { name: /Packed/ })).toBeInTheDocument();
    expect(screen.getByRole('tab', { name: /Shipped/ })).toBeInTheDocument();
    expect(screen.queryByRole('tab', { name: /Completed/ })).toBeNull();
    expect(screen.queryByRole('tab', { name: /Reserved/ })).toBeNull();
  });

  it('drops the fixture-only filters rather than offering values the API rejects', async () => {
    apiResolves([apiOrder()]);
    render(<OrdersPage mode="default" />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Omnichannel order ledger' })).toBeInTheDocument());

    expect(screen.queryByLabelText('Ngày fixture')).toBeNull();
    expect(screen.queryByLabelText('Fulfillment')).toBeNull();
    // The channel list is built from the loaded rows, so it cannot promise a filter that
    // returns nothing.
    expect(screen.getByLabelText('Kênh')).toHaveTextContent('pos');
  });

  it('says the order lines were not requested rather than that the order is empty', async () => {
    // A LIST response is a summary and carries no lines by construction.
    apiResolves([apiOrder({ item_count: 3 })]);
    render(<OrdersPage mode="default" />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Omnichannel order ledger' })).toBeInTheDocument());

    expect(screen.getByRole('table')).toHaveTextContent('3 dòng · chưa tải chi tiết');
    expect(screen.queryByText('Chưa có dòng hàng')).toBeNull();
  });

  it('does not draw a lifecycle timeline the API never recorded', async () => {
    apiResolves([apiOrder()]);
    render(<OrdersPage mode="default" />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Omnichannel order ledger' })).toBeInTheDocument());

    expect(screen.getByLabelText('Chi tiết ORD-LIVE-001')).toHaveTextContent('API chưa trả lịch sử trạng thái');
    expect(screen.queryByText('Lifecycle fixture')).toBeNull();
    expect(screen.queryByText('Sarah Jenkins')).toBeNull();
  });

  it('falls back to the prototype baseline when the API is unreachable', async () => {
    apiOffline();
    render(<OrdersPage mode="default" />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Omnichannel order ledger' })).toBeInTheDocument(), { timeout: 3000 });

    expect(screen.getByText('Dữ liệu mẫu')).toBeInTheDocument();
    expect(screen.getByRole('table')).toHaveTextContent('ORD-DEMO-001');
    expect(screen.getByLabelText('Chỉ số đơn hàng mẫu')).toBeInTheDocument();
  });

  it('does not mix a live page with a fixture row when a later page fails', async () => {
    listOrders.mockResolvedValueOnce(apiPage([apiOrder()], 'cursor-2'));
    render(<OrdersPage mode="default" />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Omnichannel order ledger' })).toBeInTheDocument());

    listOrders.mockImplementationOnce(() => Promise.reject(new Error('mạng mất')));
    fireEvent.click(screen.getByRole('button', { name: 'Tải thêm' }));
    await waitFor(() => expect(screen.getByText(/Không tải được trang tiếp theo/)).toBeInTheDocument());
    // The live rows are still the ones on screen. A fallback here would replace one shop's
    // orders with the prototype's, and the reader could not tell.
    expect(screen.getByRole('table')).toHaveTextContent('ORD-LIVE-001');
    expect(screen.getByRole('table')).not.toHaveTextContent('ORD-DEMO-001');
    expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument();
  });
});
