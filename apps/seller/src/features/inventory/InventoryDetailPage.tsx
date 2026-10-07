import { useCallback, useRef, useState } from 'react';
import { adjustInventory } from '../../api/inventory';
import { navigate } from '../../app/routes';
import { MockDataNotice } from '../../components/common/MockDataNotice';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { PageHeader } from '../../components/common/PageHeader';
import { Button } from '../../components/ui/Button';
import { Card } from '../../components/ui/Card';
import { getInventoryDetailFixture, type DemoMode } from '../../mocks/mock-api';
import { useMockData } from '../shared/useMockData';
import { InventoryAnchorMetrics } from './components/detail/InventoryAnchorMetrics';
import { InventoryDetailHeader } from './components/detail/InventoryDetailHeader';
import { InventoryDetailRail } from './components/detail/InventoryDetailRail';
import { InventoryMovementTimeline } from './components/detail/InventoryMovementTimeline';
import { InventoryAdjustmentModal, type AdjustmentFormValue } from './components/detail/InventoryAdjustmentModal';
import { InventoryVelocityCard } from './components/detail/InventoryVelocityCard';
import { useInventoryDetailSnapshot } from './hooks/useInventoryDetailSnapshot';
import { useInventoryAdjustmentLedger } from './hooks/useInventoryAdjustmentLedger';

export function InventoryDetailPage({ mode, sku, canAdjust = true }: { mode: DemoMode; sku: string; canAdjust?: boolean }) {
  const loadDetail = useCallback((currentMode: DemoMode) => getInventoryDetailFixture(sku, currentMode), [sku]);
  const { value: detail, error, loading, refresh } = useMockData(loadDetail, mode);
  const live = useInventoryDetailSnapshot(sku);
  const ledger = useInventoryAdjustmentLedger(sku);
  const [adjustmentOpen, setAdjustmentOpen] = useState(false);
  const [adjustmentSubmitting, setAdjustmentSubmitting] = useState(false);
  const [adjustmentError, setAdjustmentError] = useState<unknown>(null);
  const adjustmentAttempt = useRef<{ fingerprint: string; key: string } | null>(null);
  const adjustmentNonce = useRef(0);

  const submitAdjustment = async ({ delta, reason }: AdjustmentFormValue) => {
    const fingerprint = `${delta}|${reason}`;
    const current = adjustmentAttempt.current;
    const key = current?.fingerprint === fingerprint
      ? current.key
      : `adjust-${sku}-${Date.now()}-${adjustmentNonce.current++}`;
    adjustmentAttempt.current = { fingerprint, key };
    setAdjustmentSubmitting(true);
    setAdjustmentError(null);
    try {
      await adjustInventory({ sku, delta, reason }, key);
      adjustmentAttempt.current = null;
      setAdjustmentOpen(false);
      live.refresh();
      ledger.refresh();
    } catch (nextError: unknown) {
      setAdjustmentError(nextError);
    } finally {
      setAdjustmentSubmitting(false);
    }
  };

  if (loading) return <section className="mx-auto grid w-full max-w-[1200px] gap-6 py-8"><PageHeader eyebrow="INVENTORY / SKU DOSSIER" title="Chi tiết tồn kho" description="Đang tải prototype dossier và canonical snapshot…" /><LoadingState /></section>;
  if (error) return <section className="mx-auto grid w-full max-w-[1200px] gap-6 py-8"><PageHeader eyebrow="INVENTORY / SKU DOSSIER" title="Chi tiết tồn kho" description="Không thể đọc inventory detail fixture." /><ErrorState error={error} retry={refresh} /></section>;
  if (live.state === 'loading') return <section className="mx-auto grid w-full max-w-[1200px] gap-6 py-8"><PageHeader eyebrow="INVENTORY / SKU DOSSIER" title="Chi tiết tồn kho" description="Đang tải balance và nhật ký từ Go API…" /><LoadingState label="Đang tải dữ liệu tồn kho thật…" /></section>;
  if (live.error) return <section className="mx-auto grid w-full max-w-[1200px] gap-6 py-8"><Button variant="ghost" onClick={() => navigate('/inventory')} className="justify-self-start">← Kho</Button><ErrorState error={live.error} retry={live.refresh} /></section>;
  if (!detail || !live.snapshot) return <section className="mx-auto grid w-full max-w-[1200px] gap-6 py-8"><Button variant="ghost" onClick={() => navigate('/inventory')} className="justify-self-start">← Kho</Button><EmptyState title="Không tìm thấy SKU" detail={`SKU ${sku} chưa có snapshot từ backend.`} /></section>;

  const stock = { onHand: live.snapshot.on_hand, reserved: live.snapshot.reserved, safetyBuffer: live.snapshot.safety_buffer, availableToSell: live.snapshot.available_to_sell };

  return (
    <section className="mx-auto flex w-full max-w-[1200px] flex-col gap-6 py-8">
      <InventoryDetailHeader detail={detail} onAdjust={() => { setAdjustmentError(null); setAdjustmentOpen(true); }} adjustmentDisabled={adjustmentSubmitting || live.state !== 'success'} canAdjust={canAdjust} />
      <MockDataNotice detail="Balance và adjustment ledger bên dưới đến từ Go API. Product metadata, velocity, channel, warehouse và procurement vẫn là fixture vì backend chưa có các endpoint tương ứng." className="mb-0" />
      <InventoryAnchorMetrics stock={stock} source="api" version={live.snapshot.version} apiState={live.state} onRetry={live.refresh} />
      <div className="grid grid-cols-1 items-start gap-6 lg:grid-cols-12">
        <div className="grid gap-6 lg:col-span-8">
          {detail.hasVelocityFixture ? <InventoryVelocityCard available={live.snapshot.available_to_sell} /> : <Card><h2 className="font-display text-xl font-bold text-on-surface">Inventory velocity</h2><p className="mt-2 font-body text-body-sm text-graphite">SKU này chưa có velocity fixture.</p></Card>}
          <InventoryMovementTimeline entries={ledger.entries} error={ledger.error} loading={ledger.state === 'loading'} onRetry={ledger.refresh} sku={detail.sku} />
        </div>
        <div className="lg:col-span-4"><InventoryDetailRail detail={detail} /></div>
      </div>
      {canAdjust ? <InventoryAdjustmentModal open={adjustmentOpen} sku={sku} submitting={adjustmentSubmitting} error={adjustmentError} onClose={() => setAdjustmentOpen(false)} onSubmit={(value) => void submitAdjustment(value)} /> : null}
    </section>
  );
}
