import { useEffect, useRef, useState } from 'react';
import type { TikiPublicationSpec } from '../../../api/tiki';
import { createProductPublication, listProductPublications, previewProductPublication, type PublicationPreview } from '../../../api/products';
import { newIdempotencyKey } from '../../products/product.write';

const emptySpec = (): TikiPublicationSpec => ({
  category_id: '', brand_id: '', attributes: {}, certificates: [], image_urls: [],
  operation_model: '', warehouse_ids: [], option_attributes: [], initial_state: '',
});

export function useTikiPublication(productId: string, productVersion: number, channelId: string) {
  const [spec, setSpec] = useState<TikiPublicationSpec>(emptySpec);
  const [preview, setPreview] = useState<PublicationPreview | null>(null);
  const [loading, setLoading] = useState(true);
  const [loaded, setLoaded] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>();
  const [notice, setNotice] = useState('');
  const revision = useRef(0);
  const requestKey = useRef('');
  const [reload, setReload] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    revision.current++;
    requestKey.current = '';
    setLoading(true); setLoaded(false); setError(undefined); setPreview(null); setNotice('');
    setSpec(emptySpec());
    void listProductPublications(productId, controller.signal).then((result) => {
      if (!controller.signal.aborted) {
        setSpec(result.channels.find((item) => item.channel_id === channelId)?.tiki_spec ?? emptySpec());
        setLoaded(true);
      }
    }).catch((cause: unknown) => {
      if (!controller.signal.aborted) setError(cause);
    }).finally(() => { if (!controller.signal.aborted) setLoading(false); });
    return () => { controller.abort(); revision.current++; };
  }, [productId, productVersion, channelId, reload]);

  const change = (next: TikiPublicationSpec) => {
    revision.current++; requestKey.current = '';
    setSpec(next); setPreview(null); setNotice(''); setError(undefined);
  };
  const inspect = async (save: boolean) => {
    if (busy || loading || !loaded) return;
    const current = revision.current;
    setBusy(true); setError(undefined); setNotice('');
    const input = { channel_id: channelId, expected_product_version: productVersion, operation: 'draft' as const, tiki_spec: spec };
    try {
      const result = await previewProductPublication(productId, input);
      if (current !== revision.current) return;
      setPreview(result);
      if (save) {
        requestKey.current ||= newIdempotencyKey('tiki-publication-config');
        await createProductPublication(productId, input, requestKey.current);
        if (current === revision.current) setNotice('Đã lưu cấu hình và preflight vào lịch sử publication chung. Chưa gửi yêu cầu đến Tiki.');
      }
    } catch (cause) {
      if (current === revision.current) setError(cause);
    } finally { setBusy(false); }
  };
  return { spec, change, preview, loading, loaded, busy, error, notice, inspect, reload: () => setReload((value) => value + 1) };
}
