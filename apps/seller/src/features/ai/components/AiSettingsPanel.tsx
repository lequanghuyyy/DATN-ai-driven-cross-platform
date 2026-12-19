import { useState } from 'react';
import { clsx } from 'clsx';
import { ErrorState, LoadingState } from '../../../components/common/ScreenState';
import { Button } from '../../../components/ui/Button';
import { presentApiError } from '../../../core/api-error';
import {
  getAiSettingHistory, getAiSettings, setAiSetting,
  type AiFeatureSetting, type AiOption, type AiSettingEvent, type AiSettingKey, type AiSettings,
} from '../../../api/ai';
import type { DemoMode } from '../../../mocks/mock-api';
import { useApiResource } from '../../shared/useApiResource';

/** Why an option cannot run here, in words a shop owner can act on. The server setting is kept for the title tooltip. */
const unavailableReasons: Record<string, { text: string; setting?: string }> = {
  no_ai_provider_configured: { text: 'Chưa kết nối dịch vụ dự báo' },
  needs_local_forecast_service: { text: 'Cần bật dịch vụ dự báo đi kèm', setting: 'AI_LOCAL_URL' },
  no_sync_monitor_configured: { text: 'Chưa kết nối dịch vụ theo dõi đồng bộ', setting: 'AI_SYNC_HEALTH_URL' },
  forecast_service_unreachable: { text: 'Không liên lạc được dịch vụ dự báo' },
  lstm_weights_not_loaded: { text: 'Dịch vụ dự báo chưa nạp mô hình LSTM', setting: 'SHOP_LSTM_PATH' },
  lgbm_model_not_installed: { text: 'Máy chủ chưa cài tệp mô hình LightGBM', setting: 'python -m forecast.sku24h.install_lgbm' },
  no_allocation_engine: { text: 'Máy chủ này chưa nối bộ phân bổ với gợi ý' },
};

const reason = (code?: string) => (code ? (unavailableReasons[code]?.text ?? code) : '');
const reasonHint = (code?: string) => {
  const setting = code ? unavailableReasons[code]?.setting : undefined;
  return setting ? `Cấu hình máy chủ: ${setting}` : undefined;
};

const featureIcons: Record<string, string> = {
  demand_forecast: 'query_stats',
  daily_sku_forecast: 'schedule',
  allocation: 'swap_horiz',
  sync_monitor: 'monitor_heart',
  buffer: 'inventory_2',
  stock_mode: 'layers',
};

const penaltyDefault = 3;
// The server's defaults for the stock-mode rule: the coefficient chosen on validation data, and a five-minute order delay.
const coefficientDefault = 20;
const delayDefaultSeconds = 300;

const numberOr = (value: unknown, fallback: number) => (typeof value === 'number' && Number.isFinite(value) ? value : fallback);
const within = (text: string, min: number, max: number) => text.trim() !== '' && Number.isFinite(Number(text)) && Number(text) >= min && Number(text) <= max;

/** `delayMinutes` is what the reader types; the server stores seconds. */
type Draft = { option: string; penalty: string; coefficient: string; delayMinutes: string };

function initialDraft(feature: AiFeatureSetting): Draft {
  return {
    option: feature.selected,
    penalty: String(numberOr(feature.params.penalty_ratio, penaltyDefault)),
    coefficient: String(numberOr(feature.params.coefficient, coefficientDefault)),
    delayMinutes: String(Number((numberOr(feature.params.delay_seconds, delayDefaultSeconds) / 60).toFixed(2))),
  };
}

/** A small pill. Not the shared Badge: these sit three to a row inside a narrow card and must stay caption-sized. */
function Pill({ tone = 'neutral', icon, children }: { tone?: 'neutral' | 'danger'; icon?: string; children: string }) {
  return (
    <span className={clsx('inline-flex items-center gap-1 rounded-full px-2.5 py-0.5 font-body text-caption font-semibold', tone === 'danger' ? 'bg-error-container text-on-error-container' : 'bg-surface-container text-on-surface-variant')}>
      {icon ? <span className="material-symbols-outlined text-sm" aria-hidden="true">{icon}</span> : null}{children}
    </span>
  );
}

function optionLabel(feature: AiFeatureSetting, key: string): string {
  return feature.options.find((option) => option.key === key)?.label ?? key;
}

/** The first sentence is the one-line summary; the rest is detail a reader opens on demand. */
function splitDescription(text: string): { short: string; rest: string } {
  const cut = text.search(/[.!?]\s/);
  if (cut < 0) return { short: text, rest: '' };
  return { short: text.slice(0, cut + 1), rest: text.slice(cut + 2).trim() };
}

/**
 * Where the seller chooses which method each AI feature uses (the supervisor's requirement of 26/09).
 *
 * Three properties are deliberate. An option this deployment cannot run is shown, disabled, with the reason, so the
 * list is honest about what exists but cannot be picked. A feature whose SAVED choice cannot run says so instead of
 * looking configured. And the choice is stored on the server, not in the browser: it survives a reload and it is
 * what the backend actually calls, which the audit trail records as "requested" versus "answered".
 */
export function AiSettingsPanel({ mode, canChange, onChanged }: { mode: DemoMode; canChange: boolean; onChanged?: () => void }) {
  const settings = useApiResource<AiSettings, undefined>((signal) => getAiSettings(signal), () => Promise.resolve(undefined), mode);
  const live = settings.source === 'api' ? (settings.value as AiSettings | null) : null;

  if (settings.loading) return <LoadingState label="Đang tải cài đặt AI…" />;
  if (!live) {
    return settings.error || settings.fixtureError
      ? <ErrorState error={settings.fixtureError ?? settings.error} retry={settings.refresh} />
      : <ErrorState error={new Error('Chưa kết nối máy chủ nên chưa có cài đặt AI để hiển thị.')} retry={settings.refresh} />;
  }

  return (
    <section aria-label="Chọn cách AI làm việc" className="flex flex-col gap-4">
      <header className="flex flex-col gap-1">
        <h2 className="font-display text-xl font-bold text-on-surface">Chọn cách AI làm việc</h2>
        <p className="max-w-3xl font-body text-body-sm text-graphite">
          Mỗi tính năng có vài cách tính. Cách bạn chọn được lưu trên máy chủ và dùng cho những lần tính sau. AI chỉ đưa gợi ý; riêng mục "Chế độ tồn kho" có lựa chọn "Tự áp dụng mỗi sáng", và chỉ khi bạn chọn nó thì AI mới tự đổi.
          {canChange ? '' : ' Chỉ quản trị viên được đổi lựa chọn.'}
        </p>
      </header>
      <div className="gap-4 lg:columns-2">
        {live.features.map((feature) => (
          <FeatureCard key={`${feature.key}-${feature.selected}-${feature.updated_at ?? 'default'}`} feature={feature} canChange={canChange} onSaved={() => { settings.refresh(); onChanged?.(); }} />
        ))}
      </div>
    </section>
  );
}

function OptionCard({ feature, option, checked, canChange, onPick }: { feature: AiFeatureSetting; option: AiOption; checked: boolean; canChange: boolean; onPick: () => void }) {
  const { short, rest } = splitDescription(option.description);
  return (
    <div className={clsx('rounded-card border px-3 py-2.5 transition-colors', checked ? 'border-carbon bg-channel-paper' : 'border-outline-variant bg-pure-white', option.available ? '' : 'opacity-60')}>
      <label className={clsx('flex items-start gap-3', canChange && option.available ? 'cursor-pointer' : 'cursor-not-allowed')}>
        <input
          type="radio"
          name={`ai-${feature.key}`}
          className="mt-1 accent-carbon"
          value={option.key}
          checked={checked}
          disabled={!canChange || !option.available}
          onChange={onPick}
        />
        <span className="grid min-w-0 gap-0.5">
          <span className="font-body text-body-sm font-semibold text-on-surface">{option.label}{option.key === feature.default ? ' (mặc định)' : ''}</span>
          <span className="font-body text-caption text-graphite">{short}</span>
          {!option.available ? <span className="font-body text-caption font-semibold text-badge-blocked-text" title={reasonHint(option.reason)}>Chưa dùng được: {reason(option.reason)}</span> : null}
        </span>
      </label>
      {rest ? (
        <details className="ml-7 mt-1">
          <summary className="cursor-pointer font-body text-caption font-semibold text-graphite hover:text-on-surface">Chi tiết</summary>
          <p className="mt-1 font-body text-caption leading-5 text-graphite">{rest}</p>
        </details>
      ) : null}
    </div>
  );
}

function FeatureCard({ feature, canChange, onSaved }: { feature: AiFeatureSetting; canChange: boolean; onSaved: () => void }) {
  const [draft, setDraft] = useState<Draft>(initialDraft(feature));
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [history, setHistory] = useState<AiSettingEvent[] | null>(null);
  const [historyError, setHistoryError] = useState<string | null>(null);

  const penalty = Number(draft.penalty);
  const penaltyInvalid = feature.key === 'buffer' && draft.option === 'dynamic' && !(Number.isFinite(penalty) && penalty >= 1 && penalty <= 1000);
  const stockRule = feature.key === 'stock_mode' && draft.option !== 'off';
  const coefficientInvalid = stockRule && !within(draft.coefficient, 1, 1000);
  const delayInvalid = stockRule && !within(draft.delayMinutes, 0, 1440);
  const delaySeconds = Math.round(Number(draft.delayMinutes) * 60);
  const dirty = draft.option !== feature.selected
    || (feature.key === 'buffer' && draft.option === 'dynamic' && Number(feature.params.penalty_ratio ?? penaltyDefault) !== penalty)
    || (stockRule && (numberOr(feature.params.coefficient, coefficientDefault) !== Number(draft.coefficient) || numberOr(feature.params.delay_seconds, delayDefaultSeconds) !== delaySeconds));
  const params = feature.key === 'buffer' && draft.option === 'dynamic' ? { penalty_ratio: penalty }
    : stockRule ? { coefficient: Number(draft.coefficient), delay_seconds: delaySeconds }
      : undefined;

  const save = async () => {
    setSaving(true);
    setError(null);
    try {
      await setAiSetting(feature.key as AiSettingKey, draft.option, params);
      onSaved();
    } catch (failure) {
      setError(presentApiError(failure).detail);
    } finally {
      setSaving(false);
    }
  };

  const loadHistory = async () => {
    setHistoryError(null);
    try {
      setHistory(await getAiSettingHistory(feature.key as AiSettingKey, 10));
    } catch (failure) {
      setHistoryError(presentApiError(failure).detail);
    }
  };

  return (
    <article className="mb-4 break-inside-avoid rounded-card border border-outline-variant bg-pure-white p-4 sm:p-5">
      <fieldset className="grid gap-3" disabled={saving}>
        <legend className="sr-only">{feature.label}</legend>
        <div className="flex items-start gap-3">
          <span className="flex size-9 shrink-0 items-center justify-center rounded-full bg-surface-container-low text-graphite" aria-hidden="true">
            <span className="material-symbols-outlined text-lg">{featureIcons[feature.key] ?? 'tune'}</span>
          </span>
          <div className="min-w-0">
            <h3 className="font-display text-base font-bold text-on-surface">{feature.label}</h3>
            <p className="font-body text-caption text-graphite">{feature.question}</p>
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Pill icon="check">{`Đang dùng: ${optionLabel(feature, feature.selected)}`}</Pill>
          {!feature.saved ? <Pill>mặc định</Pill> : null}
          {feature.ready ? null : <Pill tone="danger" icon="error">chưa chạy được</Pill>}
        </div>
        {!feature.ready ? (
          <p role="status" className="rounded-card bg-badge-blocked-bg px-3 py-2 font-body text-caption text-badge-blocked-text" title={reasonHint(feature.reason)}>
            Lựa chọn đang dùng chưa chạy được: {reason(feature.reason)}. Màn hình sẽ báo "chưa sẵn sàng" chứ không đưa ra số thay thế.
          </p>
        ) : null}
        <div className="grid gap-2" role="radiogroup" aria-label={`Cách làm của ${feature.label}`}>
          {feature.options.map((option) => (
            <OptionCard key={option.key} feature={feature} option={option} checked={draft.option === option.key} canChange={canChange}
              onPick={() => setDraft((current) => ({ ...current, option: option.key }))} />
          ))}
        </div>
        {feature.key === 'buffer' && draft.option === 'dynamic' ? (
          <div className="grid gap-1 rounded-card bg-surface-container-low px-3 py-2.5">
            <label className="font-body text-body-sm text-on-surface" htmlFor="ai-buffer-penalty">Bán quá số hàng đang có thì thiệt gấp mấy lần so với mất một đơn?</label>
            <input
              id="ai-buffer-penalty"
              type="number"
              min={1}
              max={1000}
              step="any"
              className="w-32 rounded-control border border-outline-variant bg-pure-white px-3 py-2 font-body text-body-sm"
              value={draft.penalty}
              disabled={!canChange}
              onChange={(event) => setDraft((current) => ({ ...current, penalty: event.target.value }))}
            />
            <p className="font-body text-caption text-graphite">Theo thử nghiệm EX03, hàng dự phòng chỉ có lợi khi số này từ 25 trở lên và cập nhật lên kênh chậm từ 60 phút. Dưới mức đó gợi ý vẫn là 0.</p>
            {penaltyInvalid ? <p role="alert" className="font-body text-caption text-badge-blocked-text">Nhập số từ 1 đến 1000.</p> : null}
          </div>
        ) : null}
        {stockRule ? (
          <div className="grid gap-3 rounded-card bg-surface-container-low px-3 py-2.5">
            {draft.option === 'auto' ? (
              <p role="note" className="rounded-card bg-badge-blocked-bg px-3 py-2 font-body text-caption text-badge-blocked-text">
                Khi bật, mỗi sáng sau 8:00 AI tự đổi chế độ của những sản phẩm nó gợi ý, và số lượng hiển thị trên các kênh bán sẽ thay đổi theo. Mọi lần đổi đều được ghi lại ở tab "Tồn chung / chia riêng".
              </p>
            ) : null}
            <div className="grid gap-1">
              <label className="font-body text-body-sm text-on-surface" htmlFor="ai-stock-coefficient">Bán trùng một cái thì thiệt gấp mấy lần so với mất một cái bán?</label>
              <input id="ai-stock-coefficient" type="number" min={1} max={1000} step="any" className="w-32 rounded-control border border-outline-variant bg-pure-white px-3 py-2 font-body text-body-sm"
                value={draft.coefficient} disabled={!canChange} onChange={(event) => setDraft((current) => ({ ...current, coefficient: event.target.value }))} />
              <p className="font-body text-caption text-graphite">Mặc định 20, là mức được chọn trên dữ liệu thử nghiệm. Số càng lớn thì AI càng hay gợi ý chia riêng.</p>
              {coefficientInvalid ? <p role="alert" className="font-body text-caption text-badge-blocked-text">Nhập số từ 1 đến 1000.</p> : null}
            </div>
            <div className="grid gap-1">
              <label className="font-body text-body-sm text-on-surface" htmlFor="ai-stock-delay">Một đơn trên kênh mất khoảng bao nhiêu phút mới về tới hệ thống?</label>
              <input id="ai-stock-delay" type="number" min={0} max={1440} step="any" className="w-32 rounded-control border border-outline-variant bg-pure-white px-3 py-2 font-body text-body-sm"
                value={draft.delayMinutes} disabled={!canChange} onChange={(event) => setDraft((current) => ({ ...current, delayMinutes: event.target.value }))} />
              <p className="font-body text-caption text-graphite">Mặc định 5 phút. Thời gian đẩy tồn lên kênh được đo riêng và tự cộng thêm. Độ trễ càng dài thì càng nhiều sản phẩm cần chia riêng.</p>
              {delayInvalid ? <p role="alert" className="font-body text-caption text-badge-blocked-text">Nhập số phút từ 0 đến 1440 (một ngày).</p> : null}
            </div>
          </div>
        ) : null}
        {error ? <p role="alert" className="font-body text-caption text-badge-blocked-text">{error}</p> : null}
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
          <Button size="sm" onClick={() => void save()} disabled={!canChange || !dirty || penaltyInvalid || coefficientInvalid || delayInvalid} loading={saving} loadingLabel="Đang lưu…">Lưu lựa chọn</Button>
          <Button size="sm" variant="ghost" onClick={() => void loadHistory()}>Xem lịch sử thay đổi</Button>
          {feature.updated_at ? <span className="font-body text-caption text-graphite">Lần đổi gần nhất: {feature.updated_at.slice(0, 16).replace('T', ' ')}</span> : null}
        </div>
        {historyError ? <p role="alert" className="font-body text-caption text-badge-blocked-text">{historyError}</p> : null}
        {history ? (
          history.length === 0 ? (
            <p className="font-body text-caption text-graphite">Chưa có thay đổi nào: tính năng đang dùng giá trị mặc định.</p>
          ) : (
            <ul aria-label={`Lịch sử ${feature.label}`} className="grid gap-1 border-t border-outline-variant pt-2 font-body text-caption text-graphite">
              {history.map((event) => (
                <li key={event.id}>
                  {event.changed_at.slice(0, 16).replace('T', ' ')} · {optionLabel(feature, event.previous)} → <strong className="text-on-surface">{optionLabel(feature, event.selected)}</strong>
                  {event.changed_by_email ? ` · ${event.changed_by_email}` : ''}
                </li>
              ))}
            </ul>
          )
        ) : null}
      </fieldset>
    </article>
  );
}
