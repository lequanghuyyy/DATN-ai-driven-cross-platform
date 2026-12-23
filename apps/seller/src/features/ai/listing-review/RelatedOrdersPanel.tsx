import { useState } from 'react';
import { Button } from '../../../components/ui/Button';
import { Input } from '../../../components/ui/Input';
import { Select } from '../../../components/ui/Select';
import { useRelatedOrders } from './useRelatedOrders';
import { vietnamTime, listingStatusLabel, orderReadError } from './listing-review.adapter';
import type { Listing, SessionRef, Source } from './listing-review.types';
import { relatedOrdersStyles as styles } from './related-orders.styles';

interface IRelatedOrdersProps {
  context: SessionRef;
  sources: Source[];
  listings: Listing[];
  enabled: boolean;
}

export function RelatedOrdersPanel({ context, sources, listings, enabled }: IRelatedOrdersProps) {
  const [open, setOpen] = useState(false);
  const [channel, setChannel] = useState('');
  const [snapshot, setSnapshot] = useState('');
  const [from, setFrom] = useState('');
  const [to, setTo] = useState('');
  const { page, busy, error, check, reset } = useRelatedOrders(context);
  const available = [...new Map(
    listings.filter((row) => row.productId && row.variantId).map((row) => [row.snapshotId, row]),
  ).values()];
  const selected = available.find((row) => row.snapshotId === snapshot && row.sourceId === channel);
  const accounts = sources.filter((source) => source.canRead && available.some((row) => row.sourceId === source.id));

  return (
    <section id="related-orders" aria-label="Đơn hàng liên quan" className={styles.panel}>
      <Button variant="secondary" onClick={() => setOpen(!open)} aria-expanded={open}>Đơn hàng liên quan</Button>
      <p>Chọn một sản phẩm trên kênh để kiểm tra đơn. Kết quả chỉ để xem trước; nhập lịch sử đơn là bước xác nhận riêng.</p>
      {open ? (
        <>
          <form className={styles.form} onSubmit={(event) => {
            event.preventDefault();
            if (selected) void check(snapshot, from, to);
          }}>
            <Select label="Tài khoản kênh của sản phẩm" value={channel} disabled={busy || !enabled}
              onChange={(event) => { reset(); setChannel(event.target.value); setSnapshot(''); }}>
              <option value="">Chọn tài khoản kênh</option>
              {accounts.map((source) => (
                <option key={source.id} value={source.id}>{source.name} · {source.seller}</option>
              ))}
            </Select>
            <Select label="Listing cần kiểm tra đơn" value={snapshot} disabled={busy || !channel || !enabled}
              onChange={(event) => { reset(); setSnapshot(event.target.value); }}>
              <option value="">Chọn sản phẩm / biến thể</option>
              {available.filter((row) => row.sourceId === channel).map((row, index) => (
                <option key={row.snapshotId} value={row.snapshotId}>
                  {row.title} · {row.sku || 'Chưa có SKU'} · {row.color ?? 'Chưa rõ màu'} / {row.size ?? 'Chưa rõ cỡ'} · {listingStatusLabel(row.status)} · Bản đăng {index + 1}
                </option>
              ))}
            </Select>
            <div className={styles.range}>
              <Input label="Đọc đơn từ (giờ Việt Nam)" type="datetime-local" required value={from}
                disabled={busy || !enabled} onChange={(event) => { reset(); setFrom(event.target.value); }} />
              <Input label="Đến trước (giờ Việt Nam)" type="datetime-local" required value={to}
                disabled={busy || !enabled} onChange={(event) => { reset(); setTo(event.target.value); }} />
            </div>
            <p>Khoảng ngày tạo đơn [từ, đến trước), tối đa 366 ngày. Danh sách sản phẩm lấy từ trang đối chiếu đang xem; chuyển trang để chọn sản phẩm khác.</p>
            <Button type="submit" disabled={!selected || !enabled || busy} loading={busy}>Kiểm tra đơn</Button>
          </form>
          {error ? <p role="alert">{error}</p> : null}
          {page ? (
            <div className={styles.results} role="status">
              <p>Sản phẩm: {selected?.title} · {vietnamTime(page.orders_from)} → {vietnamTime(page.orders_to)} (VN)</p>
              <p>Trang {page.page} · {page.complete ? 'Đã đọc đủ các trang trong khoảng chọn' : page.status === 'BLOCKED' ? 'Chưa đầy đủ — lỗi đọc nguồn' : 'Chưa đầy đủ — còn trang tiếp'} · {page.items.length} đơn liên quan trên trang này.</p>
              {page.safe_error_code ? <p>{orderReadError(page.safe_error_code)} Bấm Kiểm tra đơn để đọc lại từ đầu.</p> : null}
              {page.items.map((order) => (
                <article className={styles.order} key={order.external_order_id}>
                  <p>{order.external_order_number || order.external_order_id} · {order.external_status}</p>
                  {order.lines.map((line, index) => (
                    <p key={index}>{line.external_sku || selected?.sku || 'Sản phẩm đã chọn'} · Số lượng {line.quantity}</p>
                  ))}
                </article>
              ))}
              {page.next_after ? (
                <Button variant="secondary" disabled={busy || !enabled || !selected}
                  onClick={() => void check(snapshot, from, to, page.next_after)}>Đọc trang đơn tiếp</Button>
              ) : null}
            </div>
          ) : null}
        </>
      ) : null}
    </section>
  );
}
