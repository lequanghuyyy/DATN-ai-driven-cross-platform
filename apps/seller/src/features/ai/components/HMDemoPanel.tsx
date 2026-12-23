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
      setResult(res.pending ? `${item.name}: đã đổi số tồn demo. Kết quả hiện ngay bên dưới khi hai kênh nhận xong.` : `${item.name}: AI đã tính lại, xem kết quả ngay bên dưới.`);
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
    <section aria-label="Thử một tình huống" className="flex flex-wrap items-center justify-between gap-3 rounded-card bg-surface-container-low px-4 py-3">
      <div className="min-w-0 flex-1 basis-60 font-body">
        <h3 className="text-body-sm font-semibold text-on-surface">Thử một tình huống</h3>
        <p role="status" className="text-body-sm text-graphite">{result || 'Đặt số còn lại và tốc độ bán của một sản phẩm, xem AI gợi ý gì. Chỉ dùng kho demo.'}</p>
      </div>
      <Button variant="secondary" onClick={() => { preferred.current = selected; setOpen(true); }}>{result ? 'Thử lại' : 'Thử ngay'}</Button>
      <Modal open={open} title="Thử một tình huống" onClose={() => { if (!lock.current) setOpen(false); }}
        description="Thay đổi chỉ nằm trong kho demo, không tạo đơn hàng hay doanh thu.">
        {problem ? <div role="alert" className="space-y-3 font-body text-sm"><p>{problem}</p>
          <Button variant="secondary" onClick={() => setAttempt((v) => v + 1)}>Tải lại danh mục</Button>
        </div> : catalog && item ? (
          <form onSubmit={submit}>
            <fieldset disabled={saving} className="min-w-0 space-y-4">
              <label className={label}>Sản phẩm
                <select className={field} value={item.variant_id} onChange={(e) => setItem(catalog.items.find((i) => i.variant_id === e.target.value))}>
                  {catalog.items.map((i) => <option key={i.variant_id} value={i.variant_id}>{i.name} ({i.sku}){i.channels ? `, ${i.channels} kênh` : ''}</option>)}
                </select>
              </label>
              <ScenarioFields key={item.variant_id} item={item} catalog={catalog} />
            </fieldset>
            <div className="mt-5 flex flex-wrap justify-end gap-2">
              <Button variant="ghost" disabled={saving} onClick={() => setOpen(false)}>Huỷ</Button>
              <Button type="submit" loading={saving} loadingLabel="Đang dự báo…">Xem AI gợi ý</Button>
            </div>
          </form>
        ) : <p role="status">Đang đọc tồn và kênh…</p>}
      </Modal>
    </section>
  );
}

const presets = [
  { name: 'Sắp hết, bán rất chạy', stock: 2, daily: 15, share: 60 },
  { name: 'Sắp hết, bán vừa', stock: 3, daily: 6, share: 60 },
  { name: 'Còn nhiều hàng', stock: 60, daily: 4, share: 60 },
];

function Slider({ name, title, unit, value, max, onChange }: { name: string; title: string; unit: string; value: number; max: number; onChange: (value: number) => void }) {
  return (
    <div className="grid gap-1">
      <div className="flex items-end justify-between gap-3">
        <span className="font-body text-body-sm font-semibold text-on-surface">{title}</span>
        <span className="flex items-center gap-2 font-body text-body-sm text-graphite">
          <input aria-label={title} name={name} type="number" min={0} max={max} required value={value} onChange={(e) => onChange(Number(e.target.value))}
            className="w-20 rounded-control border border-outline-variant bg-pure-white px-2 py-1.5 text-right font-body text-body-sm font-semibold tabular-nums text-on-surface" />{unit}
        </span>
      </div>
      {/* The slider covers the everyday range; the box beside it takes larger numbers. */}
      <input type="range" aria-label={`${title}, kéo để đổi`} className="block w-full accent-carbon" min={0} max={Math.min(max, 100)} value={Math.min(value, 100)} onChange={(e) => onChange(Number(e.target.value))} />
    </div>
  );
}

function ScenarioFields({ item, catalog }: { item: DemoSKU; catalog: DemoCatalog }) {
  const [channels, setChannels] = useState(item.channels || 2);
  const [share, setShare] = useState(60);
  const [stock, setStock] = useState(item.stock);
  const [daily, setDaily] = useState(3);
  return <>
    <div className="flex flex-wrap gap-2" role="group" aria-label="Tình huống có sẵn">
      {presets.map((preset) => {
        const active = stock === preset.stock && daily === preset.daily && share === preset.share;
        return (
          <button key={preset.name} type="button" aria-pressed={active} onClick={() => { setStock(preset.stock); setDaily(preset.daily); setShare(preset.share); }}
            className={`rounded-full border px-3 py-1.5 font-body text-body-sm font-semibold ${active ? 'border-carbon bg-carbon text-pure-white' : 'border-outline-variant text-on-surface hover:bg-surface-container-low'}`}>{preset.name}</button>
        );
      })}
    </div>
    <Slider name="stock" title="Còn lại trong kho" unit="cái" value={stock} max={10000} onChange={setStock} />
    <Slider name="daily" title="Bán mỗi ngày" unit="cái" value={daily} max={1000} onChange={setDaily} />
    {channels === 2 && <label className="grid gap-1 font-body text-body-sm font-semibold text-on-surface">
      <span className="flex justify-between gap-3"><span>Kênh nào bán nhiều hơn</span><span className="font-normal text-graphite">A {share}%, B {100 - share}%</span></span>
      <input type="range" name="share" className="block w-full accent-carbon" min={0} max={100} value={share} onChange={(e) => setShare(Number(e.target.value))} />
    </label>}
    {channels < 2 ? <p className="font-body text-caption text-badge-blocked-text">Cần hai kênh thì AI mới so sánh được cách bán.</p> : null}
    <details className="rounded-control border border-outline-variant px-3 py-2">
      <summary className="cursor-pointer font-body text-body-sm font-semibold text-graphite">Tùy chọn khác</summary>
      <div className="mt-3 grid min-w-0 gap-3 sm:grid-cols-2">
        <label className={label}>Lịch sử bán từ ngày
          <input className={field} name="from" type="date" min={catalog.earliest} max={catalog.latest} defaultValue={catalog.earliest} required />
        </label>
        <label className={label}>Ngày cuối bán gấp mấy lần
          <input className={field} name="flash" type="number" min={1} max={20} defaultValue={1} required />
        </label>
        <label className={label}>Số kênh đang bán
          <select className={field} name="channels" value={channels} disabled={item.channels > 0} onChange={(e) => setChannels(Number(e.target.value))}>
            <option value="0">Chưa đăng</option><option value="1">Chỉ kênh A</option><option value="2">Hai kênh A và B</option>
          </select>
        </label>
        <label className={label}>Đơn về hệ thống chậm (giây)
          <input className={field} name="delay" type="number" min={0} max={86400} defaultValue={300} required />
        </label>
      </div>
    </details>
  </>;
}
