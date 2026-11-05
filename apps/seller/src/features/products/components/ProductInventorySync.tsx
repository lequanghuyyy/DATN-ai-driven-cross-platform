import { useCallback, useEffect, useState } from 'react';
import { getProductChannelInventory, reconcileChannelListing, resyncChannelListing, type ProductInventoryRow } from '../../../api/channel-operations';
import { ApiRequestError } from '../../../core/api-error';
import { Button } from '../../../components/ui/Button';
import { newIdempotencyKey } from '../product.write';

const problems: Record<string, string> = {
  BASELINE_REQUIRED: 'Chưa có mốc tồn Shopify đã xác minh. Chọn “Đọc và xác minh tồn” cho SKU này, rồi gửi lại.',
  ORDER_POLL_REQUIRED: 'Chưa kiểm tra xong đơn Shopify gần đây. Kiểm tra chức năng nhập đơn, đợi lần kiểm tra thành công rồi đọc tồn lại.',
  ORDER_WEBHOOKS_REQUIRED: 'Webhook nhận đơn Shopify chưa được xác minh. Cấu hình orders/create và orders/cancelled trong Cài đặt kênh.',
  ORDER_WEBHOOKS_PCD_REQUIRED: 'Shopify chưa duyệt quyền dữ liệu khách hàng được bảo vệ (Protected Customer Data) nên chưa tạo được webhook đơn hàng. Bật quyền này trong Shopify Partner/Dev Dashboard rồi bấm “Kiểm tra kết nối”.',
  ORDER_EVENT_PENDING: 'Hoãn tăng tồn bán được: đơn Shopify liên quan chưa được nhập và hạch toán đủ dòng trong Core. Trạng thái đóng gói/giao hàng không quyết định bước này.',
  ORDER_SCOPE_UNKNOWN: 'Hoãn tăng tồn bán được: biên nhận đơn Shopify chưa đủ dòng hàng hoặc mapping tin cậy. Kiểm tra nhập đơn và ghép SKU; chưa thể xác định SKU này độc lập.',
  BASELINE_STALE: 'SKU hoặc tồn Core đã đổi trong lúc đọc. Làm mới rồi đọc lại.',
  READ_ORDERS_SCOPE_REQUIRED: 'Ứng dụng Shopify thiếu quyền đọc đơn hàng (read_orders). Cấp quyền và kết nối lại.',
  WRITE_INVENTORY_SCOPE_REQUIRED: 'Ứng dụng Shopify thiếu quyền ghi tồn (write_inventory). Cấp quyền và kết nối lại.',
  UNPROCESSED_ORDER: 'Shopify đã giảm tồn nhưng đơn tương ứng chưa vào Core. Xử lý đơn trước khi tăng tồn.',
  REMOTE_RESERVED: 'Hoãn tăng tồn: Shopify đang giữ tồn của biến thể này, có thể từ Draft Order đặt giữ tồn. Kiểm tra khoản giữ tồn trên Shopify; chưa nhập draft thành đơn bán trong Core.',
  MAPPING_INVALID: 'SKU, theo dõi tồn hoặc địa điểm Shopify chưa khớp. Kiểm tra liên kết SKU.',
  ALLOCATION_INVALID: 'Phân bổ tồn hoặc phiên bản Core đã đổi. Làm mới rồi gửi lại.',
  WRITE_DISABLED: 'Chức năng ghi tồn Shopify đang tắt trong cấu hình máy chủ.',
  CHANNEL_UNAVAILABLE: 'Kênh Shopify chưa kết nối hoặc đang không khả dụng.',
  REMOTE_READ_FAILED: 'Không đọc được tồn Shopify. Kiểm tra kết nối rồi thử lại.',
};

function requestProblem(cause: unknown): string {
  if (cause instanceof ApiRequestError) {
    if (cause.code === 'INVENTORY_RESYNC_CONFLICT') return 'SKU đang có job hoặc vừa được gửi. Đợi tiến trình kết thúc rồi thử lại.';
    if (cause.code === 'INVENTORY_RESYNC_UNAVAILABLE') return 'Chức năng ghi tồn chưa bật hoặc kết nối Shopify chưa sẵn sàng.';
    if (cause.code === 'LISTING_NOT_FOUND') return 'Liên kết SKU không còn hợp lệ. Làm mới và kiểm tra ghép SKU.';
    if (cause.code === 'FORBIDDEN') return 'Cần quyền quản trị để gửi tồn.';
  }
  return 'Không thể xếp job đồng bộ. Kiểm tra kết nối rồi thử lại.';
}

function auditProblem(cause: unknown): string {
  if (cause instanceof ApiRequestError) {
    if (cause.code === 'LISTING_NOT_FOUND') return 'Không tìm thấy liên kết SKU. Kiểm tra ghép SKU rồi thử lại.';
    if (cause.code === 'INVENTORY_RECONCILIATION_UNAVAILABLE') return 'Bộ đọc tồn Shopify chưa sẵn sàng. Kiểm tra kết nối kênh.';
    if (cause.code === 'FORBIDDEN') return 'Tài khoản không có quyền đọc tồn kênh.';
  }
  return 'Không đọc được tồn Shopify. Kiểm tra kết nối, ghép SKU và quyền đọc tồn rồi thử lại.';
}

function rowStatus(row: ProductInventoryRow): string {
  if (['queued', 'running', 'failed'].includes(row.latest_job_status ?? '') && row.latest_sync_job_id !== row.latest_job_id) return 'Đang xử lý yêu cầu mới; chưa xác nhận Shopify đã nhận.';
  if (row.latest_sync_error_code === 'BASELINE_REQUIRED' && row.has_baseline) return 'Đã có mốc tồn; gửi lại để tiếp tục.';
  if (row.latest_sync_error_code === 'ORDER_EVENT_PENDING' || row.latest_sync_error_code === 'ORDER_SCOPE_UNKNOWN') {
    const order = row.blocking_order_reference ? ` (${row.blocking_order_reference})` : '';
    return `${problems[row.latest_sync_error_code]}${order}`;
  }
  if (row.latest_sync_error_code) return problems[row.latest_sync_error_code] ?? `Lần gửi chưa hoàn tất (${row.latest_sync_error_code}). Xem Tồn kho của kênh để kiểm tra.`;
  if (['queued', 'running', 'failed'].includes(row.latest_job_status ?? '')) return 'Đang xử lý; chưa xác nhận Shopify đã nhận.';
  if (row.latest_job_status === 'succeeded' && row.latest_sync_status === 'VERIFIED') return 'Đã gửi và đọc lại từ Shopify.';
  if (row.latest_job_status === 'superseded') return 'Tồn Core đã đổi; làm mới rồi gửi lại.';
  if (row.ready && !row.has_baseline) return 'Cần đọc mốc tồn Shopify trước khi tăng tồn. Nút gửi sẽ kiểm tra bước này.';
  return row.ready ? 'Sẵn sàng gửi.' : 'Cần ghép SKU, bật theo dõi tồn và kết nối kênh.';
}

export function ProductInventorySync({ channelId, productId, canWrite }: { channelId: string; productId: string; canWrite: boolean }) {
  const [rows, setRows] = useState<ProductInventoryRow[]>([]);
  const [loading, setLoading] = useState(true);
  const [sending, setSending] = useState(false);
  const [auditing, setAuditing] = useState('');
  const [message, setMessage] = useState('');
  const [error, setError] = useState('');
  const refresh = useCallback(async (signal?: AbortSignal, quiet = false) => {
    if (!quiet) setLoading(true);
    if (!quiet) setError('');
    try { const next = await getProductChannelInventory(channelId, productId, signal); if (!signal?.aborted) setRows(next); return next; }
    catch { if (!signal?.aborted) setError('Không thể tải trạng thái tồn theo SKU. Hãy thử làm mới.'); }
    finally { if (!signal?.aborted && !quiet) setLoading(false); }
  }, [channelId, productId]);
  useEffect(() => { const controller = new AbortController(); void refresh(controller.signal); return () => controller.abort(); }, [refresh]);
  useEffect(() => {
    if (!rows.some((row) => ['queued', 'running', 'failed'].includes(row.latest_job_status ?? ''))) return;
    const timer = window.setInterval(() => void refresh(undefined, true), 3000);
    return () => window.clearInterval(timer);
  }, [refresh, rows]);

  const audit = async (row: ProductInventoryRow) => {
    setAuditing(row.listing_id); setMessage(''); setError('');
    try {
      const result = await reconcileChannelListing(channelId, row.listing_id);
      const updated = await refresh(undefined, true);
      const baselineSaved = updated?.find((item) => item.listing_id === row.listing_id)?.has_baseline;
      setMessage(result.error_code ? `${row.sku}: ${problems[result.error_code] ?? result.error_code}`
        : baselineSaved ? `${row.sku}: Đã đọc tồn Shopify (${result.remote_quantity ?? 'không rõ'}) và ghi mốc xác minh. Bây giờ có thể gửi tồn.`
          : `${row.sku}: Chưa ghi được mốc tồn. Kiểm tra kết nối, đơn hàng và ghép SKU rồi đọc lại.`);
    } catch (cause) { setError(`${row.sku}: ${auditProblem(cause)}`); }
    finally { setAuditing(''); }
  };
  const send = async () => {
    if (!canWrite || sending) return;
    setSending(true); setMessage(''); setError('');
    const queued: string[] = [];
    const failures: string[] = [];
    for (const row of rows.filter((item) => item.ready)) {
      let checkingBaseline = !row.has_baseline;
      try {
        if (!row.has_baseline) {
          const baseline = await reconcileChannelListing(channelId, row.listing_id);
          if (baseline.error_code) {
            failures.push(`${row.sku}: ${problems[baseline.error_code] ?? baseline.error_code}`);
            continue;
          }
          const updated = await refresh(undefined, true);
          if (!updated?.find((item) => item.listing_id === row.listing_id)?.has_baseline) {
            failures.push(`${row.sku}: Chưa ghi được mốc tồn Shopify. Kiểm tra kết nối và trạng thái nhập đơn rồi thử lại.`);
            continue;
          }
        }
        checkingBaseline = false;
        await resyncChannelListing(channelId, row.listing_id, newIdempotencyKey('product-inventory'));
        queued.push(row.sku);
      }
      catch (cause) { failures.push(`${row.sku}: ${checkingBaseline ? auditProblem(cause) : requestProblem(cause)}`); }
    }
    setMessage(queued.length ? `${queued.join(', ')}: đã nhận yêu cầu. Đang chờ Shopify xử lý và đọc lại; xem trạng thái từng SKU bên dưới.` : '');
    setError(failures.join(' '));
    setSending(false);
    void refresh(undefined, true);
  };
  const readyCount = rows.filter((row) => row.ready).length;
  return <section className="grid gap-3 rounded-lg border border-sandstone bg-pure-white p-4" aria-label="Tồn kho từng SKU trên Shopify">
    <div className="flex flex-wrap items-start justify-between gap-3"><div><h4 className="text-sm font-semibold text-on-surface">Số lượng theo từng SKU</h4><p className="mt-1 text-xs leading-5 text-graphite">Core có thể bán = trong kho − đang giữ − tồn an toàn. Mục tiêu Shopify là phần được phân cho kênh này; Shopify báo là số đã đọc lại từ Shopify.</p></div><Button size="sm" variant="ghost" disabled={loading || sending} onClick={() => void refresh()}>Làm mới</Button></div>
    {loading ? <p role="status" className="text-sm text-graphite">Đang tải tồn kho…</p> : null}
    {error ? <p role="alert" className="text-xs leading-5 text-error">{error}</p> : null}
    {!loading ? <div className="overflow-x-auto"><table className="w-full min-w-[760px] text-left text-xs"><thead><tr className="border-b border-outline-variant text-graphite"><th className="py-2">SKU</th><th className="py-2 text-right">Core có thể bán</th><th className="py-2 text-right">Mục tiêu Shopify</th><th className="py-2 text-right">Shopify báo</th><th className="py-2">Trạng thái và cách xử lý</th><th className="py-2 text-right">Thao tác</th></tr></thead><tbody>{rows.map((row) => <tr key={row.sku} className="border-b border-outline-variant/50"><th className="py-2 font-mono font-medium">{row.sku}</th><td className="py-2 text-right tabular-nums">{row.available_to_sell.toLocaleString('vi-VN')}</td><td className="py-2 text-right tabular-nums">{row.target_quantity ?? 'Chưa tính'}</td><td className="py-2 text-right tabular-nums">{row.reported_quantity ?? 'Chưa đọc'}</td><td className="max-w-[300px] px-3 py-2 leading-5">{rowStatus(row)}</td><td className="py-2 text-right"><Button size="sm" variant="ghost" loading={auditing === row.listing_id} disabled={!row.listing_id || Boolean(auditing) || sending} onClick={() => void audit(row)}>Đọc và xác minh tồn</Button></td></tr>)}</tbody></table></div> : null}
    {!loading && rows.length === 0 ? <p className="text-xs text-graphite">Sản phẩm chưa có SKU.</p> : null}
    {message ? <p role="status" className="text-xs leading-5 text-on-surface">{message}</p> : null}
    <div className="flex flex-wrap items-center justify-between gap-2"><p className="text-xs text-graphite">{readyCount}/{rows.length} SKU đã ghép và bật theo dõi tồn. Kết quả chỉ hoàn tất sau khi Shopify được đọc lại.</p><Button size="sm" loading={sending} disabled={!canWrite || loading || readyCount === 0 || sending || Boolean(auditing)} onClick={() => void send()}>Gửi tồn từng SKU lên Shopify</Button></div>
  </section>;
}
