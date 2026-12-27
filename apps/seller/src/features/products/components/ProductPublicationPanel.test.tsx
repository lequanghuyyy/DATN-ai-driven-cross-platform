import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { ProductPublicationPanel } from './ProductPublicationPanel';
import { notifyChannelChanged } from '../../../api/channel-changes';

const api = vi.hoisted(() => ({ list: vi.fn(), history: vi.fn(), preview: vi.fn(), destinations: vi.fn() }));
vi.mock('../../../api/shopify', () => ({ listShopifyPublications: api.destinations }));
vi.mock('../../../api/products', () => ({
  listProductPublications: api.list, getProductPublicationHistory: api.history,
  createProductPublication: vi.fn(), previewProductPublication: api.preview, retryProductPublication: vi.fn(),
}));
vi.mock('../../channels/components/TikiPublicationPanel', () => ({ TikiPublicationPanel: () => <div>Thiết lập Tiki</div> }));
afterEach(() => { cleanup(); vi.resetAllMocks(); });

it('refreshes the Tiki mapping and catalog cards after approval readback completes', async () => {
  const pending = { product_id: 'product', product_version: 9, channels: [{
    channel_id: 'channel', channel_code: 'tiki', channel_name: 'octoflow', environment: 'production', connection_state: 'connected',
    publication_state: 'publishing', mapping_state: 'unmapped', catalog_sync_state: 'syncing', inventory_sync_state: 'not_synced', allocation_states: [],
  }] };
  api.list.mockResolvedValueOnce(pending).mockResolvedValue({ ...pending, channels: [{ ...pending.channels[0],
    publication_state: 'draft', mapping_state: 'mapped', catalog_sync_state: 'verified', remote_product_id: '279885769',
  }] });
  render(<ProductPublicationPanel productId="product" productVersion={9} canWrite channelCodeFilter="tiki" />);
  await screen.findByText('Chưa ghép ID');
  expect(screen.getByText('Đang gửi')).toBeInTheDocument();
  act(() => notifyChannelChanged({ channelId: 'channel', productId: 'product', kind: 'catalog' }));
  await screen.findByText('Đã ghép ID');
  await waitFor(() => expect(screen.getByText('Đã đọc lại')).toBeInTheDocument());
  expect(screen.queryByText('Chưa ghép ID')).not.toBeInTheDocument();
  expect(screen.queryByText('Đang gửi')).not.toBeInTheDocument();
});

it('labels Tiki retry history and failures as Tiki without showing the Shopify retry action', async () => {
  api.list.mockResolvedValue({ product_id: 'product', product_version: 9, channels: [{
    channel_id: 'channel', channel_code: 'tiki', channel_name: 'octoflow', environment: 'production', connection_state: 'connected',
    publication_state: 'preflight_failed', mapping_state: 'unmapped', catalog_sync_state: 'blocked', inventory_sync_state: 'not_synced',
    allocation_states: [], last_error_code: 'TIKI_CREATE_BRAND_REJECTED', can_create_draft: true,
  }] });
  api.history.mockResolvedValue({ requests: [
    { id: 'retry', operation: 'retry', state: 'preflight_failed', attempt_count: 1, last_error_code: 'TIKI_CREATE_BRAND_REJECTED', issues: [], created_at: '2026-12-06T03:30:00Z' },
    { id: 'draft', operation: 'draft', state: 'blocked', attempt_count: 1, last_error_code: 'TIKI_UNRECOGNIZED_ERROR', issues: [], created_at: '2026-12-06T03:29:00Z' },
    { id: 'attribute', operation: 'draft', state: 'preflight_failed', attempt_count: 1, last_error_code: 'TIKI_REQUIRED_ATTRIBUTE_MISSING', issues: [], created_at: '2026-12-06T04:03:00Z' },
    { id: 'rejected', operation: 'draft', state: 'sync_failed', attempt_count: 2, last_error_code: 'TIKI_REQUEST_REJECTED', tracking_reason: 'Nhà bán chưa đủ quyền danh mục. Cần nâng cấp tài khoản.', issues: [], created_at: '2026-12-06T04:16:00Z' },
  ] });
  render(<ProductPublicationPanel productId="product" productVersion={9} canWrite channelCodeFilter="tiki" />);
  await screen.findByText('Thiết lập Tiki');
  fireEvent.click(screen.getByRole('button', { name: 'Xem lịch sử' }));
  await screen.findByText('Gửi lại bản nháp');
  expect(screen.getByText(/Tiki từ chối thông tin thương hiệu/)).toBeInTheDocument();
  expect(screen.getByText(/Tiki chưa xác nhận lần gửi này/)).toBeInTheDocument();
  expect(screen.queryByText(/Shopify chưa xác nhận/)).not.toBeInTheDocument();
  expect(screen.getByText(/Thiếu thuộc tính bắt buộc của danh mục Tiki/)).toBeInTheDocument();
  expect(screen.getByText(/Lý do từ Tiki: Nhà bán chưa đủ quyền danh mục/)).toBeInTheDocument();
  expect(screen.getByText('Tiki từ chối')).toBeInTheDocument();
  expect(screen.getByText(/2 lượt xử lý/)).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Thử lại' })).not.toBeInTheDocument();
});

function renderShopify(published: boolean, issueCodes: string[]) {
  api.list.mockResolvedValue({ product_id: 'product', product_version: 9, channels: [{
    channel_id: 'channel', channel_code: 'shopify', channel_name: 'Shopify', connection_state: 'connected',
    publication_state: published ? 'published' : 'draft', mapping_state: 'mapped', catalog_sync_state: 'verified',
    remote_product_id: 'product-id', remote_publication_id: published ? 'online' : undefined, can_unpublish: false,
  }] });
  api.destinations.mockResolvedValue([{ id: 'shop', name: 'Shop' }, { id: 'online', name: 'Online Store' }]);
  api.preview.mockResolvedValue({ supported: false, ready: false, issues: issueCodes.map(code => ({ code })) });
  render(<ProductPublicationPanel productId="product" productVersion={9} canWrite channelCodeFilter="shopify" />);
}

it('explains why a Shopify Admin draft needs no hide action even with writes disabled', async () => {
  renderShopify(false, ['SHOPIFY_PUBLICATION_WRITE_DISABLED', 'SHOPIFY_DRAFT_HIDDEN']);
  fireEvent.click(await screen.findByRole('button', { name: 'Kiểm tra hiển thị' }));
  expect(screen.queryByRole('button', { name: 'Ẩn khỏi kênh' })).not.toBeInTheDocument();
  fireEvent.change(await screen.findByRole('combobox'), { target: { value: 'online' } });
  fireEvent.click(screen.getByRole('button', { name: 'Kiểm tra điều kiện' }));
  await screen.findByText('Không cần ẩn');
  expect(screen.getByText(/Sản phẩm có trong Shopify Admin/)).toBeInTheDocument();
  expect(screen.queryByText('Chưa hỗ trợ')).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /Xác nhận/ })).not.toBeInTheDocument();
});

it('locks hiding to the managed destination', async () => {
  renderShopify(true, ['SHOPIFY_PUBLICATION_WRITE_DISABLED']);
  await screen.findByText('Online Store');
  expect(screen.queryByRole('button', { name: 'Đăng bán' })).not.toBeInTheDocument();
  expect(screen.queryByRole('combobox')).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Kiểm tra điều kiện' }));
  await screen.findByText('Chỉ đọc');
  expect(api.preview).toHaveBeenCalledWith('product', expect.objectContaining({ operation: 'unpublish', publication_id: 'online' }));
});

it('offers the previous publication when reopening sales', async () => {
  api.list.mockResolvedValueOnce({ channels: [{ channel_id: 'channel', channel_code: 'shopify', channel_name: 'Shopify',
    publication_state: 'unpublished', catalog_sync_state: 'verified', remote_product_id: 'p', remote_publication_id: 'online' }] });
  renderShopify(false, []);
  await screen.findByRole('button', { name: 'Đăng bán lại' });
  const target = await screen.findByRole('combobox');
  expect(target).toHaveValue('online');
  expect(await screen.findByText('Đã ẩn khỏi Online Store')).toBeInTheDocument();
  fireEvent.change(target, { target: { value: 'shop' } });
  expect(screen.getByText('Đã ẩn khỏi Online Store')).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Tạo bản nháp' })).not.toBeInTheDocument();
});

it.each(['sync_pending', 'published'])('shows withdrawal progress without reloading Shopify destinations (%s)', async (state) => {
  api.list.mockResolvedValue({ channels: [{ channel_id: 'channel', channel_code: 'shopify', channel_name: 'Shopify',
    publication_state: state, active_operation: state === 'sync_pending' ? 'unpublish' : undefined,
    last_error_code: 'ALLOCATION_REBALANCING', remote_product_id: 'p', remote_publication_id: 'online' }] });
  render(<ProductPublicationPanel productId="product" productVersion={9} canWrite channelCodeFilter="shopify" />);
  await waitFor(() => expect(api.list).toHaveBeenCalledTimes(2));
  expect(api.destinations).not.toHaveBeenCalled();
  expect(screen.getByRole('button', { name: 'Ẩn khỏi kênh' })).toBeDisabled();
  await screen.findAllByText('Đang thu hồi tồn kho');
  expect(screen.queryByText('Lần gửi gần nhất chưa hoàn tất.')).not.toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Kiểm tra điều kiện' })).toBeDisabled();
});

it('returns to the managed destination after Shopify rejects the final withdrawal', async () => {
  api.list.mockResolvedValueOnce({ channels: [{ channel_id: 'channel', channel_code: 'shopify', channel_name: 'Shopify',
    publication_state: 'sync_pending', active_operation: 'unpublish', last_error_code: 'ALLOCATION_REBALANCING',
    remote_product_id: 'product-id', remote_publication_id: 'online' }] })
    .mockResolvedValueOnce({ channels: [{ channel_id: 'channel', channel_code: 'shopify', channel_name: 'Shopify',
      publication_state: 'published', last_error_code: 'API_REJECTED', catalog_sync_state: 'verified',
      remote_product_id: 'product-id', remote_publication_id: 'online' }] });
  renderShopify(true, []);
  await screen.findByText('Online Store');
  expect(api.destinations).toHaveBeenCalledTimes(1);
  expect(screen.getByText(/Shopify đã từ chối yêu cầu/)).toBeInTheDocument();
  expect(screen.queryByText('Đang thu hồi tồn kho')).not.toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Kiểm tra điều kiện' })).toBeEnabled();
  expect(api.preview).not.toHaveBeenCalled();
});

it('explains how to keep the existing Shopify draft after a mapping conflict', async () => {
  api.destinations.mockResolvedValue([]);
  api.list.mockResolvedValue({ channels: [{ channel_id: 'channel', channel_code: 'shopify', channel_name: 'Shopify',
    publication_state: 'sync_failed', mapping_state: 'unmapped', catalog_sync_state: 'sync_failed',
    last_error_code: 'MAPPING_CONFLICT', can_create_draft: true }] });
  render(<ProductPublicationPanel productId="product" productVersion={9} canWrite channelCodeFilter="shopify" />);
  await screen.findByText(/Nếu Shopify đã có bản nháp/);
  expect(screen.getByRole('button', { name: 'Xác minh lại liên kết trước khi đăng bán' })).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Kiểm tra điều kiện' })).toBeDisabled();
  expect(screen.queryByRole('button', { name: 'Đăng bán' })).not.toBeInTheDocument();
});
