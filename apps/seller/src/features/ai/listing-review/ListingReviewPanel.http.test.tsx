import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { ListingReviewPanel } from './ListingReviewPanel';
import { createListingReviewPort } from './listing-review.http';
import { wireId, wireServer, wireSession, wireShop } from './listing-review.wire-fixtures';
import { activateRuntimeAuth, clearRuntimeAuth } from '../../auth/auth-runtime';

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  clearRuntimeAuth();
  window.history.replaceState(null, '', '/ai');
});
async function openWirePanel() {
  const server = wireServer();
  server.state.built = true;
  activateRuntimeAuth({ bearer: '', csrf: 'fixture-csrf' });
  vi.stubGlobal(
    'fetch',
    vi.fn((request: Request) => server.handle(request)),
  );
  const loadShops = vi.fn(async () => [structuredClone(wireShop)]);
  const port = createListingReviewPort(loadShops);
  window.history.replaceState(
    null,
    '',
    `/ai?section=listing-review&reviewShop=${wireShop.id}&reviewSession=${wireSession.id}`,
  );
  render(<ListingReviewPanel port={port} />);
  await screen.findByRole('region', { name: 'Nhóm biến thể' });
  return { ...server, loadShops };
}
it('runs the actual typed HTTP port from evidence confirmation to staged batch approval', async () => {
  const { state } = await openWirePanel();
  expect(state.calls.every((call) => call.method === 'GET')).toBe(true);
  fireEvent.click(screen.getByRole('button', { name: /^Xem và đối chiếu/ }));
  const dialog = screen.getByRole('dialog');
  expect(within(dialog).getByLabelText('Dùng tên và mã từ nhóm 1')).toBeInTheDocument();
  expect(within(dialog).queryByLabelText('Tên nội bộ nhóm 1')).not.toBeInTheDocument();
  expect(within(dialog).queryByText(/exact\/manual|phiên bản dữ liệu/)).not.toBeInTheDocument();
  expect(within(dialog).getByRole('button', { name: 'Lưu lựa chọn' })).toBeDisabled();
  fireEvent.click(within(dialog).getByRole('radio'));
  fireEvent.click(within(dialog).getByRole('checkbox', { name: /mỗi bản đăng là một biến thể bán lẻ/ }));
  expect(within(dialog).getByRole('button', { name: 'Lưu lựa chọn' })).toBeDisabled();
  fireEvent.click(within(dialog).getByRole('checkbox', { name: /Tôi đã kiểm tra sản phẩm/ }));
  fireEvent.click(within(dialog).getByRole('button', { name: 'Lưu lựa chọn' }));
  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
  await waitFor(() => expect(screen.getByRole('checkbox', { name: /^Chọn nhóm/ })).toBeEnabled());
  const saved = state.calls.find((call) => call.method === 'POST' && call.path.endsWith('/review/decisions'));
  expect(saved?.body).toMatchObject({
    session_revision: '1',
    review_revision: '1',
    action: 'match',
    choices: [{ candidate_id: wireId(51), batch_id: wireId(50), unit_listing_confirmed: true }],
  });
  fireEvent.click(screen.getByRole('checkbox', { name: /^Chọn nhóm/ }));
  fireEvent.click(screen.getByRole('button', { name: 'Xem trước lô duyệt (1)' }));
  const preview = await screen.findByRole('dialog');
  expect(within(preview).getByRole('article')).toHaveTextContent('Tạo mới');
  expect(within(preview).getByRole('heading',{name:/Áo kiểm thử/})).toBeVisible();
  expect(within(preview).getByRole('article')).toHaveTextContent('Lazada 2');
  expect(preview).not.toHaveTextContent(wireId(31));
  expect(within(preview).getByRole('button', { name: 'Xác nhận duyệt quyết định' })).toBeDisabled();
  fireEvent.click(within(preview).getByRole('checkbox'));
  fireEvent.click(within(preview).getByRole('button', { name: 'Xác nhận duyệt quyết định' }));
  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
  const approved = state.calls.find((call) => call.path.endsWith('/review/approve'));
  expect(approved?.body).toMatchObject({
    review_revision: '2',
    decision_ids: [wireId(60)],
    confirm_catalog_only: true,
  });
  expect(state.calls.some((call) => /publish|activate|catalog\/commit|feedback/.test(call.path))).toBe(false);
});
it('applies the R1 cancellation fence when effective manage permission is revoked by polling', async () => {
  vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] });
  const { loadShops, state } = await openWirePanel();
  state.session.status = 'SCANNING';
  fireEvent.click(screen.getByRole('button', { name: 'Cập nhật tiến độ' }));
  await waitFor(() => expect(screen.getByRole('button', { name: 'Hủy phiên' })).toBeEnabled());
  fireEvent.click(screen.getByRole('button', { name: 'Hủy phiên' }));
  expect(screen.getByRole('dialog', { name: 'Hủy phiên quét?' })).toBeInTheDocument();
  loadShops.mockResolvedValue([{ ...wireShop, canManage: false }]);
  await act(async () => {
    await vi.advanceTimersByTimeAsync(10000);
  });
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Hủy phiên' })).toBeDisabled();
  expect(state.calls.filter((call) => call.path.endsWith('/cancel'))).toHaveLength(0);
});
it('does not approve or retry automatically after a concurrent review revision change', async () => {
  const { state } = await openWirePanel();
  fireEvent.click(screen.getByRole('button', { name: /^Xem và đối chiếu/ }));
  const dialog = screen.getByRole('dialog');
  fireEvent.change(within(dialog).getByLabelText('Quyết định nhóm 1'), { target: { value: 'skip' } });
  fireEvent.click(within(dialog).getByRole('checkbox', { name: /Tôi đã kiểm tra sản phẩm/ }));
  state.reviewRevision = '2';
  fireEvent.click(within(dialog).getByRole('button', { name: 'Lưu lựa chọn' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Dữ liệu hoặc kết nối đã thay đổi');
  expect(state.calls.filter((call) => call.path.endsWith('/review/decisions') && call.method === 'POST')).toHaveLength(
    1,
  );
  expect(state.calls.filter((call) => call.path.endsWith('/review/approve'))).toHaveLength(0);
});
