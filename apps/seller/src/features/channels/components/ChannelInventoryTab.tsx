import type { ChannelMapping } from '../../../api/channels';
import type { Channel } from '../../../api/channels';
import { EmptyState, ErrorState, LoadingState } from '../../../components/common/ScreenState';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { ChannelApiMappingLedger } from './ChannelApiMappingLedger';
import { EbayInventoryItemsPanel } from './EbayInventoryItemsPanel';

const evidenceStates = [
  { code: 'VERIFIED', label: 'Shopify read-back khớp số có thể bán được yêu cầu.' , tone: 'success' as const },
  { code: 'MISMATCH', label: 'Shopify đọc lại số lượng khác với yêu cầu.', tone: 'danger' as const },
  { code: 'UNVERIFIED', label: 'Chưa có xác nhận độc lập từ Shopify.', tone: 'neutral' as const },
  { code: 'DEFERRED', label: 'Lần xác minh được dời lại; có thể đang chờ retry hoặc API capacity.', tone: 'warning' as const },
  { code: 'SUPERSEDED', label: 'Có phiên bản tồn mới hơn, nên kết quả cũ không còn là trạng thái hiện tại.', tone: 'warning' as const },
  { code: 'BLOCKED', label: 'Backend đã chặn thao tác vì safety guard hoặc dữ liệu chưa hợp lệ.', tone: 'danger' as const },
];

export function ChannelInventoryTab({ channel, mappings, totalCount, issues, issueCount, loading, error, loadingMore, hasMore, onLoadMore, onRefresh }: {
  channel: Channel;
  mappings: ChannelMapping[]; totalCount: number; issues: import('../../../api/channels').ChannelMappingIssue[]; issueCount: number;
  loading: boolean; error: unknown; loadingMore: boolean; hasMore: boolean; onLoadMore: () => void; onRefresh: () => void;
}) {
  if (channel.code === 'ebay') return <div className="grid min-w-0 gap-4">
    <Card className="grid gap-3 p-5"><header><p className="font-body text-caption font-semibold uppercase tracking-[0.13em] text-graphite">Tồn kho eBay Sandbox</p><h2 className="mt-1 font-display text-lg font-bold text-on-surface">Số lượng đang được eBay báo cáo</h2><p className="mt-1 max-w-3xl text-sm leading-6 text-graphite">eBay quantity chỉ là trạng thái từ Inventory Item API. Mapping exact SKU có ở tab Sản phẩm; chưa có adapter ghi tồn nên chưa thể đối chiếu với Core ATS hoặc gọi đây là tồn đã xác minh.</p></header><div className="grid gap-2 sm:grid-cols-2">{[['UNVERIFIED','Chưa có read-back sau thao tác ghi.'],['BLOCKED','Backend chưa triển khai adapter ghi eBay; không có lệnh gửi tồn.']].map(([code,description])=><div key={code} className="flex min-w-0 items-start gap-2 rounded-control bg-surface-container-low p-3"><StatusBadge tone={code==='BLOCKED'?'danger':'neutral'}>{code}</StatusBadge><p className="min-w-0 text-xs leading-5 text-graphite">{description}</p></div>)}</div></Card>
    <EbayInventoryItemsPanel channel={channel} mappings={mappings} onImported={onRefresh} mappingEnabled={false} />
  </div>;
  return <div className="grid min-w-0 gap-4">
    <Card className="grid gap-3 p-5"><header><p className="font-body text-caption font-semibold uppercase tracking-[0.13em] text-graphite">Đối soát tồn kênh</p><h2 className="mt-1 font-display text-lg font-bold text-on-surface">Số có thể bán và xác nhận từ kênh</h2><p className="mt-1 max-w-3xl text-sm leading-6 text-graphite">ATS được tính theo dữ liệu Core: on-hand trừ reserved và safety buffer. Shopify reserved, committed hoặc on-hand không được xem là cùng nghĩa với số Core.</p></header><div className="grid gap-2 sm:grid-cols-2 xl:grid-cols-3">{evidenceStates.map((state) => <div key={state.code} className="flex min-w-0 items-start gap-2 rounded-control bg-surface-container-low p-3"><StatusBadge tone={state.tone}>{state.code}</StatusBadge><p className="min-w-0 text-xs leading-5 text-graphite">{state.label}</p></div>)}</div></Card>
    {loading ? <LoadingState label="Đang tải dữ liệu đối soát tồn kho…" /> : null}
    {!loading && error ? <ErrorState error={error} retry={onRefresh} /> : null}
    {!loading && !error && mappings.length === 0 && issues.length === 0 ? <EmptyState title="Chưa có listing để đối soát" detail="Kênh chưa có mapping SKU. Đây là trạng thái chưa thiết lập, không phải xác nhận tồn bằng 0." /> : null}
    {!loading && !error && mappings.length > 0 ? <ChannelApiMappingLedger mappings={mappings} totalCount={totalCount} issues={issues} issueCount={issueCount} hasMore={hasMore} loadingMore={loadingMore} onLoadMore={onLoadMore} shopify={channel.code === 'shopify'} /> : null}
    {!loading && !error && mappings.length === 0 && issues.length > 0 ? <Card className="grid gap-2 p-5"><h2 className="font-display text-lg font-bold text-on-surface">Chưa có mapping đã đối soát</h2><p className="text-sm text-graphite">Có {issueCount} listing chưa ghép hoặc cần xử lý. Mở tab Sản phẩm để xem SKU và nguyên nhân.</p></Card> : null}
    {hasMore ? <div className="flex justify-center"><Button variant="secondary" loading={loadingMore} onClick={onLoadMore}>Tải thêm dòng đối soát</Button></div> : null}
  </div>;
}
