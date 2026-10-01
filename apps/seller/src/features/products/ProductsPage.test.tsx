import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { ProductsPage } from './ProductsPage';

afterEach(() => {
  cleanup();
  window.history.replaceState({}, '', '/products');
});

async function renderProducts() {
  render(<ProductsPage mode="default" />);
  await waitFor(() => expect(screen.getAllByText('Pro Lightweight Runner 001').length).toBeGreaterThan(0));
}

describe('ProductsPage', () => {
  it('filters the typed fixture catalog by SKU search', async () => {
    await renderProducts();
    fireEvent.change(screen.getByLabelText('Tìm kiếm catalog'), { target: { value: 'MSKU-WLT-9930' } });

    await waitFor(() => expect(screen.getAllByText('Minimalist Leather Zip Wallet').length).toBeGreaterThan(0));
    expect(screen.queryByText('Pro Lightweight Runner 001')).not.toBeInTheDocument();
    expect(screen.getByText(/Hiển thị/).parentElement).toHaveTextContent('1 / 7');
  });

  it('combines inventory filters and reset behavior', async () => {
    await renderProducts();
    fireEvent.change(screen.getByLabelText('Trạng thái tồn'), { target: { value: 'out_of_stock' } });

    expect(screen.getAllByText('Thermal Insulated Bottle 750ml').length).toBeGreaterThan(0);
    expect(screen.queryByText('Oversized Boxy Heavy Tee')).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Đặt lại' }));
    expect(screen.getAllByText('Oversized Boxy Heavy Tee').length).toBeGreaterThan(0);
  });

  it('tracks row selection and supports a grid view', async () => {
    await renderProducts();
    const table = screen.getByRole('table');
    fireEvent.click(within(table).getByLabelText('Chọn Pro Lightweight Runner 001'));
    expect(screen.getByRole('button', { name: '1 đã chọn' })).toBeDisabled();

    fireEvent.click(screen.getByRole('button', { name: 'Xem dạng lưới' }));
    expect(screen.getByRole('button', { name: 'Xem dạng lưới' })).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getAllByLabelText('Chọn Pro Lightweight Runner 001')).toHaveLength(1);
  });

  it('navigates from a product row to its detail route', async () => {
    await renderProducts();
    const row = within(screen.getByRole('table')).getByText('MSKU-RUN-4819').closest('tr');
    expect(row).not.toBeNull();
    fireEvent.click(within(row as HTMLTableRowElement).getByRole('button', { name: 'Chi tiết' }));
    expect(window.location.pathname).toBe('/products/product-runner-001');
  });

  it('retains explicit empty and error states', async () => {
    const { unmount } = render(<ProductsPage mode="empty" />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Không có sản phẩm phù hợp' })).toBeInTheDocument());
    unmount();

    render(<ProductsPage mode="error" />);
    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Không thể tải dữ liệu'));
  });
});
