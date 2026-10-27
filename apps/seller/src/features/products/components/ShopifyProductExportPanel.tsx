import { useEffect, useState } from 'react';
import { getShopifyStatus, pushShopifyProduct, type ShopifyStatus } from '../../../api/shopify';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import type { ProductApiDetail } from '../product.detail.api';

export function ShopifyProductExportPanel({ product }: { product: ProductApiDetail }) {
  const [status, setStatus] = useState<ShopifyStatus | null>(null);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [message, setMessage] = useState<string | null>(null);

  useEffect(() => {
    const controller = new AbortController();
    void getShopifyStatus(controller.signal).then(setStatus).catch((cause: unknown) => {
      if (!controller.signal.aborted) setError(cause instanceof Error ? cause.message : 'Không đọc được trạng thái Shopify.');
    }).finally(() => {
      if (!controller.signal.aborted) setLoading(false);
    });
    return () => controller.abort();
  }, []);

  const localReady = product.currency === 'VND' && product.status !== 'archived' && product.variants.length > 0 &&
    product.variants.every((variant) => variant.priceMinor !== null);
  const blockedReason = !localReady ? 'Sản phẩm cần có biến thể, giá cho từng biến thể và không ở trạng thái lưu trữ.'
    : loading ? 'Đang kiểm tra kết nối Shopify.'
      : error ? 'Không xác minh được kết nối Shopify.'
        : !status?.enabled ? 'Shopify chưa được bật trong cấu hình backend.'
          : !status.connected ? 'Hãy xác minh Dev Store trước khi xuất sản phẩm.'
            : !status.currency_compatible ? 'Đổi tiền tệ Shopify sang VND rồi kiểm tra kết nối lại.'
              : !status.product_write_enabled ? 'Xuất sản phẩm đang bị khóa trong cấu hình backend.'
                : null;

  const push = async () => {
    if (busy || blockedReason) return;
    setBusy(true);
    setError(null);
    setMessage(null);
    try {
      const result = await pushShopifyProduct(product.id);
      setMessage(`Đã đồng bộ “${result.title}” (${result.variant_count} biến thể) lên Shopify ở trạng thái bản nháp.`);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Shopify từ chối đồng bộ sản phẩm.');
    } finally {
      setBusy(false);
    }
  };

  return (
    <Card className="grid gap-3 p-5" aria-label="Đồng bộ sản phẩm lên Shopify">
      <div>
        <h2 className="font-display text-base font-bold text-on-surface">Đồng bộ lên Shopify</h2>
        <p className="mt-1 font-body text-caption leading-5 text-graphite">
          Dữ liệu Core là chuẩn: giá và toàn bộ biến thể của sản phẩm Shopify này sẽ khớp với Core. Sản phẩm ở dạng bản nháp; thao tác không ghi tồn kho hay đơn hàng.
        </p>
      </div>
      {error ? <p role="alert" className="rounded-control bg-red-50 px-3 py-2 font-body text-caption text-red-800">{error}</p> : null}
      {message ? <p role="status" className="rounded-control bg-emerald-50 px-3 py-2 font-body text-caption text-emerald-800">{message}</p> : null}
      {blockedReason ? <p className="font-body text-caption text-graphite">{blockedReason}</p> : null}
      <div>
        <Button size="sm" loading={busy} disabled={loading || blockedReason !== null} onClick={() => void push()}>
          Đồng bộ sản phẩm này
        </Button>
      </div>
    </Card>
  );
}
