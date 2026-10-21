import { Card } from '../../../components/ui/Card';

const guardrails = [
  { icon: 'lock', title: 'Giữ hàng riêng biệt', detail: 'Mỗi lần giữ hàng có mã riêng, không dùng chung với mã đơn hàng.' },
  { icon: 'timer', title: 'Giữ hàng có thời hạn', detail: 'Hàng được giữ từ 60 đến 1.800 giây, mặc định 900 giây.' },
  { icon: 'verified_user', title: 'Chưa mở thao tác', detail: 'Giao hàng, hủy, trả hàng, hoàn tiền và xuất file chưa dùng được ở chế độ dữ liệu mẫu.' },
] as const;

export function OrderGuardrails() {
  return <section className="grid gap-3 md:grid-cols-3" aria-label="Lưu ý xử lý đơn hàng">{guardrails.map((guardrail) => <Card key={guardrail.title} variant="muted" className="grid gap-3"><span className="material-symbols-outlined text-xl text-on-surface" aria-hidden="true">{guardrail.icon}</span><h2 className="font-display text-base font-bold text-on-surface">{guardrail.title}</h2><p className="font-body text-caption leading-5 text-graphite">{guardrail.detail}</p></Card>)}</section>;
}
