import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { ReportsPage } from './ReportsPage';

afterEach(() => {
  cleanup();
  window.history.replaceState({}, '', '/reports');
});

async function renderReports(mode: 'default' | 'empty' | 'error' = 'default') {
  render(<ReportsPage mode={mode} />);
  if (mode === 'default') await waitFor(() => expect(screen.getByLabelText('Supplied report metrics')).toBeInTheDocument(), { timeout: 3000 });
}

describe('ReportsPage', () => {
  it('renders a supplied seven-day brief with export actions locked', async () => {
    await renderReports();
    expect(screen.getByLabelText('Trạng thái dữ liệu')).toHaveTextContent('typed fixtures');
    expect(screen.getByLabelText('Report provenance')).toHaveTextContent('Last 7 days · fixture snapshot');
    expect(screen.getByLabelText('Supplied report metrics')).toHaveTextContent('2,840');
    expect(screen.getByRole('button', { name: 'Export CSV' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Download audit package' })).toBeDisabled();
  });

  it('switches whole supplied snapshots without calculating aggregates', async () => {
    await renderReports();
    fireEvent.click(screen.getByRole('button', { name: 'Last 30 days' }));
    expect(screen.getByRole('button', { name: 'Last 30 days' })).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByLabelText('Supplied report metrics')).toHaveTextContent('11,420');
    expect(screen.getByLabelText('Report provenance')).toHaveTextContent('Last 30 days · fixture snapshot');
  });

  it('filters inventory evidence while retaining the supplied headline snapshot', async () => {
    await renderReports();
    fireEvent.click(screen.getByRole('tab', { name: 'Inventory' }));
    fireEvent.change(screen.getByLabelText('Channel evidence'), { target: { value: 'tiktok' } });
    fireEvent.change(screen.getByLabelText('SKU category'), { target: { value: 'leather' } });
    const panel = screen.getByRole('tabpanel');
    expect(panel).toHaveTextContent('Minimalist Leather Tote');
    expect(panel).not.toHaveTextContent('AeroGlide Runner');
    expect(screen.getByLabelText('Supplied report metrics')).toHaveTextContent('2,840');
  });

  it('opens the existing canonical inventory lookup', async () => {
    await renderReports();
    fireEvent.click(screen.getByRole('tab', { name: 'Inventory' }));
    fireEvent.click(screen.getAllByRole('button', { name: 'Open inventory' })[0]!);
    expect(window.location.pathname).toBe('/inventory');
    expect(window.location.search).toBe('?sku=SHOE-001-BLK-42');
  });

  it('keeps gateway telemetry explicitly non-runtime', async () => {
    await renderReports();
    const inventoryTab = screen.getByRole('tab', { name: 'Inventory' });
    fireEvent.keyDown(inventoryTab, { key: 'End' });
    expect(screen.getByRole('tab', { name: 'Synchronization' })).toHaveAttribute('aria-selected', 'true');
    const panel = screen.getByRole('tabpanel');
    expect(within(panel).getByLabelText('Gateway report fixtures')).toHaveTextContent('99.2% fixture');
    expect(panel).toHaveTextContent('No metrics endpoint or event bus is deployed.');
  });

  it('keeps explicit empty and error states', async () => {
    const { unmount } = render(<ReportsPage mode="empty" />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Chưa có report snapshot' })).toBeInTheDocument());
    unmount();
    render(<ReportsPage mode="error" />);
    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Không thể tải dữ liệu'));
  });
});
