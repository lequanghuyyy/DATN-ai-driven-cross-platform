import { useCallback, useEffect, useState } from 'react';
import { getProductChannelInventory, reconcileChannelListing, resyncChannelListing, type ProductInventoryRow } from '../../../api/channel-operations';
import { ApiRequestError } from '../../../core/api-error';
import { Button } from '../../../components/ui/Button';
import { Modal } from '../../../components/ui/Modal';
import { newIdempotencyKey } from '../product.write';

const problems = (channelName: string): Record<string, string> => {
  const shopify = channelName === 'Shopify';
  return {
  BASELINE_REQUIRED: `Chưa có mốc tồn ${channelName} đã xác minh. Chọn “Đọc và xác minh tồn” cho SKU này, rồi gửi lại.`,
  ORDER_POLL_REQUIRED: shopify ? 'Chưa kiểm tra xong đơn Shopify gần đây. Kiểm tra chức năng nhập đơn, đợi lần kiểm tra thành công rồi đọc tồn lại.' : `Chưa nhập xong các đơn ${channelName} gần đây. Chờ đồng bộ đơn hàng rồi đọc tồn lại.`,
  ORDER_WEBHOOKS_REQUIRED: shopify ? 'Webhook nhận đơn Shopify chưa được xác minh. Cấu hình orders/create và orders/cancelled trong Cài đặt kênh.' : `Chưa xác minh được thông báo đơn hàng từ ${channelName}. Kiểm tra cấu hình nhập đơn hàng.`,
  ORDER_WEBHOOKS_PCD_REQUIRED: 'Shopify chưa duyệt quyền dữ liệu khách hàng được bảo vệ (Protected Customer Data) nên chưa tạo được webhook đơn hàng. Bật quyền này trong Shopify Partner/Dev Dashboard rồi bấm “Kiểm tra kết nối”.',
  ORDER_EVENT_PENDING: `Hoãn tăng tồn bán được: đơn ${channelName} liên quan chưa được nhập và hạch toán đủ dòng trong Core. Trạng thái đóng gói/giao hàng không quyết định bước này.`,
  ORDER_SCOPE_UNKNOWN: shopify ? 'Hoãn tăng tồn bán được: biên nhận đơn Shopify chưa đủ dòng hàng hoặc mapping tin cậy. Kiểm tra nhập đơn và ghép SKU; chưa thể xác định SKU này độc lập.' : `Hoãn tăng tồn bán được: chưa đối chiếu đủ dòng hàng của đơn ${channelName}. Kiểm tra nhập đơn và ghép SKU trước khi gửi tồn.`,
  BASELINE_STALE: 'SKU hoặc tồn Core đã đổi trong lúc đọc. Làm mới rồi đọc lại.',
  READ_ORDERS_SCOPE_REQUIRED: shopify ? 'Ứng dụng Shopify thiếu quyền đọc đơn hàng (read_orders). Cấp quyền và kết nối lại.' : `Kết nối ${channelName} chưa cấp đủ quyền đọc đơn hàng. Kiểm tra quyền rồi kết nối lại.`,
  WRITE_INVENTORY_SCOPE_REQUIRED: shopify ? 'Ứng dụng Shopify thiếu quyền ghi tồn (write_inventory). Cấp quyền và kết nối lại.' : `Kết nối ${channelName} chưa cấp đủ quyền cập nhật tồn kho. Kiểm tra quyền rồi kết nối lại.`,
  UNPROCESSED_ORDER: `Đơn ${channelName} chưa được nhập vào Core. Xử lý đơn trước khi tăng tồn.`,
  REMOTE_RESERVED: shopify ? 'Hoãn tăng tồn: Shopify đang giữ tồn của biến thể này, có thể từ Draft Order đặt giữ tồn. Kiểm tra khoản giữ tồn trên Shopify; chưa nhập draft thành đơn bán trong Core.' : `Tồn ${channelName} đang được giữ cho đơn hàng. Kiểm tra lượng giữ trước khi tăng tồn.`,
  MAPPING_INVALID: shopify ? 'SKU, theo dõi tồn hoặc địa điểm Shopify chưa khớp. Kiểm tra liên kết SKU.' : `SKU, theo dõi tồn hoặc vị trí hàng trên ${channelName} chưa khớp. Kiểm tra liên kết SKU.`,
  ALLOCATION_INVALID: 'Phân bổ tồn hoặc phiên bản Core đã đổi. Làm mới rồi gửi lại.',
  WRITE_DISABLED: `Chức năng ghi tồn ${channelName} đang tắt trong cấu hình máy chủ.`,
  CHANNEL_UNAVAILABLE: `Kênh ${channelName} chưa kết nối hoặc đang không khả dụng.`,
  REMOTE_READ_FAILED: `Không đọc được tồn ${channelName}. Kiểm tra kết nối rồi thử lại.`,
  };
};

function requestProblem(cause: unknown, channelName: string): string {
  if (cause instanceof ApiRequestError) {
    if (cause.code === 'INVENTORY_RESYNC_CONFLICT') return 'Mục tiêu, phiên bản Core hoặc trạng thái SKU đã đổi; làm mới phần xem trước rồi xác nhận lại.';
    if (cause.code === 'INVENTORY_RESYNC_UNAVAILABLE') return `Chức năng ghi tồn chưa bật hoặc kết nối ${channelName} chưa sẵn sàng.`;
    if (cause.code === 'LISTING_NOT_FOUND') return 'Liên kết SKU không còn hợp lệ. Làm mới và kiểm tra ghép SKU.';
    if (cause.code === 'FORBIDDEN') return 'Cần quyền quản trị để gửi tồn.';
  }
  return 'Không thể xếp job đồng bộ. Kiểm tra kết nối rồi thử lại.';
}

function auditProblem(cause: unknown, channelName: string): string {
  if (cause instanceof ApiRequestError) {
    if (cause.code === 'LISTING_NOT_FOUND') return 'Không tìm thấy liên kết SKU. Kiểm tra ghép SKU rồi thử lại.';
    if (cause.code === 'INVENTORY_RECONCILIATION_UNAVAILABLE') return `Bộ đọc tồn ${channelName} chưa sẵn sàng. Kiểm tra kết nối kênh.`;
    if (cause.code === 'FORBIDDEN') return 'Tài khoản không có quyền đọc tồn kênh.';
  }
  return `Không đọc được tồn ${channelName}. Kiểm tra kết nối, ghép SKU và quyền đọc tồn rồi thử lại.`;
}

function rowStatus(row: ProductInventoryRow, channelName: string, requireListedForActions: boolean): string {
  const issue = problems(channelName);
  if (row.latest_job_status === 'queued') return 'Đã tiếp nhận yêu cầu; đang chờ worker.';
  if (row.latest_job_status === 'running') return 'Đang đồng bộ; chờ đọc lại từ Shopify.';
  if (row.latest_job_status === 'superseded') return 'Mục tiêu đã thay đổi; làm mới phần xem trước rồi gửi lại.';
  if (row.latest_sync_error_code === 'BASELINE_REQUIRED' && row.has_baseline) return 'Đã có mốc tồn; gửi lại để tiếp tục.';
  if (row.latest_sync_error_code === 'ORDER_EVENT_PENDING' || row.latest_sync_error_code === 'ORDER_SCOPE_UNKNOWN') {
    const order = row.blocking_order_reference ? ` (${row.blocking_order_reference})` : '';
    return `${issue[row.latest_sync_error_code]}${order}`;
  }
  if (row.latest_sync_error_code) return issue[row.latest_sync_error_code] ?? `Lần gửi chưa hoàn tất (${row.latest_sync_error_code}). Xem Tồn kho của kênh để kiểm tra.`;
  if (row.latest_job_status === 'dead' || row.latest_job_status === 'failed') return 'Đồng bộ thất bại; kiểm tra trạng thái kênh và thử lại.';
  if (row.latest_job_status === 'succeeded' && row.latest_sync_status === 'VERIFIED') return `Đã gửi và đọc lại từ ${channelName}.`;
  if (requireListedForActions && !row.listed) return 'Bản nháp chưa mở bán. Sau khi đăng bán, làm mới để đọc và đồng bộ tồn.';
  if (!row.write_enabled) return `Chức năng ghi tồn ${channelName} chưa bật; vẫn có thể xem số dự kiến.`;
  if (row.ready && !row.has_baseline) return `Cần đọc mốc tồn ${channelName} trước khi tăng tồn. Nút gửi sẽ kiểm tra bước này.`;
  return row.ready ? 'Sẵn sàng gửi.' : 'Cần ghép SKU, bật theo dõi tồn và kết nối kênh.';
}

function previewProblem(row: ProductInventoryRow): string {
  switch (row.preview_issue) {
    case 'CORE_BALANCE_MISSING': return 'Chưa có dữ liệu tồn Core hợp lệ.';
    case 'MAPPING_INVALID': return 'SKU chưa được ghép và xác minh.';
    case 'LISTING_NOT_ACTIVE': return 'Listing chưa mở bán hoặc không còn đủ điều kiện phân bổ.';
    case 'CHANNEL_UNAVAILABLE': return 'Cửa hàng Shopify chưa kết nối.';
    case 'TRACKING_NOT_READY': return 'SKU chưa bật theo dõi tồn trên Shopify.';
    case 'LOCATION_MISSING': return 'Chưa xác minh địa điểm quản lý tồn Shopify.';
    case 'LISTING_NOT_READY': return 'Theo dõi tồn, location hoặc kết nối Shopify chưa sẵn sàng.';
    case 'ALLOCATION_INVALID': return 'Cấu hình phân bổ tồn chưa hợp lệ.';
    case 'QUANTITY_BASIS_INVALID': return 'SKU chưa dùng cơ sở tồn Core có thể bán.';
    default: return 'Chưa xác định được lượng phân bổ.';
  }
}

const amount = (value: number | null | undefined, fallback: string) => value == null ? fallback : value.toLocaleString('vi-VN');

export function ProductInventorySync({ channelId, productId, canWrite, channelName = 'Shopify', requireListedForActions = false }: { channelId: string; productId: string; canWrite: boolean; channelName?: string; requireListedForActions?: boolean }) {
  const [rows, setRows] = useState<ProductInventoryRow[]>([]);
  const [loading, setLoading] = useState(true);
  const [sending, setSending] = useState(false);
  const [previewRows, setPreviewRows] = useState<ProductInventoryRow[] | null>(null);
  const [previewLoading, setPreviewLoading] = useState(false);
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
      const issue = problems(channelName);
      setMessage(result.error_code ? `${row.sku}: ${issue[result.error_code] ?? result.error_code}`
        : baselineSaved ? `${row.sku}: Đã đọc tồn ${channelName} (${result.remote_quantity ?? 'không rõ'}) và ghi mốc xác minh. Bây giờ có thể gửi tồn.`
          : `${row.sku}: Chưa ghi được mốc tồn. Kiểm tra kết nối và ghép SKU rồi đọc lại.`);
    } catch (cause) { setError(`${row.sku}: ${auditProblem(cause, channelName)}`); }
    finally { setAuditing(''); }
  };
  const openPreview = async () => {
    setPreviewLoading(true); setMessage(''); setError('');
    const latest = await refresh();
    if (latest) setPreviewRows(latest);
    setPreviewLoading(false);
  };
  const send = async (confirmedRows: ProductInventoryRow[] = rows) => {
    if (!canWrite || sending) return;
    setPreviewRows(null);
    setSending(true); setMessage(''); setError('');
    const queued: string[] = [];
    const failures: string[] = [];
    for (const row of confirmedRows.filter((item) => item.ready && item.write_enabled && (channelName !== 'Shopify' || item.preview_quantity != null))) {
      let checkingBaseline = !row.has_baseline;
      try {
        if (!row.has_baseline) {
          const baseline = await reconcileChannelListing(channelId, row.listing_id);
          if (baseline.error_code) {
            failures.push(`${row.sku}: ${problems(channelName)[baseline.error_code] ?? baseline.error_code}`);
            continue;
          }
          const updated = await refresh(undefined, true);
          if (!updated?.find((item) => item.listing_id === row.listing_id)?.has_baseline) {
            failures.push(`${row.sku}: Chưa ghi được mốc tồn ${channelName}. Kiểm tra kết nối và trạng thái nhập đơn rồi thử lại.`);
            continue;
          }
        }
        checkingBaseline = false;
        await resyncChannelListing(channelId, row.listing_id, newIdempotencyKey('product-inventory'), channelName === 'Shopify' ? { quantity: row.preview_quantity!, version: row.core_version } : undefined);
        queued.push(row.sku);
      }
      catch (cause) { failures.push(`${row.sku}: ${checkingBaseline ? auditProblem(cause, channelName) : requestProblem(cause, channelName)}`); }
    }
    setMessage(queued.length ? `${queued.join(', ')}: đã nhận yêu cầu. Đang chờ ${channelName} xử lý và đọc lại; xem trạng thái từng SKU bên dưới.` : '');
    setError(failures.join(' '));
    setSending(false);
    void refresh(undefined, true);
  };
  const readyCount = rows.filter((row) => row.ready && row.write_enabled && (channelName !== 'Shopify' || row.preview_quantity != null)).length;
  return <section className="grid gap-3 rounded-lg border border-sandstone bg-pure-white p-4" aria-label={`Tồn kho từng SKU trên ${channelName}`}>
    <div className="flex flex-wrap items-start justify-between gap-3"><div><h4 className="text-sm font-semibold text-on-surface">Số lượng theo từng SKU</h4><p className="mt-1 text-xs leading-5 text-graphite">Core có thể bán = trong kho − đang giữ − tồn an toàn. Dự kiến {channelName} được tính theo phân bổ hiện tại; mục tiêu đã ghi là kết quả từ worker.</p></div><Button size="sm" variant="ghost" disabled={loading || sending} onClick={() => void refresh()}>Làm mới</Button></div>
    {loading ? <p role="status" className="text-sm text-graphite">Đang tải tồn kho…</p> : null}
    {error ? <p role="alert" className="text-xs leading-5 text-error">{error}</p> : null}
    {!loading ? <div className="overflow-x-auto"><table className="w-full min-w-[900px] text-left text-xs"><thead><tr className="border-b border-outline-variant text-graphite"><th className="py-2">SKU</th><th className="py-2 text-right">Core có thể bán</th>{channelName === 'Shopify' ? <th className="py-2 text-right">Dự kiến Shopify</th> : null}<th className="py-2 text-right">Mục tiêu đã ghi</th><th className="py-2 text-right">{channelName} báo</th>{channelName === 'Shopify' ? <th className="py-2 text-right">Chênh lệch</th> : null}<th className="py-2">Trạng thái và cách xử lý</th><th className="py-2 text-right">Thao tác</th></tr></thead><tbody>{rows.map((row) => <tr key={row.sku} className="border-b border-outline-variant/50"><th className="py-2 font-mono font-medium">{row.sku}</th><td className="py-2 text-right tabular-nums">{amount(row.has_balance ? row.available_to_sell : null, 'Chưa có tồn')}</td>{channelName === 'Shopify' ? <td className="py-2 text-right tabular-nums">{row.preview_quantity == null ? <span title={previewProblem(row)}>{previewProblem(row)}</span> : amount(row.preview_quantity, '')}</td> : null}<td className="py-2 text-right tabular-nums">{amount(row.target_quantity, 'Chưa ghi')}</td><td className="py-2 text-right tabular-nums">{amount(row.reported_quantity, 'Chưa đọc')}{row.reported_quantity != null && row.preview_delta == null && channelName === 'Shopify' ? <span className="block text-graphite">Số đọc chưa đủ tin cậy</span> : null}</td>{channelName === 'Shopify' ? <td className="py-2 text-right tabular-nums">{row.preview_delta == null ? 'Chưa xác minh' : `${row.preview_delta > 0 ? '+' : ''}${amount(row.preview_delta, '')}`}</td> : null}<td className="max-w-[300px] px-3 py-2 leading-5">{rowStatus(row, channelName, requireListedForActions)}</td><td className="py-2 text-right"><Button size="sm" variant="ghost" loading={auditing === row.listing_id} disabled={!row.listing_id || (requireListedForActions && !row.listed) || Boolean(auditing) || sending} onClick={() => void audit(row)}>Đọc và xác minh tồn</Button></td></tr>)}</tbody></table></div> : null}
    {!loading && rows.length === 0 ? <p className="text-xs text-graphite">Sản phẩm chưa có SKU.</p> : null}
    {message ? <p role="status" className="text-xs leading-5 text-on-surface">{message}</p> : null}
    <div className="flex flex-wrap items-center justify-between gap-2"><p className="text-xs text-graphite">{readyCount}/{rows.length} SKU sẵn sàng đồng bộ tồn. Kết quả chỉ hoàn tất sau khi {channelName} được đọc lại.</p><Button size="sm" loading={sending || previewLoading} disabled={!canWrite || loading || readyCount === 0 || sending || previewLoading || Boolean(auditing)} onClick={() => void (channelName === 'Shopify' ? openPreview() : send())}>Gửi tồn từng SKU lên {channelName}</Button></div>
    <Modal open={previewRows !== null} onClose={() => { if (!sending) setPreviewRows(null); }} title="Xem trước tồn Shopify" description="Số lượng có thể đổi nếu Core hoặc chính sách phân bổ thay đổi trước khi worker xử lý." footer={<><Button variant="ghost" disabled={sending} onClick={() => setPreviewRows(null)}>Quay lại</Button><Button loading={sending} disabled={!previewRows?.some((row) => row.ready && row.write_enabled && row.preview_quantity != null)} onClick={() => void send(previewRows ?? [])}>Xác nhận gửi tồn</Button></>}>
      <p className="text-sm text-on-surface">Bạn sắp yêu cầu cập nhật tồn cho {previewRows?.filter((row) => row.ready && row.write_enabled && row.preview_quantity != null).length ?? 0} SKU trên Shopify.</p>
      <ul className="mt-3 grid gap-2">{previewRows?.map((row) => <li key={row.sku} className="rounded-control border border-sandstone p-3 text-xs leading-5"><strong className="font-mono text-on-surface">{row.sku}</strong><p>Core: {amount(row.has_balance ? row.available_to_sell : null, 'chưa có tồn')} · Dự kiến Shopify: {amount(row.preview_quantity, previewProblem(row))}</p><p>Shopify đọc gần nhất: {amount(row.reported_quantity, 'chưa đọc')} · Chênh lệch: {row.preview_delta == null ? 'chưa đủ số đọc tin cậy' : `${row.preview_delta > 0 ? '+' : ''}${amount(row.preview_delta, '')}`}</p>{!row.write_enabled || !row.ready || row.preview_quantity == null ? <p className="text-error">Chưa thể gửi: {row.write_enabled ? previewProblem(row) : 'Chức năng ghi tồn Shopify chưa bật.'}</p> : null}</li>)}</ul>
    </Modal>
  </section>;
}
