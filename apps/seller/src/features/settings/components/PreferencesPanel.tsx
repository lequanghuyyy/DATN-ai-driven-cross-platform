import { MockDataNotice } from '../../../components/common/MockDataNotice';
import { Select } from '../../../components/ui/Select';
import { Switch } from '../../../components/ui/Switch';
import type { SettingsDensity, SettingsTimeFormat } from '../settings.types';

export interface PreferencesPanelProps {
  density: SettingsDensity;
  timeFormat: SettingsTimeFormat;
  onDensityChange: (value: SettingsDensity) => void;
  onTimeFormatChange: (value: SettingsTimeFormat) => void;
}

export function PreferencesPanel({ density, onDensityChange, onTimeFormatChange, timeFormat }: PreferencesPanelProps) {
  const preview = timeFormat === '24-hour' ? '2026-10-03 · 14:42:08' : 'Oct 03, 2026 · 02:42:08 PM';
  return (
    <section className="grid gap-5" aria-labelledby="preferences-panel-title">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between"><div className="min-w-0"><p className="font-body text-caption font-bold uppercase tracking-[0.14em] text-graphite">Local sandbox / 04</p><h2 className="mt-1 whitespace-nowrap font-display text-2xl font-bold text-on-surface" id="preferences-panel-title">Preference preview</h2></div><span className="w-fit shrink-0 rounded-full bg-badge-neutral-bg px-3 py-1 font-body text-caption font-bold text-badge-neutral-text">SESSION ONLY</span></div>
      <MockDataNotice className="mb-0 bg-badge-neutral-bg/60 text-badge-neutral-text" detail="Hai control đầu chỉ thay đổi preview trong tab Settings và reset khi reload. Notification toggles bị khóa vì chưa có persistence hoặc delivery service." />
      <div className="grid gap-5 lg:grid-cols-2">
        <article className="rounded-card border border-outline-variant/60 bg-pure-white p-5 shadow-card sm:p-6">
          <div className="mb-5 border-b border-outline-variant/50 pb-4"><p className="font-body text-caption font-bold uppercase tracking-[0.12em] text-graphite">Interface sandbox</p><h3 className="mt-1 font-display text-xl font-bold text-on-surface">Local preview controls</h3></div>
          <div className="grid gap-5"><Select label="Access directory density" value={density} onChange={(event) => onDensityChange(event.target.value as SettingsDensity)} hint="Chuyển tab Access để thấy row/card spacing thay đổi."><option value="comfortable">Comfortable</option><option value="compact">Compact</option></Select><Select label="Timestamp preview" value={timeFormat} onChange={(event) => onTimeFormatChange(event.target.value as SettingsTimeFormat)} hint={`Preview: ${preview}`}><option value="24-hour">24-hour format</option><option value="12-hour">12-hour format</option></Select><Select label="Interface language" value="unavailable" disabled hint="Localization chưa được triển khai."><option value="unavailable">Not available</option></Select><Select label="Landing screen" value="unavailable" disabled hint="Không có user preference endpoint."><option value="unavailable">Not available</option></Select></div>
        </article>
        <article className="rounded-card border border-outline-variant/60 bg-pure-white p-5 shadow-card sm:p-6">
          <div className="mb-5 border-b border-outline-variant/50 pb-4"><p className="font-body text-caption font-bold uppercase tracking-[0.12em] text-graphite">Notification policy</p><h3 className="mt-1 font-display text-xl font-bold text-on-surface">Delivery unavailable</h3></div>
          <div className="grid gap-5"><Switch checked disabled label="Low stock safety alerts" description="Requires aggregate inventory thresholds and delivery service." onCheckedChange={() => undefined} /><Switch checked disabled label="Sync gateway failure" description="No gateway retry queue or channel adapter is deployed." onCheckedChange={() => undefined} /><Switch checked disabled label="AI recommendation alerts" description="AI runtime reports ai_ready=false." onCheckedChange={() => undefined} /><Switch checked disabled label="Marketplace disconnects" description="marketplace_connected=false; OAuth monitoring is absent." onCheckedChange={() => undefined} /></div>
          <p className="mt-6 rounded-control bg-surface-container-low px-4 py-3 font-body text-caption leading-5 text-graphite">Disabled checked states preserve the source template’s requested policy, not an active subscription.</p>
        </article>
      </div>
    </section>
  );
}
