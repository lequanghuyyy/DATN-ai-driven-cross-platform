import { useState } from 'react';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { MockDataNotice } from '../../components/common/MockDataNotice';
import { getSettingsFixture, type DemoMode } from '../../mocks/mock-api';
import { useMockData } from '../shared/useMockData';
import { useSystemSnapshot } from '../shared/useSystemSnapshot';
import { AccessSettingsPanel } from './components/AccessSettingsPanel';
import { PreferencesPanel } from './components/PreferencesPanel';
import { SettingsHeader } from './components/SettingsHeader';
import { SettingsNavigation } from './components/SettingsNavigation';
import { SettingsSourceManifest } from './components/SettingsSourceManifest';
import { StoreSettingsPanel } from './components/StoreSettingsPanel';
import { SystemInformationPanel } from './components/SystemInformationPanel';
import { WarehouseSettingsPanel } from './components/WarehouseSettingsPanel';
import type { SettingsDensity, SettingsSection, SettingsTimeFormat } from './settings.types';

export function SettingsPage({ mode }: { mode: DemoMode }) {
  const fixtureState = useMockData(getSettingsFixture, mode);
  const systemState = useSystemSnapshot();
  const [section, setSection] = useState<SettingsSection>('store');
  const [density, setDensity] = useState<SettingsDensity>('comfortable');
  const [timeFormat, setTimeFormat] = useState<SettingsTimeFormat>('24-hour');
  const fixture = fixtureState.value;
  // The System tab is the only panel on this screen backed by the Go API. `mixed` rather
  // than `api`: the store, warehouse and directory panels are still fixtures, and a green
  // badge over a screen of sample merchant data would be the one thing a reader could not
  // fail to misread.
  const runtime = systemState.snapshot ? 'live' : systemState.loading ? 'loading' : 'unreachable';

  let panel;
  if (section === 'system') panel = <SystemInformationPanel {...systemState} onRefresh={() => void systemState.refresh()} />;
  else if (fixtureState.loading) panel = <LoadingState label="Đang tải settings fixtures…" />;
  else if (fixtureState.error) panel = <ErrorState error={fixtureState.error} retry={fixtureState.refresh} />;
  else if (!fixture) panel = <EmptyState title="Không có settings fixture" detail="Runtime System Information vẫn có thể được kiểm tra ở tab System." />;
  else if (section === 'store') panel = <StoreSettingsPanel store={fixture.store} />;
  else if (section === 'warehouse') panel = <WarehouseSettingsPanel warehouse={fixture.warehouse} />;
  else if (section === 'access') panel = <AccessSettingsPanel density={density} members={fixture.members} />;
  else panel = <PreferencesPanel density={density} timeFormat={timeFormat} onDensityChange={setDensity} onTimeFormatChange={setTimeFormat} />;

  return (
    <section className="mx-auto flex w-full max-w-[1240px] flex-col gap-7 py-8">
      <SettingsHeader loading={systemState.loading} onRefresh={() => void systemState.refresh()} />
      <MockDataNotice
        label="Trạng thái dữ liệu của màn Cài đặt"
        source={systemState.snapshot ? 'mixed' : 'fixture'}
        className="mb-0"
        detail={systemState.snapshot
          ? 'Tab System đọc từ Go API. Store, warehouse và danh bạ thành viên vẫn là fixture vì API chưa phục vụ cấu hình này.'
          : 'Go API không trả lời, nên tab System đang trống. Các bảng còn lại là fixture.'}
      />
      <SettingsSourceManifest runtime={runtime} />
      <SettingsNavigation value={section} onChange={setSection} />
      <div id={`settings-panel-${section}`} aria-labelledby={`settings-tab-${section}`} role="tabpanel" tabIndex={0}>{panel}</div>
    </section>
  );
}
