import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { getTikiStatus, getTikiCatalog, previewTikiMappings, importTikiMappings, verifyTiki, type TikiStatus, type TikiMappingReport } from '../../../api/tiki';
import { listChannelMappings } from '../../../api/channels';
import { TikiPanel } from './TikiPanel';
import { notifyChannelChanged } from '../../../api/channel-changes';

vi.mock('../../../api/tiki', () => ({
  getTikiCatalog: vi.fn(), getTikiStatus: vi.fn(), connectTiki: vi.fn(),
  disconnectTiki: vi.fn(), verifyTiki: vi.fn(), importTikiMappings: vi.fn(), previewTikiMappings: vi.fn(),
}));
vi.mock('../../../api/channels', () => ({ listChannelMappings: vi.fn() }));
vi.mock('./ChannelProductsWorkspace', () => ({ ChannelProductsWorkspace: ({ canPublish, refreshRevision }: { canPublish: boolean; refreshRevision?: number }) => <><div>Publish {String(canPublish)}</div><div data-testid="workspace-refresh">{refreshRevision}</div></> }));
const channel = { id: 'tiki-channel', code: 'tiki', name: 'Tiki', type: 'marketplace', environment: 'production', status: 'connected', mapping_count: 0 };
const status: TikiStatus = {
  enabled: true, configured: true, environment: 'production', write_enabled: false, inventory_write_enabled: false,
  product_write_enabled: false, order_write_enabled: false, order_import_enabled: false,
  connection: { channel_id: channel.id, seller_id: '5678', sid: 'SID', seller_name: 'Seller đã xác minh', operation_models: ['dropship'], status: 'connected' },
  capabilities: { seller_read: { state: 'verified' }, catalog_read: { state: 'not_verified' }, inventory_write: { state: 'unsupported' }, order_import: { state: 'unsupported' } },
};
afterEach(() => { cleanup(); vi.resetAllMocks(); });
beforeEach(() => {
  vi.mocked(listChannelMappings).mockResolvedValue({ items: [], nextCursor: null, totalCount: 0, issues: [], issueCount: 0, nextIssueCursor: null,
    summary: { product_count: 0, variant_count: 0, missing_balance_count: 0, total_on_hand: null, total_reserved: null,
      total_available_to_sell: null, total_received: 0, pending_inbound: 0, awaiting_shipment: 0, in_transit: 0, pending_return: 0 } });
});

it('STAFF sees seller and real capability distinctions but no administrative actions', async () => {
  vi.mocked(getTikiStatus).mockResolvedValue(status);
  render(<TikiPanel channel={channel} tab="settings" canManage={false} onUpdated={() => {}} />);
  expect(await screen.findByText('Seller đã xác minh')).toBeInTheDocument();
  expect(screen.getByText('Chưa xác minh')).toBeInTheDocument();
  expect(screen.getAllByText('Chưa hỗ trợ')).toHaveLength(2);
  expect(screen.queryByRole('button', { name: 'Kiểm tra kết nối Tiki' })).not.toBeInTheDocument();
  expect(screen.queryByText('fixture-token')).not.toBeInTheDocument();
});
it('ADMIN verifies through the connector endpoint', async () => {
  vi.mocked(getTikiStatus).mockResolvedValue(status);
  vi.mocked(verifyTiki).mockResolvedValue({ status: 'verified' });
  const updated = vi.fn();
  render(<TikiPanel channel={channel} tab="settings" canManage onUpdated={updated} />);
  fireEvent.click(await screen.findByRole('button', { name: 'Kiểm tra kết nối Tiki' }));
  await waitFor(() => expect(verifyTiki).toHaveBeenCalledWith(channel.id));
  await waitFor(() => expect(updated).toHaveBeenCalledOnce());
});
it('updates retained product permissions after the connection changes in settings', async () => {
  vi.mocked(getTikiStatus).mockResolvedValue(status);
  render(<TikiPanel channel={channel} tab="products" canManage onUpdated={() => {}} />);
  await waitFor(() => expect(getTikiStatus).toHaveBeenCalledOnce());
  expect(screen.getByText('Publish false')).toBeInTheDocument();
  vi.mocked(getTikiStatus).mockResolvedValue({ ...status, product_write_enabled: true, capabilities: { product_write: { state: 'verified' } } });
  act(() => notifyChannelChanged({ channelId: channel.id, kind: 'connection' }));
  await screen.findByText('Publish true');
});
it('requires a preview before importing and disables product publication', async () => {
  vi.mocked(getTikiStatus).mockResolvedValue(status);
  const mapping: TikiMappingReport = { fingerprint: 'a'.repeat(64), eligible: 1, imported: 0,
    snapshot_at: '2026-11-30T00:00:00Z', expires_at: '2026-11-30T00:05:00Z', credential_generation: '1', confirmed: false, replayed: false,
    candidates: [{ product_id: '123', tiki_sku: 'TK123', seller_sku: 'CORE-A', core_variant_id: 'variant-a', status: 'eligible', active_state: 'active', verified: false }], issues: [] };
  vi.mocked(previewTikiMappings).mockResolvedValue(mapping);
  vi.mocked(importTikiMappings).mockResolvedValue({ ...mapping, imported: 1 });
  const updated = vi.fn();
  render(<TikiPanel channel={channel} tab="products" canManage onUpdated={updated} />);
  expect(screen.getByText('Publish false')).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /Xác nhận/ })).not.toBeInTheDocument();
  await waitFor(() => expect(screen.getByRole('button', { name: 'Xem trước liên kết Tiki' })).toBeEnabled());
  fireEvent.click(screen.getByRole('button', { name: 'Xem trước liên kết Tiki' }));
  expect(await screen.findByText('CORE-A')).toBeInTheDocument();
  expect(importTikiMappings).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole('button', { name: 'Xác nhận 1 liên kết SKU' }));
  await waitFor(() => expect(importTikiMappings).toHaveBeenCalledWith(channel.id, mapping.fingerprint));
  expect(await screen.findByRole('button', { name: 'Xác nhận 1 liên kết SKU' })).toBeDisabled();
  await waitFor(() => expect(screen.getByTestId('workspace-refresh')).toHaveTextContent('1'));
  expect(updated).toHaveBeenCalledOnce();
  expect(listChannelMappings).toHaveBeenCalledTimes(2);
});
it('reports remote failure without retaining stale catalog or switching to fixtures', async () => {
  vi.mocked(getTikiStatus).mockResolvedValue(status);
  vi.mocked(getTikiCatalog).mockRejectedValue(new Error('Tiki đang giới hạn yêu cầu.'));
  render(<TikiPanel channel={channel} tab="products" canManage onUpdated={() => {}} />);
  await waitFor(() => expect(screen.getByRole('button', { name: 'Đọc catalog Tiki' })).toBeEnabled());
  fireEvent.click(screen.getByRole('button', { name: 'Đọc catalog Tiki' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Tiki đang giới hạn yêu cầu.');
  expect(screen.queryByText(/Nguồn Tiki API/)).not.toBeInTheDocument();
});

it('does not present an unavailable status as a disconnected seller', async () => {
  vi.mocked(getTikiStatus).mockRejectedValue(new Error('Không tải được trạng thái'));
  render(<TikiPanel channel={channel} tab="settings" canManage onUpdated={() => {}} />);
  expect(await screen.findByRole('alert')).toHaveTextContent('Không tải được trạng thái');
  expect(screen.queryByText('Chưa kết nối')).not.toBeInTheDocument();
  expect(screen.queryByText('Chưa cấu hình')).not.toBeInTheDocument();
});

it('displays exact remote decimals and warehouse identifiers without asserting VND or enabling writes', async () => {
  vi.mocked(getTikiStatus).mockResolvedValue({
    enabled: true, configured: true, environment: 'production', capabilities: {},
    write_enabled: false, product_write_enabled: false, inventory_write_enabled: false,
    order_write_enabled: false, order_import_enabled: false,
    connection: { channel_id: 'channel', seller_id: '5678', sid: '', seller_name: 'Synthetic',
      operation_models: [], status: 'connected' },
  });
  vi.mocked(getTikiCatalog).mockResolvedValue({
    source: 'tiki_live', paging: { total: 1, current_page: 1, last_page: 1, per_page: 50 },
    data: [{ product_id: '12345678901234567890123456789012', sku: 'TIKI-10',
      original_sku: '', name: 'Synthetic product', price: '9007199254740993.1250', active: null,
      observation: { source: 'tiki:catalog:v2.1', observed_at: '2026-11-29T00:00:00Z',
        verification: 'contract_only', fields: {} },
      inventory: { warehouse_stocks: [{ warehouse_id: '9007199254740993', quantity_available: '0',
        quantity_reserved: '-37', quantity_sellable: '37' }] },
    }],
  });
  render(<TikiPanel channel={{ id: 'channel', code: 'tiki', name: 'Synthetic', type: 'marketplace',
    environment: 'production', status: 'connected', mapping_count: 0 }}
    tab="products" canManage={false} onUpdated={() => {}} />);
  const read = screen.getByRole('button', { name: 'Đọc catalog Tiki' });
  await waitFor(() => expect(read).toBeEnabled());
  fireEvent.click(read);
  expect(await screen.findByText('9007199254740993.1250')).toBeInTheDocument();
  expect(screen.getByText('Giá Tiki (chưa xác minh tiền tệ)')).toBeInTheDocument();
  expect(screen.getByText(/Kho 9007199254740993: khả dụng 0/)).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /Xác nhận.*liên kết SKU/ })).not.toBeInTheDocument();
});
