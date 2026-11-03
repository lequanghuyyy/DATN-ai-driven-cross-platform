import { useCallback, useEffect, useState } from 'react';
import { getProductChannelInventory, resyncChannelListing, type ProductInventoryRow } from '../../../api/channel-operations';
import { Button } from '../../../components/ui/Button';
import { newIdempotencyKey } from '../product.write';

export function ProductInventorySync({ channelId, productId, canWrite }: { channelId: string; productId: string; canWrite: boolean }) {
  const [rows, setRows] = useState<ProductInventoryRow[]>([]);
  const [loading, setLoading] = useState(true);
  const [sending, setSending] = useState(false);
  const [message, setMessage] = useState('');
  const [error, setError] = useState('');
  const refresh = useCallback(async (signal?: AbortSignal) => {
    setLoading(true); setError('');
    try { const next = await getProductChannelInventory(channelId, productId, signal); if (!signal?.aborted) setRows(next); }
    catch { if (!signal?.aborted) setError('Không thể tải tồn kho theo SKU. Hãy thử làm mới.'); }
    finally { if (!signal?.aborted) setLoading(false); }
  }, [channelId, productId]);
  useEffect(() => { const controller = new AbortController(); void refresh(controller.signal); return () => controller.abort(); }, [refresh]);
  const send = async () => {
    if (!canWrite || sending) return;
    setSending(true); setMessage(''); setError('');
    let queued = 0;
    const failures: string[] = [];
    for (const row of rows.filter((item) => item.ready)) {
      try { await resyncChannelListing(channelId, row.listing_id, newIdempotencyKey('product-inventory')); queued++; }
      catch { failures.push(row.sku); }
    }
    setMessage(`${queued} SKU đã xếp hàng gửi tồn${failures.length ? `; chưa gửi được: ${failures.join(', ')}` : ''}. Kết quả chỉ hoàn tất sau khi đọc lại từ Shopify.`);
    setSending(false);
    void refresh();
  };
  const readyCount = rows.filter((row) => row.ready).length;
  return <section className="grid gap-3 rounded-lg border border-sandstone bg-pure-white p-4" aria-label="Tồn kho từng SKU trên Shopify">
    <div className="flex flex-wrap items-start justify-between gap-3"><div><h4 className="text-sm font-semibold text-on-surface">Số lượng theo từng SKU</h4><p className="mt-1 text-xs leading-5 text-graphite">Core tính có thể bán = trong kho − đang giữ − tồn an toàn. Khi gửi, chính sách phân bổ chia số này giữa các kênh đã ghép; không chia tồn của SKU này sang SKU khác.</p></div><Button size="sm" variant="ghost" disabled={loading || sending} onClick={() => void refresh()}>Làm mới</Button></div>
    {loading ? <p role="status" className="text-sm text-graphite">Đang tải tồn kho…</p> : null}
    {error ? <p role="alert" className="text-sm text-error">{error}</p> : null}
    {!loading && !error ? <div className="overflow-x-auto"><table className="w-full min-w-[490px] text-left text-xs"><thead><tr className="border-b border-outline-variant text-graphite"><th className="py-2">SKU</th><th className="py-2 text-right">Core có thể bán</th><th className="py-2 text-right">Mục tiêu Shopify</th><th className="py-2 text-right">Shopify báo</th><th className="py-2 text-right">Liên kết</th></tr></thead><tbody>{rows.map((row) => <tr key={row.sku} className="border-b border-outline-variant/50"><th className="py-2 font-mono font-medium">{row.sku}</th><td className="py-2 text-right tabular-nums">{row.available_to_sell.toLocaleString('vi-VN')}</td><td className="py-2 text-right tabular-nums">{row.target_quantity ?? 'Chưa gửi'}</td><td className="py-2 text-right tabular-nums">{row.reported_quantity ?? 'Chưa đọc'}</td><td className="py-2 text-right">{row.ready ? 'Sẵn sàng' : 'Cần ghép và bật theo dõi'}</td></tr>)}</tbody></table></div> : null}
    {!loading && !error && rows.length === 0 ? <p className="text-xs text-graphite">Sản phẩm chưa có SKU.</p> : null}
    {message ? <p role="status" className="text-xs leading-5 text-on-surface">{message}</p> : null}
    <div className="flex flex-wrap items-center justify-between gap-2"><p className="text-xs text-graphite">{readyCount}/{rows.length} SKU sẵn sàng gửi. Lượng gửi có thể thấp hơn Core nếu còn kênh khác cùng bán SKU.</p><Button size="sm" loading={sending} disabled={!canWrite || loading || readyCount === 0 || sending} onClick={() => void send()}>Gửi tồn từng SKU lên Shopify</Button></div>
  </section>;
}
