import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { getTikiStatus, getTikiCatalog, previewTikiMappings, importTikiMappings, verifyTiki, type TikiStatus } from '../../../api/tiki';
import { TikiPanel } from './TikiPanel';

vi.mock('../../../api/tiki', () => ({
  getTikiStatus: vi.fn(), getTikiCatalog: vi.fn(), previewTikiMappings: vi.fn(), importTikiMappings: vi.fn(),
  verifyTiki: vi.fn(), connectTiki: vi.fn(), disconnectTiki: vi.fn(),
}));
vi.mock('./ChannelProductsWorkspace', () => ({ ChannelProductsWorkspace: ({ canPublish }: { canPublish: boolean }) => <div>Publish {String(canPublish)}</div> }));
const channel = { id: 'tiki-channel', code: 'tiki', name: 'Tiki', type: 'marketplace', environment: 'production', status: 'connected', mapping_count: 0 };
const status: TikiStatus = {
  enabled: true, configured: true, environment: 'production', write_enabled: false, inventory_write_enabled: false,
  product_write_enabled: false, order_write_enabled: false, order_import_enabled: false,
  connection: { channel_id: channel.id, seller_id: '5678', sid: 'SID', seller_name: 'Seller đã xác minh', operation_models: ['dropship'], status: 'connected' },
  capabilities: { seller_read: { state: 'verified' }, catalog_read: { state: 'not_verified' }, inventory_write: { state: 'unsupported' }, order_import: { state: 'unsupported' } },
};
afterEach(() => { cleanup(); vi.resetAllMocks(); });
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
it('requires a preview before importing and disables product publication', async () => {
  vi.mocked(getTikiStatus).mockResolvedValue(status);
  const mapping = { fingerprint: 'a'.repeat(64), eligible: 1, imported: 0, candidates: [{ product_id: '123', tiki_sku: 'TK123', seller_sku: 'CORE-A', core_variant_id: 'variant-a', status: 'eligible' }], issues: [] };
  vi.mocked(previewTikiMappings).mockResolvedValue(mapping);
  vi.mocked(importTikiMappings).mockResolvedValue({ ...mapping, imported: 1 });
  render(<TikiPanel channel={channel} tab="products" canManage onUpdated={() => {}} />);
  expect(screen.getByText('Publish false')).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /Xác nhận/ })).not.toBeInTheDocument();
  await waitFor(() => expect(screen.getByRole('button', { name: 'Xem trước liên kết Tiki' })).toBeEnabled());
  fireEvent.click(screen.getByRole('button', { name: 'Xem trước liên kết Tiki' }));
  expect(await screen.findByText('CORE-A')).toBeInTheDocument();
  expect(importTikiMappings).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole('button', { name: 'Xác nhận 1 liên kết SKU' }));
  await waitFor(() => expect(importTikiMappings).toHaveBeenCalledWith(channel.id, mapping.fingerprint));
  expect(await screen.findByRole('button', { name: 'Xác nhận 1 liên kết SKU' })).toBeDisabled();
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
