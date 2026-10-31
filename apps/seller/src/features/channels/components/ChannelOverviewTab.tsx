import type { Channel, ChannelMapping, ChannelMappingIssue } from '../../../api/channels';
import type { ShopifyStatus } from '../../../api/shopify';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import type { ChannelWorkspaceTab } from './ChannelWorkspaceTabs';

type Props = {
  channel: Channel;
  shopifyStatus: ShopifyStatus | null;
  mappings: ChannelMapping[];
  issues: ChannelMappingIssue[];
  issueCount: number;
  onNavigate: (tab: ChannelWorkspaceTab) => void;
};

const tabs: Array<{ id: ChannelWorkspaceTab; label: string; icon: string }> = [
  { id: 'products', label: 'Sản phẩm', icon: 'inventory_2' },
  { id: 'inventory', label: 'Tồn kho', icon: 'warehouse' },
  { id: 'orders', label: 'Đơn hàng', icon: 'receipt_long' },
];

export function ChannelOverviewTab({ channel, shopifyStatus, mappings, issues, issueCount, onNavigate }: Props) {
  const driftCount = shopifyStatus?.drift_count ?? mappings.filter((item) => item.drifted || item.latest_sync_status === 'MISMATCH').length;
  const mappedCount = shopifyStatus?.mapping_count ?? channel.mapping_count;
  const updatedAt = shopifyStatus?.last_successful_sync ?? channel.last_sync;
  const attentionCount = shopifyStatus ? shopifyStatus.unmapped_count + shopifyStatus.conflict_count : issueCount;
  const connectionOk = shopifyStatus?.channel_id === channel.id ? shopifyStatus.connected : channel.status === 'connected';

  return <div className="grid min-w-0 gap-7">
    <section className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4" aria-label="Tóm tắt cửa hàng">
      <Summary label="Sản phẩm trên kênh" value={mappedCount.toLocaleString('vi-VN')} icon="sell" />
      <Summary label="Cần kiểm tra" value={attentionCount.toLocaleString('vi-VN')} icon="error_outline" emphasis={attentionCount > 0} />
      <Summary label="Tồn kho cần cập nhật" value={driftCount.toLocaleString('vi-VN')} icon="inventory" emphasis={driftCount > 0} />
      <Summary label="Đồng bộ gần nhất" value={formatTime(updatedAt)} icon="schedule" compact />
    </section>

    <section className="grid min-w-0 gap-4 xl:grid-cols-[minmax(0,1.35fr)_minmax(18rem,0.65fr)]">
      <Card className="grid min-w-0 content-start gap-5 p-0">
        <header className="flex items-center justify-between gap-3 border-b border-outline-variant/50 px-5 py-4">
          <h2 className="font-display text-lg font-bold text-on-surface">Trạng thái cửa hàng</h2>
          <StatusBadge tone={connectionOk ? 'success' : channel.status === 'error' ? 'danger' : 'warning'}>{connectionOk ? 'Đang hoạt động' : channel.status === 'error' ? 'Cần kiểm tra' : 'Chưa kết nối'}</StatusBadge>
        </header>
        <div className="grid gap-4 px-5 pb-5 sm:grid-cols-2">
          <Detail label="Nền tảng" value={platformName(channel.code, channel.type)} />
          <Detail label="Sản phẩm đã liên kết" value={mappedCount.toLocaleString('vi-VN')} />
          <Detail label="Sản phẩm cần xem lại" value={attentionCount.toLocaleString('vi-VN')} />
          <Detail label="Cập nhật lần cuối" value={formatTime(updatedAt)} />
        </div>
      </Card>

      <Card className="grid content-start gap-4 p-5">
        <header><h2 className="font-display text-lg font-bold text-on-surface">Việc cần chú ý</h2></header>
        {issues.length > 0 ? <ul className="grid gap-2">{issues.slice(0, 4).map((issue) => <li key={issue.external_variant_id} className="flex min-w-0 items-start gap-3 rounded-control bg-surface-container-low p-3"><span className="material-symbols-outlined mt-0.5 text-lg text-badge-blocked-text" aria-hidden="true">priority_high</span><span className="min-w-0"><strong className="block truncate text-sm font-semibold text-on-surface">{issue.product_title || issue.sku || 'Sản phẩm cần xem lại'}</strong><span className="mt-1 block text-xs leading-5 text-graphite">{issueLabel(issue.reason)}</span></span></li>)}</ul>
          : driftCount > 0 ? <div className="rounded-control bg-surface-container-low p-4"><strong className="text-sm text-on-surface">{driftCount} sản phẩm có số lượng khác với kênh</strong><p className="mt-1 text-sm text-graphite">Mở tồn kho để kiểm tra các mặt hàng này.</p></div>
            : <div className="flex items-center gap-3 rounded-control bg-surface-container-low p-4"><span className="material-symbols-outlined text-xl text-badge-progress-text" aria-hidden="true">check_circle</span><p className="text-sm text-on-surface">Chưa có mục nào cần xử lý.</p></div>}
        <Button variant="ghost" size="sm" onClick={() => onNavigate(issues.length ? 'products' : 'inventory')} className="justify-self-start">Xem chi tiết</Button>
      </Card>
    </section>

    <section className="grid gap-3">
      <h2 className="font-display text-lg font-bold text-on-surface">Quản lý cửa hàng</h2>
      <div className="grid gap-3 lg:grid-cols-3">{tabs.map((tab) => <button key={tab.id} type="button" onClick={() => onNavigate(tab.id)} className="group flex min-h-24 items-center gap-4 rounded-card border border-outline-variant/60 bg-pure-white p-4 text-left shadow-card transition hover:border-carbon/30 hover:bg-surface-container-low focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-brown">
        <span className="grid size-11 shrink-0 place-items-center rounded-control bg-surface-container-low text-on-surface-variant group-hover:bg-carbon group-hover:text-pure-white"><span className="material-symbols-outlined text-xl" aria-hidden="true">{tab.icon}</span></span>
        <strong className="min-w-0 text-sm font-semibold text-on-surface">{tab.label}</strong>
        <span className="material-symbols-outlined ml-auto text-lg text-graphite" aria-hidden="true">arrow_forward</span>
      </button>)}</div>
    </section>
  </div>;
}

function Summary({ label, value, icon, emphasis = false, compact = false }: { label: string; value: string; icon: string; emphasis?: boolean; compact?: boolean }) {
  return <Card className="flex min-w-0 items-start justify-between gap-3 p-4 sm:p-5"><div className="min-w-0"><p className="text-sm text-graphite">{label}</p><p className={`${compact ? 'mt-2 text-sm' : 'mt-3 text-2xl'} break-words font-display font-bold tabular-nums ${emphasis ? 'text-badge-blocked-text' : 'text-on-surface'}`}>{value}</p></div><span className="material-symbols-outlined text-xl text-graphite" aria-hidden="true">{icon}</span></Card>;
}

function Detail({ label, value }: { label: string; value: string }) { return <div className="min-w-0"><dt className="text-xs text-graphite">{label}</dt><dd className="mt-1 break-words text-sm font-semibold text-on-surface">{value}</dd></div>; }
function platformName(code: string, type: string) { const names: Record<string, string> = { shopify: 'Shopify', woocommerce: 'WooCommerce', ebay: 'eBay', shopee: 'Shopee', tiktok: 'TikTok Shop', simulator: 'TikTok Shop' }; return names[code] ?? names[type] ?? type; }
function issueLabel(reason: string) { const labels: Record<string, string> = { missing_sku: 'Chưa có mã sản phẩm trên kênh.', duplicate_shopify_sku: 'Mã sản phẩm bị trùng.', duplicate_shopify_variant_id: 'Thông tin biến thể bị trùng.', core_sku_missing: 'Không tìm thấy sản phẩm tương ứng trong danh mục.', core_sku_duplicate: 'Mã sản phẩm trong danh mục bị trùng.', inventory_not_tracked: 'Chưa bật theo dõi số lượng.', location_missing: 'Chưa chọn kho hàng.', mapping_conflict: 'Thông tin sản phẩm chưa khớp.', product_not_active: 'Sản phẩm trên kênh chưa được bật bán.', core_product_not_active: 'Sản phẩm trong danh mục đang ngừng bán.', invalid_sku: 'Mã sản phẩm không hợp lệ.', remote_item_missing: 'Sản phẩm không còn trên kênh.', offer_missing: 'Sản phẩm chưa có trang bán hàng.', marketplace_mismatch: 'Sản phẩm được đăng ở gian hàng khác.' }; return labels[reason] ?? 'Cần kiểm tra lại thông tin sản phẩm.'; }
function formatTime(value?: string | null) { if (!value) return 'Chưa có dữ liệu'; const date = new Date(value); return Number.isNaN(date.getTime()) ? '—' : date.toLocaleString('vi-VN', { timeZone: 'Asia/Ho_Chi_Minh', dateStyle: 'medium', timeStyle: 'short' }); }
