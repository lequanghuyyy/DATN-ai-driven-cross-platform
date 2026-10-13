import { useCallback } from 'react';
import { listReservations } from '../../api/reservations';
import { navigate } from '../../app/routes';
import { MockDataNotice } from '../../components/common/MockDataNotice';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { PageHeader } from '../../components/common/PageHeader';
import { Button } from '../../components/ui/Button';
import { Card } from '../../components/ui/Card';
import { getInventoryDetailFixture, type DemoMode } from '../../mocks/mock-api';
import { useApiResource } from '../shared/useApiResource';
import { useMockData } from '../shared/useMockData';
import { InventoryAnchorMetrics } from './components/detail/InventoryAnchorMetrics';
import { InventoryDetailHeader } from './components/detail/InventoryDetailHeader';
import { InventoryDetailRail } from './components/detail/InventoryDetailRail';
import { InventoryMovementTimeline } from './components/detail/InventoryMovementTimeline';
import { HoldLedger } from './components/detail/HoldLedger';
import { StockAdjustment } from './components/detail/StockAdjustment';
import { InventoryVelocityCard } from './components/detail/InventoryVelocityCard';
import { useInventoryDetailSnapshot } from './hooks/useInventoryDetailSnapshot';

export function InventoryDetailPage({ mode, sku }: { mode: DemoMode; sku: string }) {
  const loadDetail = useCallback((currentMode: DemoMode) => getInventoryDetailFixture(sku, currentMode), [sku]);
  const { value: detail, error, loading, refresh } = useMockData(loadDetail, mode);
  const live = useInventoryDetailSnapshot(sku);
  // The hold ledger is keyed on the same request version as the balance, so one refresh
  // re-reads both. A hold the ledger shows and a balance that has not moved would be the same
  // split-second disagreement the page exists to avoid.
  // Filtered server-side by variant_id, which the canonical snapshot carries. Filtering by SKU
  // in the browser instead would show this dossier every hold taken on any other SKU that
  // happened to be in the first page — the screen would answer a different question than the
  // one on it.
  const variantId = live.snapshot?.variant_id ?? '';
  const holds = useApiResource(
    async (signal) => {
      if (!variantId) return [];
      const page = await listReservations({ limit: 20, variant_id: variantId }, signal);
      return page.items;
    },
    () => Promise.resolve([]),
    mode,
    [variantId],
  );

  if (loading) return <section className="mx-auto grid w-full max-w-[1200px] gap-6 py-8"><PageHeader eyebrow="INVENTORY / SKU DOSSIER" title="Chi tiết tồn kho" description="Đang tải prototype dossier và canonical snapshot…" /><LoadingState /></section>;
  if (error) return <section className="mx-auto grid w-full max-w-[1200px] gap-6 py-8"><PageHeader eyebrow="INVENTORY / SKU DOSSIER" title="Chi tiết tồn kho" description="Không thể đọc inventory detail fixture." /><ErrorState error={error} retry={refresh} /></section>;
  if (!detail) return <section className="mx-auto grid w-full max-w-[1200px] gap-6 py-8"><Button variant="ghost" onClick={() => navigate('/inventory')} className="justify-self-start">← Kho</Button><EmptyState title="Không tìm thấy inventory dossier" detail={`SKU ${sku} không có trong catalog fixture.`} /></section>;

  const stock = live.snapshot ? { onHand: live.snapshot.on_hand, reserved: live.snapshot.reserved, safetyBuffer: live.snapshot.safety_buffer, availableToSell: live.snapshot.available_to_sell } : detail.stock;
  const source = live.snapshot ? 'api' : 'fixture';

  return (
    <section className="mx-auto flex w-full max-w-[1200px] flex-col gap-6 py-8">
      <InventoryDetailHeader detail={detail} />
      <MockDataNotice detail="Product metadata, velocity, movement, channel, warehouse và procurement là prototype fixture. Bốn số lượng canonical bên dưới chuyển sang Go API ngay khi request thành công." className="mb-0" />
      <InventoryAnchorMetrics stock={stock} source={source} version={live.snapshot?.version} apiState={live.state} onRetry={live.refresh} />
      <div className="grid grid-cols-1 items-start gap-6 lg:grid-cols-12">
        <div className="grid gap-6 lg:col-span-8">
          {detail.hasVelocityFixture ? <InventoryVelocityCard available={detail.stock.availableToSell} /> : <Card><h2 className="font-display text-xl font-bold text-on-surface">Inventory velocity</h2><p className="mt-2 font-body text-body-sm text-graphite">SKU này chưa có velocity fixture; backend hiện cũng chưa cung cấp history endpoint.</p></Card>}
          <InventoryMovementTimeline movements={detail.movements} sku={detail.sku} />
          {/* Only when the canonical read succeeded. A write form beside a fixture row would
              let someone adjust a number the screen is not actually showing. */}
          {live.snapshot ? <StockAdjustment sku={detail.sku} onAdjusted={live.refresh} /> : null}
          <HoldLedger
            holds={holds.value ?? []}
            loading={holds.loading}
            error={holds.fixtureError}
            onChanged={() => { holds.refresh(); live.refresh(); }}
          />
        </div>
        <div className="lg:col-span-4"><InventoryDetailRail detail={detail} /></div>
      </div>
    </section>
  );
}
