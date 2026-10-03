import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { SyncPage } from './SyncPage';

const { loadSnapshot } = vi.hoisted(() => ({ loadSnapshot: vi.fn() }));
vi.mock('../../core/api', () => ({ loadSnapshot }));

const snapshot = {
  live: { status: 'ok' as const, service: 'datt-api', version: '0.4.0' },
  ready: { status: 'ready' as const, service: 'datt-api', version: '0.4.0', database: 'up' as const },
  system: { service: 'datt-api', version: '0.4.0', stage: 'foundation' as const, inventory_ready: false, inventory_read_available: true, inventory_write_available: false, marketplace_connected: false, ai_ready: false },
};

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

async function renderSync(mode: 'default' | 'empty' | 'error' = 'default') {
  loadSnapshot.mockResolvedValue(snapshot);
  render(<SyncPage mode={mode} />);
  if (mode === 'default') await waitFor(() => expect(screen.getByLabelText('Sync event fixture ledger')).toBeInTheDocument(), { timeout: 3000 });
}

describe('SyncPage', () => {
  it('renders the transport boundary and static fixture metrics', async () => {
    await renderSync();
    expect(screen.getByLabelText('Sync runtime boundary')).toHaveTextContent('false');
    expect(screen.getByLabelText('Sync runtime boundary')).toHaveTextContent('NOT DEPLOYED');
    expect(screen.getByLabelText('Sync fixture metrics')).toHaveTextContent('6');
    expect(screen.getByRole('button', { name: 'Global resync' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Retry selected' })).toBeDisabled();
  });

  it('filters event evidence without changing supplied ATS values', async () => {
    await renderSync();
    fireEvent.change(screen.getByLabelText('Tìm sync event'), { target: { value: 'ACC-BELT-BLK-M' } });
    await waitFor(() => expect(screen.getByLabelText('Kết quả sync fixture')).toHaveTextContent('1 fixture events phù hợp'));
    const ledger = screen.getByLabelText('Sync event fixture ledger');
    expect(ledger).toHaveTextContent('— → 12 · supplied');
    expect(ledger).not.toHaveTextContent('SHOE-001-BLK-42');
  });

  it('supports keyboard tabs and reveals forensic evidence', async () => {
    await renderSync();
    const overview = screen.getByRole('tab', { name: 'Overview' });
    fireEvent.keyDown(overview, { key: 'ArrowRight' });
    expect(screen.getByRole('tab', { name: 'Activity · 6' })).toHaveAttribute('aria-selected', 'true');
    fireEvent.click(screen.getByRole('tab', { name: 'Errors · 3' }));
    expect(screen.getByLabelText('Kết quả sync fixture')).toHaveTextContent('3 fixture events phù hợp');
    fireEvent.click(screen.getAllByRole('button', { name: 'Inspect' })[0]!);
    expect(screen.getByLabelText('Sync event fixture ledger')).toHaveTextContent('Mutex race is a fixture scenario.');
  });

  it('tracks local selection without enabling bulk commands', async () => {
    await renderSync();
    fireEvent.click(screen.getAllByLabelText('Chọn EV-90241')[0]!);
    expect(within(screen.getByLabelText('Sync event fixture ledger')).getByLabelText('Sync event selection')).toHaveTextContent('1 selected');
    expect(screen.getByRole('button', { name: 'Force push ATS' })).toBeDisabled();
  });

  it('keeps explicit empty and error fixture states', async () => {
    const { unmount } = render(<SyncPage mode="empty" />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Chưa có sync evidence' })).toBeInTheDocument());
    unmount();
    render(<SyncPage mode="error" />);
    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Không thể tải dữ liệu'));
  });
});
