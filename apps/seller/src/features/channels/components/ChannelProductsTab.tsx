import { useMemo, useState } from 'react';
import type { ChannelMapping, ChannelMappingIssue } from '../../../api/channels';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import { Input } from '../../../components/ui/Input';
import { Select } from '../../../components/ui/Select';
import { EmptyState, ErrorState, LoadingState } from '../../../components/common/ScreenState';
import { StatusBadge } from '../../../components/common/StatusBadge';
import type { Channel } from '../../../api/channels';
import { ShopifyCanonicalSkuPanel } from './ShopifyCanonicalSkuPanel';
import { ShopifyMappingImportAction } from './ShopifyMappingImportAction';
import { EbayInventoryItemsPanel } from './EbayInventoryItemsPanel';
import { WooCommerceMappingPanel } from './WooCommerceMappingPanel';

type MappingFilter = 'all' | 'verified' | 'unverified' | 'conflict' | 'stale' | 'unmapped';

const unmappedIssueReasons = new Set(['missing_sku', 'core_sku_missing', 'core_sku_duplicate', 'remote_item_missing', 'offer_missing']);
const conflictIssueReasons = new Set(['duplicate_shopify_sku', 'duplicate_shopify_variant_id', 'duplicate_ebay_sku', 'mapping_conflict', 'inventory_item_missing', 'inventory_not_tracked', 'location_missing', 'product_not_active', 'core_product_not_active', 'invalid_external_id', 'marketplace_mismatch', 'invalid_sku']);

const mappingStates: Record<string, { label: string; tone: 'success' | 'neutral' | 'warning' | 'danger' }> = {
  verified: { label: 'Đã xác minh', tone: 'success' }, unverified: { label: 'Chưa xác minh', tone: 'neutral' },
  needs_attention: { label: 'Xung đột / cần xử lý', tone: 'danger' }, stale: { label: 'Cần xác minh lại', tone: 'warning' },
};

function issueText(reason: string): string {
  const labels: Record<string, string> = {
    missing_sku: 'Shopify variant thiếu SKU', duplicate_shopify_sku: 'SKU bị trùng trên Shopify',
    core_sku_missing: 'Không tìm thấy SKU chính xác trong Core', core_sku_duplicate: 'SKU Core không duy nhất',
    inventory_not_tracked: 'Inventory tracking đang tắt', location_missing: 'Chưa có tồn tại location đã cấu hình',
    mapping_conflict: 'Mapping khác listing Shopify', stale_shopify_listing: 'Listing cũ cần xác minh lại',
    product_not_active: 'Sản phẩm Shopify chưa Active', core_product_not_active: 'Sản phẩm Core chưa hoạt động',
    invalid_sku: 'SKU eBay không hợp lệ', duplicate_ebay_sku: 'SKU bị trùng trên eBay', remote_item_missing: 'Inventory Item eBay không còn tồn tại',
    offer_missing: 'Không có Offer cho Marketplace đã cấu hình', marketplace_mismatch: 'Offer thuộc Marketplace khác',
  };
  return labels[reason] ?? reason;
}

function ProductLedger({ mappings, issues, totalCount }: { mappings: ChannelMapping[]; issues: ChannelMappingIssue[]; totalCount: number }) {
  if (mappings.length === 0 && issues.length === 0) return <EmptyState title="Chưa có mapping sản phẩm" detail="Khi có listing hoặc lỗi ghép SKU từ backend, dữ liệu sẽ xuất hiện tại đây." />;
  return <div className="grid min-w-0 gap-4">
    {mappings.length ? <Card className="min-w-0 overflow-hidden p-0">
      <header className="border-b border-outline-variant/50 px-5 py-4"><h2 className="font-display text-lg font-bold text-on-surface">Mapping sản phẩm</h2><p className="mt-1 text-caption text-graphite">Đã tải {mappings.length} dòng · {totalCount.toLocaleString('vi-VN')} SKU đã mapping trên toàn kênh</p></header>
      <div className="hidden overflow-x-auto md:block"><table className="w-full min-w-[820px] border-collapse text-left"><caption className="sr-only">Mapping SKU giữa Core và nền tảng</caption><thead><tr className="h-11 bg-surface-container-low text-caption font-semibold uppercase tracking-wider text-graphite"><th className="px-5">Canonical SKU</th><th className="px-3">SKU nền tảng</th><th className="px-3">Trạng thái</th><th className="px-3">Đăng bán</th><th className="px-3">Xác minh</th><th className="px-5">Định danh</th></tr></thead><tbody className="divide-y divide-surface-container">{mappings.map((mapping) => <tr key={mapping.id} className="text-body-sm"><td className="px-5 py-3"><code className="font-mono text-on-surface">{mapping.canonical_sku}</code><small className="mt-1 block text-caption text-graphite">Variant Core · {shortId(mapping.variant_id)}</small></td><td className="px-3 py-3"><code className="break-all font-mono text-on-surface">{mapping.external_sku}</code></td><td className="px-3 py-3"><StatusBadge tone={mappingStates[mapping.mapping_status]?.tone ?? 'neutral'}>{mappingStates[mapping.mapping_status]?.label ?? mapping.mapping_status}</StatusBadge>{mapping.issue_reason ? <p className="mt-1 max-w-56 text-caption text-error">{issueText(mapping.issue_reason)}</p> : null}</td><td className="px-3 py-3">{mapping.listed ? 'Đang đăng' : 'Chưa đăng'}</td><td className="px-3 py-3 text-caption text-graphite">{formatTime(mapping.last_verified_at)}</td><td className="px-5 py-3"><details><summary className="cursor-pointer text-xs font-semibold text-on-surface underline">Xem listing</summary><dl className="mt-2 grid max-w-64 gap-2 text-caption"><Fact label="Product ID" value={mapping.external_product_id ?? '—'} /><Fact label="Variant ID" value={mapping.external_variant_id ?? '—'} /><Fact label="Inventory Item ID" value={mapping.external_inventory_item_id ?? '—'} /></dl></details></td></tr>)}</tbody></table></div>
      <div className="grid gap-3 p-3 md:hidden">{mappings.map((mapping) => <article key={mapping.id} className="grid min-w-0 gap-3 rounded-card border border-outline-variant/50 p-4"><div className="flex min-w-0 items-start justify-between gap-2"><div className="min-w-0"><code className="break-all font-mono text-sm font-semibold text-on-surface">{mapping.canonical_sku}</code><span className="mt-1 block text-caption text-graphite">SKU Core · Variant {shortId(mapping.variant_id)}</span></div><StatusBadge tone={mappingStates[mapping.mapping_status]?.tone ?? 'neutral'}>{mappingStates[mapping.mapping_status]?.label ?? mapping.mapping_status}</StatusBadge></div><div><span className="text-caption text-graphite">SKU trên nền tảng</span><code className="mt-1 block break-all font-mono text-sm text-on-surface">{mapping.external_sku}</code></div><div className="flex flex-wrap justify-between gap-2 border-t border-outline-variant/50 pt-3 text-caption"><span>{mapping.listed ? 'Đang đăng bán' : 'Chưa đăng bán'}</span><span className="text-graphite">Xác minh {formatTime(mapping.last_verified_at)}</span></div>{mapping.issue_reason ? <p className="text-caption text-error">{issueText(mapping.issue_reason)}</p> : null}<details><summary className="cursor-pointer text-xs font-semibold underline">Định danh listing</summary><dl className="mt-2 grid gap-2 text-caption"><Fact label="Product ID" value={mapping.external_product_id ?? '—'} /><Fact label="Variant ID" value={mapping.external_variant_id ?? '—'} /><Fact label="Inventory Item ID" value={mapping.external_inventory_item_id ?? '—'} /></dl></details></article>)}</div>
    </Card> : null}
    {issues.length ? <Card className="grid min-w-0 gap-3 p-5"><header><h2 className="font-display text-lg font-bold text-on-surface">Chưa ghép hoặc cần xử lý</h2><p className="mt-1 text-caption text-graphite">{issues.length} dòng đã tải · backend ghi nhận {issues[0]?.reason ? 'lý do theo từng listing' : 'vấn đề mapping'}.</p></header><ul className="grid gap-2">{issues.map((issue) => <li key={issue.external_variant_id} className="grid min-w-0 gap-2 rounded-control bg-surface-container-low p-3 sm:grid-cols-[minmax(0,1fr)_auto] sm:items-center"><div className="min-w-0"><code className="break-all font-mono text-sm text-on-surface">{issue.sku || 'SKU trống'}</code>{issue.product_title ? <p className="mt-1 break-words text-xs text-graphite">{issue.product_title}</p> : null}<p className="mt-1 break-words text-xs text-error">{issueText(issue.reason)}</p></div><time className="text-caption text-graphite">{formatTime(issue.last_seen_at)}</time></li>)}</ul></Card> : null}
  </div>;
}

export function ChannelProductsTab({
  channel, mappings, issues, totalCount, issueCount, loading, error, loadingMore, hasMore, onLoadMore, onRefresh, canManage,
}: {
  channel: Channel; mappings: ChannelMapping[]; issues: ChannelMappingIssue[]; totalCount: number; issueCount: number;
  loading: boolean; error: unknown; loadingMore: boolean; hasMore: boolean; onLoadMore: () => void; onRefresh: () => void; canManage: boolean;
}) {
  const [query, setQuery] = useState('');
  const [filter, setFilter] = useState<MappingFilter>('all');
  const filtered = useMemo(() => {
    const needle = query.trim().toLocaleLowerCase('vi');
    return mappings.filter((mapping) => {
      const matchesQuery = !needle || [mapping.canonical_sku, mapping.external_sku, mapping.external_product_id ?? '', mapping.external_variant_id ?? ''].some((value) => value.toLocaleLowerCase('vi').includes(needle));
      const matchesFilter = filter === 'all' || (filter === 'conflict' ? mapping.mapping_status === 'needs_attention' : mapping.mapping_status === filter);
      return matchesQuery && matchesFilter;
    });
  }, [filter, mappings, query]);
  const filteredIssues = useMemo(() => {
    const needle = query.trim().toLocaleLowerCase('vi');
    const visibleIssues = issues.filter((issue) => filter === 'all'
      || (filter === 'unmapped' && unmappedIssueReasons.has(issue.reason))
      || (filter === 'conflict' && conflictIssueReasons.has(issue.reason))
      || (filter === 'stale' && issue.reason === 'stale_shopify_listing'));
    return visibleIssues.filter((issue) => !needle || [issue.sku ?? '', issue.product_title ?? '', issue.reason, issue.external_product_id, issue.external_variant_id].some((value) => value.toLocaleLowerCase('vi').includes(needle)));
  }, [filter, issues, query]);

  return <div className="grid min-w-0 gap-4">
    {channel.code === 'shopify' ? <ShopifyMappingImportAction channelId={channel.id} canManage={canManage} onImported={onRefresh} /> : null}
    {channel.code === 'shopify' ? <ShopifyCanonicalSkuPanel channelId={channel.id} /> : null}
    {channel.code === 'ebay' ? <EbayInventoryItemsPanel channel={channel} mappings={mappings} onImported={onRefresh} mappingEnabled={canManage} /> : null}
    {channel.code === 'woocommerce' ? <WooCommerceMappingPanel canManage={canManage} onUpdated={onRefresh} /> : null}
    <Card className="grid min-w-0 gap-3 p-4 sm:grid-cols-[minmax(14rem,1fr)_minmax(12rem,0.55fr)] sm:items-end"><Input label="Tìm theo SKU hoặc listing" value={query} onChange={(event) => setQuery(event.target.value)} placeholder="Canonical SKU, SKU nền tảng, ID…" /><Select label="Trạng thái mapping" value={filter} onChange={(event) => setFilter(event.target.value as MappingFilter)}><option value="all">Tất cả trạng thái</option><option value="verified">Đã xác minh</option><option value="unverified">Chưa xác minh</option><option value="conflict">Xung đột / cần xử lý</option><option value="stale">Cần xác minh lại</option><option value="unmapped">Chưa ghép</option></Select><p className="text-caption text-graphite sm:col-span-2">Tìm kiếm áp dụng cho dữ liệu đã tải. Tải thêm để mở rộng phạm vi; API hiện không cung cấp bộ lọc server-side cho mapping.</p></Card>
    {loading ? <LoadingState label="Đang tải mapping sản phẩm…" /> : null}
    {!loading && error ? <ErrorState error={error} retry={onRefresh} /> : null}
    {!loading && !error && filtered.length === 0 && filteredIssues.length === 0 && (query.trim() || filter !== 'all')
      ? <EmptyState title="Không tìm thấy mapping phù hợp" detail="Thử đổi từ khóa hoặc trạng thái, hoặc tải thêm dữ liệu để mở rộng phạm vi tìm kiếm." />
      : null}
    {!loading && !error && (filtered.length > 0 || filteredIssues.length > 0 || (!query.trim() && filter === 'all')) ? <ProductLedger mappings={filtered} issues={filteredIssues} totalCount={totalCount} /> : null}
    {!loading && issueCount > issues.length ? <p className="text-caption text-graphite">Đã tải {issues.length} trên {issueCount} mục chưa ghép hoặc cần xử lý.</p> : null}
    {hasMore ? <div className="flex justify-center"><Button variant="secondary" loading={loadingMore} onClick={onLoadMore}>Tải thêm mapping</Button></div> : null}
  </div>;
}

function Fact({ label, value }: { label: string; value: string }) {
  return <div className="min-w-0"><dt className="text-graphite">{label}</dt><dd className="mt-0.5 break-all font-mono text-on-surface">{value}</dd></div>;
}

function shortId(value: string): string { return value.length > 20 ? `${value.slice(0, 9)}…${value.slice(-6)}` : value; }
function formatTime(value?: string): string {
  if (!value) return 'Chưa có';
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? '—' : date.toLocaleString('vi-VN', { timeZone: 'Asia/Ho_Chi_Minh', dateStyle: 'medium', timeStyle: 'short' });
}
