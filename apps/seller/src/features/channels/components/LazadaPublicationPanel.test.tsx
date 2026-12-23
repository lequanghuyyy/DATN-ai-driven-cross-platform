import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { LazadaPublicationPanel } from './LazadaPublicationPanel';

const api = vi.hoisted(() => ({ get: vi.fn(), publish: vi.fn() }));
vi.mock('../../../api/lazada', () => ({ getLazadaPublication: api.get, publishLazadaProduct: api.publish }));
afterEach(() => { cleanup(); vi.resetAllMocks(); });

const product = { product_version: 3, remote_item_id: '123', mapping_state: 'mapped', verified_sku_count: 1,
  expected_sku_count: 1, skus: [], history: [], state: 'live' };

it.each([['live', 'Ẩn khỏi kênh', 'deactivate'], ['inactive', 'Đăng bán lại', 'reactivate']])(
  'confirms %s before submitting once', async (state, label, operation) => {
    const publication = { ...product, state, latest_job: { operation: 'deactivate', state: 'inactive' } };
    api.get.mockResolvedValue(publication);
    api.publish.mockResolvedValue({ publication: { ...publication, latest_job: { operation, state: 'queued' } } });
    render(<LazadaPublicationPanel channelId="c" productId="p" canWrite visibilityEnabled managedWarehouse="dropshipping" />);
    fireEvent.click(await screen.findByRole('button', { name: label }));
    expect(screen.getByText('dropshipping')).toBeInTheDocument();
    expect(screen.getByText(/toàn gian hàng Lazada/)).toBeInTheDocument();
    expect(api.publish).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'Xác nhận' }));
    await waitFor(() => expect(api.publish).toHaveBeenCalledWith('c', 'p', { operation, confirm: true, expected_product_version: 3 }, expect.any(String)));
    await waitFor(() => expect(screen.queryByRole('button', { name: label })).not.toBeInTheDocument());
    expect(api.publish).toHaveBeenCalledTimes(1);
  });

it('keeps the listing hidden after a warehouse mismatch', async () => {
  api.get.mockResolvedValue({ ...product, state: 'inactive', latest_job: { operation: 'reactivate', state: 'blocked',
    last_error_code: 'LAZADA_STOCK_RECONCILIATION_REQUIRED' } });
  render(<LazadaPublicationPanel channelId="c" productId="p" canWrite visibilityEnabled />);
  await screen.findByText('Đã ẩn khỏi Lazada');
  expect(screen.getByText(/đối soát tồn từng kho/)).toBeInTheDocument();
  expect(api.publish).not.toHaveBeenCalled();
});
