import { useEffect, useId, useState } from 'react';
import { getProduct } from '../../../api/products';
import { Button } from '../../../components/ui/Button';
import { toProductApiDetail, type ProductApiVariant } from '../product.detail.api';

type StockSummary = { policy_type: string; default_shared?: boolean; available_online?: number };

export function publicationPolicyLabel(policy: string, first = false) {
  if (policy === 'shared') return first ? 'Tồn chung · mặc định lần đầu' : 'Tồn chung';
  if (policy === 'weighted') return 'Chia riêng theo tỷ trọng';
  if (policy === 'equal') return 'Chia riêng đều';
  return 'Giữ chính sách hiện tại';
}

export function PublicationStockGuidance({ allocations }: { allocations: StockSummary[] }) {
  const shared = allocations.some((item) => item.policy_type === 'shared');
  return <div className="grid gap-1 text-xs leading-5 text-graphite">
    <p>Sau khi xác nhận đăng bán, OctoFlow tự phân bổ, gửi và kiểm tra lại tồn trên các kênh đủ điều kiện ghi. Tồn online đã trừ giữ chỗ, tồn an toàn, phần dành riêng cho POS và phần giữ lại online.</p>
    {shared && <p className="font-medium text-badge-blocked-text">Tồn chung hiển thị cùng một lượng trên mỗi kênh. Không cộng các số này lại. Đơn đến cùng lúc có thể bán trùng trước khi đồng bộ xong.</p>}
    {allocations.some((item) => item.default_shared) && <p>SKU mới dùng tồn chung kể cả khi AI chưa đủ lịch sử để đề xuất.</p>}
  </div>;
}

export function PublicationStockSummary({ allocation }: { allocation: StockSummary }) {
  const quantity = allocation.available_online;
  return <span className="flex flex-wrap items-baseline gap-x-2 text-xs leading-5 text-graphite">
    <strong className="text-on-surface">{publicationPolicyLabel(allocation.policy_type, allocation.default_shared)}</strong>
    {quantity !== undefined && <span className="tabular-nums">{quantity} {allocation.policy_type === 'shared' ? 'mỗi kênh' : 'khả dụng online'}</span>}
    {quantity === 0 && <strong className="text-badge-blocked-text">Chưa có hàng online</strong>}
    {quantity === 1 && <strong className="text-badge-blocked-text">Chỉ còn 1 sản phẩm</strong>}
  </span>;
}

const pageSize = 5;
const formatQuantity = new Intl.NumberFormat('vi-VN');
const stockColumns = 'items-center gap-x-3 px-4 @min-[38rem]:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_minmax(10rem,0.75fr)] @min-[38rem]:px-5';

export function PublicationStockNotice({ variants }: { variants: ProductApiVariant[] }) {
  const [page, setPage] = useState(1);
  const [expanded, setExpanded] = useState(false);
  const helpId = useId();
  const rows = variants.filter((item): item is ProductApiVariant & { availableOnline: number } =>
    item.isActive && typeof item.availableOnline === 'number');
  if (!rows.length) return null;

  const pages = Math.ceil(rows.length / pageSize);
  const current = Math.min(page, pages);
  const start = (current - 1) * pageSize;
  const shared = rows.some((row) => row.publicationShared);
  const first = rows.some((row) => row.defaultShared);
  const low = rows.filter((row) => row.availableOnline <= 1).length;

  return <section aria-label="Tồn dự kiến khi đăng bán" className="@container min-w-0 rounded-xl border border-outline-variant bg-surface font-body text-on-surface">
    <header className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 px-4 py-3 @min-[38rem]:px-5">
      <div className="flex min-w-0 items-center gap-2.5">
        <span className="grid size-9 shrink-0 place-items-center rounded-lg bg-channel-paper text-channel-accent-ink">
          <svg aria-hidden="true" width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinejoin="round">
            <path d="m12 2 9 5v10l-9 5-9-5V7zM3 7l9 5 9-5m-9 5v10M7.5 4.5l9 5v4" />
          </svg>
        </span>
        <div className="flex flex-wrap items-baseline gap-x-2">
          <h3 className="font-display text-base font-bold leading-6">Tồn dự kiến khi đăng bán</h3>
          <span className="rounded-full bg-surface-container-low px-2 py-0.5 text-xs font-semibold text-secondary">{rows.length} SKU</span>
        </div>
      </div>
      <button type="button" aria-expanded={expanded} aria-controls={helpId} onClick={() => setExpanded(!expanded)}
        className="inline-flex min-h-10 items-center gap-1.5 rounded-control px-2 text-body-sm font-semibold text-channel-accent-ink hover:bg-channel-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-on-surface">
        Cách tính tồn
        <svg aria-hidden="true" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" className={expanded ? 'rotate-180' : ''}>
          <path d="m4 6 4 4 4-4" />
        </svg>
      </button>
    </header>
    <div id={helpId} hidden={!expanded} className="space-y-1.5 px-4 pb-4 text-body-sm text-on-surface-variant @min-[38rem]:px-5">
      <p>Tồn online đã trừ hàng giữ chỗ, tồn an toàn, phần dành riêng cho POS và phần giữ lại online.</p>
      {first && <p>SKU mới mặc định dùng tồn chung, kể cả khi AI chưa đủ lịch sử để đề xuất.</p>}
      <p>Sau khi bạn xác nhận đăng bán, OctoFlow tự phân bổ, gửi và kiểm tra lại tồn trên các kênh có quyền ghi.</p>
    </div>
    <div aria-hidden="true" className={`${stockColumns} hidden border-y border-outline-variant/60 bg-channel-paper-tint py-2 text-xs font-semibold text-secondary @min-[38rem]:grid`}>
      <span>Mã SKU</span><span>Cách phân bổ</span><span className="text-right">Số lượng dự kiến</span>
    </div>
    <ul className="divide-y divide-outline-variant/50 border-t border-outline-variant/60 @min-[38rem]:border-t-0">
      {rows.slice(start, start + pageSize).map((row) => {
        const quantity = row.availableOnline;
        const unit = row.publicationShared ? 'mỗi kênh' : 'khả dụng online';
        return <li key={row.id} className={`${stockColumns} grid grid-cols-[minmax(0,1fr)_fit-content(43%)] gap-y-1 py-3`}>
          <strong className="font-mono text-body-sm font-semibold [overflow-wrap:anywhere]">{row.sku}</strong>
          <div className="col-start-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-body-sm @min-[38rem]:col-start-2">
            <span className="inline-flex items-center gap-1.5 font-medium">
              <svg aria-hidden="true" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" className="shrink-0 text-channel-accent-ink">
                {row.publicationShared
                  ? <path d="M6 1.5h4v4H6zM8 5.5v3m-5 2V8.5h10v2m-12 0h4v4H1zm10 0h4v4h-4z" />
                  : <path d="M2 2h12v12H2zM8 2v12M2 8h6" />}
              </svg>
              {row.publicationShared ? 'Tồn chung' : 'Giữ chính sách hiện tại'}
            </span>
            {!!row.posRemaining && <span className="text-xs text-secondary">Dành cho POS {row.posRemaining}</span>}
            {row.defaultShared && <span className="rounded bg-surface-container-low px-1.5 py-0.5 text-xs text-secondary">Mặc định lần đầu</span>}
          </div>
          <div className="col-start-2 row-span-2 row-start-1 min-w-0 text-right @min-[38rem]:col-start-3 @min-[38rem]:row-span-1">
            <div className="flex flex-col items-end gap-x-2 @min-[38rem]:flex-row @min-[38rem]:flex-wrap @min-[38rem]:items-baseline @min-[38rem]:justify-end">
              <strong className={`font-display text-xl font-extrabold leading-6 tabular-nums [overflow-wrap:anywhere] ${quantity === 0 ? 'text-error' : quantity === 1 ? 'text-badge-blocked-text' : 'text-on-surface'}`}>{formatQuantity.format(quantity)}</strong>
              <span className="text-xs text-graphite"> {unit}</span>
            </div>
          </div>
          {quantity <= 1 && <span className={`col-span-full text-xs font-medium @min-[38rem]:text-right ${quantity === 0 ? 'text-error' : 'text-badge-blocked-text'}`}>
            {quantity === 0 ? 'Chưa có hàng online' : 'Chỉ còn 1 sản phẩm'}
          </span>}
        </li>;
      })}
    </ul>
    {pages > 1 && <nav aria-label="Trang tồn dự kiến" className="flex flex-wrap items-center justify-between gap-2 border-t border-outline-variant/60 px-4 py-2 @min-[38rem]:px-5">
      <p role="status" className="flex flex-wrap gap-x-3 text-xs text-secondary">
        <span>Trang {current} / {pages}</span>
        {low > 0 && <span className="text-badge-blocked-text">{low} SKU còn tối đa 1 sản phẩm online</span>}
      </p>
      <div className="ml-auto flex gap-2">
        <Button size="sm" variant="secondary" className="min-h-10" aria-label="Trang trước" disabled={current === 1} onClick={() => setPage(current - 1)}>Trước</Button>
        <Button size="sm" variant="secondary" className="min-h-10" aria-label="Trang sau" disabled={current === pages} onClick={() => setPage(current + 1)}>Sau</Button>
      </div>
    </nav>}
    {shared && <div className="flex items-start gap-2 rounded-b-xl border-t border-outline-variant/50 bg-channel-paper px-4 py-3 text-body-sm text-badge-blocked-text @min-[38rem]:px-5">
      <svg aria-hidden="true" width="18" height="18" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" className="mt-px shrink-0">
        <circle cx="10" cy="10" r="8" /><path d="M10 6v5m0 3h.01" />
      </svg>
      <p><strong>Không cộng dồn tồn chung.</strong> Các kênh cùng bán từ một nguồn hàng. Đơn đến cùng lúc có thể bán trùng trước khi đồng bộ xong.</p>
    </div>}
  </section>;
}

// Single-channel actions can open from the channel drawer without a product page.
// Read the latest stock when the user reaches confirmation, not when the drawer opens.
export function PublicationStockPreview({ productId, channelId }: { productId: string; channelId?: string }) {
  const [snapshot, setSnapshot] = useState<{ id: string; variants?: ProductApiVariant[] }>();
  useEffect(() => {
    const controller = new AbortController();
    void getProduct(productId, controller.signal).then((raw) => {
      if (!controller.signal.aborted) setSnapshot({ id: productId, variants: toProductApiDetail(raw).variants });
    }).catch(() => {
      if (!controller.signal.aborted) setSnapshot({ id: productId });
    });
    return () => controller.abort();
  }, [productId]);
  if (snapshot?.id !== productId) return <p role="status">Đang kiểm tra tồn dự kiến…</p>;
  if (!snapshot.variants) return <p role="alert">Chưa tải được tồn dự kiến. Hãy mở lại xác nhận để kiểm tra số lượng.</p>;
  return <PublicationStockNotice key={productId} variants={snapshot.variants.filter(v => !channelId || !v.excludedChannels?.includes(channelId))} />;
}
