import { useEffect, useRef, useState } from 'react';
import { Button } from '../../../components/ui/Button';
import { PRODUCT_IMAGE_ACCEPT, prepareProductImage } from '../product.image';
import { newIdempotencyKey } from '../product.write';

export type DraftProductImage = { id: string; file: File; url: string; width: number; height: number };

export function ProductImagePicker({ label, images, onChange, disabled, onPreparingChange }: {
  label: string; images: DraftProductImage[]; onChange: (images: DraftProductImage[]) => void;
  disabled?: boolean; onPreparingChange?: (busy: boolean) => void;
}) {
  const input = useRef<HTMLInputElement>(null);
  const mounted = useRef(true);
  useEffect(() => { mounted.current = true; return () => { mounted.current = false; }; }, []);
  const [preparing, setPreparing] = useState(false);
  const [error, setError] = useState('');
  const choose = async (files: File[]) => {
    if (disabled || preparing || !files.length) return;
    setPreparing(true); onPreparingChange?.(true); setError('');
    const selected: DraftProductImage[] = [];
    const errors: string[] = [];
    try {
      if (images.length + files.length > 12) errors.push('Mỗi bộ ảnh chọn tối đa 12 ảnh.');
      for (const file of files.slice(0, Math.max(0, 12 - images.length))) {
        try { const image = await prepareProductImage(file); selected.push({ ...image, id: newIdempotencyKey('create-image'), url: URL.createObjectURL(image.file) }); }
        catch (cause) { errors.push(`${file.name}: ${cause instanceof Error ? cause.message : 'Không đọc được ảnh.'}`); }
      }
      if (!mounted.current) { selected.forEach((image) => URL.revokeObjectURL(image.url)); return; }
      onChange([...images, ...selected]); setError(errors.join(' '));
    } finally { if (mounted.current) { setPreparing(false); onPreparingChange?.(false); } }
  };
  return <div className="grid min-w-0 gap-3" role="group" aria-label={label}>
    <div className="flex flex-wrap items-center justify-between gap-2"><p className="font-body text-body-sm font-semibold text-on-surface">{label}</p><span className="text-caption text-graphite">{images.length}/12 ảnh</span></div>
    <div onDragOver={(event) => event.preventDefault()} onDrop={(event) => { event.preventDefault(); void choose(Array.from(event.dataTransfer.files)); }} className="rounded-control border border-dashed border-outline-variant bg-surface-container-low/50 p-4">
      <input ref={input} type="file" multiple accept={PRODUCT_IMAGE_ACCEPT} aria-label={label} disabled={disabled || preparing} className="sr-only" onChange={(event) => { const files = Array.from(event.target.files ?? []); event.target.value = ''; void choose(files); }} />
      <div className="flex flex-wrap items-center justify-between gap-3"><p className="text-caption text-graphite">Kéo thả ảnh hoặc chọn từ thiết bị. JPG, PNG, WebP, AVIF.</p><Button size="sm" variant="secondary" disabled={disabled || preparing || images.length >= 12} loading={preparing} loadingLabel="Đang xử lý ảnh…" onClick={() => input.current?.click()}>Chọn ảnh</Button></div>
    </div>
    {images.length ? <ul className="grid grid-cols-3 gap-2 sm:grid-cols-4 lg:grid-cols-6">{images.map((image, index) => <li key={image.id} className="relative min-w-0 rounded-control border border-outline-variant bg-white p-1.5"><img src={image.url} alt={`${label} ${index + 1}`} className="aspect-square w-full rounded-control object-contain" /><button type="button" disabled={disabled || preparing} aria-label={`Bỏ ${label.toLocaleLowerCase('vi')} ${index + 1}`} className="absolute right-1 top-1 flex size-7 items-center justify-center rounded-full border border-outline-variant bg-white text-graphite" onClick={() => { URL.revokeObjectURL(image.url); onChange(images.filter((entry) => entry.id !== image.id)); }}><span aria-hidden="true">×</span></button>{index === 0 ? <p className="mt-1 text-center text-caption font-semibold text-graphite">Ảnh đại diện</p> : null}</li>)}</ul> : null}
    {error ? <p role="alert" className="text-caption text-error">{error}</p> : null}
  </div>;
}
