import { useRef, useState } from 'react';
import { getInventoryBySku, type InventorySnapshot } from '../../api/inventory';
import { ApiRequestError } from '../../core/api-error';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { PageHeader } from '../../components/common/PageHeader';

type LookupState = 'idle' | 'loading' | 'success' | 'error';

export function InventoryPage() {
  const initialSku = new URLSearchParams(window.location.search).get('sku') ?? '';
  const [sku, setSku] = useState(initialSku);
  const [submittedSku, setSubmittedSku] = useState('');
  const [state, setState] = useState<LookupState>('idle');
  const [snapshot, setSnapshot] = useState<InventorySnapshot | null>(null);
  const [error, setError] = useState<unknown>(null);
  const active = useRef<AbortController | null>(null);

  async function lookup(value = sku) {
    const canonicalSku = value.trim();
    if (!canonicalSku) {
      setSubmittedSku('');
      setSnapshot(null);
      setError(null);
      setState('idle');
      return;
    }

    active.current?.abort();
    const controller = new AbortController();
    active.current = controller;
    setSubmittedSku(canonicalSku);
    setState('loading');
    setError(null);
    setSnapshot(null);
    try {
      const result = await getInventoryBySku(canonicalSku, controller.signal);
      if (active.current !== controller) return;
      setSnapshot(result);
      setState('success');
    } catch (nextError) {
      if (active.current !== controller) return;
      setError(nextError);
      setState('error');
    }
  }

  function submit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    void lookup();
  }

  const notFound = error instanceof ApiRequestError && error.code === 'SKU_NOT_FOUND';

  return <section className="page"><PageHeader eyebrow="INVENTORY / READ-ONLY" title="Kho" description="Tra cứu một canonical SKU từ Go API. Các số lượng được backend trả về nguyên trạng." />
    <form className="inventory-lookup" onSubmit={submit}>
      <label className="search-field">Tra cứu theo canonical SKU<input aria-label="Canonical SKU" value={sku} onChange={event => setSku(event.target.value)} placeholder="SHOE-001-BLK-42" disabled={state === 'loading'} /></label>
      <button className="button-primary" type="submit" disabled={state === 'loading'}>{state === 'loading' ? 'Đang đọc…' : 'Tra cứu tồn'}</button>
    </form>
    {state === 'idle' && <EmptyState title="Nhập SKU để tra cứu" detail="Chưa có request tồn kho. Nhập canonical SKU, ví dụ SHOE-001-BLK-42." />}
    {state === 'loading' && <LoadingState label="Đang đọc snapshot tồn từ Go API…" />}
    {state === 'error' && (notFound ? <EmptyState title="Không tìm thấy SKU" detail={`SKU ${submittedSku} không tồn tại. Kiểm tra lại mã rồi thử lại.`} /> : <ErrorState error={error} retry={() => void lookup(submittedSku)} />)}
    {state === 'success' && snapshot && <article className="inventory-card inventory-result" data-testid={`inventory-${snapshot.sku}`}><div className="record-card-top"><span className="status-tag status-connected">Snapshot Go API</span><span>v{snapshot.version}</span></div><h2>{snapshot.sku}</h2><p>{snapshot.color} · Size {snapshot.size}</p><dl className="inventory-metrics"><div><dt>on_hand</dt><dd>{snapshot.on_hand}</dd></div><div><dt>reserved</dt><dd>{snapshot.reserved}</dd></div><div><dt>safety_buffer</dt><dd>{snapshot.safety_buffer}</dd></div><div className="available"><dt>available_to_sell</dt><dd>{snapshot.available_to_sell}</dd></div></dl><dl className="definition-list"><div><dt>variant_id</dt><dd>{snapshot.variant_id}</dd></div><div><dt>product_id</dt><dd>{snapshot.product_id}</dd></div></dl><p className="field-note">available_to_sell là giá trị do backend trả về; React không tính lại tồn khả dụng.</p><button className="button-ghost" type="button" onClick={() => void lookup(snapshot.sku)}>Làm mới snapshot</button></article>}
  </section>;
}
