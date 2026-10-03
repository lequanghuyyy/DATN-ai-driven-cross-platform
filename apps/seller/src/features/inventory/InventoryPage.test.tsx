import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiRequestError, parseApiError } from '../../core/api-error';
import { InventoryPage } from './InventoryPage';

const { getInventoryBySku } = vi.hoisted(() => ({ getInventoryBySku: vi.fn() }));
vi.mock('../../api/inventory', () => ({ getInventoryBySku }));

const snapshot = {
  variant_id: '20000000-0000-4000-8000-000000000002',
  product_id: '10000000-0000-4000-8000-000000000001',
  sku: 'SHOE-001-BLK-42',
  color: 'BLACK',
  size: '42',
  on_hand: 10,
  reserved: 8,
  safety_buffer: 1,
  available_to_sell: 42,
  version: 7,
};

function submit(sku = 'SHOE-001-BLK-42') {
  fireEvent.change(screen.getByLabelText('Canonical SKU'), { target: { value: sku } });
  fireEvent.click(screen.getByRole('button', { name: 'Tra cứu tồn' }));
}

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  window.history.replaceState({}, '', '/inventory');
});

describe('InventoryPage', () => {
  it('shows input guidance without a lookup request', () => {
    render(<InventoryPage />);
    expect(screen.getByRole('heading', { name: 'Nhập SKU để tra cứu' })).toBeInTheDocument();
    expect(getInventoryBySku).not.toHaveBeenCalled();
  });

  it('shows loading while the backend snapshot request is pending', () => {
    getInventoryBySku.mockReturnValue(new Promise(() => undefined));
    render(<InventoryPage />);
    submit();
    expect(screen.getByText('Đang đọc snapshot tồn từ Go API…')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Đang đọc…' })).toBeDisabled();
  });

  it('renders backend-provided stock fields without deriving available_to_sell', async () => {
    getInventoryBySku.mockResolvedValue(snapshot);
    render(<InventoryPage />);
    submit();

    await waitFor(() => expect(screen.getByTestId('inventory-SHOE-001-BLK-42')).toBeInTheDocument());
    expect(screen.getByText('42', { exact: true })).toBeInTheDocument();
    expect(screen.getByText('available_to_sell')).toBeInTheDocument();
    expect(getInventoryBySku).toHaveBeenCalledWith('SHOE-001-BLK-42', expect.any(AbortSignal));
  });

  it('keeps input and renders a not-found empty state', async () => {
    getInventoryBySku.mockRejectedValue(new ApiRequestError(parseApiError({ error: { code: 'SKU_NOT_FOUND', message: 'not found', request_id: 'req-404' } })));
    render(<InventoryPage />);
    submit('MISSING');

    await waitFor(() => expect(screen.getByRole('heading', { name: 'Không tìm thấy SKU' })).toBeInTheDocument());
    expect(screen.getByLabelText('Canonical SKU')).toHaveValue('MISSING');
  });

  it('renders typed API errors and retries the same lookup', async () => {
    getInventoryBySku.mockRejectedValue(new ApiRequestError(parseApiError({ error: { code: 'INVENTORY_UNAVAILABLE', message: 'unavailable', request_id: 'req-503' } })));
    render(<InventoryPage />);
    submit();

    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Kho tạm thời không khả dụng'));
    fireEvent.click(screen.getByRole('button', { name: 'Thử lại' }));
    expect(getInventoryBySku).toHaveBeenCalledTimes(2);
  });

  it('filters the fixture ledger without replacing the API inspector', async () => {
    render(<InventoryPage />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Canonical inventory ledger' })).toBeInTheDocument());

    fireEvent.change(screen.getByLabelText('Tìm kiếm ledger'), { target: { value: 'WLT-ZIP-TAN-01' } });
    await waitFor(() => expect(screen.getByRole('table')).toHaveTextContent('Vintage Leather Zip Wallet'));
    expect(screen.getByRole('table')).not.toHaveTextContent('Pro Lightweight Runner 001');
    expect(screen.getByRole('heading', { name: 'Canonical SKU snapshot inspector' })).toBeInTheDocument();
  });

  it('uses a ledger SKU to request a backend snapshot', async () => {
    getInventoryBySku.mockResolvedValue(snapshot);
    render(<InventoryPage />);
    await waitFor(() => expect(screen.getByRole('table')).toBeInTheDocument());

    const row = within(screen.getByRole('table')).getByText('SHOE-001-BLK-42').closest('tr');
    expect(row).not.toBeNull();
    fireEvent.click(within(row as HTMLTableRowElement).getByRole('button', { name: 'Snapshot API' }));

    await waitFor(() => expect(screen.getByTestId('inventory-SHOE-001-BLK-42')).toBeInTheDocument());
    expect(getInventoryBySku).toHaveBeenCalledWith('SHOE-001-BLK-42', expect.any(AbortSignal));
  });

  it('opens the typed inventory detail route from the ledger', async () => {
    render(<InventoryPage />);
    await waitFor(() => expect(screen.getByRole('table')).toBeInTheDocument());
    const row = within(screen.getByRole('table')).getByText('SHOE-001-BLK-42').closest('tr');
    expect(row).not.toBeNull();
    fireEvent.click(within(row as HTMLTableRowElement).getByRole('button', { name: 'Chi tiết' }));
    expect(window.location.pathname).toBe('/inventory/SHOE-001-BLK-42');
  });

  it('supports explicit empty and fixture error states', async () => {
    const { unmount } = render(<InventoryPage mode="empty" />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Chưa có SKU trong ledger' })).toBeInTheDocument());
    unmount();

    render(<InventoryPage mode="error" />);
    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Không thể kết nối API'));
  });
});
