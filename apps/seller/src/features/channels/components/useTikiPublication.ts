import { useEffect, useRef, useState } from 'react';
import { connectTiki, type TikiPublicationSpec } from '../../../api/tiki';
import { createProductPublication, listProductPublications, previewProductPublication, type PublicationPreview, type ProductChannelPublication, type PublicationActionInput } from '../../../api/products';
import { notifyChannelChanged } from '../../../api/channel-changes';
import { newIdempotencyKey } from '../../products/product.write';
import { useChannelChanges } from '../../shared/useChannelChanges';
import { withTikiDefaults } from './tiki-publication-defaults';

const emptySpec = (): TikiPublicationSpec => withTikiDefaults();

export function useTikiPublication(productId: string, productVersion: number, channelId: string) {
  const [spec, setSpec] = useState<TikiPublicationSpec>(emptySpec);
  const [preview, setPreview] = useState<PublicationPreview | null>(null);
  const [loading, setLoading] = useState(true);
  const [loaded, setLoaded] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>();
  const [notice, setNotice] = useState<string | { queuedId: string }>('');
  const [channel, setChannel] = useState<ProductChannelPublication>();
  const revision = useRef(0);
  const requestKey = useRef('');
  const submitKeys = useRef<Record<string, string>>({});
  const [reload, setReload] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    revision.current++;
    requestKey.current = '';
    submitKeys.current = {};
    setLoading(true); setLoaded(false); setError(undefined); setPreview(null); setNotice('');
    setSpec(emptySpec());
    void listProductPublications(productId, controller.signal).then((result) => {
      if (!controller.signal.aborted) {
        const item = result.channels.find((item) => item.channel_id === channelId);
        setSpec(withTikiDefaults(item?.tiki_spec)); setChannel(item);
        setLoaded(true);
      }
    }).catch((cause: unknown) => {
      if (!controller.signal.aborted) setError(cause);
    }).finally(() => { if (!controller.signal.aborted) setLoading(false); });
    return () => { controller.abort(); revision.current++; };
  }, [productId, productVersion, channelId, reload]);

  const waitingForStock = channel?.publication_state === 'published' && channel.inventory_sync_state === 'syncing';
  const deliveryState = channel?.tiki_delivery?.state;
  const delivery = channel?.tiki_delivery;
  const retryRequestId = preview?.retry_request_id ?? (delivery && ['draft', 'retry'].includes(delivery.operation)
    && (delivery.state === 'failed' || delivery.state === 'unknown' && !delivery.track_id)
    && !channel?.remote_product_id ? delivery.request_id : undefined);
  useEffect(() => { setPreview(null); }, [delivery?.request_id, delivery?.state, delivery?.track_id]);
  useEffect(() => {
    if (!waitingForStock && (!deliveryState || !['queued', 'sending', 'tracking'].includes(deliveryState))) return;
    const controller = new AbortController();
    const timer = window.setInterval(() => {
      void listProductPublications(productId, controller.signal).then((result) => {
        if (controller.signal.aborted) return;
        const item = result.channels.find((value) => value.channel_id === channelId);
        setChannel(item);
        if (item?.tiki_delivery?.state !== deliveryState) notifyChannelChanged({ channelId, productId, kind: 'catalog' });
      }).catch((cause: unknown) => { if (!controller.signal.aborted) setError(cause); });
    }, 6000);
    return () => { controller.abort(); window.clearInterval(timer); };
  }, [productId, channelId, deliveryState, waitingForStock]);

  const change = (next: TikiPublicationSpec) => {
    revision.current++; requestKey.current = '';
    submitKeys.current = {};
    setSpec(withTikiDefaults(next)); setPreview(null); setNotice(''); setError(undefined);
  };
  useChannelChanges(channelId, (event) => {
    if (event.kind === 'price' && (!event.productId || event.productId === productId)) change(spec);
  });
  const inspect = async (save: boolean) => {
    if (busy || loading || !loaded) return;
    const current = revision.current;
    setBusy(true); setError(undefined); setNotice('');
    const input = { channel_id: channelId, expected_product_version: productVersion, operation: 'draft' as const, tiki_spec: spec };
    try {
      const result = await previewProductPublication(productId, save ? input : { ...input, auto_publish: true });
      if (current !== revision.current) return;
      setPreview(result);
      if (save) {
        requestKey.current ||= newIdempotencyKey('tiki-publication-config');
        await createProductPublication(productId, { ...input, configuration_only: true }, requestKey.current);
        if (current === revision.current) setNotice('Đã lưu cấu hình trong OctoFlow. Chưa gửi yêu cầu đến Tiki.');
      }
    } catch (cause) {
      if (current === revision.current) setError(cause);
    } finally { setBusy(false); }
  };
  const submit = async (operation: PublicationActionInput['operation'] = 'draft') => {
    if (busy || loading || !loaded) return;
    const current = revision.current;
    setBusy(true); setError(undefined); setNotice('');
    const input: PublicationActionInput = { channel_id: channelId, expected_product_version: productVersion, operation,
      ...(operation === 'draft' ? { tiki_spec: spec, auto_publish: true, confirm: true, ...(retryRequestId ? { retry_request_id: retryRequestId } : {}) } : { confirm: true }) };
    try {
      const checked = await previewProductPublication(productId, input);
      if (current !== revision.current) return;
      setPreview(checked);
      if (!checked.ready) return;
      if (operation === 'draft' && checked.retry_request_id !== retryRequestId) return;
      const key = `${operation}:${retryRequestId ?? ''}`;
      submitKeys.current[key] ||= newIdempotencyKey(`tiki-${operation}`);
      const result = await createProductPublication(productId, input, submitKeys.current[key]);
      if (current !== revision.current) return;
      if (result.state === 'preflight_failed') {
        delete submitKeys.current[key];
        setPreview(null);
      }
      setNotice(result.state === 'queued' ? { queuedId: result.id } : `Backend trả về: ${result.state}. Xem lịch sử để biết lý do.`);
      const collection = await listProductPublications(productId);
      if (current === revision.current) setChannel(collection.channels.find((item) => item.channel_id === channelId));
      notifyChannelChanged({ channelId, productId, kind: 'catalog' });
    } catch (cause) { if (current === revision.current) setError(cause); }
    finally { setBusy(false); }
  };
  const reconnect = async () => {
    if (busy) return;
    setBusy(true); setError(undefined); setPreview(null);
    try {
      await connectTiki();
      const result = await listProductPublications(productId);
      setChannel(result.channels.find((item) => item.channel_id === channelId));
      setNotice('Đã xác minh lại kết nối gian hàng Tiki.');
    } catch (cause) { setError(cause); }
    finally { setBusy(false); }
  };
  const settled = typeof notice !== 'string' && delivery && (!delivery.request_id || delivery.request_id === notice.queuedId || delivery.operation === 'publish')
    && ['failed', 'verified', 'superseded', 'unknown'].includes(delivery.state);
  return { spec, change, channel, preview, retryRequestId, loading, loaded, busy, error,
    notice: typeof notice === 'string' ? notice : settled ? '' : 'Đã xếp hàng. Theo dõi kết quả xử lý từ Tiki.', inspect, submit, reconnect, reload: () => setReload((value) => value + 1) };
}
