import { useEffect, useRef, useState } from 'react';
import { apiFetch } from '../../../api/client';
import type { operations } from '../../../api/generated/openapi';
import { Button } from '../../../components/ui/Button';

type Query = operations['getOnboardingCatalogImage']['parameters']['query'];

// Request only a receipt-bound index. Never send the browser to a seller-supplied URL.
export function CatalogImagePicker({ productId, disabled, choose }: {
  productId: string;
  disabled: boolean;
  choose: (files: File[]) => Promise<void>;
}) {
  const params = new URLSearchParams(window.location.search);
  const session = params.get('reviewSession');
  const shop = params.get('reviewShop');
  const batch = params.get('batch');
  const [loading, setLoading] = useState(false);
  const [image, setImage] = useState<{ url: string; file: File; index: number; count: number }>();
  const [error, setError] = useState('');
  const area = useRef<HTMLDivElement>(null);
  const current = useRef<AbortController | null>(null);
  useEffect(() => {
    area.current?.scrollIntoView?.({block:'center'});
    return () => current.current?.abort();
  }, []);
  useEffect(() => () => { if (image) URL.revokeObjectURL(image.url); }, [image]);
  if (params.get('media') !== '1' || !session || !shop || !batch) return null;

  async function load(index: number) {
    if (loading || disabled || !session || !shop || !batch) return;
    const request = new AbortController();
    current.current?.abort();
    current.current = request;
    setLoading(true);
    setError('');
    try {
      const query: Query = { shop_id: shop, product_id: productId, preview_id: batch, index };
      const search = new URLSearchParams({...query, index: String(index)});
      const response = await apiFetch('/api/v1/onboarding/sessions/' + encodeURIComponent(session) +
        '/catalog/image?' + search, { method:'GET', signal: request.signal });
      if (!response.ok) throw new Error();
      const count = Number(response.headers.get('X-Image-Count'));
      const blob = await response.blob();
      if (request.signal.aborted) return;
      if (!Number.isInteger(count) || count <= index || !['image/jpeg','image/png'].includes(blob.type)) throw new Error();
      const file = new File([blob], 'anh-kenh-' + (index + 1) + (blob.type === 'image/png' ? '.png' : '.jpg'), { type: blob.type });
      setImage({ url: URL.createObjectURL(file), file, count, index });
    } catch {
      if (!request.signal.aborted) setError('Không lấy được ảnh từ kênh mẫu. Bạn có thể chọn ảnh từ thiết bị bên dưới.');
    } finally {
      if (!request.signal.aborted) setLoading(false);
    }
  }
  return (
    <div ref={area} className="grid gap-3 rounded-control bg-surface-container-low p-4 text-body-sm">
      <p className="font-semibold">Ảnh từ kênh mẫu</p>
      {!image ? <Button className="justify-self-start" variant="secondary" loading={loading} disabled={disabled}
        onClick={() => void load(0)}>Xem ảnh từ kênh</Button> : <>
        <img src={image.url} alt={'Ảnh kênh mẫu ' + (image.index + 1)} className="h-40 max-w-full rounded-control object-contain" />
        <div className="flex flex-wrap items-center gap-3">
          {image.count > 1 && <>
            <Button variant="secondary" disabled={disabled || loading || !image.index} onClick={() => void load(image.index - 1)}>Ảnh trước</Button>
            <span>{image.index + 1} / {image.count}</span>
            <Button variant="secondary" disabled={disabled || loading || image.index + 1 >= image.count} onClick={() => void load(image.index + 1)}>Ảnh sau</Button>
          </>}
          <Button disabled={disabled || loading} onClick={() => void choose([image.file])}>Chọn ảnh này</Button>
        </div>
        <p>Ảnh đã chọn sẽ nằm trong danh sách chờ. Kiểm tra và bấm tải lên để lưu.</p>
      </>}
      {error && <p role="alert">{error}</p>}
    </div>
  );
}
