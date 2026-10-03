import { Card } from '../../../components/ui/Card';

const guardrails = [
  { icon: 'lock', title: 'Reservation boundary', detail: 'Inventory commands tồn tại riêng cho reservation lifecycle; order ID không được dùng thay reservation ID.' },
  { icon: 'timer', title: 'Bounded TTL', detail: 'Runtime reservation TTL là 60–1.800 giây, mặc định 900 giây; không trình bày soft hold 24 giờ như template.' },
  { icon: 'verified_user', title: 'No fake mutation', detail: 'Fulfill, cancel, return, refund, export và POS creation giữ disabled cho đến khi order command API được triển khai.' },
] as const;

export function OrderGuardrails() {
  return <section className="grid gap-3 md:grid-cols-3" aria-label="Order workflow guardrails">{guardrails.map((guardrail) => <Card key={guardrail.title} variant="muted" className="grid gap-3"><span className="material-symbols-outlined text-xl text-on-surface" aria-hidden="true">{guardrail.icon}</span><h2 className="font-display text-base font-bold text-on-surface">{guardrail.title}</h2><p className="font-body text-caption leading-5 text-graphite">{guardrail.detail}</p></Card>)}</section>;
}
