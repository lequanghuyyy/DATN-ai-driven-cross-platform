import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { SettingsPage } from './SettingsPage';

const { loadSnapshot } = vi.hoisted(() => ({ loadSnapshot: vi.fn() }));
vi.mock('../../core/api', () => ({ loadSnapshot }));

const snapshot = {
  live: { status: 'ok' as const, service: 'datt-api', version: '0.4.0' },
  ready: { status: 'ready' as const, service: 'datt-api', version: '0.4.0', database: 'up' as const },
  system: {
    service: 'datt-api', version: '0.4.0', stage: 'foundation' as const,
    inventory_ready: false, inventory_read_available: true, inventory_write_available: false,
    marketplace_connected: false, ai_ready: false,
  },
};

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

async function renderSettings(mode: 'default' | 'empty' | 'error' = 'default') {
  loadSnapshot.mockResolvedValue(snapshot);
  render(<SettingsPage mode={mode} />);
  await waitFor(() => expect(screen.queryByText('Đang tải settings fixtures…')).not.toBeInTheDocument(), { timeout: 3000 });
}

describe('SettingsPage', () => {
  it('separates runtime, fixture and session-only sources', async () => {
    await renderSettings();
    expect(screen.getByLabelText('Configuration source manifest')).toHaveTextContent('Runtime API');
    expect(screen.getByLabelText('Configuration source manifest')).toHaveTextContent('Fixture reference');
    expect(screen.getByRole('heading', { name: 'Store profile' })).toBeInTheDocument();
    expect(screen.getByLabelText('Store name')).toHaveAttribute('readonly');
    expect(screen.getByRole('button', { name: 'Save changes' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Auth unavailable' })).toBeDisabled();
  });

  it('supports arrow-key section navigation and read-only access evidence', async () => {
    await renderSettings();
    const storeTab = screen.getByRole('tab', { name: /Store/ });
    fireEvent.keyDown(storeTab, { key: 'ArrowRight' });
    expect(screen.getByRole('tab', { name: /Warehouse/ })).toHaveAttribute('aria-selected', 'true');
    expect(screen.getByRole('heading', { name: 'Primary warehouse node' })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('tab', { name: /Access/ }));
    expect(screen.getByRole('table', { name: 'Fixture access directory' })).toBeInTheDocument();
    expect(screen.getAllByRole('button', { name: 'Edit role' })[0]).toBeDisabled();
  });

  it('applies only explicit session preview preferences', async () => {
    await renderSettings();
    fireEvent.click(screen.getByRole('tab', { name: /Preferences/ }));
    expect(within(screen.getByRole('tabpanel')).getByRole('heading', { name: 'Preference preview' })).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText('Timestamp preview'), { target: { value: '12-hour' } });
    expect(screen.getByText('Preview: Oct 03, 2026 · 02:42:08 PM')).toBeInTheDocument();
    expect(screen.getByRole('switch', { name: 'AI recommendation alerts' })).toBeDisabled();
  });

  it('renders actual system capability flags without upgrading route availability to readiness', async () => {
    await renderSettings();
    fireEvent.click(screen.getByRole('tab', { name: /System/ }));
    await waitFor(() => expect(screen.getByText('0.4.0', { exact: true })).toBeInTheDocument());
    const readCapability = screen.getByRole('heading', { name: 'Inventory read route' }).closest('article');
    const coreCapability = screen.getByRole('heading', { name: 'Inventory core accepted' }).closest('article');
    expect(readCapability).not.toBeNull();
    expect(coreCapability).not.toBeNull();
    expect(within(readCapability!).getByText('Available')).toBeInTheDocument();
    expect(within(coreCapability!).getByText('Unavailable')).toBeInTheDocument();
    expect(screen.getByText('Capability is not readiness:', { exact: true })).toBeInTheDocument();
  });

  it('keeps runtime information reachable when fixture data is empty or unavailable', async () => {
    await renderSettings('empty');
    expect(screen.getByRole('heading', { name: 'Không có settings fixture' })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('tab', { name: /System/ }));
    expect(screen.getByRole('heading', { name: 'System information' })).toBeInTheDocument();
  });
});
