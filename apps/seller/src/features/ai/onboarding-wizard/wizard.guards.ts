import type { Schema } from '../../../api/onboarding-wizard';
export function handoffWindow(from: string, expires: string, now = Date.now()) {
  const start = Date.parse(from),
    expiry = Date.parse(expires),
    end = Math.min(expiry, start + 600000);
  if (
    !Number.isFinite(start) ||
    !Number.isFinite(expiry) ||
    Math.abs(start - now) > 60000 ||
    end <= now ||
    end <= start
  )
    throw new Error(
      'Cửa sổ chuyển giao không hợp lệ: chọn thời điểm bắt đầu trong ±60 giây và trước hết hạn preview.',
    );
  return { window_from: new Date(start).toISOString(), window_to: new Date(end).toISOString() };
}
export function matchesSelection(p: Schema['CutoverPreview'], input: Schema['CutoverInput']) {
  return (
    p.rows.length === input.counts.length &&
    new Set(p.rows.map((r) => r.variant_id)).size === p.rows.length &&
    p.rows.every((r) =>
      input.counts.some(
        (c) => c.variant_id === r.variant_id && c.physical_count === r.physical_count,
      ),
    ) &&
    input.targets.every((t) =>
      p.rows.some((r) =>
        r.targets.some(
          (row) =>
            row.listing_id === t.listing_id &&
            row.in_write_scope &&
            row.proposed_quantity === t.quantity,
        ),
      ),
    )
  );
}
export function validPlan(
  p: Schema['CutoverPreview'],
  shop: string,
  session: string,
  revision: string,
  now = Date.now(),
) {
  return (
    p.shop_id === shop &&
    p.session_id === session &&
    p.session_revision === revision &&
    Boolean(p.id && p.digest && p.actor_id) &&
    p.reviewable &&
    !p.stale &&
    p.preview_only &&
    !p.can_activate &&
    Date.parse(p.expires_at) > now &&
    p.rows.length > 0 &&
    new Set(p.rows.map((r) => r.variant_id)).size === p.rows.length
  );
}
export function samePlan(a: Schema['CutoverPreview'], b: Schema['CutoverPreview']) {
  return (
    a.id === b.id &&
    a.version === b.version &&
    a.digest === b.digest &&
    a.proof_digest === b.proof_digest &&
    a.actor_id === b.actor_id &&
    a.expires_at === b.expires_at &&
    a.session_revision === b.session_revision &&
    JSON.stringify(a.rows) === JSON.stringify(b.rows) &&
    JSON.stringify(a.coverage) === JSON.stringify(b.coverage)
  );
}
export function quantity(value: string): number {
  if (!/^\d+$/.test(value) || !Number.isSafeInteger(Number(value)) || Number(value) > 2000000000)
    throw new Error('Nhập số nguyên từ 0 đến 2.000.000.000; để trống chưa phải số 0.');
  return Number(value);
}
export function scopedExecution(
  e: Schema['HandoffExecution'],
  shop: string,
  session: string,
  preview?: string,
  expectedId?: string,
) {
  if (
    e.shop_id !== shop ||
    e.session_id !== session ||
    !e.id ||
    !e.revision ||
    (expectedId && e.id !== expectedId) ||
    (preview && e.preview_id !== preview)
  )
    throw new Error('Kết quả chuyển giao sai phạm vi');
  return e;
}
