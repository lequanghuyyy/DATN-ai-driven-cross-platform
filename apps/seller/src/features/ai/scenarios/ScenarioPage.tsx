import { useRef, useState } from 'react';
import { href, navigate } from '../../../app/routes';
import { Button } from '../../../components/ui/Button';
import { type Scenario, type Variant } from './scenarioApi';
import { changePreset, datedDays, dateLabel, historyLengths, manual, names, parseFile, presets, resizeHistory, sample, sum, type Preset } from './scenarioData';
import { ScenarioApproval } from './ScenarioApproval';
import { ScenarioResult } from './ScenarioResult';
import { useCatalog, useScenario } from './useScenario';

const field = 'mt-1 w-full min-w-0 rounded-lg border border-outline-variant bg-pure-white px-3 py-2 text-sm font-normal text-on-surface';
const box = 'min-w-0 rounded-card border border-outline-variant bg-pure-white p-5';
const environment: Record<string, string> = { sandbox: 'Sandbox', development: 'Phát triển', production: 'Vận hành', simulated: 'Giả lập' };

export function ScenarioLink({ variantId }: { variantId?: string }) {
  const { catalog } = useCatalog();
  if (!catalog?.items?.length) return null;
  const selected = catalog.items.find(v => v.variant_id === variantId);
  return <div className="flex flex-wrap items-center justify-between gap-3 rounded-card border border-outline-variant bg-pure-white px-5 py-3">
    <p className="text-body-sm text-graphite">Chọn SKU để thử dự báo và chia tồn. Chạy thử giữ nguyên kho. Đẩy tồn cần duyệt riêng.</p>
    <Button variant="secondary" onClick={() => navigate(href({ name: 'ai-scenarios' }) + (selected ? '?variant=' + encodeURIComponent(selected.variant_id) : ''))}>Kiểm thử AI</Button>
  </div>;
}

function normalize(value: string) {
  return value.trim().toLowerCase().normalize('NFD').replace(/[\u0300-\u036f]/g, '').replaceAll('đ', 'd');
}

export function ScenarioPage() {
  const { catalog, error, refresh } = useCatalog();
  const [id, setId] = useState(() => new URLSearchParams(window.location.search).get('variant'));
  const [query, setQuery] = useState('');
  const [virtual, setVirtual] = useState<boolean>();
  const selected = catalog?.items.find(item => item.variant_id === id);
  const simulated = virtual ?? selected?.virtual ?? false;
  const search = normalize(query);
  const matches = (catalog?.items ?? []).filter(item => normalize(
    [item.product_name, item.sku, item.color, item.size].join(' '),
  ).includes(search));
  const options = matches.filter(item => item.virtual === simulated).sort((a, b) =>
    Number(!!a.blocked) - Number(!!b.blocked) || Number(!a.budget) - Number(!b.budget) ||
    b.channels.length - a.channels.length || Number(a.mode !== 'shared') - Number(b.mode !== 'shared') ||
    b.budget - a.budget);
  const v = id ? options.find(item => item.variant_id === id) : options[0];
  function changeScope(next: boolean) {
    if (next !== simulated) {
      setVirtual(next);
      setId(null);
    }
  }
  return <section className="mx-auto flex w-full max-w-[1100px] flex-col gap-5 py-7 text-body-sm text-on-surface">
    <div className="flex flex-wrap items-center justify-between gap-2">
      <Button variant="ghost" size="sm" onClick={() => navigate('/ai')}>← Trở về Trợ lý AI</Button>
      <Button variant="secondary" size="sm" onClick={refresh}>Tải lại kho và liên kết</Button>
    </div>
    <div className="flex flex-wrap items-center justify-between gap-3">
      <h1 className="font-display text-3xl font-bold">Kiểm thử AI</h1>
      <strong className="rounded-full bg-badge-progress-bg px-4 py-2 text-badge-progress-text">Chạy thử không thay đổi kho</strong>
    </div>
    {error ? <p role="alert">{error}</p> : !catalog ? <p role="status">Đang kiểm tra liên kết…</p> : !catalog.items.length ? <p>Chưa có SKU đang hoạt động trong cửa hàng.</p> : <>
      <div className={box}>
        <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
          <h2 className="font-display text-lg font-semibold">Chọn sản phẩm</h2>
          <div role="group" aria-label="Loại kênh" className="flex flex-wrap gap-1 rounded-control bg-surface-container-low p-1">
            {[false, true].map(scope => <button type="button" key={String(scope)} aria-pressed={simulated === scope}
              className={`min-h-9 rounded-control px-3 text-caption font-semibold ${simulated === scope ? 'bg-carbon text-pure-white' : 'text-on-surface-variant hover:bg-pure-white'}`}
              onClick={() => changeScope(scope)}>
              {scope ? 'Kênh giả lập' : 'Kênh đang liên kết'} ({matches.filter(item => item.virtual === scope).length})
            </button>)}
          </div>
        </div>
        <div className="grid min-w-0 gap-3 md:grid-cols-[1fr_2fr]">
          <label className="min-w-0 font-semibold">Tìm sản phẩm
            <input type="search" className={field} placeholder="Tên, SKU, màu, kích cỡ" value={query}
              onChange={e => { setVirtual(simulated); setQuery(e.target.value); setId(null); }} />
          </label>
          <label className="min-w-0 font-semibold">Sản phẩm và SKU
            <select className={field} disabled={!options.length} value={v?.variant_id ?? ''} onChange={e => { setId(e.target.value); setVirtual(simulated); }}>
              {!v && <option value="" disabled>{options.length ? 'Chọn lại SKU' : 'Không có SKU phù hợp'}</option>}
              {options.map(item => <option key={item.variant_id} value={item.variant_id}>
                {[item.product_name, item.sku, item.color, item.size, item.blocked ? 'Chưa sẵn sàng' : item.virtual ? '' : `${item.channels.length} kênh`].filter(Boolean).join(' · ')}
              </option>)}
            </select>
          </label>
        </div>
        {!v ? <p role="status" className="mt-3 text-graphite">
          {options.length ? 'SKU đã chọn không còn trong nhóm này. Hãy chọn lại sản phẩm.' : 'Không tìm thấy SKU trong nhóm này.'}
          {!options.length && matches.length > 0 && <Button variant="ghost" size="sm" onClick={() => changeScope(!simulated)}>
            {simulated ? 'Xem kênh đang liên kết' : 'Xem kênh giả lập'}
          </Button>}
        </p> : <>
          <div className="mt-4 flex flex-wrap items-center gap-x-5 gap-y-2 border-t border-outline-variant pt-4">
            <strong className="min-w-0 flex-auto [overflow-wrap:anywhere]">{v.product_name} · {v.sku}</strong>
            <span>Tồn online <strong>{v.budget} chiếc</strong>{!v.virtual && (v.mode === 'shared' ? ' · Tồn chung' : ' · Chia riêng')}</span>
            <span className="text-graphite">Giữ online {v.held} · Tại quầy {v.pos}</span>
            {v.product_id && <a className="font-semibold underline" href={`/products/${v.product_id}?allocation=1&sku=${encodeURIComponent(v.sku)}`}>Chừa hàng cho POS</a>}
          </div>
          {v.blocked ? <p className="mt-3 text-error" role="alert">{v.blocked}</p> : <>
            {v.virtual && <p className="mt-3 rounded-control bg-badge-blocked-bg p-3 text-badge-blocked-text">SKU chưa có kênh tham gia phân bổ. Bốn kênh dưới đây chỉ dùng để mô phỏng với tồn online hiện tại.</p>}
            {!v.virtual && !v.execution_enabled && v.channels.length > 1 && <p className="mt-3 text-graphite">SKU này chỉ hỗ trợ mô phỏng. Chỉ SKU được cấp quyền và xác minh đầy đủ các kênh tham gia (2–4 kênh) mới có thể đẩy tồn từ PA3.</p>}
            {v.channels.length === 1 && <p className="mt-3 text-graphite">Chỉ thử dự báo. Cần ít nhất 2 kênh để so sánh tồn chung và chia riêng.</p>}
            {!v.budget && <p className="mt-3 text-graphite">Chưa có tồn online để chia. Bạn vẫn có thể thử dự báo.</p>}
          </>}
        </>}
      </div>
      {v && !v.blocked && <ScenarioEditor key={v.variant_id} variant={v} refresh={() => { setId(v.variant_id); setVirtual(v.virtual); refresh(); }} />}
    </>}
  </section>;
}

function ScenarioEditor({ variant, refresh }: { variant: Variant; refresh: () => void }) {
  const [data, setData] = useState(() => sample(variant, 1));
  const [preset, setPreset] = useState<Preset>('even');
  const [reading, setReading] = useState(false);
  const { error, result, busy, clear, run, setError } = useScenario();
  const output = useRef<HTMLDivElement>(null);
  const direct = data.source === 'manual';
  const imported = data.source === 'hm_user';
  const length = data.days.length;
  const lengths = historyLengths.includes(length) ? historyLengths : [length, ...historyLengths];
  const n = variant.channels.length;
  const receipt = data.simulated_receipt ?? 0;
  const validReceipt = Number.isInteger(receipt) && receipt >= 0 && receipt <= 10000;
  const canSample = !direct && n > 1;
  const second = data.channels[0]?.after_day_14 != null;
  const total = sum(data.days.map(d => d.quantity));
  const percent = sum(data.channels.map(c => c.percent ?? 0));
  const after = sum(data.channels.map(c => c.after_day_14 ?? 0));
  const invalid = !direct && (percent !== 100 || (second && after !== 100));
  function update(next: Scenario) { clear(); setData(next); }
  function choose(next: Preset) { setPreset(next); update(changePreset(data, next)); }
  function synthetic(units: number) {
    const next = imported ? sample(variant, units) : sample(variant, units, data.target_date, data.days.length);
    if (direct || imported) setPreset('even');
    update({ ...next, channels: direct || imported ? next.channels : data.channels, seed: data.seed, simulated_receipt: receipt });
  }
  function changeLength(length: number) {
    if (second && length <= 14) setPreset('custom');
    update(resizeHistory(data, length));
  }
  async function calculate(regenerate = false) {
    if (invalid || !validReceipt || reading || busy) return;
    const next = regenerate ? { ...data, seed: (data.seed + 1) % 2147483647 } : data;
    if (regenerate) setData(next);
    await run(next);
    output.current?.scrollIntoView?.({ block: 'nearest' });
  }
  function changeDay(index: number, value: number, column?: number) {
    const next = structuredClone(data);
    const day = next.days[index];
    if (!day) return;
    if (column == null) day.quantity = value;
    else {
      const daily = next.channels[column]?.daily;
      if (daily) daily[index] = value;
      day.quantity = sum(next.channels.map(c => c.daily?.[index] ?? 0));
    }
    update(next);
  }
  async function openFile(file: File) {
    clear();
    setReading(true);
    try {
      if (file.size > 16384) throw Error('Tệp vượt giới hạn 16 KB.');
      const next = parseFile(await file.text(), data);
      setPreset('even');
      update(next);
    } catch (e) {
      setError(e instanceof SyntaxError ? 'Tệp JSON không hợp lệ.' : e instanceof Error ? e.message : 'Không đọc được tệp.');
    } finally { setReading(false); }
  }
  return <>
    <form onSubmit={e => { e.preventDefault(); void calculate(); }}>
      <fieldset disabled={reading} className="grid min-w-0 gap-5 lg:grid-cols-2">
        <div className={box}>
          <h2 className="font-display text-lg font-semibold">1. Lịch sử bán</h2>
          <div className="my-3 flex flex-wrap gap-2">
            <Button type="button" variant="secondary" size="sm" onClick={() => synthetic(1)}>1 chiếc/ngày</Button>
            <Button type="button" variant="secondary" size="sm" onClick={() => synthetic(40)}>Nhu cầu cao · 40/ngày</Button>
            <Button type="button" variant="secondary" size="sm" disabled={direct} onClick={() => update(manual(data))}>Nhập từng kênh</Button>
          </div>
          {variant.sku.startsWith('HM-') && <label className="block font-semibold">Nạp tệp H&amp;M (.json)
            <input className={field} type="file" accept=".json,application/json" onChange={e => {
              const file = e.target.files?.[0]; e.target.value = '';
              if (file) void openFile(file);
            }} />
          </label>}
          <p className="mt-2 text-caption text-graphite">{imported ? 'H&M do người dùng cung cấp. Ngày gốc được giữ nguyên. Máy chủ không xác thực tệp CSV.' : direct ? 'Số bán giả định từng kênh. Mở bảng bên dưới để sửa.' : 'Dữ liệu giả lập hoàn toàn. Có thể sửa số bán từng ngày.'}</p>
          <div className="mt-4 grid gap-3 sm:grid-cols-2">
            <label className="min-w-0 font-semibold">Ngày dự báo
              <input type="date" required disabled={imported} min="1900-01-01" max="9999-12-31" className={field} value={data.target_date} onChange={e => update({ ...data, target_date: e.target.value, days: datedDays(e.target.value, data.days.map(d => d.quantity)) })} />
            </label>
            <label className="min-w-0 font-semibold">Số ngày lịch sử
              <select className={field} disabled={imported} value={data.days.length} onChange={e => changeLength(Number(e.target.value))}>
                {lengths.map(days => <option value={days} key={days}>{days} ngày</option>)}
              </select>
            </label>
          </div>
          <p className="mt-4 font-semibold">{data.days.length} ngày · {total} chiếc</p>
          {data.target_date && <p className="text-graphite">{dateLabel(data.days[0]?.date ?? '')} – {dateLabel(data.days.at(-1)?.date ?? '')}{imported && ' · Ngày gốc H&M'}</p>}
          {canSample && <p className="mt-2 text-caption text-graphite">“Tạo lại lịch sử” phân bổ lại lượt bán theo kênh, giữ nguyên tổng từng ngày.</p>}
          {canSample && <details className="mt-4 border-t border-outline-variant pt-3">
            <summary className="cursor-pointer font-semibold">Cài đặt nâng cao</summary>
            <label className="mt-3 block font-semibold">Mã mẫu (seed)
              <input className={field} type="number" required min={0} max={2147483646} value={data.seed} onChange={e => update({ ...data, seed: Number(e.target.value) })} />
            </label>
            <p className="mt-2 text-caption text-graphite">Giữ nguyên mã, số bán và tỷ lệ để lặp lại cùng lịch sử theo kênh.</p>
          </details>}
        </div>
        <div className={box}>
          <h2 className="font-display text-lg font-semibold">2. Kịch bản {n} kênh{variant.virtual && ' giả lập'}</h2>
          {canSample && <label className="mt-3 block font-semibold">Xác suất phát sinh lượt bán
            <select value={preset} className={field} onChange={e => choose(e.target.value as Preset)}>
              {Object.entries(presets).filter(([key]) => n > 2 || key !== 'two').map(([key, p]) => <option key={key} disabled={key === 'switch' && data.days.length <= 14} value={key}>{p.name}</option>)}
            </select>
          </label>}
          <div className="mt-2 divide-y divide-outline-variant">
            {variant.channels.map((c, i) => <div key={c.channel_id} className="flex flex-wrap items-center gap-3 py-2">
              <div className="flex-1"><strong>{names[c.code]}</strong><p className="text-caption text-graphite">{environment[c.environment] ?? c.environment}{!variant.virtual && ` · Đang hiển thị ${c.quota}`}</p></div>
              {direct ? <strong>{sum(data.channels[i]?.daily ?? [])} chiếc</strong> : n === 1 ? <strong>100%</strong> : (second ? ['percent', 'after_day_14'] as const : ['percent'] as const).map(key =>
                <label key={key} className="w-20 text-caption">{key === 'percent' ? second ? '1–14 (%)' : 'Tỷ lệ (%)' : 'Từ 15 (%)'}
                  <input aria-label={names[c.code] + (key === 'percent' ? ' (%)' : ' từ ngày 15 (%)')} type="number" min={0} max={100} required className={field}
                    value={data.channels[i]?.[key]} onChange={e => {
                      if (!second) setPreset('custom');
                      update({ ...data, channels: data.channels.map((col, j) => j === i ? { ...col, [key]: Number(e.target.value) } : col) });
                    }} />
                </label>)}
            </div>)}
          </div>
          {canSample && <p className={invalid ? 'text-error' : 'text-graphite'}>Tổng {percent}%{second && ` / ${after}%`}. {invalid ? 'Mỗi giai đoạn phải đủ 100%.' : 'Các tỷ lệ này dùng để tạo lịch sử bán thử. AI-02 ước tính lại tỷ trọng từ lịch sử đó.'}</p>}
        </div>
        {n > 1 && <div className={`${box} lg:col-span-2`}>
          <h2 className="font-display text-lg font-semibold">3. Nhập hàng giả lập</h2>
          <div className="mt-3 flex flex-wrap items-end gap-3">
            <label className="min-w-0 font-semibold">Nhập thêm (chiếc)
              <input className={field} type="number" required min={0} max={10000} value={Number.isNaN(receipt) ? '' : receipt}
                onChange={e => update({ ...data, simulated_receipt: e.target.valueAsNumber })} />
            </label>
            <Button variant="secondary" onClick={() => update({ ...data, simulated_receipt: 100 })}>Thử +100</Button>
            {receipt !== 0 && <Button variant="ghost" onClick={() => update({ ...data, simulated_receipt: 0 })}>Đặt lại</Button>}
            {validReceipt && <p className="rounded-control bg-surface-container-low px-4 py-2 tabular-nums sm:ml-auto">
              {receipt ? 'Tồn giả lập' : 'Tồn online'} <strong>{receipt > 0 && `${variant.budget} + ${receipt} = `}{variant.budget + receipt} chiếc</strong>
            </p>}
          </div>
          {!validReceipt && <p role="alert" className="mt-2 text-error">Nhập số nguyên từ 0 đến 10.000 chiếc.</p>}
          <p className="mt-3 text-graphite">{receipt === 0
            ? 'Giữ mức 0 để dùng tồn hiện tại. Nhập thêm để so sánh đề xuất trước và sau khi hàng về.'
            : 'Chỉ mô phỏng. Không tạo phiếu nhập, lập kế hoạch hoặc đẩy tồn lên kênh.'}</p>
        </div>}
      </fieldset>
      <details key={data.source} open={direct || undefined} className={`${box} mt-4`}>
        <summary className="cursor-pointer font-semibold">Bảng bán từng ngày · {data.days.length} ngày</summary>
        <div className="mt-3 max-h-80 overflow-auto">
          <table className="w-full text-right tabular-nums"><thead className="sticky top-0 bg-pure-white"><tr><th className="text-left">Ngày</th><th>Tổng</th>{(direct || result) && variant.channels.map(c => <th key={c.code} className="px-2">{names[c.code]}</th>)}</tr></thead>
            <tbody>{data.days.map((d, i) => <tr key={i} className="border-t border-outline-variant">
              <th className="whitespace-nowrap py-2 text-left font-normal">{dateLabel(d.date)}</th>
              <td>{direct || imported ? d.quantity : <input type="number" aria-label={d.date} min={0} max={10000} required className="w-24 rounded border border-outline-variant p-1 text-right" value={d.quantity} onChange={e => changeDay(i, Number(e.target.value))} />}</td>
              {(direct || result) && variant.channels.map((c, j) => <td key={c.channel_id} className="px-2">{direct ? <input type="number" min={0} max={10000} required aria-label={d.date + ' ' + names[c.code]} className="w-20 rounded border border-outline-variant p-1 text-right" value={data.channels[j]?.daily?.[i]} onChange={e => changeDay(i, Number(e.target.value), j)} /> : result?.history_by_channel_id[c.channel_id]?.[i]}</td>)}
            </tr>)}</tbody>
          </table>
        </div>
      </details>
      <div className="mt-4 flex flex-wrap items-center justify-between gap-3">
        <span className="text-graphite">Chỉ tính thử. Không tạo đơn, giữ hàng hay gửi hạn mức lên kênh.</span>
        <div className="flex flex-wrap gap-2">
          {canSample && <Button variant="secondary" disabled={invalid || reading || busy}
            onClick={e => { if (e.currentTarget.form?.reportValidity()) void calculate(true); }}>Tạo lại lịch sử</Button>}
          <Button type="submit" loading={busy} loadingLabel="Đang tính…" disabled={invalid || reading || busy}>Chạy thử</Button>
        </div>
      </div>
    </form>
    <div ref={output} aria-live="polite">
      {error && <p className="text-error" role="alert">{error}</p>}
      {result && <ScenarioResult report={result} />}
      {!busy && receipt === 0 && <ScenarioApproval key={result?.read_at ?? 'restore'} variant={variant} report={result} refresh={refresh} />}
    </div>
  </>;
}
