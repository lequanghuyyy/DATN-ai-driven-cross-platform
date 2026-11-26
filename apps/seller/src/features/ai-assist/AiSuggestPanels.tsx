import { useEffect, useRef, useState, type ReactNode } from 'react';
import { navigate } from '../../app/routes';
import {
  llmErrorMessage, suggestProduct, suggestVariants,
  type LlmProductSuggestion, type LlmVariantSuggestion,
} from '../../api/llm';
import { Button } from '../../components/ui/Button';
import { useLlmStatus } from './useLlmStatus';

const NOTE_MIN = 3;
const NOTE_MAX = 800;

const formatVnd = (value: number) => `${new Intl.NumberFormat('vi-VN').format(value)} ₫`;

/** The labels of the form's "Tình trạng" box. */
const CONDITION_LABELS = { new: 'Mới', used: 'Đã qua sử dụng', refurbished: 'Tân trang', for_parts: 'Lấy linh kiện' } as const;

/** "Dài 1500 × rộng 1200 × cao 300 mm · 250 g", or a dash when the AI gave none. */
function describeMeasurements(suggestion: Pick<LlmProductSuggestion, 'length_mm' | 'width_mm' | 'height_mm' | 'weight_grams'>): string {
  const sizes = [['Dài', suggestion.length_mm], ['rộng', suggestion.width_mm], ['cao', suggestion.height_mm]] as const;
  const size = sizes.filter(([, value]) => value != null).map(([label, value]) => `${label} ${value}`).join(' × ');
  const parts = [size ? `${size} mm` : '', suggestion.weight_grams != null ? `${suggestion.weight_grams} g` : ''].filter(Boolean);
  return parts.length > 0 ? parts.join(' · ') : '—';
}

/**
 * The shared frame of the "Gợi ý bằng AI" boxes: a closed one-line bar, and when opened either the working area or a
 * plain explanation of why it cannot work yet. Suggestions are drafts; nothing here saves anything.
 */
function AssistFrame({ title, caption, children }: { title: string; caption: string; children: ReactNode }) {
  const { status } = useLlmStatus();
  const [open, setOpen] = useState(false);
  const ready = status.state === 'ready';
  return (
    <section aria-label={title} className="grid gap-3 rounded-control border border-line bg-surface-container-low p-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex min-w-0 items-start gap-3">
          <span className="material-symbols-outlined mt-0.5 text-xl text-carbon" aria-hidden="true">auto_awesome</span>
          <div className="min-w-0">
            <h3 className="font-display font-bold">{title}</h3>
            <p className="font-body text-caption text-graphite">{caption}</p>
          </div>
        </div>
        <Button type="button" size="sm" variant={open ? 'ghost' : 'secondary'} aria-expanded={open} onClick={() => setOpen((value) => !value)}>
          {open ? 'Đóng' : 'Gợi ý bằng AI'}
        </Button>
      </div>
      {open && status.state === 'loading' ? <p role="status" className="font-body text-caption text-graphite">Đang kiểm tra Trợ lý AI…</p> : null}
      {open && status.state === 'error' ? <p role="alert" className="font-body text-body-sm text-error">Không kiểm tra được Trợ lý AI. Hãy tải lại trang rồi thử lại.</p> : null}
      {open && status.state === 'not-ready' ? (
        <div className="grid gap-2 rounded-control border border-dashed border-outline-variant bg-pure-white p-3">
          <p className="font-body text-body-sm text-on-surface">Trợ lý AI chưa được cài đặt.</p>
          <p className="font-body text-caption text-graphite">Quản trị viên cần chọn nhà cung cấp, nhập model và API key trong Cài đặt → Trợ lý AI. Sau đó nút này dùng được ngay.</p>
          <Button type="button" size="sm" variant="secondary" className="justify-self-start" onClick={() => navigate('/settings?section=llm')}>Mở Cài đặt Trợ lý AI</Button>
        </div>
      ) : null}
      {open && ready ? children : null}
    </section>
  );
}

/** One request at a time; a newer request or leaving the screen cancels the older one. */
function useSuggestion<T>() {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [result, setResult] = useState<T | null>(null);
  const controller = useRef<AbortController | null>(null);
  useEffect(() => () => controller.current?.abort(), []);
  const run = async (call: (signal: AbortSignal) => Promise<T>) => {
    controller.current?.abort();
    const mine = new AbortController();
    controller.current = mine;
    setBusy(true);
    setError(null);
    try {
      const value = await call(mine.signal);
      if (!mine.signal.aborted) setResult(value);
    } catch (cause) {
      if (!mine.signal.aborted) { setResult(null); setError(llmErrorMessage(cause)); }
    } finally {
      if (!mine.signal.aborted) setBusy(false);
    }
  };
  return { busy, error, result, run, clear: () => { setResult(null); setError(null); } };
}

function NoteField({ id, label, placeholder, value, onChange, disabled }: { id: string; label: string; placeholder: string; value: string; onChange: (value: string) => void; disabled: boolean }) {
  return (
    <label className="grid gap-1 font-body text-caption font-semibold text-on-surface" htmlFor={id}>{label}
      <textarea id={id} rows={3} maxLength={NOTE_MAX} value={value} disabled={disabled} placeholder={placeholder} onChange={(event) => onChange(event.target.value)}
        className="rounded-control border border-outline-variant bg-pure-white p-3 text-body-sm font-normal placeholder:text-graphite/70 focus:border-carbon focus:outline-none focus:ring-2 focus:ring-carbon/20" />
      <span className="text-right font-normal text-graphite">{value.length}/{NOTE_MAX}</span>
    </label>
  );
}

function Warnings({ items }: { items: string[] }) {
  if (items.length === 0) return null;
  return (
    <ul className="grid gap-1 rounded-control bg-secondary-fixed/60 p-3 font-body text-caption text-on-surface" aria-label="Lưu ý về gợi ý">
      {items.map((item) => <li key={item}>• {item}</li>)}
    </ul>
  );
}

function VariantTable({ variants, onPick, picked }: { variants: LlmVariantSuggestion[]; onPick?: (variant: LlmVariantSuggestion) => void; picked?: Set<string> }) {
  if (variants.length === 0) return <p className="font-body text-caption text-graphite">AI không đề xuất biến thể nào.</p>;
  return (
    <div className="overflow-x-auto">
      <table className="w-full min-w-[420px] text-left font-body text-caption">
        <caption className="sr-only">Biến thể được gợi ý</caption>
        <thead><tr className="border-b border-line text-graphite"><th className="py-1 pr-3 font-semibold">SKU</th><th className="py-1 pr-3 font-semibold">Màu</th><th className="py-1 pr-3 font-semibold">Kích cỡ</th><th className="py-1 pr-3 font-semibold">Giá gợi ý</th>{onPick ? <th className="py-1"><span className="sr-only">Chọn</span></th> : null}</tr></thead>
        <tbody>
          {variants.map((variant) => (
            <tr key={variant.sku} className="border-b border-line/60">
              <td className="py-1.5 pr-3 font-mono">{variant.sku}</td>
              <td className="py-1.5 pr-3">{variant.color}</td>
              <td className="py-1.5 pr-3">{variant.size}</td>
              <td className="py-1.5 pr-3">{variant.price_minor != null ? formatVnd(variant.price_minor) : '—'}</td>
              {onPick ? <td className="py-1 text-right">
                <Button type="button" size="sm" variant={picked?.has(variant.sku) ? 'ghost' : 'secondary'} onClick={() => onPick(variant)} aria-label={`Dùng ${variant.sku}`}>{picked?.has(variant.sku) ? 'Đã dùng' : 'Dùng'}</Button>
              </td> : null}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/** "Gợi ý bằng AI" on the create-product form: a short note in, a draft out, applied to the form only on a click. */
export function AiProductSuggestion({ category, masterSku, onApply }: { category: string; masterSku: string; onApply: (suggestion: LlmProductSuggestion) => void }) {
  const [note, setNote] = useState('');
  const [applied, setApplied] = useState(false);
  const { busy, error, result, run, clear } = useSuggestion<LlmProductSuggestion>();
  const tooShort = note.trim().length < NOTE_MIN;
  const generate = () => {
    setApplied(false);
    void run((signal) => suggestProduct({ hint: note.trim(), ...(category.trim() ? { category: category.trim() } : {}), ...(masterSku.trim() ? { master_sku: masterSku.trim() } : {}) }, signal));
  };
  return (
    <AssistFrame title="Gợi ý bằng AI" caption="Mô tả sản phẩm bằng vài từ, AI soạn sẵn tên, mô tả, thuộc tính và biến thể để bạn chỉnh lại.">
      <NoteField id="ai-product-note" label="Mô tả ngắn về sản phẩm" placeholder="Ví dụ: áo thun cotton nam, cổ tròn, có màu đen và trắng, size M đến XL" value={note} onChange={(value) => { setNote(value); clear(); setApplied(false); }} disabled={busy} />
      <div className="flex flex-wrap items-center gap-2">
        <Button type="button" size="sm" onClick={generate} disabled={tooShort} loading={busy} loadingLabel="AI đang soạn…">{result ? 'Tạo lại' : 'Tạo gợi ý'}</Button>
        <p className="font-body text-caption text-graphite">Chỉ nội dung mô tả và danh mục được gửi tới mô hình AI. Không gửi dữ liệu khách hàng, đơn hàng hay tồn kho.</p>
      </div>
      {error ? <p role="alert" className="font-body text-body-sm text-error">{error}</p> : null}
      {result ? (
        <div className="grid gap-3 rounded-control border border-line bg-pure-white p-4" aria-label="Gợi ý của AI">
          <dl className="grid gap-2 font-body text-body-sm sm:grid-cols-[9rem_1fr]">
            <dt className="font-semibold text-graphite">Tên sản phẩm</dt><dd className="font-semibold">{result.name}</dd>
            <dt className="font-semibold text-graphite">Master SKU</dt><dd className="font-mono">{result.master_sku}</dd>
            <dt className="font-semibold text-graphite">Danh mục</dt><dd>{result.category || '—'}</dd>
            <dt className="font-semibold text-graphite">Thương hiệu</dt><dd>{result.brand || '—'}</dd>
            <dt className="font-semibold text-graphite">Mô tả ngắn</dt><dd>{result.short_description || '—'}</dd>
            <dt className="font-semibold text-graphite">Mô tả</dt><dd className="whitespace-pre-line">{result.description || '—'}</dd>
            <dt className="font-semibold text-graphite">Thuộc tính</dt>
            <dd>{Object.keys(result.attributes).length === 0 ? '—' : <ul className="flex flex-wrap gap-2">{Object.entries(result.attributes).map(([key, value]) => <li key={key} className="rounded-full bg-surface-container-low px-3 py-1 text-caption"><strong>{key}:</strong> {value}</li>)}</ul>}</dd>
            <dt className="font-semibold text-graphite">Tình trạng</dt><dd>{result.condition ? CONDITION_LABELS[result.condition] : '—'}</dd>
            <dt className="font-semibold text-graphite">Kích thước, cân nặng</dt><dd>{describeMeasurements(result)}</dd>
          </dl>
          <div><h4 className="mb-1 font-body text-caption font-bold uppercase tracking-[0.1em] text-graphite">Biến thể đề xuất</h4><VariantTable variants={result.variants} /></div>
          <Warnings items={result.warnings} />
          <div className="flex flex-wrap items-center gap-3">
            <Button type="button" size="sm" onClick={() => { onApply(result); setApplied(true); }}>Áp dụng vào biểu mẫu</Button>
            {applied ? <p role="status" className="font-body text-caption font-semibold text-badge-progress-text">Đã điền vào biểu mẫu. Kiểm tra lại rồi bấm "Tạo sản phẩm".</p> : <p className="font-body text-caption text-graphite">AI chỉ soạn nháp. Chưa có gì được lưu.</p>}
          </div>
        </div>
      ) : null}
    </AssistFrame>
  );
}

export interface VariantSketch { sku: string; color: string; size: string }

/** "Gợi ý bằng AI" on the add-variant form: new colour/size combinations, each applied to the form with one click. */
export function AiVariantSuggestion({ productName, masterSku, category, existing, onPick }: {
  productName: string; masterSku: string; category: string; existing: VariantSketch[]; onPick: (variant: LlmVariantSuggestion) => void;
}) {
  const [note, setNote] = useState('');
  const [picked, setPicked] = useState<Set<string>>(new Set());
  const { busy, error, result, run } = useSuggestion<{ variants: LlmVariantSuggestion[]; warnings: string[] }>();
  const generate = () => {
    setPicked(new Set());
    void run((signal) => suggestVariants({
      product_name: productName,
      ...(masterSku.trim() ? { master_sku: masterSku.trim() } : {}),
      ...(category.trim() ? { category: category.trim() } : {}),
      ...(note.trim() ? { hint: note.trim() } : {}),
      existing: existing.slice(0, 200),
    }, signal));
  };
  return (
    <AssistFrame title="Gợi ý biến thể bằng AI" caption="AI đề xuất thêm màu và kích cỡ phù hợp. Chọn một dòng để điền vào biểu mẫu bên dưới.">
      <NoteField id="ai-variant-note" label="Ghi chú thêm (không bắt buộc)" placeholder="Ví dụ: thêm các màu tối, size lớn" value={note} onChange={setNote} disabled={busy} />
      <div className="flex flex-wrap items-center gap-2">
        <Button type="button" size="sm" onClick={generate} loading={busy} loadingLabel="AI đang soạn…">{result ? 'Tạo lại' : 'Gợi ý biến thể'}</Button>
        <p className="font-body text-caption text-graphite">Chỉ tên sản phẩm, danh mục và các màu/cỡ đã có được gửi tới mô hình AI.</p>
      </div>
      {error ? <p role="alert" className="font-body text-body-sm text-error">{error}</p> : null}
      {result ? (
        <div className="grid gap-3 rounded-control border border-line bg-pure-white p-4" aria-label="Biến thể AI đề xuất">
          <VariantTable variants={result.variants} picked={picked} onPick={(variant) => { onPick(variant); setPicked((current) => new Set(current).add(variant.sku)); }} />
          <Warnings items={result.warnings} />
        </div>
      ) : null}
    </AssistFrame>
  );
}
