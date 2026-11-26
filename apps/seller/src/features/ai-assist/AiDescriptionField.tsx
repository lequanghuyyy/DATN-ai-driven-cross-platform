import { useEffect, useRef, useState } from 'react';
import { navigate } from '../../app/routes';
import { llmErrorMessage, suggestContent, type LlmContentRequest, type LlmContentSuggestion } from '../../api/llm';
import { Button } from '../../components/ui/Button';
import { useLlmStatus } from './useLlmStatus';

/** What the form did with a suggestion: the names of the fields it filled, and how to put them back. */
export type ContentApplied = { filled: string[]; undo: () => void };

const DESCRIPTION_MAX = 4000;

/**
 * The description box with a "Gợi ý mô tả" button in its top-right corner. One click sends what the seller has already
 * typed (name, category, brand, colours and sizes…) and the model writes the description and fills the fields that are
 * still empty. Nothing is saved, and the fields it changed can be put back with one click.
 */
export function AiDescriptionField({ id, label, value, onChange, buildRequest, apply }: {
  id: string;
  label: string;
  value: string;
  onChange: (value: string) => void;
  /** The product as typed so far, or null when there is not enough yet (no name). */
  buildRequest: () => LlmContentRequest | null;
  /** Puts a suggestion into the form and returns what it changed. */
  apply: (suggestion: LlmContentSuggestion) => ContentApplied;
}) {
  const { status } = useLlmStatus();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [applied, setApplied] = useState<ContentApplied | null>(null);
  const [warnings, setWarnings] = useState<string[]>([]);
  const [notice, setNotice] = useState<'name' | 'setup' | null>(null);
  const controller = useRef<AbortController | null>(null);
  useEffect(() => () => controller.current?.abort(), []);

  const generate = async () => {
    setError(null);
    setApplied(null);
    setWarnings([]);
    if (status.state !== 'ready') { setNotice('setup'); return; }
    const request = buildRequest();
    if (!request) { setNotice('name'); return; }
    setNotice(null);
    controller.current?.abort();
    const mine = new AbortController();
    controller.current = mine;
    setBusy(true);
    try {
      const suggestion = await suggestContent(request, mine.signal);
      if (!mine.signal.aborted) { setApplied(apply(suggestion)); setWarnings(suggestion.warnings); }
    } catch (cause) {
      if (!mine.signal.aborted) setError(llmErrorMessage(cause));
    } finally {
      if (!mine.signal.aborted) setBusy(false);
    }
  };

  return (
    <div className="grid gap-2 sm:col-span-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <label htmlFor={id} className="font-body text-body-sm font-semibold text-on-surface">{label}</label>
        <Button type="button" size="sm" variant="secondary" onClick={() => void generate()} loading={busy} loadingLabel="AI đang viết…"
          leadingIcon={<span className="material-symbols-outlined text-base" aria-hidden="true">auto_awesome</span>}>
          {value.trim() ? 'Viết lại bằng AI' : 'Gợi ý mô tả'}
        </Button>
      </div>
      <textarea id={id} rows={7} maxLength={DESCRIPTION_MAX} value={value} disabled={busy} onChange={(event) => { onChange(event.target.value); setApplied(null); setWarnings([]); }}
        placeholder="Mô tả sản phẩm. Hoặc nhập tên, danh mục rồi bấm “Gợi ý mô tả” để AI viết giúp và điền các ô còn trống."
        className="min-h-40 rounded-control border border-outline-variant bg-pure-white p-3 text-body-sm placeholder:text-graphite/70 focus:border-carbon focus:outline-none focus:ring-2 focus:ring-carbon/20 disabled:opacity-60" />
      <div className="flex flex-wrap items-center justify-between gap-2 font-body text-caption text-graphite">
        <span aria-live="polite">
          {busy ? 'AI đang viết dựa trên những gì bạn đã nhập…' : applied ? <>
            <strong className="text-badge-progress-text">AI đã điền: {applied.filled.join(', ')}.</strong> Hãy đọc lại trước khi tạo sản phẩm.
            {' '}<button type="button" className="font-semibold text-on-surface underline" onClick={() => { applied.undo(); setApplied(null); setWarnings([]); }}>Hoàn tác</button>
          </> : 'AI dùng tên, danh mục, màu và cỡ bạn đã nhập; chỉ điền các ô đang trống. Chưa có gì được lưu.'}
        </span>
        <span>{value.length}/{DESCRIPTION_MAX}</span>
      </div>
      {warnings.length > 0 ? (
        <ul className="grid gap-1 rounded-control bg-secondary-fixed/60 p-3 font-body text-caption text-on-surface" aria-label="Lưu ý về gợi ý">
          {warnings.map((item) => <li key={item}>• {item}</li>)}
        </ul>
      ) : null}
      {error ? <p role="alert" className="font-body text-body-sm text-error">{error}</p> : null}
      {notice === 'name' ? <p role="status" className="font-body text-body-sm text-on-surface">Nhập tên sản phẩm trước để AI biết cần viết gì.</p> : null}
      {notice === 'setup' ? (
        <div className="grid gap-2 rounded-control border border-dashed border-outline-variant bg-surface-container-low p-3">
          <p className="font-body text-body-sm text-on-surface">{status.state === 'loading' ? 'Đang kiểm tra Trợ lý AI…' : 'Trợ lý AI chưa được cài đặt.'}</p>
          {status.state === 'not-ready' || status.state === 'error' ? <>
            <p className="font-body text-caption text-graphite">Quản trị viên cần chọn nhà cung cấp, nhập model và API key trong Cài đặt → Trợ lý AI.</p>
            <Button type="button" size="sm" variant="secondary" className="justify-self-start" onClick={() => navigate('/settings?section=llm')}>Mở Cài đặt Trợ lý AI</Button>
          </> : null}
        </div>
      ) : null}
    </div>
  );
}
