import { useCallback, useEffect, useRef, useState } from 'react';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import { Input } from '../../../components/ui/Input';
import { EmptyState, ErrorState, LoadingState } from '../../../components/common/ScreenState';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { getChannelPrices, reconcileChannelPrice, setChannelPrice, type ChannelVariantPrice } from '../../../api/products';
import { newIdempotencyKey } from '../product.write';

const stateLabel: Record<string, string> = {
  unconfigured: 'Dùng giá Core', pending: 'Chờ đồng bộ', syncing: 'Đang đồng bộ', verified: 'Đã xác minh',
  drifted: 'Giá remote lệch', failed: 'Đồng bộ lỗi', blocked: 'Bị chặn',
};
const priceErrors: Record<string, string> = {
  BLOCKED_BY_PLATFORM_PERMISSION: 'Giá cũ chỉ được lưu tại OctoFlow. Lưu và đồng bộ lại để gửi lên Lazada.',
  LAZADA_PRICE_WRITE_DISABLED: 'Máy chủ chưa bật quyền ghi sản phẩm Lazada.',
  LAZADA_PRICE_MAPPING_REQUIRED: 'Chưa có liên kết SKU đã xác minh. Giá được lưu cho lần đăng Lazada.',
  LAZADA_PRICE_MODEL_UNSUPPORTED: 'Gian hàng dùng giá cung ứng. Hãy kiểm tra giá tại Seller Center.',
  LAZADA_PRICE_READ_FAILED: 'Không đọc được giá hoặc mã SKU Lazada. Kiểm tra kết nối và liên kết sản phẩm.',
  LAZADA_PRICE_CONNECTION_REQUIRED: 'Kiểm tra lại kết nối và quyền cập nhật giá của ứng dụng Lazada.',
  LAZADA_PRICE_OUTCOME_UNKNOWN: 'Chưa xác nhận được giá mới. Đọc lại giá Lazada trước khi gửi tiếp.',
  LAZADA_PRICE_DRIFT: 'Giá trên Lazada khác giá đã lưu. Kiểm tra chương trình khuyến mãi và giá niêm yết.',
  LAZADA_PRICE_REJECTED: 'Lazada từ chối cập nhật. Kiểm tra giá niêm yết và giới hạn chỉnh sửa trên Seller Center.',
  LAZADA_PRICE_INTENT_STALE: 'Liên kết SKU hoặc phiên bản giá đã thay đổi. Tải lại để kiểm tra.',
};
const channelLabel: Record<string, string> = { shopify: 'Shopify', ebay: 'eBay', woocommerce: 'WooCommerce', lazada: 'Lazada', tiki: 'Tiki' };

export function ChannelPriceManager({ productId, canWrite, channelCodes, onSaved }: { productId: string; canWrite: boolean; channelCodes?: readonly string[]; onSaved?: () => void }) {
  const [rows, setRows] = useState<ChannelVariantPrice[]>([]);
  const [drafts, setDrafts] = useState<Record<string, { amount: string; currency: string; reason: string }>>({});
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<unknown>(null);
  const [busy, setBusy] = useState<{ key: string; action: 'save' | 'reconcile' } | null>(null);
  const [message, setMessage] = useState('');
  const requestKeys = useRef<Record<string, { fingerprint: string; key: string }>>({});
  const load = useCallback(async (signal?: AbortSignal) => {
    setLoading(true); setError(null);
    try {
      const result = await getChannelPrices(productId, signal);
      if (signal?.aborted) return;
      setRows(result.prices);
      setDrafts((current) => {
        const next = { ...current };
        for (const row of result.prices) {
          const key = priceKey(row);
          if (!next[key]) next[key] = { amount: row.override_amount ?? (row.core_currency === 'VND' && row.currency === 'VND' && row.core_price_minor !== undefined ? String(row.core_price_minor) : ''), currency: row.currency, reason: '' };
        }
        return next;
      });
    } catch (reason) {
      if (!signal?.aborted) setError(reason);
    } finally {
      if (!signal?.aborted) setLoading(false);
    }
  }, [productId]);

  useEffect(() => {
    const controller = new AbortController();
    void load(controller.signal);
    return () => controller.abort();
  }, [load]);

  useEffect(() => {
    if (!rows.some((row) => ['lazada', 'tiki'].includes(row.channel_code) && row.write_enabled && ['pending', 'syncing'].includes(row.sync_state))) return;
    const controller = new AbortController();
    const timer = window.setTimeout(() => { void load(controller.signal); }, 3000);
    return () => { window.clearTimeout(timer); controller.abort(); };
  }, [load, rows]);

  const save = async (row: ChannelVariantPrice) => {
    const key = priceKey(row);
    const draft = drafts[key];
    if (!draft || busy) return;
    setBusy({ key, action: 'save' }); setError(null); setMessage('');
    try {
      const fingerprint = JSON.stringify([productId, row.revision, draft]);
      if (requestKeys.current[key]?.fingerprint !== fingerprint) requestKeys.current[key] = { fingerprint, key: newIdempotencyKey(`channel-price-${row.variant_id}`) };
      const result = await setChannelPrice(productId, row.channel_id, row.variant_id, {
        currency: draft.currency.trim().toUpperCase(), amount: draft.amount.trim(),
        expected_revision: row.revision, reason: draft.reason.trim(),
      }, requestKeys.current[key]!.key);
      setMessage(['lazada', 'tiki'].includes(row.channel_code) && result.sync_state === 'verified' ? 'Đã đọc lại và xác minh giá trên kênh.'
        : ['lazada', 'tiki'].includes(row.channel_code) && row.write_enabled && ['pending', 'syncing'].includes(result.sync_state)
        ? 'Đã xếp hàng cập nhật giá. Chỉ xác nhận thành công sau khi đọc lại giá trên kênh.'
        : ['lazada', 'tiki'].includes(row.channel_code)
        ? `Đã lưu giá riêng ${draft.amount} ${draft.currency} cho ${row.sku} trong OctoFlow. Giá chưa được gửi lên ${channelLabel[row.channel_code]}.`
        : `Đã lưu giá ${draft.amount} ${draft.currency} cho ${row.sku} · ${channelLabel[row.channel_code] ?? row.channel_code}.`);
      await load();
      onSaved?.();
      setDrafts((current) => ({ ...current, [key]: { ...current[key]!, reason: '' } }));
    } catch (reason) {
      setError(reason);
    } finally {
      setBusy(null);
    }
  };
  const visibleRows = channelCodes ? rows.filter((row) => channelCodes.includes(row.channel_code)) : rows;

  return <section className="grid min-w-0 gap-4">
    <header className="border-b border-outline-variant/60 pb-4">
      <p className="font-body text-caption font-semibold uppercase tracking-[0.12em] text-octo-ember">GIÁ THEO KÊNH BÁN</p>
      <h2 className="mt-1 font-display text-xl font-bold text-on-surface">Giá riêng theo kênh</h2>
    </header>
    <Card className="grid min-w-0 gap-4 p-5">
    {loading ? <LoadingState label="Đang tải giá theo kênh…" /> : null}
    {!loading && error ? <ErrorState error={error} retry={() => void load()} /> : null}
    {!loading && !error && rows.length === 0 ? <EmptyState title="Chưa có kênh đang kết nối" detail="Kết nối một kênh bán để xem hoặc đặt giá riêng theo SKU." /> : null}
    {!loading && !error && rows.length > 0 && visibleRows.length === 0 ? <p className="text-body-sm text-graphite">Chưa có giá cho các kênh đang chọn.</p> : null}
    {!loading && !error && rows.length > 0 && channelCodes?.includes('lazada') && !visibleRows.some((row) => row.channel_code === 'lazada') ? <p className="rounded-control border border-outline-variant/60 bg-surface-container-low px-3 py-2 text-body-sm text-graphite">Chưa có gian hàng Lazada kết nối để hiển thị giá theo kênh.</p> : null}
    {message ? <p className="rounded-control bg-badge-progress-bg px-3 py-2 text-body-sm text-badge-progress-text" role="status">{message}</p> : null}
    <div className="grid gap-3">
      {visibleRows.map((row) => {
        const key = priceKey(row);
        const draft = drafts[key] ?? { amount: '', currency: row.currency, reason: '' };
        const isBusy = busy?.key === key;
        const fallbackCurrencyBlocked = row.channel_code !== 'ebay' && row.core_currency !== row.currency;
        const localOnly = ['lazada', 'tiki'].includes(row.channel_code) && !row.write_enabled;
        const invalidVndPrice = ['lazada', 'tiki'].includes(row.channel_code) && !/^[1-9][0-9]{0,13}$/.test(draft.amount.trim());
        const outcomeUnknown = ['TIKI_PRICE_OUTCOME_UNKNOWN', 'LAZADA_PRICE_OUTCOME_UNKNOWN'].includes(row.last_error_code ?? '');
        return <article key={key} className="grid min-w-0 gap-4 rounded-control border border-outline-variant/60 bg-surface-container-low p-4">
          <header className="flex flex-wrap items-start justify-between gap-3">
            <div className="min-w-0"><code className="break-all font-mono text-body-sm font-bold text-on-surface">{row.sku}</code><p className="mt-1 text-caption text-graphite">{channelLabel[row.channel_code] || row.channel_code} · Core {row.core_currency}</p>{row.channel_name && row.channel_name !== channelLabel[row.channel_code] ? <p className="mt-1 break-words text-caption text-graphite">Gian hàng: {row.channel_name}</p> : null}</div>
            <div><span className="text-caption text-graphite">Giá Core</span><strong className="mt-1 block font-mono text-body-sm text-on-surface">{row.core_price_minor ?? '—'} {row.core_currency}</strong></div>
          </header>
          <div className="grid items-start gap-3 sm:grid-cols-2 lg:grid-cols-3">
            <Input label="Giá kênh" inputMode="decimal" value={draft.amount} disabled={!canWrite || isBusy || fallbackCurrencyBlocked} onChange={(event) => setDrafts((current) => ({ ...current, [key]: { ...draft, amount: event.target.value } }))} placeholder="Nhập giá" />
            <Input label="Currency" value={draft.currency} disabled={!canWrite || isBusy || fallbackCurrencyBlocked || ['lazada','tiki'].includes(row.channel_code)} onChange={(event) => setDrafts((current) => ({ ...current, [key]: { ...draft, currency: event.target.value.toUpperCase() } }))} maxLength={3} />
            <div className="sm:col-span-2 lg:col-span-1"><Input label="Lý do thay đổi" value={draft.reason} disabled={!canWrite || isBusy || fallbackCurrencyBlocked} onChange={(event) => setDrafts((current) => ({ ...current, [key]: { ...draft, reason: event.target.value } }))} placeholder="Ví dụ: giá campaign" maxLength={500} /></div>
          </div>
          <footer className="flex flex-wrap items-center justify-between gap-3 border-t border-outline-variant/60 pt-3">
            <div className="grid min-w-0 gap-2">
              <StatusBadge tone={priceTone(row.sync_state)}>{row.sync_state === 'verified' ? 'Đã xác minh' : localOnly ? `Chưa gửi lên ${channelLabel[row.channel_code]}` : row.write_enabled ? priceStateLabel(row) : 'Ghi kênh đang tắt'}</StatusBadge>
              {row.last_error_code ? <span className="text-caption text-error">{priceErrors[row.last_error_code] ?? row.last_error_code}</span> : null}
            </div>
            <div className="flex flex-wrap items-center gap-2">
              {outcomeUnknown ? <Button size="sm" variant="secondary" disabled={!canWrite || !row.write_enabled || busy !== null} loading={isBusy && busy?.action === 'reconcile'} loadingLabel="Đang đọc lại…" onClick={() => {
                if (busy) return;
                setBusy({ key, action: 'reconcile' }); setError(null); setMessage('');
                void reconcileChannelPrice(productId,row.channel_id,row.variant_id).then(() => { setMessage('Đã yêu cầu đọc lại giá; không gửi lại lệnh ghi.'); return load(); }).catch(setError).finally(() => setBusy(null));
              }}>Đọc lại kết quả {channelLabel[row.channel_code]}</Button> : null}
              <Button size="sm" disabled={!canWrite || (!localOnly && !row.write_enabled) || busy !== null || outcomeUnknown || fallbackCurrencyBlocked || invalidVndPrice || !draft.amount.trim() || !draft.reason.trim()} loading={isBusy && busy?.action === 'save'} loadingLabel="Đang lưu giá…" title={outcomeUnknown ? 'Đọc lại kết quả trên kênh trước khi lưu giá mới.' : undefined} onClick={() => void save(row)}>{['lazada', 'tiki'].includes(row.channel_code) && row.write_enabled ? 'Lưu và đồng bộ' : 'Lưu giá riêng'}</Button>
            </div>
          </footer>
          {fallbackCurrencyBlocked ? <p className="text-caption text-error">Currency của kênh chưa khớp với Core; không thể đồng bộ giá này an toàn.</p> : null}
          {invalidVndPrice && draft.amount ? <p className="text-caption text-error">Giá {channelLabel[row.channel_code]} phải là số nguyên VND dương, tối đa 14 chữ số.</p> : null}
          {row.last_verified_amount ? <p className="text-caption text-graphite">Đã xác minh remote: <strong className="font-mono text-on-surface">{row.last_verified_amount} {row.currency}</strong>{row.last_verified_at ? ` · ${formatDate(row.last_verified_at)}` : ''}</p> : null}
        </article>;
      })}
    </div>
    {!canWrite ? <p className="text-caption text-graphite">Chỉ ADMIN có quyền thay đổi giá theo kênh.</p> : null}
    </Card>
  </section>;
}

function priceKey(row: ChannelVariantPrice) { return `${row.channel_id}:${row.variant_id}`; }
function priceStateLabel(row: ChannelVariantPrice) {
  if (row.last_error_code === 'CORE_PRICE_MISSING' && row.override_amount && Number(row.override_amount) > 0) return 'Chờ thử lại';
  if (row.last_error_code === 'CORE_PRICE_MISSING' || row.last_error_code === 'CORE_PRICE_INVALID') return 'Giá chưa hợp lệ';
  if (row.channel_code === 'shopify' && row.sync_state === 'pending' && !row.last_pushed_amount) return 'Chờ tạo bản nháp';
  return stateLabel[row.sync_state] ?? row.sync_state;
}
function priceTone(state: string): 'neutral' | 'success' | 'warning' | 'danger' {
  if (state === 'verified') return 'success';
  if (state === 'failed' || state === 'drifted' || state === 'blocked') return 'danger';
  if (state === 'pending' || state === 'syncing') return 'warning';
  return 'neutral';
}
function formatDate(value: string) { const date = new Date(value); return Number.isNaN(date.getTime()) ? '' : date.toLocaleString('vi-VN'); }
