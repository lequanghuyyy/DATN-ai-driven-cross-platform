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

function EbayChannelOverview({ channel, issues, onNavigate }: {
  channel: Channel; issues: ChannelMappingIssue[]; onNavigate: (tab: ChannelWorkspaceTab) => void;
}) {
  const [status, setStatus] = useState<EbayStatus | null>(null);
  const [operations, setOperations] = useState<EbayOperationalStatus | null>(null);
  const [capabilities, setCapabilities] = useState<EbayCapability[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    setLoading(true); setError(null);
    void Promise.all([getEbayStatus(controller.signal), getEbayCapabilities(channel.id, controller.signal), getEbayOperationalStatus(channel.id, controller.signal)]).then(([nextStatus, nextCapabilities, nextOperations]) => {
      if (controller.signal.aborted) return;
      setStatus(nextStatus); setCapabilities(nextCapabilities); setOperations(nextOperations);
    }).catch((cause: unknown) => { if (!controller.signal.aborted) setError(cause instanceof Error ? cause.message : 'Không đọc được trạng thái eBay.'); })
      .finally(() => { if (!controller.signal.aborted) setLoading(false); });
    return () => controller.abort();
  }, [channel.id]);
  const connection = status?.connections.find((item) => item.channel_id === channel.id);
  const verified = (key: string) => capabilities.find((item) => item.capability_key === key)?.verification_status;
  const sellerReady = verified('seller_account') === 'VERIFIED';
  const actionItems = [
    ...(channel.last_error ? [{ label: channel.last_error, tab: 'history' as const }] : []),
    ...(issues.length ? [{ label: `${issues.length} mapping issue đang có trong dữ liệu đã tải.`, tab: 'products' as const }] : []),
    ...(verified('inventory_write') === 'NOT_REQUESTED' ? [{ label: 'eBay inventory write đang tắt; chưa có tồn được gửi từ Core.', tab: 'settings' as const }] : []),
    ...(operations?.last_order_poll_error ? [{ label: `Polling đơn hàng lỗi: ${operations.last_order_poll_error}.`, tab: 'orders' as const }] : []),
    ...(operations && operations.malformed_failures_open > 0 ? [{ label: `${operations.malformed_failures_open} malformed order chưa phục hồi; tăng tồn eBay đang bị chặn.`, tab: 'orders' as const }] : []),
    ...(operations && operations.blocked_sync_jobs > 0 ? [{ label: `${operations.blocked_sync_jobs} job tồn kho eBay đang bị chặn.`, tab: 'history' as const }] : []),
    ...(verified('product_publish') === 'NOT_REQUESTED' ? [{ label: 'eBay product write đang tắt; mở trang sản phẩm để xem trạng thái hoặc cấu hình Sandbox trước khi ghi.', tab: 'products' as const }] : []),
  ];

  return <div className="grid min-w-0 gap-4">
    <div className="grid min-w-0 gap-4 xl:grid-cols-[minmax(0,1.2fr)_minmax(19rem,0.8fr)]">
      <Card className="grid min-w-0 gap-4 p-5"><header className="flex flex-wrap items-start justify-between gap-3"><div><p className="font-body text-caption font-semibold uppercase tracking-[0.13em] text-graphite">Kết nối eBay</p><h2 className="mt-1 font-display text-lg font-bold text-on-surface">{connection?.seller_username || channel.name}</h2></div><StatusBadge tone={connection?.connection_status === 'connected' ? 'success' : 'danger'}>{connection?.connection_status === 'connected' ? sellerReady ? 'Seller đã xác minh' : 'OAuth đã kết nối' : 'Cần kết nối lại'}</StatusBadge></header>
        {loading ? <LoadingState label="Đang đọc trạng thái eBay…" /> : null}{error ? <p role="status" className="text-sm text-graphite">{error}</p> : null}
        <dl className="grid gap-3 border-t border-outline-variant/50 pt-4 sm:grid-cols-2"><Fact label="Platform" value="eBay" /><Fact label="Seller" value={connection?.seller_user_id ?? 'Chưa xác minh'} /><Fact label="Marketplace quản lý" value={connection?.marketplace_id ?? status?.marketplace_id ?? '—'} /><Fact label="Marketplace đăng ký seller" value={connection?.registration_marketplace_id ?? 'eBay không trả về'} /><Fact label="Environment" value="Sandbox · không phải Production" /><Fact label="Xác thực OAuth" value={connection?.connection_status === 'connected' ? 'Đã kết nối' : 'Cần kết nối lại'} /><Fact label="Lần kiểm tra gần nhất" value={formatTime(connection?.last_verified_at)} /></dl>
      </Card>
      <Card className="grid content-start gap-4 p-5"><header><p className="font-body text-caption font-semibold uppercase tracking-[0.13em] text-graphite">Hoạt động kênh</p><h2 className="mt-1 font-display text-lg font-bold text-on-surface">Sản phẩm và đồng bộ</h2></header>
        <div className="grid grid-cols-2 gap-3"><Metric label="SKU đã mapping" value={(connection?.mapping_count ?? channel.mapping_count).toLocaleString('vi-VN')} /><Metric label="Mapping issue đã tải" value={issues.length.toLocaleString('vi-VN')} /><Metric label="eBay Inventory Item" value={verified('inventory_items_read') === 'VERIFIED' ? 'Đọc được' : verified('inventory_items_read') === 'FAILED' ? 'Có lỗi' : 'Chưa kiểm chứng'} /><Metric label="Đồng bộ tồn đã xác nhận" value={inventoryWriteLabel(verified('inventory_write'))} /><Metric label="Order polling gần nhất" value={formatTime(operations?.last_successful_order_poll)} /><Metric label="Đơn đã nhập / quarantine / lỗi" value={`${operations?.orders_imported ?? '—'} / ${operations?.orders_quarantined ?? '—'} / ${operations?.orders_failed ?? '—'}`} /><Metric label="Malformed chưa phục hồi" value={(operations?.malformed_failures_open ?? 0).toLocaleString('vi-VN')} /><Metric label="Job đang chờ / bị chặn" value={`${operations?.pending_sync_jobs ?? '—'} / ${operations?.blocked_sync_jobs ?? '—'}`} /><Metric label="Read-back xác minh gần nhất" value={formatTime(operations?.last_verified_readback)} /></div>
        <p className="text-xs leading-5 text-graphite">Ghi tồn và product actions Sandbox chỉ được xác nhận sau khi đọc lại remote. Fulfillment tracking sẽ bật riêng khi quyền và workflow ghi được xác minh.</p><Button variant="secondary" size="sm" onClick={() => onNavigate('products')} className="justify-self-start">Mở sản phẩm</Button>
      </Card>
    </div>
    <Card className="grid gap-3 p-5"><header><p className="font-body text-caption font-semibold uppercase tracking-[0.13em] text-graphite">Capability eBay</p><h2 className="mt-1 font-display text-lg font-bold text-on-surface">Trạng thái theo nghiệp vụ</h2><p className="mt-1 text-xs leading-5 text-graphite">Từng operation được xem là đã hoạt động khi có evidence riêng.</p></header>
      <div className="grid gap-2 sm:grid-cols-2 xl:grid-cols-5">{[
        ['Tài khoản', 'account_identity', 'seller_account'], ['Sản phẩm', 'inventory_items_read', 'offers_read'], ['Tồn kho', 'inventory_locations_read', 'inventory_write'], ['Đơn hàng', 'orders_read'], ['Thông báo', 'notifications'],
      ].map(([label, ...keys]) => { const states=keys.map((key)=>verified(key!)).filter(Boolean);const allVerified=states.length>0&&states.every((item)=>item==='VERIFIED');const problem=states.some((item)=>['FAILED','DENIED','NOT_GRANTED'].includes(item!));const groupStatus=problem?'Cần xử lý':allVerified?'Đã kiểm chứng':states.length?'Chưa kiểm chứng':'Chưa cấu hình';return <article key={label} className="grid gap-2 rounded-control border border-outline-variant/50 p-3"><h3 className="text-sm font-semibold text-on-surface">{label}</h3><StatusBadge tone={problem?'danger':allVerified?'success':'neutral'}>{groupStatus}</StatusBadge><p className="text-xs text-graphite">{states.length} capability có bằng chứng</p></article>;})}</div>
    </Card>
    <Card className="grid min-w-0 gap-3 p-5"><header className="flex flex-wrap items-center justify-between gap-2"><div><p className="font-body text-caption font-semibold uppercase tracking-[0.13em] text-graphite">Tiếp theo</p><h2 className="mt-1 font-display text-lg font-bold text-on-surface">Vấn đề và hành động an toàn</h2></div><StatusBadge tone={actionItems.length?'warning':'neutral'}>{actionItems.length?`${actionItems.length} mục`:'Chưa có cảnh báo đã ghi nhận'}</StatusBadge></header>
      {!actionItems.length ? <p className="text-sm text-graphite">Backend chưa ghi nhận vấn đề hành động nào cho channel này.</p> : <ul className="grid gap-2">{actionItems.map((item,index)=><li key={`${item.tab}-${index}`} className="flex min-w-0 flex-col justify-between gap-2 rounded-control bg-surface-container-low p-3 sm:flex-row sm:items-center"><p className="break-words text-sm text-on-surface">{item.label}</p><Button variant="ghost" size="sm" onClick={()=>onNavigate(item.tab)} className="self-start sm:self-auto">Mở mục</Button></li>)}</ul>}
    </Card>
  </div>;
}

function Detail({ label, value }: { label: string; value: string }) { return <div className="min-w-0"><dt className="text-xs text-graphite">{label}</dt><dd className="mt-1 break-words text-sm font-semibold text-on-surface">{value}</dd></div>; }
function platformName(code: string, type: string) { const names: Record<string, string> = { shopify: 'Shopify', woocommerce: 'WooCommerce', ebay: 'eBay', shopee: 'Shopee', tiktok: 'TikTok Shop', simulator: 'TikTok Shop' }; return names[code] ?? names[type] ?? type; }
function issueLabel(reason: string) { const labels: Record<string, string> = { missing_sku: 'Chưa có mã sản phẩm trên kênh.', duplicate_shopify_sku: 'Mã sản phẩm bị trùng.', duplicate_shopify_variant_id: 'Thông tin biến thể bị trùng.', core_sku_missing: 'Không tìm thấy sản phẩm tương ứng trong danh mục.', core_sku_duplicate: 'Mã sản phẩm trong danh mục bị trùng.', inventory_not_tracked: 'Chưa bật theo dõi số lượng.', location_missing: 'Chưa chọn kho hàng.', mapping_conflict: 'Thông tin sản phẩm chưa khớp.', product_not_active: 'Sản phẩm trên kênh chưa được bật bán.', core_product_not_active: 'Sản phẩm trong danh mục đang ngừng bán.', invalid_sku: 'Mã sản phẩm không hợp lệ.', remote_item_missing: 'Sản phẩm không còn trên kênh.', offer_missing: 'Sản phẩm chưa có trang bán hàng.', marketplace_mismatch: 'Sản phẩm được đăng ở gian hàng khác.' }; return labels[reason] ?? 'Cần kiểm tra lại thông tin sản phẩm.'; }
function formatTime(value?: string | null) { if (!value) return 'Chưa có dữ liệu'; const date = new Date(value); return Number.isNaN(date.getTime()) ? '—' : date.toLocaleString('vi-VN', { timeZone: 'Asia/Ho_Chi_Minh', dateStyle: 'medium', timeStyle: 'short' }); }
