import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { listChannels } from '../../../api/channels';
import { SyncChannels } from './SyncChannels';

vi.mock('../../../api/channels', () => ({ listChannels: vi.fn() }));

const channel = (id: string, code: string, status: string) => ({ id, code, name: `${code} shop`, status, type: 'website', environment: 'production', mapping_count: 0 });
afterEach(() => { cleanup(); vi.resetAllMocks(); });

describe('SyncChannels', () => {
  it('loads all pages and shows actual connections', async () => {
    vi.mocked(listChannels).mockResolvedValueOnce({ items: [channel('1', 'shopify', 'connected')], nextCursor: 'next' })
      .mockResolvedValueOnce({ items: [channel('2', 'lazada', 'error'), channel('3', 'lazada', 'connected')], nextCursor: null });
    render(<SyncChannels mode="default" />);
    expect(await screen.findByText('Cần kiểm tra')).toBeInTheDocument();
    const cards = screen.getAllByRole('article');
    expect(within(cards[0]!).getByText('Đã kết nối')).toBeInTheDocument();
    expect(within(cards[1]!).getByText('Chưa có cửa hàng kết nối.')).toBeInTheDocument();
    expect(within(cards[2]!).getAllByText('lazada shop')).toHaveLength(2);
    expect(screen.queryByText(/Công cụ kết nối Shopify|Đồng bộ gần nhất/)).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Xem kênh shopify shop' })).toBeInTheDocument();
    expect(listChannels).toHaveBeenCalledTimes(2);
  });
  it('reports a failed request without claiming channels are disconnected, then retries', async () => {
    vi.mocked(listChannels).mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce({ items: [], nextCursor: null });
    render(<SyncChannels mode="default" />);
    expect(await screen.findByRole('alert')).toHaveTextContent('Không tải đủ trạng thái kênh');
    expect(screen.queryByText('Chưa có cửa hàng kết nối.')).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Thử tải lại' }));
    expect(await screen.findAllByText('Chưa có cửa hàng kết nối.')).toHaveLength(4);
  });
  it('labels demo data without inventing connection statuses', () => {
    render(<SyncChannels mode="demo" />);
    expect(screen.getByText(/Đang xem dữ liệu demo/)).toBeInTheDocument();
    expect(screen.getAllByText('Trạng thái kết nối không có trong dữ liệu demo.')).toHaveLength(3);
    expect(listChannels).not.toHaveBeenCalled();
  });
});
