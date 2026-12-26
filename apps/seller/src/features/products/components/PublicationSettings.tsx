import { useEffect, useState } from 'react';
import { listChannels, type Channel } from '../../../api/channels';
import { savePublicationSettings } from '../../../api/publication-workflows';
import { Button } from '../../../components/ui/Button';
import { type ProductApiDetail, type ProductApiVariant, variantLabel } from '../product.detail.api';

export function selectedForChannel(product: ProductApiDetail, channelId: string) {
  const variants = product.variants.filter(v => !v.excludedChannels?.includes(channelId));
  return { ...product, variants, variantCount: variants.length };
}

export function PublicationSettings({ product, channelIds, onSaved, onDirty, posOnly = false }: {
  product: ProductApiDetail;
  channelIds: string[];
  onSaved: () => void | Promise<void>;
  onDirty?: (dirty: boolean) => void;
  posOnly?: boolean;
}) {
  const [choices, setChoices] = useState<Record<string, boolean>>({});
  const [amounts, setAmounts] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState('');
  const variants = product.variants.filter(v => v.isActive && v.variantIsActive && v.sku.trim());
  const included = (v: ProductApiVariant, id: string) => !v.excludedChannels?.includes(id);
  const picked = (v: ProductApiVariant) => choices[v.id] ?? channelIds.every(id => included(v, id));
  const quantity = (v: ProductApiVariant) => amounts[v.id] ?? String(v.posRemaining ?? 0);
  const selected = variants.filter(picked);
  const changedChannels = channelIds.filter(id => variants.some(v => included(v, id) !== picked(v)));
  const reservations = selected.filter(v => v.canReserveBeforePublish && Number(quantity(v)) !== v.posRemaining);
  const valid = selected.every(v => !v.canReserveBeforePublish ||
    (/^\d+$/.test(quantity(v)) && Number.isSafeInteger(Number(quantity(v))) && Number(quantity(v)) <= v.availableToSell));
  const dirty = variants.length > 0 && (!valid || !selected.length || changedChannels.length > 0 || reservations.length > 0);
  useEffect(() => { onDirty?.(dirty || busy); }, [dirty, busy, onDirty]);

  async function save() {
    if (busy || !valid || !selected.length || !dirty) return;
    setBusy(true);
    setMessage('');
    try {
      await savePublicationSettings(product.id, {
        expected_product_version: product.productVersion,
        variant_ids: selected.map(v => v.id),
        channel_ids: changedChannels,
        reservations: reservations.map(v => ({ variant_id: v.id, pos_revision: v.posRevision!, quantity: Number(quantity(v)) })),
      });
      await onSaved();
      setMessage('Đã lưu lựa chọn SKU và tồn POS.');
      setChoices({});
      setAmounts({});
    } catch {
      setMessage('Chưa xác nhận được thay đổi. Tải lại sản phẩm để kiểm tra. SKU đã gửi lên kênh phải giữ nguyên, tồn đã đăng cần điều chỉnh trong Phân bổ tồn.');
    } finally {
      setBusy(false);
    }
  }

  if (!variants.length) return null;
  return <fieldset disabled={busy} className="grid gap-3 rounded-card border border-outline-variant bg-pure-white p-4 text-body-sm">
    <legend className="px-1 font-display font-bold">{posOnly ? 'Chừa hàng cho POS' : `SKU cần đăng · ${selected.length}/${variants.length}`}</legend>
    <p className="text-caption text-graphite">
      {!posOnly && 'Chọn SKU trước lần gửi đầu tiên. Lựa chọn được lưu riêng cho từng kênh. '}
      Hàng dành cho POS được trừ một lần trước khi tính tồn chung hoặc chia riêng. Đặt 0 để dùng chung với online. Nếu đồng bộ chậm, quầy và kênh online có thể bán trùng. Lưu sẽ áp dụng ngay cho SKU trên toàn cửa hàng.
    </p>
    <div className="max-h-80 divide-y divide-outline-variant/60 overflow-auto">
      {variants.map(v => {
        const checked = picked(v);
        const value = quantity(v);
        return <div key={v.id} className="flex flex-wrap items-center justify-between gap-3 py-3">
          <label className="flex min-w-0 items-center gap-2">
            {!posOnly && <input type="checkbox" className="size-5 shrink-0 accent-carbon" checked={checked}
              onChange={() => { setChoices({ ...choices, [v.id]: !checked }); setMessage(''); }} />}
            <span className="min-w-0"><strong className="break-all font-mono">{v.sku}</strong>
              <span className="block text-caption text-graphite">{variantLabel(v)} · Có thể bán {v.availableToSell}</span>
            </span>
          </label>
          {checked && (v.canReserveBeforePublish && v.posRevision ? <div className="flex items-center gap-3">
            <label className="flex items-center gap-2 text-caption">Chừa cho POS
              <input aria-label={`Chừa cho POS ${v.sku}`} className="min-h-10 w-20 rounded-control border border-outline-variant px-2 text-right"
                type="number" inputMode="numeric" min={0} max={v.availableToSell} step={1} value={value}
                onChange={e => { setAmounts({ ...amounts, [v.id]: e.target.value }); setMessage(''); }} />
            </label>
            <span className="min-w-20 text-right font-semibold tabular-nums">Online {/^\d+$/.test(value) && Number(value) <= v.availableToSell ? v.availableToSell - Number(value) : '—'}</span>
          </div> : <a className="text-caption font-semibold underline" href={`/products/${product.id}?allocation=1&sku=${encodeURIComponent(v.sku)}`}>POS {v.posRemaining ?? 0} · Phân bổ tồn</a>)}
        </div>;
      })}
    </div>
    {!valid && <p role="alert" className="text-error">Nhập số nguyên từ 0 đến số lượng có thể bán của từng SKU.</p>}
    {!selected.length && <p role="alert">Chọn ít nhất một SKU.</p>}
    {message && <p role="status">{message}</p>}
    {dirty && <Button className="justify-self-start" size="sm" disabled={!valid || !selected.length} loading={busy} onClick={() => void save()}>
      {posOnly ? 'Lưu tồn POS' : 'Lưu SKU và tồn POS'}
    </Button>}
  </fieldset>;
}

export function ProductPublicationSettings({ product, onSaved, onDirty }: {
  product: ProductApiDetail; onSaved: () => void; onDirty: (value: boolean) => void;
}) {
  const [channels, setChannels] = useState<Channel[]>([]);
  const [id, setId] = useState('');
  const [failed, setFailed] = useState(false);
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    setFailed(false);
    void (async () => {
      const found: Channel[] = [];
      let cursor: string | undefined;
      do {
        const page = await listChannels({ limit: 100, ...(cursor ? { cursor } : {}) }, controller.signal);
        found.push(...page.items.filter(c => c.status === 'connected' &&
          ['shopify', 'woocommerce', 'tiki', 'lazada', 'ebay'].includes(c.code)));
        cursor = page.nextCursor ?? undefined;
      } while (cursor && !controller.signal.aborted);
      if (!controller.signal.aborted) setChannels(found);
    })().catch(() => { if (!controller.signal.aborted) setFailed(true); });
    return () => controller.abort();
  }, [attempt]);
  if (failed) return <p role="alert">Chưa tải được kênh để chọn SKU. <Button size="sm" variant="ghost" onClick={() => setAttempt(a => a + 1)}>Thử lại</Button></p>;
  const channel = channels.find(c => id ? c.id === id : c.code === new URLSearchParams(window.location.search).get('channel')) ?? channels[0];
  if (!channel || product.status !== 'active') return null;
  return <div className="grid gap-3">
    <label className="flex flex-wrap items-center gap-3 text-body-sm font-semibold">Chọn SKU theo kênh
      <select value={channel.id} className="min-h-10 rounded-control border border-outline-variant bg-white px-3" onChange={e => setId(e.target.value)}>
        {channels.map(c => <option key={c.id} value={c.id}>{c.name}</option>)}
      </select>
    </label>
    <PublicationSettings key={channel.id} product={product} channelIds={[channel.id]} onSaved={onSaved} onDirty={onDirty} />
  </div>;
}
