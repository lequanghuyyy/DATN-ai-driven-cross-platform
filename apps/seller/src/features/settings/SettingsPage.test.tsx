import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { SettingsPage } from './SettingsPage';

const { loadSnapshot } = vi.hoisted(() => ({ loadSnapshot: vi.fn() }));
vi.mock('../../core/api', () => ({ loadSnapshot }));

const defaultSnapshot = {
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
  loadSnapshot.mockResolvedValue(defaultSnapshot);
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

// The provenance card is the only thing that tells a reader which panel is live. Asserted
// against all three connection states, because a card that always says "Runtime API" is a
// decoration rather than a status.
describe('SettingsPage · runtime source is stated, not assumed', () => {
  it('marks the runtime card as loaded when the snapshot arrived', async () => {
    loadSnapshot.mockResolvedValue(defaultSnapshot);
    render(<SettingsPage mode="default" />);
    await waitFor(() => expect(screen.getByLabelText('Configuration source manifest')).toHaveTextContent('đã kết nối'));
    expect(screen.getByLabelText('Configuration source manifest')).toHaveTextContent('vừa đọc từ Go API');
  });

  it('says the runtime is unreachable rather than showing stale evidence', async () => {
    loadSnapshot.mockRejectedValue(new Error('Không kết nối được API (HTTP 0).'));
    render(<SettingsPage mode="default" />);
    await waitFor(() => expect(screen.getByLabelText('Configuration source manifest')).toHaveTextContent('không kết nối'));
    // "Live" on a screen whose numbers never loaded is the exact failure the manifest exists
    // to prevent, so the unreachable case must be visible, not merely absent.
    expect(screen.getByLabelText('Trạng thái dữ liệu của màn Cài đặt')).toHaveTextContent('Dữ liệu mẫu');
  });

  it('never badges the whole screen as live while merchant config is still fixture', async () => {
    loadSnapshot.mockResolvedValue(defaultSnapshot);
    render(<SettingsPage mode="default" />);
    await waitFor(() => expect(screen.getByLabelText('Trạng thái dữ liệu của màn Cài đặt')).toBeInTheDocument());
    // `mixed` renders the amber badge on purpose: one green badge over a screen where only
    // the System tab is real would claim the store and directory panels are live too.
    const notice = screen.getByLabelText('Trạng thái dữ liệu của màn Cài đặt');
    expect(notice).toHaveTextContent('Dữ liệu mẫu');
    expect(notice).toHaveTextContent('vẫn là fixture');
    // Every landmark on the screen carries a distinct accessible name. Two regions announced
    // identically leave a screen-reader user unable to tell which panel either describes.
    const names = screen.getAllByLabelText(/^Trạng thái dữ liệu/).map((node) => node.getAttribute('aria-label'));
    expect(new Set(names).size).toBe(names.length);
  });
});
