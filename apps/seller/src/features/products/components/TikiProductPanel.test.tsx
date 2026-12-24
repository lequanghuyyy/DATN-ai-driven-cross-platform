import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { TikiProductPanel } from './TikiProductPanel';
import type { ProductApiDetail } from '../product.detail.api';

const api = vi.hoisted(() => ({ list: vi.fn(), history: vi.fn() }));
vi.mock('../../../api/products', () => ({ listProductPublications: api.list, getProductPublicationHistory: api.history }));
vi.mock('../../channels/components/TikiPublicationPanel', () => ({
  TikiPublicationPanel: ({ canWrite, showPrices, showStockPreview = true }: { canWrite: boolean; showPrices: boolean; showStockPreview?: boolean }) => <div>
    <input aria-label="Cấu hình Tiki" disabled={!canWrite} defaultValue="" />
    {showPrices ? <div>Duplicate price manager</div> : null}
    {showStockPreview && <div>Tồn dự kiến khi đăng bán</div>}
  </div>,
}));
afterEach(() => { cleanup(); vi.resetAllMocks(); });

it('uses shared channel status and history without repeating price or allocation tabs', async () => {
  api.list.mockResolvedValue({ channels: [
    { channel_id: 'tiki', channel_code: 'tiki', channel_name: 'octoflow', connection_state: 'connected', publication_state: 'not_exported' },
    { channel_id: 'other', channel_code: 'shopify', channel_name: 'Other store' },
  ] });
  api.history.mockResolvedValue({ requests: [] });
  render(<TikiProductPanel product={{ id: 'product', productVersion: 1 } as ProductApiDetail} canWrite />);
  await screen.findByLabelText('Cấu hình Tiki');
  expect(screen.getByRole('heading', { name: 'Đăng và đồng bộ' })).toBeInTheDocument();
  expect(screen.getByText('Ghép mã sản phẩm')).toBeInTheDocument();
  expect(screen.queryByText('Other store')).not.toBeInTheDocument();
  expect(screen.queryByRole('tablist')).not.toBeInTheDocument();
  expect(screen.queryByText('Duplicate price manager')).not.toBeInTheDocument();
  expect(screen.queryByText('Tồn dự kiến khi đăng bán')).not.toBeInTheDocument();
  fireEvent.change(screen.getByLabelText('Cấu hình Tiki'), { target: { value: 'Draft category' } });
  fireEvent.click(screen.getByRole('button', { name: 'Xem lịch sử' }));
  await screen.findByText('Chưa có thao tác nào.');
  expect(api.history).toHaveBeenCalledWith('product', 'tiki');
  expect(screen.getByLabelText('Cấu hình Tiki')).toHaveValue('Draft category');
});

it('keeps channel configuration read-only for users without write access', async () => {
  api.list.mockResolvedValue({ channels: [{ channel_id: 'tiki', channel_code: 'tiki', channel_name: 'Tiki' }] });
  render(<TikiProductPanel product={{ id: 'product', productVersion: 1 } as ProductApiDetail} channelId="tiki" canWrite={false} />);
  expect(await screen.findByLabelText('Cấu hình Tiki')).toBeDisabled();
});
