import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { OrdersPage } from './OrdersPage';

afterEach(() => {
  cleanup();
  window.history.replaceState({}, '', '/orders');
});

async function renderOrders() {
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
