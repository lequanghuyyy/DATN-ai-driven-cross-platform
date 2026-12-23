import { useEffect, useState } from 'react';
import { getLazadaPublicationHistory, type LazadaPublicationHistory } from '../../../api/lazada';
import {
  getProductPublicationHistory, listProductPublications, retryProductPublication,
  type ProductChannelPublication, type ProductPublicationHistory,
} from '../../../api/products';
import { getWooCommerceProductJobs, retryWooCommerceProductJob, type WooCommerceProductSyncJob } from '../../../api/woocommerce';
import { ChannelBrandIcon } from '../../../components/common/ChannelBrandIcon';
import { ErrorState, LoadingState } from '../../../components/common/ScreenState';
import { Button } from '../../../components/ui/Button';
import { Modal } from '../../../components/ui/Modal';
import { LazadaHistoryRows } from '../../channels/components/LazadaPublicationPanel';
import { newIdempotencyKey } from '../product.write';
import { productWriteErrorMessage } from '../product.write.messages';
import { PublicationHistoryRows } from './ProductPublicationPanel';
import { WooHistoryRows } from './WooCommerceProductPanel';

type History =
  | { kind: 'woocommerce'; jobs: WooCommerceProductSyncJob[] }
  | { kind: 'lazada'; history: LazadaPublicationHistory }
  | { kind: 'publication'; history: ProductPublicationHistory };

async function loadHistory(productId: string, channel: ProductChannelPublication, signal: AbortSignal): Promise<History> {
  if (channel.channel_code === 'woocommerce') {
    return { kind: 'woocommerce', jobs: await getWooCommerceProductJobs(productId, signal) };
  }
  if (channel.channel_code === 'lazada') {
    return { kind: 'lazada', history: await getLazadaPublicationHistory(channel.channel_id, productId, signal) };
  }
  return { kind: 'publication', history: await getProductPublicationHistory(productId, channel.channel_id, signal) };
}

export function ProductChannelHistory({ productId, canWrite, selected, onSelect }: {
  productId: string;
  canWrite: boolean;
  selected: string;
  onSelect: (channel: string) => void;
}) {
  const [channels, setChannels] = useState<ProductChannelPublication[]>();
  const [error, setError] = useState<unknown>();
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    setError(undefined);
    void listProductPublications(productId, controller.signal).then((result) => {
      if (!controller.signal.aborted) setChannels(result.channels.filter((item) =>
        ['shopify', 'woocommerce', 'lazada', 'tiki'].includes(item.channel_code)));
    }).catch((cause: unknown) => { if (!controller.signal.aborted) setError(cause); });
    return () => controller.abort();
  }, [productId, attempt]);

  if (error) return <ErrorState error={error} retry={() => setAttempt((value) => value + 1)} />;
  if (!channels) return <LoadingState label="Đang tải danh sách kênh…" />;
  const channel = channels.find((item) => item.channel_id === selected || item.channel_code === selected) ?? channels[0];
  if (!channel) return <p className="text-body-sm text-graphite">Chưa có kênh bán để xem lịch sử.</p>;

  return <section className="grid min-w-0 gap-4 rounded-card border border-outline-variant bg-pure-white p-4 sm:p-5">
    <label className="grid min-w-0 gap-2 text-body-sm font-semibold text-on-surface sm:max-w-md">
      Kênh bán
      <span className="flex min-w-0 items-center gap-3">
        <span aria-hidden="true"><ChannelBrandIcon code={channel.channel_code} /></span>
        <select className="min-h-10 min-w-0 flex-1 rounded-control border border-outline-variant bg-pure-white px-3 font-normal focus-visible:outline-primary"
          value={channel.channel_id} onChange={(event) => onSelect(event.target.value)}>
          {channels.map((item) => <option key={item.channel_id} value={item.channel_id}>{item.channel_name}</option>)}
        </select>
      </span>
    </label>
    <ChannelEntries key={channel.channel_id} channel={channel} productId={productId} canWrite={canWrite} />
  </section>;
}

function ChannelEntries({ channel, productId, canWrite }: {
  channel: ProductChannelPublication; productId: string; canWrite: boolean;
}) {
  const [data, setData] = useState<History>();
  const [error, setError] = useState<unknown>();
  const [revision, setRevision] = useState(0);
  const [pending, setPending] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState('');
  const reload = () => setRevision((value) => value + 1);

  useEffect(() => {
    const controller = new AbortController();
    setError(undefined);
    setData(undefined);
    void loadHistory(productId, channel, controller.signal).then((result) => {
      if (!controller.signal.aborted) setData(result);
    }).catch((cause: unknown) => { if (!controller.signal.aborted) setError(cause); });
    return () => controller.abort();
  }, [productId, channel, revision]);

  const retry = async () => {
    if (!canWrite || !pending || busy) return;
    setBusy(true);
    try {
      if (channel.channel_code === 'woocommerce') {
        await retryWooCommerceProductJob(pending, newIdempotencyKey('woo-product-retry'));
      } else {
        await retryProductPublication(productId, channel.channel_id, pending, newIdempotencyKey('publication-retry'));
      }
      setMessage('Đã gửi yêu cầu thử lại.');
      reload();
    } catch (cause) {
      setMessage(productWriteErrorMessage(cause, 'Không thể gửi lại yêu cầu.'));
    } finally {
      setBusy(false);
      setPending(undefined);
    }
  };

  const onRetry = canWrite ? setPending : undefined;
  return <div className="grid min-w-0 gap-3 border-t border-outline-variant/60 pt-4">
    <div className="flex flex-wrap items-center justify-between gap-2">
      <h3 className="break-words text-body-sm font-semibold text-on-surface">Các lần gửi</h3>
      <Button size="sm" variant="secondary" disabled={busy || (!data && !error)} onClick={reload}>Làm mới</Button>
    </div>
    {message && <p role="status" className="text-body-sm text-on-surface">{message}</p>}
    {error ? <ErrorState error={error} retry={reload} /> : !data ? <LoadingState label="Đang tải lịch sử…" /> : null}
    {data?.kind === 'woocommerce' && <WooHistoryRows jobs={data.jobs} busy={busy} onRetry={onRetry} />}
    {data?.kind === 'lazada' && <LazadaHistoryRows history={data.history} />}
    {data?.kind === 'publication' && <PublicationHistoryRows channel={channel} history={data.history} busy={busy} onRetry={onRetry} />}
    <Modal open={!!pending} title="Gửi lại yêu cầu?" onClose={() => { if (!busy) setPending(undefined); }}
      footer={<><Button variant="ghost" disabled={busy} onClick={() => setPending(undefined)}>Hủy</Button>
        <Button loading={busy} onClick={() => void retry()}>Xác nhận</Button></>}>
      OctoFlow sẽ gửi lại thao tác đã chọn đến {channel.channel_name} và kiểm tra kết quả trên kênh.
    </Modal>
  </div>;
}
