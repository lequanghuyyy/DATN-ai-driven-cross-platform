import { useEffect, useState } from 'react';
import { getChannelAPICapabilities, type Channel, type ChannelMapping, type ChannelMappingIssue, type ShopifyCapabilityEvidence, type ShopifyCapabilityReport } from '../../../api/channels';
import type { ShopifyStatus } from '../../../api/shopify';
import { Card } from '../../../components/ui/Card';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';
import { LoadingState } from '../../../components/common/ScreenState';
import type { ChannelWorkspaceTab } from './ChannelWorkspaceTabs';

const capabilityGroups = [
  { id: 'shop', label: 'Thông tin shop', icon: 'storefront', keys: ['shop_identity'] },
  { id: 'products', label: 'Sản phẩm', icon: 'sell', keys: ['product_read', 'product_write'] },
  { id: 'inventory', label: 'Tồn kho', icon: 'inventory_2', keys: ['location_read', 'inventory_read', 'inventory_write'] },
  { id: 'orders', label: 'Đơn hàng', icon: 'receipt_long', keys: ['orders_read'] },
  { id: 'webhooks', label: 'Webhook', icon: 'webhook', keys: ['webhook_subscription_read', 'webhook_subscription_write', 'webhook_delivery', 'webhook_product_update', 'webhook_inventory_update', 'webhook_orders_update', 'webhook_app_uninstalled'] },
] as const;

type SummaryState = { label: string; tone: 'neutral' | 'success' | 'warning' | 'danger'; detail: string };

function summarize(items: ShopifyCapabilityEvidence[]): SummaryState {
  if (items.length === 0) return { label: 'Chưa kiểm chứng', tone: 'neutral', detail: 'Chưa có bằng chứng operation-level.' };
  const statuses = items.map((item) => item.verification_status);
  if (statuses.every((status) => status === 'VERIFIED')) return { label: 'Đã kiểm chứng', tone: 'success', detail: `${items.length} capability đã có bằng chứng đọc lại thành công.` };
  const problem = items.find((item) => ['DENIED', 'FAILED', 'NOT_GRANTED'].includes(item.verification_status));
  if (problem) return { label: 'Cần xử lý', tone: 'danger', detail: problem.reason || `${items.filter((item) => ['DENIED', 'FAILED', 'NOT_GRANTED'].includes(item.verification_status)).length} capability thiếu quyền hoặc gặp lỗi.` };
  if (statuses.includes('GRANTED_UNTESTED')) return { label: 'Được cấp · chưa kiểm chứng', tone: 'warning', detail: 'Scope được cấp chưa chứng minh operation chạy thành công.' };
  if (statuses.every((status) => status === 'NOT_SUPPORTED')) return { label: 'Không hỗ trợ', tone: 'neutral', detail: 'Nền tảng không hỗ trợ nhóm operation này.' };
  return { label: 'Chưa cấu hình', tone: 'neutral', detail: 'Chưa có đủ bằng chứng để xác nhận nhóm operation.' };
}

function issueLabel(issue: ChannelMappingIssue): string {
  const labels: Record<string, string> = {
    missing_sku: 'Variant trên Shopify chưa có SKU', duplicate_shopify_sku: 'SKU xuất hiện trên nhiều variant',
    core_sku_missing: 'Không tìm thấy SKU chính xác trong Core', core_sku_duplicate: 'SKU trong Core không duy nhất',
    inventory_not_tracked: 'Shopify chưa bật theo dõi tồn kho', location_missing: 'Chưa có tồn tại location đã cấu hình',
    mapping_conflict: 'Mapping khác với listing Shopify', stale_shopify_listing: 'Listing cũ cần xác minh lại',
  };
  return labels[issue.reason] ?? issue.reason;
}

export function ChannelOverviewTab({ channel, shopifyStatus, mappings, issues, onNavigate }: {
  channel: Channel;
  shopifyStatus: ShopifyStatus | null;
  mappings: ChannelMapping[];
  issues: ChannelMappingIssue[];
  onNavigate: (tab: ChannelWorkspaceTab) => void;
}) {
  const isShopify = channel.code === 'shopify';
  const [capabilities, setCapabilities] = useState<ShopifyCapabilityReport | null>(null);
  const [capabilityError, setCapabilityError] = useState<string | null>(null);
  const [capabilityLoading, setCapabilityLoading] = useState(false);

  useEffect(() => {
    if (!isShopify) return;
    const controller = new AbortController();
    setCapabilities(null);
    setCapabilityLoading(true);
    setCapabilityError(null);
    void getChannelAPICapabilities(channel.id, controller.signal).then((report) => {
      if (!controller.signal.aborted) setCapabilities(report);
    }).catch((cause: unknown) => {
      if (!controller.signal.aborted) setCapabilityError(cause instanceof Error ? cause.message : 'Không đọc được bằng chứng operation Shopify.');
    }).finally(() => { if (!controller.signal.aborted) setCapabilityLoading(false); });
    return () => controller.abort();
  }, [channel.id, isShopify]);

  const actionableIssues = [
    ...(channel.last_error ? [{ label: channel.last_error, tab: 'history' as const }] : []),
    ...(isShopify && shopifyStatus && !shopifyStatus.currency_compatible ? [{ label: `Tiền tệ Core (${shopifyStatus.core_currency ?? '—'}) khác Shopify (${shopifyStatus.shop_currency ?? '—'}).`, tab: 'settings' as const }] : []),
    ...(isShopify && shopifyStatus && shopifyStatus.conflict_count > 0 ? [{ label: `${shopifyStatus.conflict_count} SKU bị xung đột mapping.`, tab: 'products' as const }] : []),
    ...(isShopify && shopifyStatus && shopifyStatus.unmapped_count > 0 ? [{ label: `${shopifyStatus.unmapped_count} SKU chưa được ghép.`, tab: 'products' as const }] : []),
    ...(isShopify && shopifyStatus && shopifyStatus.stale_mapping_count > 0 ? [{ label: `${shopifyStatus.stale_mapping_count} mapping cần xác minh lại.`, tab: 'products' as const }] : []),
    ...(isShopify && shopifyStatus && shopifyStatus.drift_count > 0 ? [{ label: `${shopifyStatus.drift_count} listing đang lệch số lượng đã xác minh.`, tab: 'inventory' as const }] : []),
    ...(isShopify && shopifyStatus?.webhook_status === 'unconfigured' ? [{ label: 'Webhook Shopify chưa được cấu hình ở backend.', tab: 'settings' as const }] : []),
    ...issues.slice(0, 3).map((issue) => ({ label: issueLabel(issue), tab: 'products' as const })),
    ...mappings.filter((mapping) => !mapping.inventory_tracking_enabled).slice(0, 2).map((mapping) => ({ label: `Shopify chưa bật inventory tracking cho ${mapping.canonical_sku}.`, tab: 'products' as const })),
  ].filter((issue, index, list) => list.findIndex((candidate) => candidate.label === issue.label) === index).slice(0, 6);

  return <div className="grid min-w-0 gap-4">
    <div className="grid min-w-0 gap-4 xl:grid-cols-[minmax(0,1.2fr)_minmax(19rem,0.8fr)]">
      <Card className="grid min-w-0 gap-4 p-5">
        <header className="flex items-start justify-between gap-3"><div><p className="font-body text-caption font-semibold uppercase tracking-[0.13em] text-graphite">Kết nối</p><h2 className="mt-1 font-display text-lg font-bold text-on-surface">{isShopify ? shopifyStatus?.shop_name ?? channel.name : channel.name}</h2></div><StatusBadge tone={channel.status === 'connected' ? 'success' : channel.status === 'error' ? 'danger' : channel.status === 'syncing' ? 'warning' : 'neutral'}>{channel.status === 'connected' ? 'Kênh đã kết nối' : channel.status === 'syncing' ? 'Đang đồng bộ' : channel.status === 'error' ? 'Cần xử lý' : 'Chưa kết nối'}</StatusBadge></header>
        <dl className="grid gap-3 border-t border-outline-variant/50 pt-4 sm:grid-cols-2"><Fact label="Nền tảng" value={channel.type === 'simulator' ? 'Simulator' : channel.type} /><Fact label="Môi trường" value={channel.environment === 'simulated' ? 'Simulator · dữ liệu giả lập' : channel.environment} /><Fact label="Shop domain" value={isShopify ? shopifyStatus?.shop_domain ?? 'Chưa xác minh' : 'Không áp dụng'} /><Fact label="API version" value={isShopify ? shopifyStatus?.api_version ?? 'Chưa xác minh' : 'Không áp dụng'} /><Fact label="Xác thực" value={isShopify ? shopifyStatus?.connected ? 'Đã xác thực kết nối' : shopifyStatus?.enabled ? 'Chưa xác thực' : 'Chưa cấu hình' : channel.status === 'connected' ? 'Backend báo đã kết nối' : 'Chưa xác minh'} /><Fact label="Xác minh gần nhất" value={isShopify ? formatTime(shopifyStatus?.last_verified_at) : 'Chưa có bằng chứng xác minh'} /></dl>
        {!isShopify ? <p className="rounded-control bg-surface-container-low p-3 text-xs leading-5 text-graphite">Trạng thái kết nối của Simulator và nền tảng khác được hiển thị riêng. Trang chưa có operation-level evidence cho các nền tảng này.</p> : null}
      </Card>

      <Card className="grid content-start gap-4 p-5">
        <header><p className="font-body text-caption font-semibold uppercase tracking-[0.13em] text-graphite">Hoạt động kênh</p><h2 className="mt-1 font-display text-lg font-bold text-on-surface">Mapping và xác nhận tồn</h2></header>
        <div className="grid grid-cols-2 gap-3"><div className="rounded-control bg-surface-container-low p-3"><span className="text-caption text-graphite">SKU đã mapping</span><strong className="mt-1 block font-display text-xl tabular-nums text-on-surface">{(shopifyStatus?.mapping_count ?? channel.mapping_count).toLocaleString('vi-VN')}</strong></div><div className="rounded-control bg-surface-container-low p-3"><span className="text-caption text-graphite">Chưa ghép / xung đột</span><strong className="mt-1 block font-display text-xl tabular-nums text-on-surface">{isShopify && shopifyStatus ? (shopifyStatus.unmapped_count + shopifyStatus.conflict_count).toLocaleString('vi-VN') : '—'}</strong></div><div className="rounded-control bg-surface-container-low p-3"><span className="text-caption text-graphite">Listing lệch</span><strong className="mt-1 block font-display text-xl tabular-nums text-on-surface">{isShopify && shopifyStatus ? shopifyStatus.drift_count.toLocaleString('vi-VN') : '—'}</strong></div><div className="rounded-control bg-surface-container-low p-3"><span className="text-caption text-graphite">Đồng bộ xác minh gần nhất</span><strong className="mt-1 block break-words text-xs text-on-surface">{isShopify ? formatTime(shopifyStatus?.last_successful_sync) : formatTime(channel.last_sync)}</strong></div></div>
        <p className="text-xs leading-5 text-graphite">Dữ liệu tổng hợp lấy từ backend. Bảng chi tiết hiển thị theo trang và giữ riêng số có thể bán (ATS) với tồn kho gộp cũ.</p>
        <Button variant="secondary" size="sm" onClick={() => onNavigate('inventory')} className="justify-self-start">Mở đối soát tồn kho</Button>
      </Card>
    </div>

    <Card className="grid min-w-0 gap-4 p-5">
      <header className="flex flex-wrap items-end justify-between gap-2"><div><p className="font-body text-caption font-semibold uppercase tracking-[0.13em] text-graphite">Tình trạng đồng bộ</p><h2 className="mt-1 font-display text-lg font-bold text-on-surface">Bằng chứng theo nghiệp vụ</h2></div><p className="max-w-2xl text-xs leading-5 text-graphite">Kết nối shop thành công không tự xác nhận quyền hoặc operation đã hoạt động.</p></header>
      {capabilityLoading ? <LoadingState label="Đang đọc bằng chứng Shopify…" /> : null}
      {capabilityError ? <p role="status" className="rounded-control bg-surface-container-low p-3 text-sm text-graphite">Chưa đọc được capability report. Trạng thái operation được giữ là chưa kiểm chứng. {capabilityError}</p> : null}
      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-5">{capabilityGroups.map((group) => {
        const items = capabilities?.capabilities.filter((item) => (group.keys as readonly string[]).includes(item.capability_key)) ?? [];
        const state = isShopify ? summarize(items) : { label: 'Chưa kiểm chứng', tone: 'neutral' as const, detail: 'Chưa có bằng chứng operation-level cho nền tảng này.' };
        return <article key={group.id} className="grid min-w-0 content-start gap-2 rounded-control border border-outline-variant/50 p-3"><div className="flex items-center gap-2"><span className="material-symbols-outlined text-lg text-secondary" aria-hidden="true">{group.icon}</span><h3 className="font-body text-sm font-semibold text-on-surface">{group.label}</h3></div><StatusBadge tone={state.tone}>{state.label}</StatusBadge><p className="break-words text-xs leading-5 text-graphite">{state.detail}</p></article>;
      })}</div>
    </Card>

    <Card className="grid min-w-0 gap-3 p-5">
      <header className="flex flex-wrap items-center justify-between gap-2"><div><p className="font-body text-caption font-semibold uppercase tracking-[0.13em] text-graphite">Tiếp theo</p><h2 className="mt-1 font-display text-lg font-bold text-on-surface">Vấn đề cần xử lý</h2></div><StatusBadge tone={actionableIssues.length ? 'warning' : 'success'}>{actionableIssues.length ? `${actionableIssues.length} mục` : 'Không có cảnh báo đã ghi nhận'}</StatusBadge></header>
      {actionableIssues.length ? <ul className="grid gap-2">{actionableIssues.map((issue, index) => <li key={`${issue.tab}-${issue.label}-${index}`} className="flex min-w-0 flex-col justify-between gap-2 rounded-control bg-surface-container-low p-3 sm:flex-row sm:items-center"><p className="break-words text-sm text-on-surface">{issue.label}</p><Button variant="ghost" size="sm" onClick={() => onNavigate(issue.tab)} className="self-start sm:self-auto">Mở mục xử lý</Button></li>)}</ul> : <p className="text-sm text-graphite">Chưa có vấn đề nào trong dữ liệu backend hiện tại.</p>}
    </Card>
  </div>;
}

function Fact({ label, value }: { label: string; value: string }) {
  return <div className="min-w-0"><dt className="text-caption text-graphite">{label}</dt><dd className="mt-1 break-words text-sm font-medium text-on-surface">{value}</dd></div>;
}

function formatTime(value?: string): string {
  if (!value) return 'Chưa có';
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? '—' : date.toLocaleString('vi-VN', { timeZone: 'Asia/Ho_Chi_Minh', dateStyle: 'medium', timeStyle: 'short' });
}
