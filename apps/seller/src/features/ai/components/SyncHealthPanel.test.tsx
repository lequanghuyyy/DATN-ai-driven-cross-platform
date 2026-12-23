import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiRequestError } from '../../../core/api-error';
import { SyncHealthPanel } from './SyncHealthPanel';

const { getAiSyncHealth } = vi.hoisted(() => ({ getAiSyncHealth: vi.fn() }));
vi.mock('../../../api/ai', () => ({ getAiSyncHealth }));

const score = (overrides: Record<string, unknown> = {}) => ({
  end: '2026-10-26T12:00:00Z', score: 0.4, over_threshold: false, alarm: false, explanation: [], ...overrides,
});

const channel = (overrides: Record<string, unknown> = {}) => ({
  code: 'shop-a', name: 'Shop A', type: 'simulator', environment: 'simulated', status: 'ok',
  active_windows: 12, idle_windows: 18, peak_score: 0.52, latest: score(), series: [score()], ...overrides,
});

const report = (overrides: Record<string, unknown> = {}) => ({
  ready: true, generated_at: '2026-10-26T12:00:00Z', minutes: 30, window_seconds: 60, model: 'octoflow-sync-health', version: 'sync-health/1.0.0',
  threshold: 0.68, simulated_training_data: true, channels: [channel()], ...overrides,
});

// Braces matter: mockReset() returns the mock, and vitest would run a function returned from beforeEach as teardown.
beforeEach(() => {
  getAiSyncHealth.mockReset();
});
afterEach(cleanup);

async function open() {
  render(<SyncHealthPanel mode="default" />);
  await waitFor(() => expect(getAiSyncHealth).toHaveBeenCalled());
}

/** The table is the twin of the channel cards; it carries every value. */
async function asTable() {
  fireEvent.click(await screen.findByRole('button', { name: 'Bảng' }));
}

describe('SyncHealthPanel · channel_profile monitor', () => {
  const profile = (overrides: Record<string, unknown> = {}) => ({
    code: 'shop-a', attempts: 40, failed: 0, fail_rate: 0, latency_samples: 40, latency_p50_ms: 1200, latency_p95_ms: 1800, ...overrides,
  });
  const profileReport = (channels: unknown[]) => report({ method: 'channel_profile', model: 'octoflow-channel-profile', version: 'channel-profile/1.0.0', threshold: undefined, simulated_training_data: false, channels });

  it('shows rates, latencies and the rule that fired, not scores', async () => {
    getAiSyncHealth.mockResolvedValue(profileReport([
      channel({ code: 'shop-a', status: 'ok', latest: undefined, series: [], profile: profile(), baseline: profile({ latency_p95_ms: 1700 }), reasons: [] }),
      channel({ code: 'shop-c', status: 'alarm', latest: undefined, series: [], profile: profile({ code: 'shop-c', attempts: 12, failed: 12, fail_rate: 1, latency_samples: 0, latency_p95_ms: null }),
        baseline: profile({ code: 'shop-c', latency_p95_ms: 134734 }), reasons: ['fail_rate_high'] }),
    ]));
    await open();
    // The cards draw the fail rate as a meter against the 20% / 50% rules, with the number written beside it.
    const card = await screen.findByRole('article', { name: 'Kênh shop-c' });
    expect(within(card).getByRole('meter')).toHaveAttribute('aria-valuetext', '100%');
    expect(card).toHaveTextContent('Đang báo lỗi');
    expect(card).toHaveTextContent('lỗi nhiều (từ 50% số lần gửi)');
    expect(within(screen.getByRole('group', { name: 'Số kênh theo trạng thái' })).getByText('Đang báo lỗi').closest('div')).toHaveTextContent('1');
    await asTable();
    const table = await screen.findByRole('table', { name: 'Tỉ lệ lỗi và thời gian cập nhật theo kênh' });
    const bad = within(table).getByText('shop-c').closest('tr')!;
    expect(bad).toHaveTextContent('Đang báo lỗi');
    expect(bad).toHaveTextContent('100%');
    expect(bad).toHaveTextContent('chưa đủ dữ liệu');
    expect(bad).toHaveTextContent('2,2 phút');
    expect(bad).toHaveTextContent('lỗi nhiều');
    const good = within(table).getByText('shop-a').closest('tr')!;
    expect(good).toHaveTextContent('1,8 giây');
    expect(screen.queryByText('Điểm cao nhất')).toBeNull();
    expect(screen.getByLabelText('Trạng thái giám sát')).toHaveTextContent('Dưới 5 lần gửi gần đây thì coi là "không hoạt động"');
    expect(screen.getByLabelText('Trạng thái giám sát')).not.toHaveTextContent('không phải xác suất');
  });

  it('says a channel with no recent deliveries is idle rather than showing empty scores', async () => {
    getAiSyncHealth.mockResolvedValue(profileReport([channel({ code: 'shop-b', status: 'idle', latest: undefined, series: [], profile: undefined, baseline: profile({ code: 'shop-b' }), reasons: [] })]));
    await open();
    const card = await screen.findByRole('article', { name: 'Kênh shop-b' });
    expect(card).toHaveTextContent('Không có lần cập nhật nào trong 30 phút qua');
    expect(card).toHaveTextContent('Thường ngày cập nhật mất khoảng 1,8 giây');
    expect(within(card).queryByRole('meter')).toBeNull();
    await asTable();
    const row = within(await screen.findByRole('table')).getByText('shop-b').closest('tr')!;
    expect(row).toHaveTextContent('Không hoạt động');
    expect(row).toHaveTextContent('1,8 giây');
  });
});

describe('SyncHealthPanel', () => {
  it('says the model is not a probability and was trained on simulated logs', async () => {
    getAiSyncHealth.mockResolvedValue(report());
    await open();
    const notice = await screen.findByLabelText('Trạng thái giám sát');
    expect(notice).toHaveTextContent('octoflow-sync-health');
    expect(notice).toHaveTextContent('không phải xác suất');
    expect(notice).toHaveTextContent('nhật ký mô phỏng');
  });

  it('shows an alarmed channel with its main reasons in words, not feature codes', async () => {
    getAiSyncHealth.mockResolvedValue(report({
      channels: [channel({
        status: 'alarm', peak_score: 0.93,
        latest: score({ score: 0.93, over_threshold: true, alarm: true, explanation: [{ feature: 'fail_rate', value: 1 }, { feature: 'staleness_s', value: 900 }] }),
      })],
    }));
    await open();
    expect(await screen.findByRole('article', { name: 'Kênh shop-a' })).toHaveTextContent('Lý do: tỉ lệ lỗi, lâu rồi chưa gửi thành công');
    await asTable();
    const table = await screen.findByRole('table', { name: 'Sức khoẻ đồng bộ theo kênh' });
    expect(within(table).getByText('Đang báo lỗi')).toBeInTheDocument();
    expect(table).toHaveTextContent('tỉ lệ lỗi, lâu rồi chưa gửi thành công');
    expect(table).toHaveTextContent('12/30');
    expect(table).not.toHaveTextContent('fail_rate');
  });

  it('does not score or call an idle channel healthy', async () => {
    getAiSyncHealth.mockResolvedValue(report({ channels: [channel({ status: 'idle', active_windows: 0, idle_windows: 30, peak_score: 0, latest: undefined, series: [] })] }));
    await open();
    const card = await screen.findByRole('article', { name: 'Kênh shop-a' });
    expect(card).toHaveTextContent('Không có lần cập nhật nào trong 30 phút qua');
    expect(within(card).queryByRole('img')).toBeNull();
    expect(within(card).queryByText('Bình thường')).toBeNull();
    await asTable();
    const table = await screen.findByRole('table', { name: 'Sức khoẻ đồng bộ theo kênh' });
    expect(within(table).getByText('Không hoạt động')).toBeInTheDocument();
    expect(within(table).queryByText('Bình thường')).toBeNull();
    expect(table).toHaveTextContent('0/30');
  });

  it('says plainly when no monitor is configured instead of showing an all-clear', async () => {
    getAiSyncHealth.mockResolvedValue(report({ ready: false, reason: 'no_sync_monitor_configured', channels: [], model: undefined, threshold: undefined }));
    await open();
    const notice = await screen.findByLabelText('Trạng thái giám sát');
    expect(notice).toHaveTextContent('Chưa có giám sát');
    expect(screen.queryByRole('table')).toBeNull();
  });

  it('shows an error, not an empty all-clear, when the monitor fails', async () => {
    getAiSyncHealth.mockRejectedValue(new ApiRequestError({ code: 'AI_PROVIDER_FAILED', message: 'The sync health monitor could not be reached', request_id: 'r1' }, 502));
    await open();
    expect(await screen.findByRole('button', { name: 'Thử lại' })).toBeInTheDocument();
    expect(screen.queryByLabelText('Trạng thái giám sát')).toBeNull();
    expect(screen.queryByRole('table')).toBeNull();
  });

  it('draws a channel\'s scores over time against the threshold, with the same values in the table', async () => {
    getAiSyncHealth.mockResolvedValue(report({
      channels: [channel({
        status: 'alarm', active_windows: 3, idle_windows: 27, peak_score: 0.93,
        latest: score({ end: '2026-10-26T11:59:00Z', score: 0.93, over_threshold: true, alarm: true, explanation: [{ feature: 'fail_rate', value: 1 }] }),
        series: [
          score({ end: '2026-10-26T11:57:00Z', score: 0.41 }),
          score({ end: '2026-10-26T11:58:00Z', score: 0.74, over_threshold: true, explanation: [{ feature: 'fail_rate', value: 0.6 }] }),
          score({ end: '2026-10-26T11:59:00Z', score: 0.93, over_threshold: true, alarm: true, explanation: [{ feature: 'fail_rate', value: 1 }] }),
        ],
      }), channel({ code: 'shop-b', status: 'idle', active_windows: 0, idle_windows: 30, peak_score: 0, latest: undefined, series: [] })],
    }));
    await open();
    const chart = await screen.findByRole('img', { name: /Điểm bất thường của shop-a/ });
    expect(chart).toHaveAccessibleName('Điểm bất thường của shop-a trong 30 phút qua: cao nhất 0,93, ngưỡng 0,68');
    expect(screen.getByRole('list', { name: 'Chú thích biểu đồ' })).toHaveTextContent('Vượt ngưỡng');
    expect(screen.getByRole('article', { name: 'Kênh shop-a' })).toHaveTextContent('3/30 phút có hoạt động · điểm cao nhất 0,93');
    // Only the active channel has a chart; the idle one says so calmly.
    expect(screen.getAllByRole('img', { name: /Điểm bất thường/ })).toHaveLength(1);
    expect(screen.getByRole('article', { name: 'Kênh shop-b' })).toHaveTextContent('Không có lần cập nhật nào');
    await asTable();
    const row = within(screen.getByRole('table', { name: 'Sức khoẻ đồng bộ theo kênh' })).getByText('shop-a').closest('tr')!;
    expect(row).toHaveTextContent('3/30');
    expect(row).toHaveTextContent('0,93');
    expect(row).toHaveTextContent('tỉ lệ lỗi');
  });

  it('asks for the window the user picked', async () => {
    getAiSyncHealth.mockResolvedValue(report());
    await open();
    fireEvent.click(await screen.findByRole('button', { name: '120 phút' }));
    await waitFor(() => expect(getAiSyncHealth).toHaveBeenLastCalledWith(120, expect.anything()));
  });
});
