import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { POSPage } from './POSPage';

afterEach(() => {
  cleanup();
  window.history.replaceState({}, '', '/pos');
});

async function renderPOS(mode: 'default' | 'empty' | 'error' = 'default') {
  render(<POSPage mode={mode} />);
  if (mode === 'default') {
    await waitFor(() => expect(screen.getByLabelText('Danh mục sản phẩm POS')).toBeInTheDocument(), { timeout: 3000 });
  }
}

describe('POSPage', () => {
  it('renders the POS terminal with product catalog and locked checkout', async () => {
    await renderPOS();
    expect(screen.getByLabelText('Trạng thái dữ liệu')).toHaveTextContent('typed fixtures');
    expect(screen.getByRole('heading', { name: 'Point of Sale' })).toBeInTheDocument();
    expect(screen.getByLabelText('Danh mục sản phẩm POS')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Xác nhận bán hàng' })).toBeDisabled();
  });

  it('adds in-stock products to cart and updates subtotal', async () => {
    await renderPOS();
    fireEvent.click(screen.getByRole('button', { name: 'Thêm SHOE-001-BLK-42 vào giỏ' }));
    expect(screen.getByLabelText('Danh sách sản phẩm trong giỏ')).toHaveTextContent('AeroGlide Runner 001');
    expect(screen.getByLabelText('Tổng thanh toán')).toHaveTextContent('1.850.000');
  });

  it('out-of-stock products have disabled add button', async () => {
    await renderPOS();
    expect(screen.getByRole('button', { name: 'Hết hàng SHOE-OXF-BRN-41' })).toBeDisabled();
  });

  it('simulator switcher shows conflict banner', async () => {
    await renderPOS();
    fireEvent.click(screen.getByRole('tab', { name: 'Xung đột tồn kho đồng thời' }));
    expect(screen.getByRole('alert')).toHaveTextContent('SHOE-001-BLK-42');
    expect(screen.getByRole('button', { name: /Tự điều chỉnh/ })).toBeInTheDocument();
  });

  it('simulator switcher shows network outage banner', async () => {
    await renderPOS();
    fireEvent.click(screen.getByRole('tab', { name: 'Mất mạng / Khóa' }));
    expect(screen.getByRole('alert')).toHaveTextContent('pos_77a9b');
  });

  it('keeps explicit empty and error states', async () => {
    const { unmount } = render(<POSPage mode="empty" />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Chưa có dữ liệu POS' })).toBeInTheDocument());
    unmount();
    render(<POSPage mode="error" />);
    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Không thể tải dữ liệu'));
  });
});
