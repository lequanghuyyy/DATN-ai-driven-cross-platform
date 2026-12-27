import { useEffect, useRef, useState } from 'react';
import { getProduct } from '../../api/products';
import { createPublicationWorkflow, getPublicationWorkflow, previewPublicationWorkflow, type PublicationWorkflowDetail } from '../../api/publication-workflows';
import { newIdempotencyKey } from './product.write';

const finished = ['completed', 'partial_failure', 'failed', 'blocked'];

// The same server workflow owns verification, activation and allocation even if
// the seller closes the product page immediately after confirming.
export function useFirstPublication(productId: string, refresh: () => Promise<void>) {
  const [workflow, setWorkflow] = useState<PublicationWorkflowDetail>();
  const [error, setError] = useState('');
  const attempt = useRef<{ input: string; key: string } | null>(null);
  const pending = workflow && workflow.product_id === productId && !finished.includes(workflow.state) ? workflow.id : undefined;
  useEffect(() => { setWorkflow(undefined); setError(''); attempt.current = null; }, [productId]);
  useEffect(() => {
    if (!pending) return;
    const controller = new AbortController();
    const { signal } = controller;
    let timer: number;
    const poll = async () => {
      try {
        const next = await getPublicationWorkflow(productId, pending, signal);
        if (signal.aborted) return;
        setWorkflow(next);
        setError('');
        if (finished.includes(next.state)) {
          await refresh();
          return;
        }
      } catch {
        if (!signal.aborted) setError('Chưa đọc được tiến trình đăng bán. Kiểm tra lịch sử kênh trước khi gửi lại.');
      }
      if (!signal.aborted) timer = window.setTimeout(poll, 3000);
    };
    timer = window.setTimeout(poll, 2000);
    return () => { controller.abort(); window.clearTimeout(timer); };
  }, [pending, productId, refresh]);

  const start = async (version: number, channelId: string, publicationId?: string) => {
    if (pending) return;
    setError('');
    const product = await getProduct(productId);
    const variant_ids = product.variants.filter((v) => v.is_active && v.variant_is_active &&
      !v.excluded_channels?.includes(channelId)).map((v) => v.id);
    const request = { expected_product_version: version, variant_ids, channels: [
      { channel_id: channelId, ...(publicationId ? { publication_id: publicationId } : {}) },
    ] };
    const preview = await previewPublicationWorkflow(productId, request);
    if (!preview.can_start) {
      setError(preview.blockers.map((item) => item.message).join(' ') || 'Chưa thể đăng bán. Kiểm tra điều kiện phân bổ tồn.');
      return;
    }
    const input = { ...request, allocation_snapshot: preview.allocation_snapshot, confirm: true as const };
    const fingerprint = JSON.stringify(input);
    if (attempt.current?.input !== fingerprint) attempt.current = { input: fingerprint, key: newIdempotencyKey('first-publication') };
    const result = await createPublicationWorkflow(productId, input, attempt.current.key);
    attempt.current = null;
    setWorkflow(result);
  };
  const failed = workflow && !pending && workflow.state !== 'completed';
  return { start, pending: Boolean(pending),
    error: error || (failed ? 'Đăng bán chưa hoàn tất. Xem lịch sử kênh để kiểm tra bước gặp lỗi.' : ''),
    message: pending ? 'Đang xác minh sản phẩm, tự mở bán và đồng bộ tồn kho…' : '' };
}
