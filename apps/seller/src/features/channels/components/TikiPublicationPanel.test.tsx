import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { useEffect } from 'react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { TikiPublicationPanel } from './TikiPublicationPanel';
import { notifyChannelChanged } from '../../../api/channel-changes';

const api = vi.hoisted(() => ({ list: vi.fn(), preview: vi.fn(), create: vi.fn(), media: vi.fn() }));
vi.mock('../../../api/products', () => ({
  listProductPublications: api.list, previewProductPublication: api.preview, createProductPublication: api.create, listProductMedia: api.media,
}));
vi.mock('../../products/components/ChannelPriceManager', () => ({
  ChannelPriceManager: () => <div>Giá riêng theo kênh chung</div>,
}));
vi.mock('./TikiPublicationFields', () => ({ TikiPublicationFields: ({ onDocumentsReadyChange }: { onDocumentsReadyChange: (ready: boolean) => void }) => {
  useEffect(() => onDocumentsReadyChange(true), [onDocumentsReadyChange]);
  return null;
} }));
const spec = {
  category_id: '9007199254740993', brand_id: '', attributes: {}, certificates: [], image_urls: [],
  operation_model: 'dropship', warehouse_ids: ['12345678901234567890123456789012'], option_attributes: [], initial_state: 'inactive',
};
const preflight = {
  product_id: 'product', channel_id: 'channel', operation: 'draft', product_version: 1, supported: false, ready: false,
  issues: [{ code: 'TIKI_SAFE_CREATE_UNVERIFIED', message: 'Cần xác minh inactive và warehouse.', field: 'initial_state' }],
  tiki_product: { name: 'Core', description: 'Content', currency: 'VND', variants: [{ sku: 'CORE-A', price: '90071992547409', source: 'channel_override' }] },
};
beforeEach(() => {
  vi.clearAllMocks();
  api.list.mockResolvedValue({ channels: [{ channel_id: 'channel', connection_state: 'connected', tiki_spec: spec }] });
  api.media.mockResolvedValue({ media: [{ id: 'image', mime_type: 'image/png' }] });
  api.preview.mockResolvedValue(preflight);
  api.create.mockResolvedValue({ id: 'audit-only', state: 'preflight_failed' });
});
afterEach(cleanup);

it('loads exact saved identities and shows explicit blocked preflight, not a publish control', async () => {
  render(<TikiPublicationPanel productId="product" productVersion={1} channelId="channel" canWrite onConfigurationChange={vi.fn()} />);
  await screen.findByDisplayValue('9007199254740993');
  expect(screen.getByDisplayValue('12345678901234567890123456789012')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Kiểm tra điều kiện' }));
  await screen.findByText('TIKI_SAFE_CREATE_UNVERIFIED');
  expect(screen.getByText(/90071992547409/)).toBeInTheDocument();
  expect(screen.getByText(/Cần hoàn tất trước khi gửi/)).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /^Đăng bán$/ })).not.toBeInTheDocument();
  expect(api.create).not.toHaveBeenCalled();
  fireEvent.change(screen.getByLabelText('Category ID Tiki'), { target: { value: '999' } });
  expect(screen.queryByText('TIKI_SAFE_CREATE_UNVERIFIED')).not.toBeInTheDocument();
});

it('invalidates checked prices while retaining unsaved Tiki configuration', async () => {
  render(<TikiPublicationPanel productId="product" productVersion={1} channelId="channel" canWrite />);
  await screen.findByDisplayValue('9007199254740993');
  fireEvent.change(screen.getByLabelText('Category ID Tiki'), { target: { value: '999' } });
  fireEvent.click(screen.getByRole('button', { name: 'Kiểm tra điều kiện' }));
  await screen.findByText('TIKI_SAFE_CREATE_UNVERIFIED');
  act(() => notifyChannelChanged({ channelId: 'channel', productId: 'product', kind: 'price' }));
  expect(screen.queryByText('TIKI_SAFE_CREATE_UNVERIFIED')).not.toBeInTheDocument();
  expect(screen.getByLabelText('Category ID Tiki')).toHaveValue('999');
});

it('saves configuration through shared publications with the same key after an ambiguous local response', async () => {
  api.create.mockRejectedValueOnce(new Error('Local response lost'));
  render(<TikiPublicationPanel productId="product" productVersion={1} channelId="channel" canWrite onConfigurationChange={vi.fn()} />);
  await screen.findByDisplayValue('9007199254740993');
  const save = screen.getByRole('button', { name: 'Lưu cấu hình tại OctoFlow' });
  fireEvent.click(save);
  await waitFor(() => expect(api.create).toHaveBeenCalledTimes(1));
  await waitFor(() => expect(save).not.toBeDisabled());
  fireEvent.click(save);
  await screen.findByText(/Chưa gửi yêu cầu đến Tiki/);
  expect(api.create).toHaveBeenCalledTimes(2);
  const first = api.create.mock.calls[0]!;
  const second = api.create.mock.calls[1]!;
  expect(first[2]).toBe(second[2]);
  expect(first[1]).toEqual({
    channel_id: 'channel', expected_product_version: 1, operation: 'draft', tiki_spec: spec, configuration_only: true,
  });
  expect(first[1]).not.toHaveProperty('quantity');
  expect(first[1]).not.toHaveProperty('active');
});

it('does not allow a read-only user to save configuration', async () => {
  render(<TikiPublicationPanel productId="product" productVersion={1} channelId="channel" canWrite={false} onConfigurationChange={vi.fn()} />);
  await screen.findByDisplayValue('9007199254740993');
  expect(screen.getByRole('button', { name: 'Lưu cấu hình tại OctoFlow' })).toBeDisabled();
  expect(screen.getByLabelText('Category ID Tiki')).toBeDisabled();
});

it('shows locked publishing actions and reuses the existing Core image selection', async () => {
  api.list.mockResolvedValue({ channels: [{ channel_id: 'channel', connection_state: 'connected', tiki_spec: spec, tiki_write_enabled: false }] });
  render(<TikiPublicationPanel productId="product" productVersion={1} channelId="channel" canWrite />);
  await screen.findByText(/Máy chủ chưa bật chức năng gửi sản phẩm Tiki/);
  expect(screen.getByRole('button', { name: 'Tạo bản nháp Tiki' })).toBeDisabled();
  expect(screen.getByRole('button', { name: 'Đăng bán Tiki' })).toBeDisabled();
  expect(screen.queryByRole('button', { name: 'Thêm URL ảnh' })).not.toBeInTheDocument();
  expect(api.media).not.toHaveBeenCalled();
});

it('queues create only after a ready preflight and explicit confirmation, then shows tracking', async () => {
 api.list.mockResolvedValueOnce({ channels: [{ channel_id: 'channel', connection_state: 'connected', tiki_spec: spec, can_create_draft: true }] });
 api.preview.mockResolvedValue({ ...preflight, ready: true, supported: true, issues: [] });
 api.create.mockResolvedValue({ id: 'remote-request', state: 'queued' });
 api.list.mockResolvedValue({ channels: [{ channel_id: 'channel', tiki_spec: spec, can_create_draft: false, tiki_delivery: { state: 'tracking', track_id: 'a'.repeat(32), tracking_state: 'awaiting_approve', correlation_id: 'correlation', updated_at: '2026-11-30T12:00:00Z' } }] });
 render(<TikiPublicationPanel productId="product" productVersion={1} channelId="channel" canWrite onConfigurationChange={vi.fn()} />);
 await screen.findByDisplayValue('9007199254740993');
 const send = screen.getByRole('button', { name: 'Tạo bản nháp Tiki' });
 expect(send).toBeDisabled();
 fireEvent.click(screen.getByRole('button', { name: 'Kiểm tra điều kiện' }));
 await screen.findByText(/Thông tin đã sẵn sàng/);
 expect(send).toBeDisabled();
 fireEvent.click(screen.getByRole('checkbox', { name: /Tôi xác nhận/ }));
 fireEvent.click(send);
 await screen.findByText(/Đã xếp hàng/);
 expect(api.create.mock.calls[0]![1]).not.toHaveProperty('configuration_only');
 expect(api.create.mock.calls[0]![1]).not.toHaveProperty('quantity');
 expect(await screen.findByText('Đang theo dõi duyệt')).toBeInTheDocument();
 expect(screen.queryByText('Đã đọc lại và xác minh')).not.toBeInTheDocument();
});
