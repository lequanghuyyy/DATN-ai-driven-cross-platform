import { useEffect } from 'react';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { ProductApiDetail } from '../product.detail.api';
import { LazadaProductDetailPanel } from './LazadaProductDetailPanel';

const api = vi.hoisted(() => ({ getLazadaStatus: vi.fn(), listChannels: vi.fn(), submit: vi.fn() }));
vi.mock('../../../api/lazada', () => ({ getLazadaStatus: api.getLazadaStatus }));
vi.mock('../../../api/channels', () => ({ listChannels: api.listChannels }));
vi.mock('../../channels/components/LazadaPublicationPanel', () => ({
  LazadaPublicationPanel: ({ onStartPublish, refreshToken }: { onStartPublish: () => void; refreshToken: number }) => <div>
    <button type="button" onClick={onStartPublish}>Thiết lập đăng Lazada</button>
    <span data-testid="publication-refresh">{refreshToken}</span>
  </div>,
}));
vi.mock('../../channels/components/LazadaProductPreflightPanel', () => ({
  LazadaProductPreflightPanel: ({ onReadinessChange, onSubmitReady, onQueued }: {
    onReadinessChange: (ready: boolean) => void;
    onSubmitReady: (submit: () => Promise<void>) => void;
    onQueued: () => void;
  }) => {
    useEffect(() => { onSubmitReady(async () => { api.submit(); onQueued(); }); }, [onQueued, onSubmitReady]);
    return <button type="button" onClick={() => onReadinessChange(true)}>Kiểm tra điều kiện Lazada mẫu</button>;
  },
}));

afterEach(() => { cleanup(); vi.clearAllMocks(); });

describe('LazadaProductDetailPanel', () => {
  it('opens setup over the product page and confirms only after preflight', async () => {
    api.listChannels.mockResolvedValue({ items: [{ id: 'channel-1', code: 'lazada', name: 'Lazada test', status: 'connected' }], nextCursor: null });
    api.getLazadaStatus.mockResolvedValue({ enabled: true, configured: true, product_write_enabled: true, connection: { channel_id: 'channel-1', status: 'connected' } });
    const product = { id: 'product-1', name: 'Áo thun', currency: 'VND' } as ProductApiDetail;
    render(<LazadaProductDetailPanel product={product} canWrite />);

    fireEvent.click(await screen.findByRole('button', { name: 'Thiết lập đăng Lazada' }));
    expect(screen.getByRole('dialog', { name: 'Thông tin riêng cho Lazada' })).toBeInTheDocument();
    const confirm = screen.getByRole('button', { name: 'Xác nhận đăng Lazada' });
    expect(confirm).toBeDisabled();

    fireEvent.click(screen.getByRole('button', { name: 'Kiểm tra điều kiện Lazada mẫu' }));
    expect(confirm).toBeEnabled();
    fireEvent.click(confirm);

    await waitFor(() => expect(api.submit).toHaveBeenCalledOnce());
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Thông tin riêng cho Lazada' })).not.toBeInTheDocument());
    expect(screen.getByTestId('publication-refresh')).toHaveTextContent('1');
  });

  it('selects the requested Lazada shop', async () => {
    api.listChannels.mockResolvedValue({ items: [
      { id: 'shop-1', code: 'lazada', name: 'Lazada VN', status: 'connected' },
      { id: 'shop-2', code: 'lazada', name: 'Lazada VN · seller test', status: 'connected' },
    ], nextCursor: null });
    api.getLazadaStatus.mockImplementation((_signal, channelId) => Promise.resolve({ enabled: true, configured: true, product_write_enabled: true, connection: { channel_id: channelId, status: 'connected' } }));
    render(<LazadaProductDetailPanel product={{ id: 'product-1', currency: 'VND' } as ProductApiDetail} canWrite />);
    fireEvent.change(await screen.findByLabelText('Gian hàng Lazada'), { target: { value: 'shop-2' } });
    await waitFor(() => expect(api.getLazadaStatus).toHaveBeenCalledWith(expect.any(AbortSignal), 'shop-2'));
  });
});
