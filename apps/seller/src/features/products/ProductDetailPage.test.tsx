import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ProductDetailPage } from './ProductDetailPage';

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  window.history.replaceState({}, '', '/products/product-runner-001');
});

async function renderDetail() {
  render(<ProductDetailPage id="product-runner-001" mode="default" />);
  await waitFor(() => expect(screen.getByRole('heading', { name: 'Pro Lightweight Runner 001' })).toBeInTheDocument());
}

describe('ProductDetailPage', () => {
  it('renders the variant ledger and precomputed inventory fields', async () => {
    await renderDetail();
    expect(screen.getByLabelText('Tóm tắt master product')).toHaveTextContent('245');
    expect(screen.getByRole('table')).toHaveTextContent('SHOE-001-BLK-42');
    expect(screen.getByRole('table')).toHaveTextContent('15');
    expect(screen.getByRole('table')).toHaveTextContent('10');
    expect(screen.getByRole('table')).toHaveTextContent('2');
    expect(screen.getByRole('table')).toHaveTextContent('3');
    expect(screen.getByRole('heading', { name: 'Channel mapping preview' })).toBeInTheDocument();
  });

  it('copies a canonical SKU with accessible feedback', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });
    await renderDetail();

    fireEvent.click(within(screen.getByRole('table')).getByRole('button', { name: 'Sao chép SHOE-001-BLK-42' }));
    await waitFor(() => expect(writeText).toHaveBeenCalledWith('SHOE-001-BLK-42'));
    expect(screen.getByText('Đã sao chép SHOE-001-BLK-42')).toBeInTheDocument();
  });

  it('opens the real inventory lookup with the selected SKU', async () => {
    await renderDetail();
    const row = within(screen.getByRole('table')).getByText('SHOE-001-BLK-42').closest('tr');
    expect(row).not.toBeNull();
    fireEvent.click(within(row as HTMLTableRowElement).getByRole('button', { name: 'Tra cứu tồn' }));
    expect(window.location.pathname).toBe('/inventory');
    expect(window.location.search).toBe('?sku=SHOE-001-BLK-42');
  });

  it('switches between overview and channel mapping panels', async () => {
    await renderDetail();
    fireEvent.click(screen.getByRole('tab', { name: 'Tổng quan' }));
    expect(screen.getByRole('heading', { name: 'Ranh giới product master' })).toBeInTheDocument();
    expect(screen.queryByRole('table')).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole('tab', { name: 'Channel mapping' }));
    expect(screen.getByText('SHOPEE-LR-B42')).toBeInTheDocument();
  });

  it('keeps explicit missing and error states', async () => {
    const { unmount } = render(<ProductDetailPage id="missing" mode="default" />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Không tìm thấy sản phẩm' })).toBeInTheDocument());
    unmount();

    render(<ProductDetailPage id="product-runner-001" mode="error" />);
    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Không thể tải dữ liệu'));
  });
});
