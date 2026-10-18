import { useCallback, useState } from 'react';
import { importProducts, type ProductImportResult } from '../../../api/products';
import { Button } from '../../../components/ui/Button';

const template = 'master_sku,variant_sku,name,category,brand,color,size,currency\n';

/**
 * The CSV import panel.
 *
 * The order of operations is the whole design: **dry run first, always.** The button reads
 * "Kiểm tra" and the commit button is disabled until a dry run has come back, so the operator
 * cannot commit a file they have not read. A catalogue import is bulk data from a spreadsheet a
 * human edited; committing first and reviewing afterwards means reviewing a catalogue that has
 * already changed.
 *
 * The problem list is the reason the dry run exists. Each row is numbered the way the file is
 * — line 1 is the header — so "line 47" points at something the operator can find without
 * counting.
 */
export function ProductImportPanel() {
  const [text, setText] = useState('');
  const [preview, setPreview] = useState<ProductImportResult | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState<'dry' | 'commit' | null>(null);
  const [committed, setCommitted] = useState<ProductImportResult | null>(null);

  const run = useCallback(async (dryRun: boolean) => {
    if (text.trim() === '') {
      setError('Dán nội dung CSV trước khi kiểm tra.');
      return;
    }
    setBusy(dryRun ? 'dry' : 'commit');
    setError(null);
    try {
      const result = await importProducts(text, dryRun);
      if (dryRun) {
        setPreview(result);
        setCommitted(null);
      } else {
        setCommitted(result);
      }
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Không nhập được danh mục.');
    } finally {
      setBusy(null);
    }
  }, [text]);

  return (
    <section aria-label="Nhập danh mục bằng CSV" className="grid gap-4 rounded-card border border-line bg-white p-5">
      <div>
        <h2 className="font-display text-lg font-bold text-on-surface">Nhập danh mục bằng CSV</h2>
        <p className="mt-1 font-body text-body-sm text-graphite">
          Kiểm tra trước, ghi sau. Một dòng bị từ chối thì <strong>cả tệp không được ghi</strong> — nhập một nửa sẽ tạo ra danh mục không ai tái tạo lại được từ chính tệp đó.
        </p>
        <p className="mt-1 font-body text-caption text-graphite">
          Sản phẩm mới luôn vào trạng thái <span className="font-mono">draft</span>, không bao giờ là <span className="font-mono">active</span>. Biến thể nhập vào không có số tồn, nên không thể bán cho đến khi nhập kho có ghi sự kiện đồng bộ.
        </p>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <button
          type="button"
          className="font-body text-caption font-semibold text-graphite underline"
          onClick={() => setText(template)}
        >
          Dùng mẫu CSV
        </button>
      </div>
      <textarea
        aria-label="Nội dung CSV"
        className="min-h-40 w-full rounded-control border border-line p-3 font-mono text-caption"
        value={text}
        placeholder={template}
        onChange={(event) => {
          setText(event.target.value);
          // A dry run describes the file that was checked, not the file now in the box. Editing
          // the text invalidates the preview so the commit button cannot write content nobody
          // has run through the checker; the operator must re-check before committing.
          setPreview(null);
          setCommitted(null);
          setError(null);
        }}
      />
      <div className="flex flex-wrap gap-2">
        <Button size="sm" disabled={busy !== null} onClick={() => void run(true)}>
          {busy === 'dry' ? 'Đang kiểm tra…' : 'Kiểm tra (không ghi)'}
        </Button>
        {/* Disabled until a dry run has come back on THIS text. Without that, the commit button
            is a one-click path to a catalogue nobody has read. */}
        <Button
          size="sm"
          variant="secondary"
          disabled={busy !== null || !preview || preview.rejected > 0 || preview.created + preview.attached === 0}
          onClick={() => void run(false)}
        >
          {busy === 'commit' ? 'Đang ghi…' : 'Ghi vào danh mục'}
        </Button>
      </div>
      {error ? <p role="alert" className="font-body text-body-sm text-badge-blocked-text">{error}</p> : null}
      {preview ? (
        <div role="status" className="grid gap-2 rounded-control bg-surface-container-low p-3 font-body text-body-sm">
          <p className="text-on-surface">
            Kiểm tra xong: tạo mới <strong>{preview.created}</strong> · thêm biến thể <strong>{preview.attached}</strong> · không đổi <strong>{preview.unchanged}</strong> · bị từ chối <strong>{preview.rejected}</strong>.
          </p>
          {preview.rejected > 0 ? (
            <ul className="grid gap-1 text-badge-blocked-text">
              {preview.problems.map((problem) => (
                <li key={`${problem.row_number}-${problem.message}`}>
                  Dòng {problem.row_number}{problem.sku ? ` (${problem.sku})` : ''}: {problem.message}
                </li>
              ))}
            </ul>
          ) : null}
          {preview.rejected === 0 && preview.created + preview.attached === 0 ? (
            <p className="text-graphite">Không có gì để ghi — tệp đã khớp với danh mục hiện tại.</p>
          ) : null}
        </div>
      ) : null}
      {committed ? (
        <p role="status" className="font-body text-body-sm text-badge-progress-text">
          Đã ghi: {committed.created} sản phẩm mới, {committed.attached} biến thể, {committed.unchanged} dòng không đổi.
        </p>
      ) : null}
    </section>
  );
}