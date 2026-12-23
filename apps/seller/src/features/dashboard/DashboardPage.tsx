import { useEffect, useState } from 'react';
import { getReportSummary, type ReportSummary } from '../../api/reports';
import { listSyncEvents, type SyncEvent } from '../../api/sync';
import { ErrorState, LoadingState } from '../../components/common/ScreenState';
import { AttentionPanel } from './components/AttentionPanel';
import { DashboardHeader } from './components/DashboardHeader';
import { InventoryHealthCard } from './components/InventoryHealthCard';
import { KpiGrid } from './components/KpiGrid';
import { RecentSyncTable } from './components/RecentSyncTable';
import { SalesByChannelCard } from './components/SalesByChannelCard';
import { SalesOverviewCard } from './components/SalesOverviewCard';

export function DashboardPage() {
  const [attempt, setAttempt] = useState(0);
  const [report, setReport] = useState<ReportSummary | null>(null);
  const [events, setEvents] = useState<SyncEvent[] | null>(null);
  const [reportError, setReportError] = useState<unknown>(null);
  const [eventsError, setEventsError] = useState<unknown>(null);
  const [reportLoading, setReportLoading] = useState(true);
  const [eventsLoading, setEventsLoading] = useState(true);
  const refresh = () => setAttempt((value) => value + 1);

  useEffect(() => {
    const controller = new AbortController();
    setReportLoading(true); setEventsLoading(true);
    setReportError(null); setEventsError(null);
    void getReportSummary({ period: '7d' }, controller.signal).then((value) => {
      if (!controller.signal.aborted) setReport(value);
    }).catch((error: unknown) => {
      if (!controller.signal.aborted) { setReport(null); setReportError(error); }
    }).finally(() => { if (!controller.signal.aborted) setReportLoading(false); });
    void listSyncEvents({ limit: 5 }, controller.signal).then((value) => {
      if (!controller.signal.aborted) setEvents(value.items);
    }).catch((error: unknown) => {
      if (!controller.signal.aborted) { setEvents(null); setEventsError(error); }
    }).finally(() => { if (!controller.signal.aborted) setEventsLoading(false); });
    return () => controller.abort();
  }, [attempt]);

  return <section className="mx-auto flex w-full max-w-[1200px] flex-col gap-8 py-8 native:gap-4 native:py-4">
    <DashboardHeader onRefresh={refresh} refreshing={reportLoading || eventsLoading} />
    {reportLoading ? <LoadingState label="Đang tổng hợp dữ liệu cửa hàng…" /> : reportError ? <ErrorState error={reportError} retry={refresh} /> : report ? <>
      <KpiGrid summary={report} />
      <p className="-mt-4 font-body text-caption native:mt-0 text-graphite">Số liệu bán hàng từ {report.from.slice(0, 10)} đến trước {report.to.slice(0, 10)} theo giờ UTC. Tồn kho là số liệu tại thời điểm tổng hợp. Cập nhật: {new Intl.DateTimeFormat('vi-VN', { dateStyle: 'short', timeStyle: 'short', timeZone: 'Asia/Ho_Chi_Minh' }).format(new Date(report.generated_at))}.</p>
    </> : null}
    <div className="grid grid-cols-1 items-start gap-6 lg:grid-cols-12">
      <div className="flex flex-col gap-6 lg:col-span-8">
        {!reportLoading && report ? <SalesOverviewCard summary={report} /> : null}
        {eventsLoading ? <LoadingState label="Đang tải hoạt động đồng bộ…" /> : eventsError ? <ErrorState error={eventsError} retry={refresh} /> : events ? <RecentSyncTable events={events} /> : null}
      </div>
      {!reportLoading && report ? <div className="flex flex-col gap-6 lg:col-span-4">
        <AttentionPanel summary={report} />
        <InventoryHealthCard inventory={report.inventory} />
        <SalesByChannelCard summary={report} />
      </div> : null}
    </div>
  </section>;
}
