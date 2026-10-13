import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiRequestError } from '../../core/api-error';
import { InventoryDetailPage } from './InventoryDetailPage';

const { getInventoryBySku, adjustInventory } = vi.hoisted(() => ({
  getInventoryBySku: vi.fn(),
  adjustInventory: vi.fn(),
}));
vi.mock('../../api/inventory', async (importOriginal) => ({
  ...(await importOriginal<Record<string, unknown>>()),
  getInventoryBySku,
  adjustInventory,
}));

const { listReservationsMock, releaseHoldMock, getReservationMock } = vi.hoisted(() => ({
  listReservationsMock: vi.fn(),
  releaseHoldMock: vi.fn(),
  getReservationMock: vi.fn(),
}));
vi.mock('../../api/reservations', async (importOriginal) => ({
  ...(await importOriginal<Record<string, unknown>>()),
  listReservations: listReservationsMock,
  releaseHold: releaseHoldMock,
  getReservation: getReservationMock,
}));

const snapshot = {
  variant_id: 'variant-42', product_id: 'product-1', sku: 'SHOE-001-BLK-42', color: 'BLACK', size: '42',
  on_hand: 10, reserved: 8, safety_buffer: 1, available_to_sell: 42, version: 7,
};

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  window.history.replaceState({}, '', '/inventory/SHOE-001-BLK-42');
});

describe('InventoryDetailPage', () => {
  it('replaces fixture stock anchors with the backend snapshot without deriving ATS', async () => {
    getInventoryBySku.mockResolvedValue(snapshot);
    render(<InventoryDetailPage sku="SHOE-001-BLK-42" mode="default" />);

    await waitFor(() => expect(screen.getByRole('heading', { name: 'Pro Lightweight Runner 001' })).toBeInTheDocument());
    await waitFor(() => expect(screen.getByText('Go API snapshot · v7')).toBeInTheDocument());
    const stock = screen.getByLabelText('Stock snapshot');
    expect(stock).toHaveTextContent('On Hand (10)');
    expect(stock).toHaveTextContent('Reserved (8)');
    expect(stock).toHaveTextContent('Safety Buffer (1)');
    expect(stock).toHaveTextContent('42 units');
    expect(getInventoryBySku).toHaveBeenCalledWith('SHOE-001-BLK-42', expect.any(AbortSignal));
  });

  it('keeps prototype evidence explicit and mutations disabled', async () => {
    getInventoryBySku.mockResolvedValue(snapshot);
    render(<InventoryDetailPage sku="SHOE-001-BLK-42" mode="default" />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Inventory level & velocity history' })).toBeInTheDocument());

    expect(screen.getByText('Prototype event history, không phải audit ledger từ backend.')).toBeInTheDocument();
    expect(screen.getByText('PostgreSQL row locking', { exact: false })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Điều chỉnh tồn' })).toBeDisabled();
    expect(screen.getByRole('button', { name: '30 ngày' })).toBeDisabled();
  });

  it('falls back to the labelled baseline and retries the API', async () => {
    getInventoryBySku.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce(snapshot);
    render(<InventoryDetailPage sku="SHOE-001-BLK-42" mode="default" />);
    await waitFor(() => expect(screen.getByText('Fixture baseline · API không khả dụng')).toBeInTheDocument());
    expect(screen.getByLabelText('Stock snapshot')).toHaveTextContent('On Hand (15)');

    fireEvent.click(screen.getByRole('button', { name: 'Thử lại API' }));
    await waitFor(() => expect(screen.getByText('Go API snapshot · v7')).toBeInTheDocument());
    expect(getInventoryBySku).toHaveBeenCalledTimes(2);
  });

  it('renders an explicit missing dossier state', async () => {
    getInventoryBySku.mockRejectedValue(new Error('missing'));
    render(<InventoryDetailPage sku="MISSING" mode="default" />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Không tìm thấy inventory dossier' })).toBeInTheDocument());
  });
});

// The adjustment form is the only control on this screen that writes. These cases are about
// what it refuses to send: a blank reason is an audit hole, and an unbounded retry is a
// double decrement.
describe('InventoryDetailPage · stock adjustment', () => {
  it('refuses to send an adjustment without a reason', async () => {
    getInventoryBySku.mockResolvedValue({ sku: 'SHOE-001-BLK-41', on_hand: 12, reserved: 0, safety_buffer: 0, available_to_sell: 12, version: 4 });
    render(<InventoryDetailPage mode="default" sku="SHOE-001-BLK-41" />);
    await waitFor(() => expect(screen.getByLabelText('Điều chỉnh tồn kho')).toBeInTheDocument());

    fireEvent.change(screen.getByLabelText('Số lượng'), { target: { value: '2' } });
    fireEvent.click(screen.getByRole('button', { name: 'Ghi điều chỉnh' }));
    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Cần nhập lý do'));
    expect(adjustInventory).not.toHaveBeenCalled();
  });

  it('reuses one idempotency key for a retried attempt so the write cannot double', async () => {
    adjustInventory.mockRejectedValue(new Error('Mạng tạm thời không phản hồi.'));
    getInventoryBySku.mockResolvedValue({ sku: 'SHOE-001-BLK-41', on_hand: 12, reserved: 0, safety_buffer: 0, available_to_sell: 12, version: 4 });
    render(<InventoryDetailPage mode="default" sku="SHOE-001-BLK-41" />);
    await waitFor(() => expect(screen.getByLabelText('Điều chỉnh tồn kho')).toBeInTheDocument());

    fireEvent.change(screen.getByLabelText('Lý do'), { target: { value: 'Kiểm kê tổn thất' } });
    fireEvent.click(screen.getByRole('button', { name: 'Ghi điều chỉnh' }));
    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Mạng tạm thời'));
    fireEvent.click(screen.getByRole('button', { name: 'Ghi điều chỉnh' }));
    await waitFor(() => expect(adjustInventory).toHaveBeenCalledTimes(2));

    const firstKey = adjustInventory.mock.calls[0]?.[1];
    const secondKey = adjustInventory.mock.calls[1]?.[1];
    // Same key: the server replays the first response instead of applying the delta twice.
    expect(secondKey).toBe(firstKey);
    expect(adjustInventory.mock.calls[1]?.[0]).toEqual({ sku: 'SHOE-001-BLK-41', delta: 1, reason: 'Kiểm kê tổn thất' });
  });

  it('shows what the write produced and starts a fresh key afterwards', async () => {
    adjustInventory.mockResolvedValue({ sku: 'SHOE-001-BLK-41', on_hand: 13, reserved: 0, safety_buffer: 0, available_to_sell: 13, version: 5, reason: 'Kiểm kê tổn thất' });
    getInventoryBySku.mockResolvedValue({ sku: 'SHOE-001-BLK-41', on_hand: 12, reserved: 0, safety_buffer: 0, available_to_sell: 12, version: 4 });
    render(<InventoryDetailPage mode="default" sku="SHOE-001-BLK-41" />);
    await waitFor(() => expect(screen.getByLabelText('Điều chỉnh tồn kho')).toBeInTheDocument());

    fireEvent.change(screen.getByLabelText('Lý do'), { target: { value: 'Kiểm kê tổn thất' } });
    fireEvent.click(screen.getByRole('button', { name: 'Ghi điều chỉnh' }));
    await waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('còn 13'));
    // The figures are re-read rather than patched locally: a local patch would be the screen
    // asserting a number the core has not confirmed.
    await waitFor(() => expect(getInventoryBySku).toHaveBeenCalledTimes(2));

    fireEvent.change(screen.getByLabelText('Lý do'), { target: { value: 'Kiểm kê tổn thất' } });
    fireEvent.click(screen.getByRole('button', { name: 'Ghi điều chỉnh' }));
    await waitFor(() => expect(adjustInventory).toHaveBeenCalledTimes(2));
    // A deliberate repeat is a NEW request, not a replay of the one that already landed.
    expect(adjustInventory.mock.calls[1]?.[1]).not.toBe(adjustInventory.mock.calls[0]?.[1]);
  });

  it('hides the form entirely when the canonical balance did not load', async () => {
    getInventoryBySku.mockRejectedValue(new Error('Không kết nối được API (HTTP 0).'));
    render(<InventoryDetailPage mode="default" sku="SHOE-001-BLK-41" />);
    await waitFor(() => expect(screen.getByText(/Chưa tải được số liệu tồn|prototype dossier/i)).toBeInTheDocument());
    // Writing stock the screen is not displaying is the one thing this placement prevents.
    expect(screen.queryByLabelText('Điều chỉnh tồn kho')).toBeNull();
  });
});

// The hold ledger is the audit surface the balance's `reserved` figure cannot be. These cases
// pin the two things that make it useful: it is filtered to THIS variant, and it offers the
// move the API actually serves rather than a permanent set of buttons.
describe('InventoryDetailPage · hold ledger', () => {
  beforeEach(() => {
    listReservationsMock.mockReset();
    getInventoryBySku.mockReset();
  });

  it('asks the API for this variant and not for the whole ledger', async () => {
    getInventoryBySku.mockResolvedValue({ variant_id: 'v-41', product_id: 'p-1', sku: 'SHOE-001-BLK-41', color: 'BLACK', size: '41', on_hand: 12, reserved: 2, safety_buffer: 0, available_to_sell: 10, version: 4 });
    listReservationsMock.mockResolvedValue({ items: [], nextCursor: null });
    render(<InventoryDetailPage mode="default" sku="SHOE-001-BLK-41" />);
    await waitFor(() => expect(screen.getByLabelText('Sổ giữ chỗ đọc từ Go API')).toBeInTheDocument());
    await waitFor(() => expect(listReservationsMock).toHaveBeenCalledWith(
      expect.objectContaining({ variant_id: 'v-41' }), expect.anything(),
    ));
  });

  it('offers the terminal moves only while the hold is active', async () => {
    getInventoryBySku.mockResolvedValue({ variant_id: 'v-41', product_id: 'p-1', sku: 'SHOE-001-BLK-41', color: 'BLACK', size: '41', on_hand: 12, reserved: 2, safety_buffer: 0, available_to_sell: 10, version: 4 });
    listReservationsMock.mockResolvedValue({
      items: [
        { id: '11111111-1111-4111-8111-111111111111', variant_id: 'v-41', order_id: 'o-1', quantity: 2, status: 'ACTIVE', created_at: '2026-10-13T00:00:00Z', expires_at: '2026-10-13T01:00:00Z', updated_at: '2026-10-13T00:00:00Z', confirmed_at: null, sku: 'SHOE-001-BLK-41', is_due: false, is_held: true, has_order: true },
        { id: '22222222-2222-4222-8222-222222222222', variant_id: 'v-41', order_id: 'o-2', quantity: 1, status: 'CONFIRMED', created_at: '2026-10-12T00:00:00Z', expires_at: '2026-10-12T01:00:00Z', updated_at: '2026-10-12T00:30:00Z', confirmed_at: '2026-10-12T00:30:00Z', sku: 'SHOE-001-BLK-41', is_due: false, is_held: false, has_order: true },
      ],
      nextCursor: null,
    });
    render(<InventoryDetailPage mode="default" sku="SHOE-001-BLK-41" />);
    const ledger = await screen.findByLabelText('Sổ giữ chỗ đọc từ Go API');
    expect(ledger).toHaveTextContent('Đang giữ');
    expect(ledger).toHaveTextContent('Đã bán');

    const activeRow = within(ledger).getAllByRole('row')[1]!;
    expect(within(activeRow as HTMLElement).getByRole('button', { name: 'Bán ra' })).toBeEnabled();
    // `expire` is offered only when the clock says the hold is due. The API refuses it
    // otherwise, and a button that is always there and always fails teaches the operator the
    // route is broken.
    expect(within(activeRow as HTMLElement).queryByRole('button', { name: 'Hết hạn ngay' })).toBeNull();

    const settledRow = within(ledger).getAllByRole('row')[2]!;
    expect(within(settledRow as HTMLElement).queryByRole('button', { name: 'Bán ra' })).toBeNull();
    expect(settledRow).toHaveTextContent('Không còn chuyển trạng thái nào');
  });

  it('sends the move with a key naming the hold and the action, then re-reads', async () => {
    getInventoryBySku.mockResolvedValue({ variant_id: 'v-41', product_id: 'p-1', sku: 'SHOE-001-BLK-41', color: 'BLACK', size: '41', on_hand: 12, reserved: 2, safety_buffer: 0, available_to_sell: 10, version: 4 });
    listReservationsMock.mockResolvedValue({
      items: [{ id: '11111111-1111-4111-8111-111111111111', variant_id: 'v-41', order_id: 'o-1', quantity: 2, status: 'ACTIVE', created_at: '2026-10-13T00:00:00Z', expires_at: '2026-10-13T01:00:00Z', updated_at: '2026-10-13T00:00:00Z', confirmed_at: null, sku: 'SHOE-001-BLK-41', is_due: true, is_held: true, has_order: true }],
      nextCursor: null,
    });
    releaseHoldMock.mockResolvedValue({ id: '11111111-1111-4111-8111-111111111111', variant_id: 'v-41', order_id: 'o-1', quantity: 2, status: 'RELEASED', created_at: '2026-10-13T00:00:00Z', expires_at: '2026-10-13T01:00:00Z', updated_at: '2026-10-13T00:10:00Z', confirmed_at: null });
    render(<InventoryDetailPage mode="default" sku="SHOE-001-BLK-41" />);
    const ledger = await screen.findByLabelText('Sổ giữ chỗ đọc từ Go API');
    // Scoped to the table: the ledger renders cards AND a table, with CSS picking one by
    // width. jsdom applies no media query, so both are in the document and an unscoped query
    // matches every button twice.
    const table = within(ledger).getByRole('table');
    fireEvent.click(within(table).getByRole('button', { name: 'Giải phóng' }));
    await waitFor(() => expect(releaseHoldMock).toHaveBeenCalledWith(
      '11111111-1111-4111-8111-111111111111',
      '11111111-1111-4111-8111-111111111111:release',
    ));
    // Both the ledger and the balance are re-read: a row patched locally would show a release
    // the core has not confirmed.
    await waitFor(() => expect(listReservationsMock.mock.calls.length).toBeGreaterThan(1));
  });

  it('shows the API refusal rather than pretending the hold moved', async () => {
    getInventoryBySku.mockResolvedValue({ variant_id: 'v-41', product_id: 'p-1', sku: 'SHOE-001-BLK-41', color: 'BLACK', size: '41', on_hand: 12, reserved: 2, safety_buffer: 0, available_to_sell: 10, version: 4 });
    listReservationsMock.mockResolvedValue({
      items: [{ id: '11111111-1111-4111-8111-111111111111', variant_id: 'v-41', order_id: 'o-1', quantity: 2, status: 'ACTIVE', created_at: '2026-10-13T00:00:00Z', expires_at: '2026-10-13T01:00:00Z', updated_at: '2026-10-13T00:00:00Z', confirmed_at: null, sku: 'SHOE-001-BLK-41', is_due: false, is_held: true, has_order: true }],
      nextCursor: null,
    });
    releaseHoldMock.mockRejectedValue(new ApiRequestError(
      { code: 'RESERVATION_NOT_ACTIVE', message: 'This hold is no longer active', request_id: 'r-9' }, 409,
    ));
    render(<InventoryDetailPage mode="default" sku="SHOE-001-BLK-41" />);
    const ledger = await screen.findByLabelText('Sổ giữ chỗ đọc từ Go API');
    const table = within(ledger).getByRole('table');
    fireEvent.click(within(table).getByRole('button', { name: 'Giải phóng' }));
    await waitFor(() => expect(within(ledger).getByRole('alert')).toHaveTextContent('no longer active'));
  });
});

describe('InventoryDetailPage · look up one hold by id', () => {
  it('reads the hold the operator named and shows its full record', async () => {
    getInventoryBySku.mockResolvedValue({ variant_id: 'v-41', product_id: 'p-1', sku: 'SHOE-001-BLK-41', color: 'BLACK', size: '41', on_hand: 12, reserved: 2, safety_buffer: 0, available_to_sell: 10, version: 4 });
    listReservationsMock.mockResolvedValue({ items: [], nextCursor: null });
    getReservationMock.mockResolvedValue({ id: '33333333-3333-4333-8333-333333333333', variant_id: 'v-41', order_id: 'o-9', quantity: 2, status: 'ACTIVE', created_at: '2026-10-13T00:00:00Z', expires_at: '2026-10-13T01:00:00Z', updated_at: '2026-10-13T00:00:00Z', confirmed_at: null, sku: 'SHOE-001-BLK-41', is_due: true, is_held: true, has_order: true });
    render(<InventoryDetailPage mode="default" sku="SHOE-001-BLK-41" />);
    const ledger = await screen.findByLabelText('Sổ giữ chỗ đọc từ Go API');

    fireEvent.change(within(ledger).getByLabelText('Tra một lần giữ theo mã'), { target: { value: '33333333-3333-4333-8333-333333333333' } });
    fireEvent.click(within(ledger).getByRole('button', { name: 'Tra' }));
    await waitFor(() => expect(getReservationMock).toHaveBeenCalledWith('33333333-3333-4333-8333-333333333333'));
    const status = within(ledger).getAllByRole('status').find((node) => node.textContent?.includes('33333333'))!;
    expect(status).toHaveTextContent('Đang giữ');
    // is_due describes the clock, not the sweeper, and the row says so rather than implying
    // the worker has already been.
    expect(status).toHaveTextContent('đã quá hạn');
  });

  it('reports a 404 rather than substituting another hold', async () => {
    getInventoryBySku.mockResolvedValue({ variant_id: 'v-41', product_id: 'p-1', sku: 'SHOE-001-BLK-41', color: 'BLACK', size: '41', on_hand: 12, reserved: 2, safety_buffer: 0, available_to_sell: 10, version: 4 });
    listReservationsMock.mockResolvedValue({ items: [], nextCursor: null });
    getReservationMock.mockRejectedValue(new ApiRequestError({ code: 'RESERVATION_NOT_FOUND', message: 'Reservation was not found', request_id: 'r-1' }, 404));
    render(<InventoryDetailPage mode="default" sku="SHOE-001-BLK-41" />);
    const ledger = await screen.findByLabelText('Sổ giữ chỗ đọc từ Go API');

    fireEvent.change(within(ledger).getByLabelText('Tra một lần giữ theo mã'), { target: { value: '44444444-4444-4444-8444-444444444444' } });
    fireEvent.click(within(ledger).getByRole('button', { name: 'Tra' }));
    await waitFor(() => expect(within(ledger).getByRole('alert')).toHaveTextContent('Reservation was not found'));
    expect(within(ledger).queryByRole('status')).toBeNull();
  });
});
