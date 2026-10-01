import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { DashboardPage } from './DashboardPage';

const { loadSnapshot } = vi.hoisted(() => ({ loadSnapshot: vi.fn() }));
vi.mock('../../core/api', () => ({ loadSnapshot }));

const snapshot = {
  live: { status: 'ok' as const, service: 'datt-api', version: '0.1.0' },
  ready: { status: 'ready' as const, service: 'datt-api', version: '0.1.0', database: 'up' as const },
  system: {
    service: 'datt-api',
    version: '0.1.0',
    stage: 'foundation' as const,
    inventory_ready: true,
    marketplace_connected: false,
    ai_ready: false,
  },
};

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe('DashboardPage', () => {
  it('renders the template modules and real system status together', async () => {
    loadSnapshot.mockResolvedValue(snapshot);
    render(<DashboardPage />);

    expect(screen.getByRole('heading', { name: 'Không gian bán hàng' })).toBeInTheDocument();
    expect(screen.getByLabelText('Phạm vi dữ liệu Dashboard')).toHaveTextContent('Go API thật');
    expect(screen.getByRole('heading', { name: 'Tổng quan bán hàng theo kênh' })).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Hoạt động đồng bộ gần đây' })).toBeInTheDocument();
    expect(screen.getAllByText('SHOE-001-BLK-42')).toHaveLength(2);

    await waitFor(() => expect(screen.getByRole('heading', { name: 'Backend và database đã kết nối' })).toBeInTheDocument());
    expect(screen.getByText('0.1.0', { exact: true })).toBeInTheDocument();
    expect(loadSnapshot).toHaveBeenCalledWith(expect.any(AbortSignal));
  });

  it('switches the sales visualization without mutating the static data source', () => {
    loadSnapshot.mockReturnValue(new Promise(() => undefined));
    render(<DashboardPage />);

    fireEvent.click(screen.getByRole('tab', { name: 'Đơn hàng' }));
    expect(screen.getByRole('tab', { name: 'Đơn hàng' })).toHaveAttribute('aria-selected', 'true');
    expect(screen.getByRole('img', { name: 'Biểu đồ đơn hàng trong 7 ngày' })).toBeInTheDocument();
  });

  it('replaces an API error after a successful retry', async () => {
    loadSnapshot.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce(snapshot);
    render(<DashboardPage />);

    await waitFor(() => expect(screen.getByText('Chưa kết nối được backend.', { exact: false })).toBeInTheDocument());
    fireEvent.click(screen.getByRole('button', { name: 'Kiểm tra lại' }));
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Backend và database đã kết nối' })).toBeInTheDocument());
    expect(loadSnapshot).toHaveBeenCalledTimes(2);
  });
});
