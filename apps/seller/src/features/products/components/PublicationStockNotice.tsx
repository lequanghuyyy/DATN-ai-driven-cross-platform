import { useEffect, useState } from 'react';
import { getProduct } from '../../../api/products';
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

export function PublicationStockNotice({ variants }: { variants: ProductApiVariant[] }) {
  const rows = variants.filter((item) => item.isActive && item.availableOnline !== undefined).map((item) => ({
    id: item.id, sku: item.sku, default_shared: item.defaultShared,
    policy_type: item.publicationShared ? 'shared' : 'split', available_online: item.availableOnline,
  }));
  if (!rows.length) return null;
  return <section aria-label="Tồn dự kiến khi đăng bán" className="grid min-w-0 gap-3 rounded-lg border border-outline-variant bg-cream-paper p-4">
    <h4 className="font-display text-sm font-bold text-on-surface">Tồn dự kiến khi đăng bán</h4>
    <ul className="grid max-h-52 gap-2 overflow-auto">
      {rows.map((row) => <li key={row.id} className="flex flex-wrap items-baseline justify-between gap-x-3 rounded-md bg-pure-white px-3 py-2">
        <strong className="break-all font-mono text-xs text-on-surface">{row.sku}</strong>
        <PublicationStockSummary allocation={row} />
      </li>)}
    </ul>
    <PublicationStockGuidance allocations={rows} />
  </section>;
}

// Single-channel actions can open from the channel drawer without a product page.
// Read the latest stock when the user reaches confirmation, not when the drawer opens.
export function PublicationStockPreview({ productId }: { productId: string }) {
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
  return <PublicationStockNotice variants={snapshot.variants} />;
}
