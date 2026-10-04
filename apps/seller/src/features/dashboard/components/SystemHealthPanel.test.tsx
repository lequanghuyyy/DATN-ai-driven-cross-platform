import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import type { Snapshot } from '../../../core/api';
import { SystemHealthPanel } from './SystemHealthPanel';

function snapshotWith(sweeper?: 'ok' | 'stale' | 'never_run'): Snapshot {
  return {
    live: { status: 'ok', service: 'datt-api', version: '0.1.0' },
    ready: { status: 'ready', service: 'datt-api', version: '0.1.0', database: 'up', sweeper },
    system: {
      service: 'datt-api',
      version: '0.1.0',
      stage: 'foundation',
      inventory_ready: true,
      marketplace_connected: false,
      ai_ready: false,
    },
  };
}

function renderPanel(snapshot: Snapshot | null) {
  return render(
    <SystemHealthPanel
      snapshot={snapshot}
      loading={false}
      error=""
      checked="10:00"
      platform="web"
    />,
  );
}

afterEach(cleanup);

describe('SystemHealthPanel sweeper reporting', () => {
  // The headline must not change for a sweeper problem. A stale expiry job is a warning;
  // flipping the panel to "Cần kiểm tra kết nối" would tell an operator the API or database
  // is down and send them to restart the wrong thing.
  it('keeps the healthy headline while warning about a stale sweeper', () => {
    renderPanel(snapshotWith('stale'));

    expect(screen.getByRole('heading', { name: 'Backend và database đã kết nối' })).toBeInTheDocument();
    expect(screen.getByText(/nền dọn giữ chỗ hết hạn đã ngừng/i)).toBeInTheDocument();
    expect(screen.getByText('Ngừng hoạt động')).toBeInTheDocument();
  });

  it('distinguishes a sweeper that never ran from one that went stale', () => {
    const { unmount } = renderPanel(snapshotWith('never_run'));
    expect(screen.getByText('Chưa chạy lần nào')).toBeInTheDocument();
    expect(screen.getByText(/kiểm tra SWEEP_INTERVAL/i)).toBeInTheDocument();
    unmount();

    renderPanel(snapshotWith('stale'));
    expect(screen.getByText('Ngừng hoạt động')).toBeInTheDocument();
  });

  it('says nothing about a sweeper the API does not run', () => {
    renderPanel(snapshotWith(undefined));

    expect(screen.getByText('Không cấu hình')).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Backend và database đã kết nối' })).toBeInTheDocument();
  });

  it('reports a healthy sweeper without any warning copy', () => {
    renderPanel(snapshotWith('ok'));

    expect(screen.getByText('Đang giải phóng')).toBeInTheDocument();
    expect(screen.getByText('Go API trả phản hồi thật và PostgreSQL sẵn sàng nhận kết nối.')).toBeInTheDocument();
  });
});