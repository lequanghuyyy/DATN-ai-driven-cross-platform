import { Capacitor } from '@capacitor/core';
import { AttentionPanel } from './components/AttentionPanel';
import { DashboardHeader } from './components/DashboardHeader';
import { InventoryHealthCard } from './components/InventoryHealthCard';
import { KpiGrid } from './components/KpiGrid';
import { RecentSyncTable } from './components/RecentSyncTable';
import { SalesByChannelCard } from './components/SalesByChannelCard';
import { SalesOverviewCard } from './components/SalesOverviewCard';
import { SystemHealthPanel } from './components/SystemHealthPanel';
import { useSystemSnapshot } from '../shared/useSystemSnapshot';

export function DashboardPage() {
  const { checked, error, loading, refresh, snapshot } = useSystemSnapshot();

  return (
    <section className="mx-auto flex w-full max-w-[1200px] flex-col gap-8 py-8">
      <DashboardHeader loading={loading} onRefresh={() => void refresh()} />
      <SystemHealthPanel snapshot={snapshot} loading={loading} error={error} checked={checked} platform={Capacitor.getPlatform()} />
      <aside className="flex items-start gap-2 rounded-control border border-badge-neutral-text/15 bg-badge-neutral-bg/45 px-4 py-3 font-body text-caption leading-5 text-badge-neutral-text" aria-label="Phạm vi dữ liệu Dashboard">
        <span className="material-symbols-outlined mt-0.5 text-base" aria-hidden="true">info</span>
        <p><strong>Ranh giới dữ liệu:</strong> trạng thái nền tảng phía trên đến từ Go API thật; KPI, doanh số và sự kiện bên dưới là dữ liệu trình diễn từ `DashboardView.html`.</p>
      </aside>
      <KpiGrid />
      <div className="grid grid-cols-1 items-start gap-6 lg:grid-cols-12">
        <div className="flex flex-col gap-6 lg:col-span-8">
          <SalesOverviewCard />
          <RecentSyncTable />
        </div>
        <div className="flex flex-col gap-6 lg:col-span-4">
          <AttentionPanel />
          <InventoryHealthCard />
          <SalesByChannelCard />
        </div>
      </div>
    </section>
  );
}
