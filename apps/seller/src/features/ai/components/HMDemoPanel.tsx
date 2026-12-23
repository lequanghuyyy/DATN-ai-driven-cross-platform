import { useEffect, useRef, useState, type FormEvent } from 'react';
import { demoCatalog, runScenario, type DemoCatalog, type DemoResult, type DemoSKU } from '../../../api/hm-demo';
import { Button } from '../../../components/ui/Button';
import { Modal } from '../../../components/ui/Modal';
import { presentApiError } from '../../../core/api-error';

type Props = {
  selected?: string;
  onResult: (result: DemoResult, sku: string) => void;
};
const field = 'mt-1 block w-full min-w-0 rounded-lg border border-outline-variant bg-pure-white p-2 font-body text-sm text-on-surface tabular-nums focus:ring-2 focus:ring-carbon';
const label = 'block min-w-0 font-body text-xs font-semibold text-graphite';

export function HMDemoPanel({ selected, onResult }: Props) {
  const [open, setOpen] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const [catalog, setCatalog] = useState<DemoCatalog>();
  const [item, setItem] = useState<DemoSKU>();
  const [problem, setProblem] = useState('');
  const [saving, setSaving] = useState(false);
  const [result, setResult] = useState('');
  const lock = useRef(false);
  const preferred = useRef(selected);

  useEffect(() => {
    if (!open) return;
    const controller = new AbortController();
    setProblem('');
    setCatalog(undefined);
    setItem(undefined);
    demoCatalog(controller.signal).then((data) => {
      if (controller.signal.aborted) return;
      setItem(data.items.find((i) => i.variant_id === preferred.current) ?? data.items[0]);
      setCatalog(data);
    }).catch((err) => {
      if (!controller.signal.aborted) setProblem(presentApiError(err).detail);
    });
    return () => controller.abort();
  }, [open, attempt]);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (lock.current || !catalog || !item || problem) return;
    const data = new FormData(event.currentTarget);
    lock.current = true;
    setSaving(true);
    setResult('');
    try {
      const res = await runScenario({
        variant_id: item.variant_id, previous_batch: item.batch, version: item.version, period: catalog.period,
        from: String(data.get('from')), stock: Number(data.get('stock')), daily: Number(data.get('daily')),
        channels: item.channels || Number(data.get('channels')), share_a: Number(data.get('share') ?? 100),
        flash: Number(data.get('flash')), delay: Number(data.get('delay')),
      });
      setResult(`${item.sku} · Lượt ${res.batch.slice(0, 8)} · ${res.date}. ${res.pending ? 'Chờ hai kênh đồng bộ rồi bấm Tính lại.' : 'Đã tính lại. Xem lý do và duyệt nếu phù hợp.'}`);
      onResult(res, item.sku);
      setOpen(false);
    } catch (err) {
      preferred.current = item.variant_id;
      setProblem(presentApiError(err).detail);
    } finally {
      lock.current = false;
      setSaving(false);
    }
  }

  return (
    <div className="flex flex-wrap items-center justify-between gap-3 rounded-card border border-outline-variant bg-surface-container-low px-4 py-3">
      <div role="status" className="min-w-0 flex-1 basis-60 font-body text-body-sm text-graphite">
        {result || 'Thử tốc độ bán, tồn và độ trễ cho một SKU trong kỳ 24 giờ hiện tại.'}
      </div>
      <Button onClick={() => { preferred.current = selected; setOpen(true); }}>Mô phỏng H&amp;M</Button>
      <Modal open={open} title="Mô phỏng một SKU" onClose={() => { if (!lock.current) setOpen(false); }}
        description="Tồn và kênh sẽ thay đổi trong kho demo. Lịch sử giả lập chỉ dùng cho dự báo 24 giờ, không tạo đơn hay doanh thu.">
        {problem ? <div role="alert" className="space-y-3 font-body text-sm"><p>{problem}</p>
          <Button variant="secondary" onClick={() => setAttempt((v) => v + 1)}>Tải lại danh mục</Button>
        </div> : catalog && item ? (
          <form onSubmit={submit}>
            <fieldset disabled={saving} className="min-w-0 space-y-4">
              <label className={label}>Sản phẩm · {catalog.items.length} SKU
                <select className={field} value={item.variant_id} onChange={(e) => setItem(catalog.items.find((i) => i.variant_id === e.target.value))}>
                  {catalog.items.map((i) => <option key={i.variant_id} value={i.variant_id}>{i.sku} · {i.name} · {i.channels} kênh</option>)}
                </select>
              </label>
              <ScenarioFields key={item.variant_id} item={item} catalog={catalog} />
            </fieldset>
            <div className="mt-5 flex flex-wrap justify-end gap-2">
              <Button variant="ghost" disabled={saving} onClick={() => setOpen(false)}>Huỷ</Button>
              <Button type="submit" loading={saving} loadingLabel="Đang dự báo…">Cập nhật kho demo và dự báo</Button>
            </div>
          </form>
        ) : <p role="status">Đang đọc tồn và kênh…</p>}
      </Modal>
    </div>
  );
}

function ScenarioFields({ item, catalog }: { item: DemoSKU; catalog: DemoCatalog }) {
  const [channels, setChannels] = useState(item.channels || 2);
  const [share, setShare] = useState(60);
  const [stock, setStock] = useState(String(item.stock));
  return <>
    <p className="font-body text-xs text-graphite">Mã H&amp;M {item.article_id} · FREE · {item.has_image ? 'Đã có ảnh' : 'Thiếu ảnh đúng màu'}
      {item.batch && ` · Lượt trước ${item.batch.slice(0, 8)}`}</p>
    <div className="grid min-w-0 grid-cols-2 gap-3">
      <label className="col-span-2 block min-w-0 text-xs font-semibold text-graphite sm:col-span-1">Lịch sử từ ngày
        <input className={field} name="from" type="date" min={catalog.earliest} max={catalog.latest} defaultValue={catalog.earliest} required />
      </label>
      <label className="col-span-2 block min-w-0 text-xs font-semibold text-graphite sm:col-span-1">Tồn kho demo
        <input className={field} name="stock" type="number" min={0} max={10000} value={stock} onChange={(e) => setStock(e.target.value)} required />
      </label>
      <label className={label}>Sản phẩm / ngày
        <input className={field} name="daily" type="number" min={0} max={1000} defaultValue={3} required />
      </label>
      <label className={label}>Flash ngày cuối (×)
        <input className={field} name="flash" type="number" min={1} max={20} defaultValue={1} required />
      </label>
      <label className={label}>Kênh mô phỏng
        <select className={field} name="channels" value={channels} disabled={item.channels > 0} onChange={(e) => setChannels(Number(e.target.value))}>
          <option value="0">Chưa đăng</option><option value="1">Chỉ kênh A</option><option value="2">Hai kênh A và B</option>
        </select>
      </label>
      <label className={label}>Trễ đồng bộ (giây)
        <input className={field} name="delay" type="number" min={0} max={86400} defaultValue={120} required />
      </label>
    </div>
    {channels === 2 && <label className={label}>Tỷ trọng bán · A {share}% / B {100 - share}%
      <input type="range" name="share" className="mt-1 block w-full accent-carbon" min={0} max={100} value={share} onChange={(e) => setShare(Number(e.target.value))} />
    </label>}
    <div className="rounded-lg bg-surface-container-low p-3 text-sm text-on-surface">
      <strong>Tồn {item.stock} → {stock || '…'} · {channels} kênh</strong>
      <p className="mt-1 text-xs">Kỳ {catalog.period} lúc 08 giờ. {item.channels === 0 && channels > 0 && 'Kênh mới sẽ được giữ lại. '}
        {channels < 2 ? 'Cần hai kênh để gợi ý đổi tồn.' : 'Bạn sẽ duyệt riêng nếu có gợi ý đổi tồn.'}</p>
    </div>
  </>;
}
