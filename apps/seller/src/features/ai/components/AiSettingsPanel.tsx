import { useState } from 'react';
import { ErrorState, LoadingState } from '../../../components/common/ScreenState';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import { presentApiError } from '../../../core/api-error';
import {
  getAiSettingHistory, getAiSettings, setAiSetting,
  type AiFeatureSetting, type AiSettingEvent, type AiSettingKey, type AiSettings,
} from '../../../api/ai';
import type { DemoMode } from '../../../mocks/mock-api';
import { useApiResource } from '../../shared/useApiResource';

const unavailableReasons: Record<string, string> = {
  no_ai_provider_configured: 'Chưa kết nối dịch vụ dự báo',
  needs_local_forecast_service: 'Cần dịch vụ dự báo cục bộ (AI_LOCAL_URL)',
  no_sync_monitor_configured: 'Chưa kết nối dịch vụ giám sát (AI_SYNC_HEALTH_URL)',
  forecast_service_unreachable: 'Không kết nối được dịch vụ dự báo',
  lstm_weights_not_loaded: 'Dịch vụ dự báo chưa nạp trọng số LSTM (SHOP_LSTM_PATH)',
};

const reason = (code?: string) => (code ? (unavailableReasons[code] ?? code) : '');

const penaltyDefault = 3;

type Draft = { option: string; penalty: string };

function initialDraft(feature: AiFeatureSetting): Draft {
  const penalty = feature.params.penalty_ratio;
  return { option: feature.selected, penalty: String(typeof penalty === 'number' ? penalty : penaltyDefault) };
}

function optionLabel(feature: AiFeatureSetting, key: string): string {
  return feature.options.find((option) => option.key === key)?.label ?? key;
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

  if (settings.loading) return <LoadingState label="Đang tải lựa chọn mô hình…" />;
  if (!live) {
    return settings.error || settings.fixtureError
      ? <ErrorState error={settings.fixtureError ?? settings.error} retry={settings.refresh} />
      : <ErrorState error={new Error('Chưa kết nối máy chủ nên chưa có lựa chọn mô hình để hiển thị.')} retry={settings.refresh} />;
  }

  return (
    <section aria-label="Chọn mô hình cho từng tính năng" className="flex flex-col gap-4">
      <header className="flex flex-col gap-2">
        <h2 className="font-display text-xl font-bold text-on-surface">Chọn mô hình cho từng tính năng</h2>
        <p className="font-body text-body-sm text-graphite">
          Mỗi tính năng AI có vài cách làm. Bạn chọn cách nào thì hệ thống dùng cách đó, và ghi lại mỗi lần chạy đã dùng cách nào.
          Lựa chọn chỉ quyết định AI đưa ra gợi ý theo cách nào; AI không bao giờ tự sửa tồn kho.
          {canChange ? '' : ' Chỉ quản trị viên được đổi lựa chọn.'}
        </p>
      </header>
      {live.features.map((feature) => (
        <FeatureCard key={`${feature.key}-${feature.selected}-${feature.updated_at ?? 'default'}`} feature={feature} canChange={canChange} onSaved={() => { settings.refresh(); onChanged?.(); }} />
      ))}
    </section>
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
  const dirty = draft.option !== feature.selected
    || (feature.key === 'buffer' && draft.option === 'dynamic' && Number(feature.params.penalty_ratio ?? penaltyDefault) !== penalty);

  const save = async () => {
    setSaving(true);
    setError(null);
    try {
      await setAiSetting(feature.key as AiSettingKey, draft.option, feature.key === 'buffer' && draft.option === 'dynamic' ? { penalty_ratio: penalty } : undefined);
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
    <Card className="p-5">
      <fieldset className="grid gap-3" disabled={saving}>
        <legend className="sr-only">{feature.label}</legend>
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div>
            <h3 className="font-display text-lg font-bold text-on-surface">{feature.label}</h3>
            <p className="font-body text-body-sm text-graphite">{feature.question}</p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <StatusBadge tone="neutral">Đang dùng: {optionLabel(feature, feature.selected)}</StatusBadge>
            {!feature.saved ? <StatusBadge tone="neutral">mặc định</StatusBadge> : null}
            {feature.ready ? null : <StatusBadge tone="danger">chưa chạy được</StatusBadge>}
          </div>
        </div>
        {!feature.ready ? (
          <p role="status" className="rounded-card bg-badge-blocked-bg px-4 py-3 font-body text-caption text-badge-blocked-text">
            Lựa chọn đang dùng chưa chạy được: {reason(feature.reason)}. Tính năng này sẽ báo "chưa sẵn sàng" thay vì đưa ra số liệu thay thế.
          </p>
        ) : null}
        <div className="grid gap-2" role="radiogroup" aria-label={`Cách làm của ${feature.label}`}>
          {feature.options.map((option) => (
            <label key={option.key} className={`flex items-start gap-3 rounded-card border border-line p-3 ${option.available ? '' : 'opacity-60'}`}>
              <input
                type="radio"
                name={`ai-${feature.key}`}
                className="mt-1"
                value={option.key}
                checked={draft.option === option.key}
                disabled={!canChange || !option.available}
                onChange={() => setDraft((current) => ({ ...current, option: option.key }))}
              />
              <span className="grid gap-1">
                <span className="font-body text-body-sm font-semibold text-on-surface">{option.label}{option.key === feature.default ? ' (mặc định)' : ''}</span>
                <span className="font-body text-caption text-graphite">{option.description}</span>
                {!option.available ? <span className="font-body text-caption text-badge-blocked-text">Chưa dùng được: {reason(option.reason)}</span> : null}
              </span>
            </label>
          ))}
        </div>
        {feature.key === 'buffer' && draft.option === 'dynamic' ? (
          <div className="grid gap-1">
            <label className="font-body text-body-sm text-on-surface" htmlFor="ai-buffer-penalty">Một đơn bán vượt tồn thiệt hại gấp mấy lần một đơn bị mất</label>
            <input
              id="ai-buffer-penalty"
              type="number"
              min={1}
              max={1000}
              step="any"
              className="w-32 rounded-control border border-line px-3 py-2 font-body text-body-sm"
              value={draft.penalty}
              disabled={!canChange}
              onChange={(event) => setDraft((current) => ({ ...current, penalty: event.target.value }))}
            />
            <p className="font-body text-caption text-graphite">Thí nghiệm EX03 cho thấy hàng đệm chỉ có lợi khi hệ số này từ 25 trở lên và đồng bộ chậm từ 60 phút. Dưới mức đó gợi ý vẫn là 0.</p>
            {penaltyInvalid ? <p role="alert" className="font-body text-caption text-badge-blocked-text">Nhập số từ 1 đến 1000.</p> : null}
          </div>
        ) : null}
        {error ? <p role="alert" className="font-body text-caption text-badge-blocked-text">{error}</p> : null}
        <div className="flex flex-wrap items-center gap-3">
          <Button size="sm" onClick={() => void save()} disabled={!canChange || !dirty || penaltyInvalid} loading={saving} loadingLabel="Đang lưu…">Lưu lựa chọn</Button>
          <Button size="sm" variant="ghost" onClick={() => void loadHistory()}>Xem lịch sử thay đổi</Button>
          {feature.updated_at ? <span className="font-body text-caption text-graphite">Lần đổi gần nhất: {feature.updated_at.slice(0, 16).replace('T', ' ')}</span> : null}
        </div>
        {historyError ? <p role="alert" className="font-body text-caption text-badge-blocked-text">{historyError}</p> : null}
        {history ? (
          history.length === 0 ? (
            <p className="font-body text-caption text-graphite">Chưa có thay đổi nào: tính năng đang dùng giá trị mặc định.</p>
          ) : (
            <ul aria-label={`Lịch sử ${feature.label}`} className="grid gap-1 font-body text-caption text-graphite">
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
    </Card>
  );
}
