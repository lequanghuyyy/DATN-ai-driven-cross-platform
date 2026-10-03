import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { InventoryDetailPage } from './InventoryDetailPage';

const { getInventoryBySku } = vi.hoisted(() => ({ getInventoryBySku: vi.fn() }));
vi.mock('../../api/inventory', () => ({ getInventoryBySku }));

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
