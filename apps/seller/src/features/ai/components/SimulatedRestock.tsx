import { useEffect, useState } from 'react';
import { getAiSimulatedRestock, setAiSimulatedRestock, type AiRestockOption } from '../../../api/ai';
import { Button } from '../../../components/ui/Button';
import { ApiRequestError } from '../../../core/api-error';
import { channelCodeLabel } from '../../inventory/allocation.presentation';
import { fmtForecast } from '../charts/ChartKit';
import type { SkuContext } from '../usePeriodReport';

type Props = {
  option?: AiRestockOption;
  running: boolean;
  onOpenStock?: (context: SkuContext) => void;
};

const expiry = (o: AiRestockOption) => new Date(o.expires_at).toLocaleString('vi-VN', {
  timeZone: 'Asia/Ho_Chi_Minh', timeStyle: 'short', dateStyle: 'short',
});

function channels(o: AiRestockOption) {
  return o.channels.map(({ code, environment, units }) =>
    `${channelCodeLabel(code)} (${environment === 'production' ? 'thật' : 'thử nghiệm'}) · ${units} cái`).join('   /   ');
}

export function SimulatedRestock({ option, running, onOpenStock }: Props) {
  const [active, setActive] = useState<AiRestockOption[]>([]);
  const [confirmed, setConfirmed] = useState('');
  const [saving, setSaving] = useState(false);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [attempt, setAttempt] = useState(0);
  const [consumed, setConsumed] = useState<string[]>([]);
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    setLoading(true);
    setError('');
    getAiSimulatedRestock(signal).then(({ items }) => {
      if (!signal.aborted) setActive(items);
    }).catch(() => {
      if (!signal.aborted) setError('Không tải được danh sách giả lập nhập hàng.');
    }).finally(() => { if (!signal.aborted) setLoading(false); });
    return () => controller.abort();
  }, [attempt]);

  useEffect(() => {
    setConfirmed('');
  }, [option?.id]);

  useEffect(() => {
    if (!active.length) return;
    const nextExpiry = Math.min(...active.map((item) => Date.parse(item.expires_at)));
    const timer = window.setTimeout(() => {
      setActive((items) => items.filter((item) => Date.parse(item.expires_at) > Date.now()));
    }, Math.max(0, nextExpiry - Date.now()) + 100);
    return () => window.clearTimeout(timer);
  }, [active]);

  async function change(o: AiRestockOption, enabled: boolean) {
    if (saving || !o.id) return;
    setSaving(true);
    setError('');
    try {
      const result = await setAiSimulatedRestock(o.id, enabled, enabled && o.production && confirmed === o.id);
      setActive(result.items);
      setConfirmed('');
      setConsumed((ids) => [...ids, o.id!]);
    } catch (cause) {
      setError(cause instanceof ApiRequestError && cause.status === 409
        ? cause.message : 'Chưa xác nhận được thay đổi. Hãy tải lại danh sách giả lập nhập hàng.');
    } finally {
      setSaving(false);
    }
  }

  if (!option && !active.length && !error) return null;
  const current = active.find((item) => item.variant_id === option?.variant_id);
  const used = option?.id && consumed.includes(option.id);
  const showPreview = option && (!option.id || option.id !== current?.id);
  return (
    <section aria-label="Phân bổ theo dự báo giả lập" className="grid gap-3 rounded-card border border-outline-variant bg-pure-white px-4 py-3 text-body-sm text-graphite">
      <h3 className="font-semibold text-on-surface">Tự phân bổ khi nhập hàng</h3>
      {showPreview && (
        <div className="grid justify-items-start gap-2">
          <p><strong>{option.sku}</strong> · AI dự báo {fmtForecast(option.expected)} cái trong 24 giờ.</p>
          {option.blocked ? <p>{option.blocked}</p> : used || Date.parse(option.expires_at) <= Date.now() ? (
            <p>Hãy giả lập lại SKU để bật một dự báo mới.</p>
          ) : option.id && <>
            <p className="text-caption">Dữ liệu H&amp;M chỉ có tổng số bán. Số bán giả định theo kênh trong 28 ngày là {channels(option)}.</p>
            <p>Đến {expiry(option)}, mỗi lần nhập thêm sẽ tính lại toàn bộ tồn online có thể bán. Phần dành cho quầy được giữ nguyên.</p>
            {option.production && (
              <label className="flex items-start gap-2 font-semibold text-badge-blocked-text">
                <input type="checkbox" checked={confirmed === option.id} disabled={saving}
                  onChange={(event) => setConfirmed(event.target.checked ? option.id! : '')} />
                Tôi đồng ý cập nhật tồn bán thật trên {option.channels.filter((c) => c.environment === 'production').map((c) => channelCodeLabel(c.code)).join(', ')} theo dự báo giả lập.
              </label>
            )}
            <Button size="sm" disabled={loading || running || saving || !!error || (option.production && confirmed !== option.id)}
              onClick={() => void change(option, true)}>
              {current ? 'Thay dự báo đang dùng khi nhập hàng' : 'Dùng dự báo này khi nhập hàng'}
            </Button>
          </>}
        </div>
      )}
      {!!active.length && (
        <div className="grid gap-2" aria-live="polite">
          <p className="font-semibold text-on-surface">Đang dùng dự báo giả lập cho {active.length} SKU</p>
          {active.map((item) => (
            <div key={item.id} className="flex flex-wrap items-center justify-between gap-2 border-t border-outline-variant pt-2">
              <div className="min-w-0 basis-72 grow">
                <p><strong>{item.sku}</strong> · {fmtForecast(item.expected)} cái/24 giờ · Đến {expiry(item)}</p>
                <p className="text-caption">Số bán giả lập trong 28 ngày · {channels(item)}</p>
              </div>
              {onOpenStock && <Button size="sm" variant="ghost" onClick={() => onOpenStock({ variantId: item.variant_id, sku: item.sku })}>Xem phân bổ</Button>}
              <Button size="sm" variant="secondary" disabled={saving || loading} onClick={() => void change(item, false)}>Tắt giả lập {item.sku}</Button>
            </div>
          ))}
          <p className="text-caption">Về dữ liệu thật chỉ đổi nội dung đang xem. Tắt giả lập để ngừng dùng dự báo này cho lần nhập tiếp theo.</p>
        </div>
      )}
      {error && <div role="alert">{error} <Button size="sm" variant="ghost" onClick={() => setAttempt((n) => n + 1)}>Tải lại danh sách</Button></div>}
    </section>
  );
}
