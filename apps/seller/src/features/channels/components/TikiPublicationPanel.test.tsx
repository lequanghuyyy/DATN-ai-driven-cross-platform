import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { useEffect } from 'react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { TikiPublicationPanel } from './TikiPublicationPanel';
import { notifyChannelChanged } from '../../../api/channel-changes';
import { withTikiDefaults } from './tiki-publication-defaults';
import type { TikiPublicationSpec } from '../../../api/tiki';

const api = vi.hoisted(() => ({ list: vi.fn(), preview: vi.fn(), create: vi.fn(), media: vi.fn() }));
vi.mock('../../../api/products', () => ({
  listProductPublications: api.list, previewProductPublication: api.preview, createProductPublication: api.create, listProductMedia: api.media,
}));
vi.mock('../../products/components/PublicationStockNotice', () => ({ PublicationStockPreview: () => <div>Tồn dự kiến</div> }));
vi.mock('../../products/components/ChannelPriceManager', () => ({
  ChannelPriceManager: () => <div>Giá riêng theo kênh chung</div>,
}));
vi.mock('./TikiPublicationFields', () => ({ TikiPublicationFields: ({ spec, onChange, disabled, onDocumentsReadyChange }: { spec: TikiPublicationSpec; onChange: (spec: TikiPublicationSpec) => void; disabled: boolean; onDocumentsReadyChange: (ready: boolean) => void }) => {
  useEffect(() => onDocumentsReadyChange(true), [onDocumentsReadyChange]);
  return <input aria-label="Danh mục Tiki" disabled={disabled} value={spec.category_id} onChange={(event) => onChange({ ...spec, category_id: event.target.value })} />;
} }));
const spec: TikiPublicationSpec = {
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

it('shows the actual Tiki rejection reason as text instead of an unknown outcome', async () => {
  const reason = 'Nhà bán chưa đủ quyền danh mục. Cần nâng cấp tài khoản. <img src=x onerror=alert(1)>';
  api.list.mockResolvedValue({ channels: [{ channel_id: 'channel', connection_state: 'connected', tiki_spec: spec,
    tiki_delivery: { state: 'failed', safe_error_code: 'TIKI_REQUEST_REJECTED', tracking_reason: reason, track_id: 'a'.repeat(32), correlation_id: 'correlation', updated_at: '2026-12-06T04:16:30Z' } }] });
  const view = render(<TikiPublicationPanel productId="product" productVersion={1} channelId="channel" canWrite />);
  await screen.findByText(reason);
  expect(screen.getByText(/Tiki đã từ chối yêu cầu sau khi tiếp nhận/)).toBeInTheDocument();
  expect(view.container.querySelector('img')).toBeNull();
  expect(screen.queryByText(/Tiki chưa xác nhận lần gửi này/)).not.toBeInTheDocument();
});

it('loads exact saved identities and shows explicit blocked preflight, not a publish control', async () => {
  render(<TikiPublicationPanel productId="product" productVersion={1} channelId="channel" canWrite onConfigurationChange={vi.fn()} />);
  await screen.findByDisplayValue('9007199254740993');
  expect(screen.queryByText('Thiết lập nâng cao')).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Kiểm tra điều kiện' }));
  await screen.findByText('TIKI_SAFE_CREATE_UNVERIFIED');
  expect(screen.getByText(/90071992547409/)).toBeInTheDocument();
  expect(screen.getByText(/Cần hoàn tất trước khi gửi/)).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /^Đăng bán$/ })).not.toBeInTheDocument();
  expect(api.create).not.toHaveBeenCalled();
  fireEvent.change(screen.getByLabelText('Danh mục Tiki'), { target: { value: '999' } });
  expect(screen.queryByText('TIKI_SAFE_CREATE_UNVERIFIED')).not.toBeInTheDocument();
});

it('invalidates checked prices while retaining unsaved Tiki configuration', async () => {
  render(<TikiPublicationPanel productId="product" productVersion={1} channelId="channel" canWrite />);
  await screen.findByDisplayValue('9007199254740993');
  fireEvent.change(screen.getByLabelText('Danh mục Tiki'), { target: { value: '999' } });
  fireEvent.click(screen.getByRole('button', { name: 'Kiểm tra điều kiện' }));
  await screen.findByText('TIKI_SAFE_CREATE_UNVERIFIED');
  act(() => notifyChannelChanged({ channelId: 'channel', productId: 'product', kind: 'price' }));
  expect(screen.queryByText('TIKI_SAFE_CREATE_UNVERIFIED')).not.toBeInTheDocument();
  expect(screen.getByLabelText('Danh mục Tiki')).toHaveValue('999');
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
    channel_id: 'channel', expected_product_version: 1, operation: 'draft', tiki_spec: withTikiDefaults(spec), configuration_only: true,
  });
  expect(first[1]).not.toHaveProperty('quantity');
  expect(first[1]).not.toHaveProperty('active');
});

it('does not allow a read-only user to save configuration', async () => {
  render(<TikiPublicationPanel productId="product" productVersion={1} channelId="channel" canWrite={false} onConfigurationChange={vi.fn()} />);
  await screen.findByDisplayValue('9007199254740993');
  expect(screen.getByRole('button', { name: 'Lưu cấu hình tại OctoFlow' })).toBeDisabled();
  expect(screen.getByLabelText('Danh mục Tiki')).toBeDisabled();
});

it('shows locked publishing actions and reuses the existing Core image selection', async () => {
  api.list.mockResolvedValue({ channels: [{ channel_id: 'channel', connection_state: 'connected', tiki_spec: spec, tiki_write_enabled: false }] });
  render(<TikiPublicationPanel productId="product" productVersion={1} channelId="channel" canWrite />);
  await screen.findByText(/Máy chủ chưa bật chức năng gửi sản phẩm Tiki/);
  expect(screen.getByRole('button', { name: 'Gửi duyệt và tự đăng bán Tiki' })).toBeDisabled();
  expect(screen.queryByRole('button', { name: 'Đăng bán Tiki' })).not.toBeInTheDocument();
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
 const send = screen.getByRole('button', { name: 'Gửi duyệt và tự đăng bán Tiki' });
 expect(send).toBeDisabled();
 fireEvent.click(screen.getByRole('button', { name: 'Kiểm tra điều kiện' }));
 await screen.findByText(/Thông tin đã sẵn sàng/);
 expect(send).toBeDisabled();
 fireEvent.click(screen.getByRole('checkbox', { name: /Tôi xác nhận/ }));
 expect(send).toBeEnabled();
 fireEvent.click(send);
 await screen.findByText(/Đã xếp hàng/);
  expect(api.create.mock.calls[0]![1]).toMatchObject({ auto_publish: true, confirm: true });
 expect(api.create.mock.calls[0]![1]).not.toHaveProperty('configuration_only');
 expect(api.create.mock.calls[0]![1]).not.toHaveProperty('quantity');
 expect(await screen.findByText('Đang theo dõi duyệt')).toBeInTheDocument();
 expect(screen.getByLabelText('Danh mục Tiki')).toBeVisible();
 expect(screen.queryByText('Đã đọc lại và xác minh')).not.toBeInTheDocument();
});

it('collapses verified draft information, retaining the form and publication actions', async () => {
  const channel = { channel_id: 'channel', connection_state: 'connected', tiki_spec: spec };
  api.list.mockResolvedValueOnce({ channels: [{ ...channel, can_create_draft: true }] });
  api.preview.mockResolvedValue({ ...preflight, ready: true, supported: true, issues: [] });
  api.create.mockResolvedValue({ id: 'draft-id', state: 'queued' });
  api.list.mockResolvedValue({ channels: [{ ...channel, can_publish: true, publication_state: 'draft',
    tiki_delivery: { request_id: 'draft-id', operation: 'draft', state: 'verified', updated_at: '2026-12-24T10:00:00Z' } }] });
  render(<TikiPublicationPanel productId="product" productVersion={1} channelId="channel" canWrite showStockPreview={false} />);
  const field = await screen.findByLabelText('Danh mục Tiki');
  fireEvent.click(screen.getByRole('button', { name: 'Kiểm tra điều kiện' }));
  await screen.findByText(/Thông tin đã sẵn sàng/);
  fireEvent.click(screen.getByRole('checkbox', { name: /Tôi xác nhận/ }));
  fireEvent.click(screen.getByRole('button', { name: 'Gửi duyệt và tự đăng bán Tiki' }));
  expect(await screen.findByText('Đã xác minh trên Tiki')).toBeVisible();
  const toggle = screen.getByRole('button', { name: 'Thông tin sản phẩm Tiki', expanded: false });
  expect(field).not.toBeVisible();
  expect(screen.getByRole('button', { name: 'Đăng bán Tiki' })).toBeDisabled();
  fireEvent.click(toggle);
  expect(field).toBeVisible();
  fireEvent.change(field, { target: { value: '999' } });
  fireEvent.click(toggle);
  fireEvent.click(toggle);
  expect(field).toHaveValue('999');
  expect(api.create).toHaveBeenCalledTimes(1);
});

it('requires a fresh check and confirmation to retry an unknown send, and shows definite refusal traces', async () => {
  api.list.mockResolvedValue({ channels: [{ channel_id: 'channel', connection_state: 'connected', tiki_spec: spec, can_create_draft: true,
    tiki_delivery: { request_id: '11111111-1111-4111-8111-111111111111', operation: 'draft', state: 'unknown', track_id: '', safe_error_code: 'TIKI_CREATE_OUTCOME_UNKNOWN', correlation_id: 'correlation', updated_at: '2026-12-05T16:18:13Z' } }] });
  api.preview.mockResolvedValue({ ...preflight, retry_request_id: '11111111-1111-4111-8111-111111111111', ready: true, supported: true, issues: [] });
  api.create.mockResolvedValue({ id: 'retry-request', state: 'queued' });
  const view = render(<TikiPublicationPanel productId="product" productVersion={1} channelId="channel" canWrite />);
  await screen.findByText(/Bấm Kiểm tra điều kiện, xác nhận rồi tạo lại/);
  fireEvent.click(screen.getByRole('checkbox', { name: /Tôi xác nhận/ }));
  expect(screen.getByRole('button', { name: 'Gửi duyệt và tự đăng bán Tiki' })).toBeDisabled();
  fireEvent.click(screen.getByRole('button', { name: 'Kiểm tra điều kiện' }));
  await screen.findByText(/Thông tin đã sẵn sàng/);
  expect(screen.getByRole('button', { name: 'Gửi duyệt và tự đăng bán Tiki' })).toBeDisabled();
  fireEvent.click(screen.getByRole('checkbox', { name: /Tôi xác nhận/ }));
  expect(screen.getByRole('button', { name: 'Gửi duyệt và tự đăng bán Tiki' })).toBeEnabled();
  fireEvent.click(screen.getByRole('button', { name: 'Gửi duyệt và tự đăng bán Tiki' }));
  await waitFor(() => expect(api.create).toHaveBeenCalledTimes(1));
  expect(api.preview.mock.calls[0]![1]).not.toHaveProperty('retry_request_id');
  expect(api.create.mock.calls[0]![1]).toMatchObject({ operation: 'draft', retry_request_id: '11111111-1111-4111-8111-111111111111', confirm: true });
  await screen.findByText(/Đã xếp hàng/);
  view.unmount();
  api.list.mockResolvedValue({ channels: [{ channel_id: 'channel', connection_state: 'connected', tiki_spec: spec,
    tiki_delivery: { state: 'failed', safe_error_code: 'TIKI_CREATE_BRAND_REJECTED', http_status: 422, response_request_id: 'safe-create-trace', correlation_id: 'correlation', updated_at: '2026-12-05T16:18:13Z' } }] });
  render(<TikiPublicationPanel productId="product" productVersion={1} channelId="channel" canWrite />);
  await screen.findByText(/Tiki từ chối thông tin thương hiệu/);
  expect(screen.getByText('Phản hồi Tiki: HTTP 422')).toBeInTheDocument();
  expect(screen.getByText('safe-create-trace')).toBeInTheDocument();
  expect(screen.queryByText('Chưa rõ kết quả — chặn gửi lại')).not.toBeInTheDocument();
});

it('requires another check after another failed attempt and uses a new key for that attempt', async () => {
  const previous = '11111111-1111-4111-8111-111111111111';
  const next = '22222222-2222-4222-8222-222222222222';
  const failed = (id: string) => ({ channels: [{ channel_id: 'channel', connection_state: 'connected', tiki_spec: spec, can_create_draft: true,
    tiki_delivery: { request_id: id, operation: 'retry', state: 'unknown', track_id: '', safe_error_code: 'TIKI_CREATE_OUTCOME_UNKNOWN', correlation_id: id, updated_at: '2026-12-05T16:18:13Z' } }] });
  api.list.mockResolvedValueOnce(failed(previous));
  api.list.mockResolvedValue(failed(next));
  api.preview.mockResolvedValueOnce({ ...preflight, retry_request_id: previous, ready: true, supported: true, issues: [] });
  api.preview.mockResolvedValueOnce({ ...preflight, retry_request_id: previous, ready: true, supported: true, issues: [] });
  api.preview.mockResolvedValue({ ...preflight, retry_request_id: next, ready: true, supported: true, issues: [] });
  api.create.mockResolvedValue({ id: next, state: 'queued' });
  render(<TikiPublicationPanel productId="product" productVersion={1} channelId="channel" canWrite />);
  await screen.findByText(previous);
  const checkAndSend = async () => {
    fireEvent.click(screen.getByRole('button', { name: 'Kiểm tra điều kiện' }));
    await screen.findByText(/Thông tin đã sẵn sàng/);
    fireEvent.click(screen.getByRole('checkbox', { name: /Tôi xác nhận/ }));
    fireEvent.click(screen.getByRole('button', { name: 'Gửi duyệt và tự đăng bán Tiki' }));
  };
  await checkAndSend();
  await screen.findByText(next);
  await waitFor(() => expect(screen.queryByText(/Thông tin đã sẵn sàng/)).not.toBeInTheDocument());
  expect(screen.getByRole('checkbox', { name: /Tôi xác nhận/ })).not.toBeChecked();
  expect(screen.getByRole('button', { name: 'Gửi duyệt và tự đăng bán Tiki' })).toBeDisabled();
  await checkAndSend();
  await waitFor(() => expect(api.create).toHaveBeenCalledTimes(2));
  expect(api.create.mock.calls[0]![1].retry_request_id).toBe(previous);
  expect(api.create.mock.calls[1]![1].retry_request_id).toBe(next);
  expect(api.create.mock.calls[0]![2]).not.toBe(api.create.mock.calls[1]![2]);
});

it('uses a fresh check to unlock a stale channel summary and discover the retry after editing Core', async () => {
  const previous = '11111111-1111-4111-8111-111111111111';
  api.list.mockResolvedValue({ channels: [{ channel_id: 'channel', connection_state: 'connected', tiki_spec: spec,
    can_create_draft: false, publication_state: 'queued', last_error_code: 'TIKI_CREATE_OUTCOME_UNKNOWN' }] });
  api.preview.mockResolvedValue({ ...preflight, product_version: 2, retry_request_id: previous, ready: true, supported: true, issues: [] });
  api.create.mockResolvedValue({ id: 'corrected-retry', state: 'queued' });
  render(<TikiPublicationPanel productId="product" productVersion={2} channelId="channel" canWrite />);
  await screen.findByDisplayValue(spec.category_id);
  fireEvent.click(screen.getByRole('button', { name: 'Kiểm tra điều kiện' }));
  await screen.findByText(/Thông tin đã sẵn sàng/);
  const send = screen.getByRole('button', { name: 'Gửi duyệt và tự đăng bán Tiki' });
  expect(send).toBeDisabled();
  fireEvent.click(screen.getByRole('checkbox', { name: /Tôi xác nhận/ }));
  expect(send).toBeEnabled();
  fireEvent.click(send);
  await waitFor(() => expect(api.create).toHaveBeenCalledTimes(1));
  expect(api.create.mock.calls[0]![1]).toMatchObject({ expected_product_version: 2, retry_request_id: previous, confirm: true });
});

it('keeps a pending create blocked when the fresh check finds an existing request', async () => {
  api.list.mockResolvedValue({ channels: [{ channel_id: 'channel', connection_state: 'connected', tiki_spec: spec, can_create_draft: true }] });
  api.preview.mockResolvedValue({ ...preflight, supported: true, issues: [{ code: 'TIKI_CREATE_ALREADY_REQUESTED', message: 'Already pending', field: 'operation' }] });
  render(<TikiPublicationPanel productId="product" productVersion={1} channelId="channel" canWrite />);
  await screen.findByDisplayValue(spec.category_id);
  fireEvent.click(screen.getByRole('button', { name: 'Kiểm tra điều kiện' }));
  await screen.findByText('TIKI_CREATE_ALREADY_REQUESTED');
  fireEvent.click(screen.getByRole('checkbox', { name: /Tôi xác nhận/ }));
  expect(screen.getByRole('button', { name: 'Gửi duyệt và tự đăng bán Tiki' })).toBeDisabled();
  expect(api.create).not.toHaveBeenCalled();
});

it('uses a new key after a definite local preflight refusal', async () => {
  api.list.mockResolvedValue({ channels: [{ channel_id: 'channel', connection_state: 'connected', tiki_spec: spec, can_create_draft: true }] });
  api.preview.mockImplementation(async () => ({ ...preflight, ready: true, supported: true, issues: [] }));
  render(<TikiPublicationPanel productId="product" productVersion={1} channelId="channel" canWrite />);
  await screen.findByDisplayValue(spec.category_id);
  for (let attempt = 1; attempt <= 2; attempt++) {
    fireEvent.click(screen.getByRole('button', { name: 'Kiểm tra điều kiện' }));
    await screen.findByText(/Thông tin đã sẵn sàng/);
    await waitFor(() => expect(screen.getByRole('button', { name: 'Kiểm tra điều kiện' })).toBeEnabled());
    fireEvent.click(screen.getByRole('checkbox', { name: /Tôi xác nhận/ }));
    expect(screen.getByRole('button', { name: 'Gửi duyệt và tự đăng bán Tiki' })).toBeEnabled();
    fireEvent.click(screen.getByRole('button', { name: 'Gửi duyệt và tự đăng bán Tiki' }));
    await waitFor(() => expect(api.create).toHaveBeenCalledTimes(attempt));
    await waitFor(() => expect(screen.getByRole('button', { name: 'Kiểm tra điều kiện' })).toBeEnabled());
  }
  expect(api.create.mock.calls[0]![2]).not.toBe(api.create.mock.calls[1]![2]);
});

it('keeps the same key when the local create response is lost', async () => {
  api.list.mockResolvedValue({ channels: [{ channel_id: 'channel', connection_state: 'connected', tiki_spec: spec, can_create_draft: true }] });
  api.preview.mockImplementation(async () => ({ ...preflight, ready: true, supported: true, issues: [] }));
  api.create.mockRejectedValueOnce(new Error('Response lost')).mockResolvedValue({ id: 'same-request', state: 'queued' });
  render(<TikiPublicationPanel productId="product" productVersion={1} channelId="channel" canWrite />);
  await screen.findByDisplayValue(spec.category_id);
  for (let attempt = 1; attempt <= 2; attempt++) {
    fireEvent.click(screen.getByRole('button', { name: 'Kiểm tra điều kiện' }));
    await waitFor(() => expect(screen.getByRole('button', { name: 'Kiểm tra điều kiện' })).toBeEnabled());
    fireEvent.click(screen.getByRole('checkbox', { name: /Tôi xác nhận/ }));
    fireEvent.click(screen.getByRole('button', { name: 'Gửi duyệt và tự đăng bán Tiki' }));
    await waitFor(() => expect(api.create).toHaveBeenCalledTimes(attempt));
    await waitFor(() => expect(screen.getByRole('button', { name: 'Kiểm tra điều kiện' })).toBeEnabled());
  }
  expect(api.create.mock.calls[0]![2]).toBe(api.create.mock.calls[1]![2]);
});

it('drops the queued notice when the same request has already been rejected', async () => {
  api.list.mockResolvedValueOnce({ channels: [{ channel_id: 'channel', connection_state: 'connected', tiki_spec: spec, can_create_draft: true }] });
  api.preview.mockResolvedValue({ ...preflight, ready: true, supported: true, issues: [] });
  api.create.mockResolvedValue({ id: 'remote-request', state: 'queued' });
  api.list.mockResolvedValue({ channels: [{ channel_id: 'channel', tiki_spec: spec, tiki_delivery: {
    request_id: 'remote-request', state: 'failed', tracking_state: 'rejected', safe_error_code: 'TIKI_REQUEST_REJECTED',
    updated_at: '2026-12-22T09:04:27Z' } }] });
  render(<TikiPublicationPanel productId="product" productVersion={1} channelId="channel" canWrite />);
  await screen.findByDisplayValue('9007199254740993');
  fireEvent.click(screen.getByRole('button', { name: 'Kiểm tra điều kiện' }));
  await screen.findByText(/Thông tin đã sẵn sàng/);
  fireEvent.click(screen.getByRole('checkbox', { name: /Tôi xác nhận/ }));
  fireEvent.click(screen.getByRole('button', { name: 'Gửi duyệt và tự đăng bán Tiki' }));
  await screen.findByText('Cần chỉnh sửa trước khi gửi lại');
  expect(screen.queryByText(/Đã xếp hàng/)).toBeNull();
});
