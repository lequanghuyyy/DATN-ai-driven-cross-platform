import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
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
});
