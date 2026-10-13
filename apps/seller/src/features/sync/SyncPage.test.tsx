import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiRequestError } from '../../core/api-error';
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

// ---------------------------------------------------------------------------
// Live API mode.
//
// The prototype block above asserts a fixture snapshot. Everything here asserts the
// transactional outbox: that every row on this screen is a change the core actually recorded
// in the same transaction as the stock movement it describes.
// ---------------------------------------------------------------------------

const { getSyncMetrics, listSyncEvents, listSyncJobs, openSyncStream, getSyncEvent } = vi.hoisted(() => ({
  getSyncMetrics: vi.fn(),
  listSyncEvents: vi.fn(),
  listSyncJobs: vi.fn(),
  getSyncEvent: vi.fn(),
  // The stream is opened on mount in API mode. A stub that records whether it was opened and
  // lets the test fire an event is what makes the live-update path testable at all — jsdom has
  // no EventSource, and a real connection in a unit test is a flake waiting to happen.
  openSyncStream: vi.fn((_onEvent: () => void) => ({ close: () => undefined })),
}));
vi.mock('../../api/sync', () => ({ getSyncMetrics, listSyncEvents, listSyncJobs, openSyncStream, getSyncEvent }));

const liveSnapshot = (overrides: Record<string, unknown> = {}) => ({
  on_hand: 10,
  reserved: 0,
  safety_buffer: 0,
  available_to_sell: 10,
  ...overrides,
});

const liveEvent = (overrides: Record<string, unknown> = {}) => ({
  id: 25,
  event_id: '0e68457d-8a0b-4f91-8edb-71d705eea69f',
  variant_id: 'v-1',
  sku: 'SHOE-001-BLK-41',
  operation: 'sold',
  source: 'pos',
  before: liveSnapshot(),
  after: liveSnapshot({ on_hand: 8, available_to_sell: 8 }),
  version: 23,
  correlation_id: 'ord-1',
  occurred_at: '2026-10-13T02:00:00Z',
  state: 'delivered',
  attempts: 1,
  delivered_at: '2026-10-13T02:00:01Z',
  delivered_channels: ['shop-a', 'shop-b'],
  ...overrides,
});

const page = (items: unknown[], nextCursor: string | null = null) => ({ items, nextCursor });

const fireStreamEvent = () => {
  const call = openSyncStream.mock.calls[0] as unknown as [(() => void)] | undefined;
  call?.[0]?.();
};

const liveResolves = (events: unknown[], metrics: Record<string, unknown> = {}, jobs: unknown[] = []) => {
  openSyncStream.mockClear();
  getSyncEvent.mockClear();
  getSyncEvent.mockImplementation((id: string) => Promise.resolve({
    ...(events.find((event) => (event as { event_id: string }).event_id === id) ?? {}),
    event_id: id,
  }));
  listSyncEvents.mockImplementation(() => Promise.resolve(page(events)));
  getSyncMetrics.mockImplementation(() => Promise.resolve({
    events_by_state: { delivered: events.length },
    delivered: events.length,
    sync_latency_p50_ms: 128,
    sync_latency_p95_ms: 400,
    sync_latency_max_ms: 900,
    ...metrics,
  }));
  listSyncJobs.mockImplementation(() => Promise.resolve(page(jobs)));
};

const apiOffline = () => listSyncEvents.mockImplementation(() => Promise.reject(new Error('Không kết nối được API (HTTP 0).')));

describe('SyncPage · live API', () => {
  it('renders the committed transition, not just a status word', async () => {
    liveResolves([liveEvent()]);
    render(<SyncPage mode="default" />);
    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());

    // Two tables render in live mode — the event log and the job log — so the event ledger is
    // addressed by its own caption rather than by position, which would break the moment a
    // third table appears above it.
    const table = screen.getByRole('table', { name: 'Nhật ký sự kiện tồn kho đọc từ Go API' });
    expect(table).toHaveTextContent('SHOE-001-BLK-41');
    expect(table).toHaveTextContent('Bán ra');
    expect(table).toHaveTextContent('POS');
    // before → after on the canonical numbers, plus the ATS pair and the version. An event
    // that only said "sold" would leave a reader unable to tell a sale of two from twenty.
    expect(table).toHaveTextContent('10');
    expect(table).toHaveTextContent('8');
    expect(table).toHaveTextContent('ATS 10 → 8');
    expect(table).toHaveTextContent('v23');
  });

  it('names the channels that acknowledged the change', async () => {
    liveResolves([liveEvent()]);
    render(<SyncPage mode="default" />);
    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());
    // Without this the screen cannot answer the only question it exists for.
    expect(screen.getByRole('table', { name: 'Nhật ký sự kiện tồn kho đọc từ Go API' })).toHaveTextContent('shop-a, shop-b');
  });

  it('shows measured latency and says what it covers', async () => {
    liveResolves([liveEvent()], { delivered: 1, sync_latency_p50_ms: 128, sync_latency_p95_ms: 400 });
    render(<SyncPage mode="default" />);
    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());

    // The metrics arrive on their own request, so waiting for the source badge is not enough:
    // that flips as soon as the event page resolves and the numbers may still be loading.
    await waitFor(() => expect(screen.getByLabelText('Số đo đồng bộ tính từ Go API')).toBeInTheDocument());
    const metrics = screen.getByLabelText('Số đo đồng bộ tính từ Go API');
    expect(metrics).toHaveTextContent('128 ms');
    expect(metrics).toHaveTextContent('400 ms');
    expect(metrics).toHaveTextContent('Chỉ tính sự kiện đã được kênh xác nhận');
  });

  it('surfaces the delivery job log with its retry count and latency', async () => {
    liveResolves([liveEvent()], {}, [{
      id: 'j-1', channel_id: 'c-1', channel_code: 'shop-a', event_id: '0e68457d-8a0b-4f91-8edb-71d705eea69f',
      kind: 'push_event', status: 'succeeded', attempts: 3, latency_ms: 900,
      queued_at: '2026-10-13T02:00:00Z', started_at: '2026-10-13T02:00:00Z', finished_at: '2026-10-13T02:00:01Z',
    }]);
    render(<SyncPage mode="default" />);
    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());

    // The job log arrives on its own request, independently of the event page. Waiting for
    // the event ledger alone races it, and the failure looks like a rendering bug rather than
    // a missing await.
    // 15s, not the default 1s: the job log resolves on its own request, and the whole suite
    // shares this machine's cores, so a short bound here would measure CPU contention rather
    // than the behaviour under test.
    const jobs = await screen.findByRole('table', { name: 'Lịch sử giao sự kiện tới kênh bán đọc từ Go API' }, { timeout: 15000 });
    expect(jobs).toHaveTextContent('shop-a');
    expect(jobs).toHaveTextContent('Thành công');
    expect(jobs).toHaveTextContent('900 ms');
  });

  it('counts a dead-lettered event as needing a person', async () => {
    liveResolves([
      liveEvent({ id: 1, state: 'dead', attempts: 8, last_error: 'listing archived on this channel', delivered_channels: [] }),
      liveEvent({ id: 2, state: 'delivered' }),
    ], { events_by_state: { dead: 1, delivered: 1 }, delivered: 1 });
    render(<SyncPage mode="default" />);
    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());

    await waitFor(() => expect(screen.getByLabelText('Số đo đồng bộ tính từ Go API')).toBeInTheDocument());
    expect(screen.getByLabelText('Số đo đồng bộ tính từ Go API')).toHaveTextContent('1 chết');
    // The channel's own words survive into the log; that sentence is what an operator acts on.
    const table = screen.getByRole('table', { name: 'Nhật ký sự kiện tồn kho đọc từ Go API' });
    expect(table).toHaveTextContent('listing archived on this channel');
    expect(table).toHaveTextContent('8 lần thử');
  });

  it('sends reconciliation to the channel ledger instead of faking it from events', async () => {
    liveResolves([liveEvent()]);
    render(<SyncPage mode="default" />);
    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());

    fireEvent.click(screen.getByRole('tab', { name: /Reconciliation/ }));
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Đối soát nằm ở màn Kênh bán' })).toBeInTheDocument());
  });

  it('never shows a fixture latency figure beside a live event', async () => {
    liveResolves([liveEvent()], { delivered: 1, sync_latency_p50_ms: 128, sync_latency_p95_ms: 400 });
    render(<SyncPage mode="default" />);
    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());

    await waitFor(() => expect(screen.getByLabelText('Số đo đồng bộ tính từ Go API')).toBeInTheDocument());
    // The prototype card and its hardcoded SLA are gone. "99,4%" under live events would read
    // as a measured figure.
    expect(screen.queryByText(/99,4%/)).toBeNull();
    expect(screen.queryByText(/99,9%/)).toBeNull();
  });

  it('falls back to the fixture snapshot when the API is unreachable', async () => {
    apiOffline();
    render(<SyncPage mode="default" />);
    // `source` starts as 'fixture', so waiting for the badge would pass before anything
    // loaded. The fixture ledger's own label is what only appears once the snapshot arrives.
    await waitFor(() => expect(screen.getByLabelText('Sync runtime boundary')).toHaveTextContent('NOT DEPLOYED'));
    expect(screen.getByText('Dữ liệu mẫu')).toBeInTheDocument();
  });
});

describe('SyncPage · live stream', () => {
  beforeEach(() => openSyncStream.mockClear());

  it('opens the dispatcher stream only once the ledger is live', async () => {
    liveResolves([liveEvent()]);
    render(<SyncPage mode="default" />);
    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());
    // The stream exists only to tell the screen something changed; opening it against a
    // fixture screen would be a connection to an API it is not using.
    expect(openSyncStream).toHaveBeenCalledTimes(1);
    expect(screen.getByText(/Đang chờ sự kiện từ luồng SSE/)).toBeInTheDocument();
  });

  it('does not open a stream over the fixture baseline', async () => {
    getSyncMetrics.mockRejectedValue(new Error('offline'));
    listSyncEvents.mockRejectedValue(new Error('offline'));
    render(<SyncPage mode="default" />);
    await waitFor(() => expect(screen.getByText('Dữ liệu mẫu')).toBeInTheDocument());
    expect(openSyncStream).not.toHaveBeenCalled();
  });

  it('re-reads the rows when the dispatcher publishes, rather than patching them', async () => {
    liveResolves([liveEvent()]);
    render(<SyncPage mode="default" />);
    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());

    const before = listSyncEvents.mock.calls.length;
    fireStreamEvent();
    // Both conditions in ONE poll rather than two in sequence. The re-read briefly flips the
    // ledger back to its loading state, which unmounts the paragraph below the table; two
    // sequential waits can each land on the wrong side of that flip, and the failure then
    // reads as "the stream did not re-read" when it did.
    //
    // 20s rather than the default: a re-read is two more rounds of promises plus two sidecar
    // requests, and under the whole suite's CPU contention a short bound measures the machine.
    await waitFor(() => {
      expect(listSyncEvents.mock.calls.length).toBeGreaterThan(before);
      expect(screen.getByText(/Cập nhật trực tiếp lúc/)).toBeInTheDocument();
    }, { timeout: 20000 });
  });

  it('closes the stream when the screen goes away', async () => {
    const close = vi.fn();
    openSyncStream.mockReturnValue({ close });
    liveResolves([liveEvent()]);
    const { unmount } = render(<SyncPage mode="default" />);
    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());
    unmount();
    // A stream left open keeps a connection and a reconnect loop alive with nobody reading.
    expect(close).toHaveBeenCalled();
  });
});

describe('SyncPage · one event, read by id', () => {
  beforeEach(() => { openSyncStream.mockClear(); getSyncEvent.mockClear(); });

  it('reads the event by its id and shows the committed pair', async () => {
    liveResolves([liveEvent()]);
    render(<SyncPage mode="default" />);
    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());

    fireEvent.click(screen.getByRole('button', { name: /^Tra sự kiện/ }));
    await waitFor(() => expect(getSyncEvent).toHaveBeenCalledWith('0e68457d-8a0b-4f91-8edb-71d705eea69f'));
    const detail = await screen.findByRole('status');
    expect(detail).toHaveTextContent('0e68457d-8a0b-4f91-8edb-71d705eea69f');
    expect(detail).toHaveTextContent('ATS 10 → 8');
    expect(detail).toHaveTextContent('v23');
  });

  it('reports a 404 instead of substituting a different event', async () => {
    liveResolves([liveEvent()]);
    getSyncEvent.mockRejectedValue(new ApiRequestError(
      { code: 'SYNC_EVENT_NOT_FOUND', message: 'Sync event was not found', request_id: 'r-1' }, 404,
    ));
    render(<SyncPage mode="default" />);
    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());

    fireEvent.click(screen.getByRole('button', { name: /^Tra sự kiện/ }));
    // Putting a different event on screen under the id the reader clicked is the one
    // substitution an audit ledger cannot afford.
    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Sync event was not found'));
    // No detail panel appears at all. Substituting a row from the list would put an event the
    // reader never asked for under the id they clicked.
    expect(screen.queryByText('0e68457d-8a0b-4f91-8edb-71d705eea69f ·')).toBeNull();
  });
});
