import { useState } from 'react';
import { clsx } from 'clsx';
import { EmptyState, ErrorState, LoadingState } from '../../../components/common/ScreenState';
import { getAiSyncHealth, type AiChannelHealth, type AiSyncHealth } from '../../../api/ai';
import type { DemoMode } from '../../../mocks/mock-api';
import { useApiResource } from '../../shared/useApiResource';
import { Legend, StatRow, StatTile, ViewSwitch, viz } from '../charts/ChartKit';
import { LatencyPair, RateMeter } from '../charts/ChannelMeters';
import { ScoreTimeline, scoreLineColor, scoreOverColor } from '../charts/ScoreTimeline';

const windows = [30, 60, 120] as const;

type Status = AiChannelHealth['status'];

/** Every state has an icon and a word: colour alone never carries it. */
const statusPresentation: Record<Status, { label: string; icon: string; className: string }> = {
  ok: { label: 'Bình thường', icon: 'check_circle', className: 'bg-badge-progress-bg text-badge-progress-text' },
  watch: { label: 'Cần để ý', icon: 'visibility', className: 'bg-badge-blocked-bg text-badge-blocked-text' },
  alarm: { label: 'Đang báo lỗi', icon: 'error', className: 'bg-error-container text-on-error-container' },
  idle: { label: 'Không hoạt động', icon: 'bedtime', className: 'bg-surface-container text-graphite' },
};

const featureLabels: Record<string, string> = {
  fail_rate: 'tỉ lệ lỗi', skip_rate: 'tỉ lệ bị bỏ qua', retry_share: 'tỉ lệ phải gửi lại', lat_mean_ms: 'thời gian cập nhật trung bình',
  lat_p95_ms: 'thời gian cập nhật chậm nhất thường gặp', mismatch_rate: 'tỉ lệ số tồn bị lệch', staleness_s: 'lâu rồi chưa gửi thành công',
  queue_age_s: 'việc chờ gửi bị tồn lâu', fail_streak: 'lỗi liên tiếp nhiều lần', pending_depth: 'nhiều việc đang chờ gửi',
};

/** The rule that fired for the channel_profile monitor, in words. */
const profileReasons: Record<string, string> = {
  fail_rate_high: 'lỗi nhiều (từ 50% số lần gửi)',
  fail_rate_elevated: 'lỗi tăng (từ 20% số lần gửi)',
  latency_far_above_baseline: 'chậm gấp 5 lần thường ngày',
  latency_above_baseline: 'chậm gấp 3 lần thường ngày',
};

const score = (value: number) => new Intl.NumberFormat('vi-VN', { maximumFractionDigits: 2 }).format(value);
const percent = (value: number) => `${new Intl.NumberFormat('vi-VN', { maximumFractionDigits: 0 }).format(value * 100)}%`;

/** A latency is only shown when enough delivered updates back it; the API sends null otherwise. */
function latency(ms: number | null | undefined): string {
  if (ms === null || ms === undefined) return 'chưa đủ dữ liệu';
  if (ms < 1000) return `${Math.round(ms)} ms`;
  if (ms < 120_000) return `${new Intl.NumberFormat('vi-VN', { maximumFractionDigits: 1 }).format(ms / 1000)} giây`;
  return `${new Intl.NumberFormat('vi-VN', { maximumFractionDigits: 1 }).format(ms / 60_000)} phút`;
}

function StatusPill({ status }: { status: Status }) {
  const p = statusPresentation[status];
  return (
    <span className={clsx('inline-flex shrink-0 items-center gap-1 whitespace-nowrap rounded-full px-2.5 py-1 font-body text-caption font-semibold', p.className)}>
      <span className="material-symbols-outlined text-sm" aria-hidden="true">{p.icon}</span>{p.label}
    </span>
  );
}

/** The main reason, in words, for either monitor. Empty when nothing is wrong. */
function reasonText(channel: AiChannelHealth, method: string | undefined): string {
  if (method === 'channel_profile') return (channel.reasons ?? []).map((code) => profileReasons[code] ?? code).join('; ');
  const latest = channel.latest;
  if (!latest || !latest.over_threshold || latest.explanation.length === 0) return '';
  return latest.explanation.map((item) => featureLabels[item.feature] ?? item.feature).join(', ');
}

/** Calm, one line: a channel that sent nothing is quiet, not broken. */
function IdleNote({ minutes, extra }: { minutes: number; extra?: string }) {
  return (
    <div className="flex items-start gap-2 rounded-md bg-surface-container-low px-3 py-2.5">
      <span className="material-symbols-outlined text-base text-graphite" aria-hidden="true">bedtime</span>
      <div className="grid gap-0.5 font-body text-caption">
        <p className="font-semibold text-on-surface-variant">Không có lần cập nhật nào trong {minutes} phút qua</p>
        {extra ? <p className="text-graphite">{extra}</p> : null}
      </div>
    </div>
  );
}

function ChannelCard({ channel, live }: { channel: AiChannelHealth; live: AiSyncHealth }) {
  const profile = live.method === 'channel_profile';
  const reason = reasonText(channel, live.method);
  const to = Date.parse(live.generated_at);
  const from = to - live.minutes * 60_000;
  const activeProfile = channel.profile && channel.profile.attempts > 0 ? channel.profile : undefined;
  return (
    <article aria-label={`Kênh ${channel.code}`} className="flex min-w-0 flex-col gap-3 rounded-card border border-outline-variant bg-pure-white p-4">
      <header className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <h3 className="truncate font-display text-base font-bold text-on-surface">{channel.name || channel.code}</h3>
          <p className="truncate font-mono text-caption text-graphite">{channel.code} · {channel.environment}</p>
        </div>
        <StatusPill status={channel.status} />
      </header>

      {profile ? (
        activeProfile ? (
          <div className="grid gap-3">
            <RateMeter value={activeProfile.fail_rate} warnAt={0.2} alarmAt={0.5} label={`Tỉ lệ lỗi (${activeProfile.failed}/${activeProfile.attempts} lần gửi)`} />
            <LatencyPair recentMs={activeProfile.latency_p95_ms} usualMs={channel.baseline?.latency_p95_ms} format={latency} />
          </div>
        ) : (
          <IdleNote minutes={live.minutes} extra={channel.baseline ? `Thường ngày cập nhật mất khoảng ${latency(channel.baseline.latency_p95_ms)}.` : undefined} />
        )
      ) : channel.series.length > 0 ? (
        <ScoreTimeline
          points={channel.series.map((w) => ({ t: Date.parse(w.end), score: w.score, over: w.over_threshold, note: w.over_threshold && w.explanation.length > 0 ? `Lý do: ${w.explanation.map((e) => featureLabels[e.feature] ?? e.feature).join(', ')}` : undefined }))}
          threshold={live.threshold}
          from={from}
          to={to}
          gapMs={live.window_seconds * 1000}
          ariaLabel={`Điểm bất thường của ${channel.code} trong ${live.minutes} phút qua: cao nhất ${score(channel.peak_score)}${live.threshold !== undefined ? `, ngưỡng ${score(live.threshold)}` : ''}`}
        />
      ) : (
        <IdleNote minutes={live.minutes} />
      )}

      <footer className="mt-auto grid gap-1 border-t border-outline-variant pt-3 font-body text-caption">
        {reason ? (
          <p className="text-on-surface"><span className="font-semibold">Lý do: </span>{reason}</p>
        ) : channel.status === 'idle' ? null : (
          <p className="text-graphite">Không thấy gì bất thường.</p>
        )}
        <p className="text-graphite">
          {profile
            ? `${channel.profile?.attempts ?? 0} lần gửi trong ${live.minutes} phút qua`
            : `${channel.active_windows}/${channel.active_windows + channel.idle_windows} phút có hoạt động${channel.active_windows > 0 ? ` · điểm cao nhất ${score(channel.peak_score)}` : ''}`}
        </p>
      </footer>
    </article>
  );
}

function ProfileTable({ channels }: { channels: AiChannelHealth[] }) {
  return (
    <div className="overflow-x-auto rounded-card border border-outline-variant bg-pure-white px-4">
      <table className="w-full text-left font-body text-body-sm">
        <caption className="sr-only">Tỉ lệ lỗi và thời gian cập nhật theo kênh</caption>
        <thead>
          <tr className="text-caption uppercase tracking-[0.1em] text-graphite">
            <th className="py-2">Kênh</th><th className="py-2">Trạng thái</th><th className="py-2">Số lần gửi gần đây</th><th className="py-2">Tỉ lệ lỗi</th>
            <th className="py-2">Cập nhật gần đây</th><th className="py-2">Thường ngày (7 ngày)</th><th className="py-2">Lý do</th>
          </tr>
        </thead>
        <tbody>
          {channels.map((channel) => (
            <tr key={channel.code} className="border-t border-outline-variant">
              <td className="py-2"><span className="font-mono text-caption">{channel.code}</span> <span className="text-graphite">· {channel.environment}</span></td>
              <td className="py-2"><StatusPill status={channel.status} /></td>
              <td className="py-2 tabular-nums">{channel.profile ? channel.profile.attempts : 0}</td>
              <td className="py-2 tabular-nums">{channel.profile && channel.profile.attempts > 0 ? percent(channel.profile.fail_rate) : '—'}</td>
              <td className="py-2 tabular-nums">{channel.profile ? latency(channel.profile.latency_p95_ms) : '—'}</td>
              <td className="py-2 tabular-nums">{channel.baseline ? latency(channel.baseline.latency_p95_ms) : '—'}</td>
              <td className="py-2">{channel.reasons && channel.reasons.length > 0 ? channel.reasons.map((code) => profileReasons[code] ?? code).join('; ') : <span className="text-graphite">—</span>}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function ScoreTable({ channels, method }: { channels: AiChannelHealth[]; method?: string }) {
  return (
    <div className="overflow-x-auto rounded-card border border-outline-variant bg-pure-white px-4">
      <table className="w-full text-left font-body text-body-sm">
        <caption className="sr-only">Sức khoẻ đồng bộ theo kênh</caption>
        <thead>
          <tr className="text-caption uppercase tracking-[0.1em] text-graphite">
            <th className="py-2">Kênh</th><th className="py-2">Trạng thái</th><th className="py-2">Số phút có hoạt động</th>
            <th className="py-2">Điểm cao nhất</th><th className="py-2">Điểm gần nhất</th><th className="py-2">Lý do chính</th>
          </tr>
        </thead>
        <tbody>
          {channels.map((channel) => {
            const reason = reasonText(channel, method);
            return (
              <tr key={channel.code} className="border-t border-outline-variant">
                <td className="py-2"><span className="font-mono text-caption">{channel.code}</span> <span className="text-graphite">· {channel.environment}</span></td>
                <td className="py-2"><StatusPill status={channel.status} /></td>
                <td className="py-2 tabular-nums">{channel.active_windows}/{channel.active_windows + channel.idle_windows}</td>
                <td className="py-2 tabular-nums">{channel.active_windows > 0 ? score(channel.peak_score) : '—'}</td>
                <td className="py-2 tabular-nums">{channel.latest ? score(channel.latest.score) : '—'}</td>
                <td className="py-2">{reason || <span className="text-graphite">—</span>}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

/** How to read the screen, in one or two sentences, for the monitor in use. */
function MonitorNote({ live }: { live: AiSyncHealth }) {
  const profile = live.method === 'channel_profile';
  return (
    <div aria-label="Trạng thái giám sát" className="flex items-start gap-3 rounded-card bg-surface-container-low px-4 py-3 font-body text-caption text-graphite">
      <span className="material-symbols-outlined mt-0.5 text-base text-graphite" aria-hidden="true">info</span>
      <div className="grid gap-1">
        <p className="text-on-surface">
          <span className="font-semibold">{profile ? 'So với mức thường ngày của từng kênh' : 'Phát hiện bất thường (Isolation Forest)'}</span>
          {live.model ? <>{' · '}<span className="font-mono">{live.model}{live.version ? ` ${live.version}` : ''}</span></> : null}{' · '}{live.minutes} phút gần nhất
        </p>
        {profile ? (
          <p>
            Báo lỗi khi từ 50% lần gửi bị lỗi hoặc chậm gấp 5 lần thường ngày; cần để ý khi từ 20% hoặc chậm gấp 3 lần.
            Dưới 5 lần gửi gần đây thì coi là "không hoạt động", không phải "bình thường".
          </p>
        ) : (
          <p>
            Mỗi phút có gửi tồn được chấm một điểm bất thường; vượt ngưỡng{live.threshold !== undefined ? ` ${score(live.threshold)}` : ' của mô hình'} là đáng ngờ, 2 phút liền vượt thì báo lỗi.
            Điểm chỉ để so sánh, không phải xác suất. Kênh không gửi gì thì không có gì để chấm, đó không phải lỗi.
            {live.simulated_training_data ? ' Mô hình học từ nhật ký mô phỏng, nên cần kiểm chứng thêm với kênh thật.' : ''}
          </p>
        )}
      </div>
    </div>
  );
}

/**
 * The Sync Health Monitor's reading of each channel: a count of channels per state, one card per channel with a small
 * chart of its recent activity, and the same values as a table. A score is a ranking score, not a probability, and the
 * monitor may have been trained on simulated logs; both are said on the screen rather than left to a footnote.
 */
export function SyncHealthPanel({ mode }: { mode: DemoMode }) {
  const [minutes, setMinutes] = useState<number>(30);
  const [view, setView] = useState<'chart' | 'table'>('chart');
  const health = useApiResource<AiSyncHealth, undefined>(
    (signal) => getAiSyncHealth(minutes, signal),
    () => Promise.resolve(undefined),
    mode,
    [minutes],
  );
  const live = health.source === 'api' ? (health.value as AiSyncHealth | null) : null;
  const counts = (status: Status) => (live?.channels ?? []).filter((channel) => channel.status === status);

  return (
    <section aria-label="Theo dõi đồng bộ" className="flex flex-col gap-5">
      <header className="flex flex-col gap-1">
        <h2 className="font-display text-xl font-bold text-on-surface">Theo dõi đồng bộ tồn kho</h2>
        <p className="max-w-3xl font-body text-body-sm text-graphite">
          Mỗi khi tồn kho thay đổi, hệ thống gửi số mới lên từng kênh bán. AI xem các lần gửi đó và báo khi một kênh chậm hoặc lỗi bất thường.
          Đây chỉ là cảnh báo: hệ thống không tự gửi lại, tạm dừng hay sửa tồn.
        </p>
      </header>

      <div className="flex flex-wrap items-center justify-between gap-3">
        {/* Font classes sit on the group: the global `button { font: inherit }` rule outranks utilities on the button. */}
        <div role="group" aria-label="Khoảng thời gian giám sát" className="flex rounded-control border border-outline-variant bg-surface-container-low p-0.5 font-body text-caption font-semibold">
          {windows.map((option) => (
            <button key={option} type="button" aria-pressed={minutes === option} onClick={() => setMinutes(option)}
              className={clsx('min-h-8 rounded-md px-3', minutes === option ? 'bg-pure-white text-on-surface shadow-sm' : 'text-graphite hover:text-on-surface')}>
              {option} phút
            </button>
          ))}
        </div>
        {live && live.ready && live.channels.length > 0 ? <ViewSwitch value={view} onChange={setView} /> : null}
      </div>

      {health.loading ? <LoadingState label="Đang đọc nhật ký đồng bộ…" /> : null}
      {/* A monitor that was called and failed is an error to show, never an all-clear. */}
      {!health.loading && !live && (health.error || health.fixtureError) ? <ErrorState error={health.fixtureError ?? health.error} retry={health.refresh} /> : null}
      {!health.loading && !live && !health.error && !health.fixtureError ? (
        <EmptyState title="Chưa có dữ liệu theo dõi" detail="Cần kết nối máy chủ để đọc nhật ký đồng bộ thật." />
      ) : null}

      {live && !live.ready ? (
        <p aria-label="Trạng thái giám sát" className="flex items-start gap-2 rounded-card bg-badge-blocked-bg px-4 py-3 font-body text-body-sm text-badge-blocked-text">
          <span className="material-symbols-outlined mt-0.5 text-base" aria-hidden="true">link_off</span>
          <span><strong>Chưa có giám sát.</strong> Chưa kết nối dịch vụ theo dõi đồng bộ, nên chưa thể nói các kênh đang ổn hay không.</span>
        </p>
      ) : null}

      {live && live.ready ? (
        <>
          <StatRow label="Số kênh theo trạng thái">
            <StatTile label="Bình thường" icon="check_circle" value={counts('ok').length} detail={counts('ok').map((c) => c.code).join(', ') || 'Không có kênh nào'} tone={counts('ok').length > 0 ? 'good' : 'neutral'} />
            <StatTile label="Cần để ý" icon="visibility" value={counts('watch').length} detail={counts('watch').map((c) => c.code).join(', ') || 'Không có kênh nào'} tone={counts('watch').length > 0 ? 'warn' : 'neutral'} />
            <StatTile label="Đang báo lỗi" icon="error" value={counts('alarm').length} detail={counts('alarm').map((c) => c.code).join(', ') || 'Không có kênh nào'} tone={counts('alarm').length > 0 ? 'bad' : 'neutral'} />
            <StatTile label="Không hoạt động" icon="bedtime" value={counts('idle').length} detail={counts('idle').length > 0 ? `Không gửi gì trong ${live.minutes} phút qua` : 'Không có kênh nào'} />
          </StatRow>
          <MonitorNote live={live} />
          {live.channels.length === 0 ? <EmptyState title="Chưa có kênh nào" detail="Hệ thống chưa có kênh bán hàng để theo dõi." /> : view === 'table' ? (
            live.method === 'channel_profile' ? <ProfileTable channels={live.channels} /> : <ScoreTable channels={live.channels} method={live.method} />
          ) : (
            <>
              {live.method !== 'channel_profile' && live.channels.some((c) => c.series.length > 0) ? (
                <Legend items={[
                  { label: 'Điểm bất thường mỗi phút', shape: 'line', color: scoreLineColor },
                  { label: 'Ngưỡng', shape: 'dash', color: viz.ink },
                  { label: 'Vượt ngưỡng', shape: 'dot', color: scoreOverColor },
                ]} />
              ) : null}
              <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
                {live.channels.map((channel) => <ChannelCard key={channel.code} channel={channel} live={live} />)}
              </div>
            </>
          )}
        </>
      ) : null}
    </section>
  );
}
