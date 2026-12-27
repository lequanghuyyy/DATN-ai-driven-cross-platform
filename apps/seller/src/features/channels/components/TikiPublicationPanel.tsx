import { PublicationStockPreview } from '../../products/components/PublicationStockNotice';
import { useEffect, useId, useLayoutEffect, useState } from 'react';
import type { TikiPublicationSpec } from '../../../api/tiki';
import { Button } from '../../../components/ui/Button';
import { ErrorState, LoadingState } from '../../../components/common/ScreenState';
import { ChannelPriceManager } from '../../products/components/ChannelPriceManager';
import { useTikiPublication } from './useTikiPublication';
import { TikiPublicationFields } from './TikiPublicationFields';
import { tikiPublicationFailureMessage, tikiRejectionMessage } from './tiki-publication.messages';

export function TikiPublicationPanel({ productId, productVersion, channelId, canWrite, onConfigurationChange, showPrices = true, showStockPreview = true }: {
  productId: string; productVersion: number; channelId: string; canWrite: boolean;
  onConfigurationChange?: (channelId: string, spec: TikiPublicationSpec, ready: boolean) => void;
  showPrices?: boolean;
  showStockPreview?: boolean;
}) {
  const state = useTikiPublication(productId, productVersion, channelId);
  const { spec, change } = state;

  const [confirmed, setConfirmed] = useState(false);
  const [requirementsReady, setRequirementsReady] = useState(false);
  const informationId = useId();
  const [expanded, setExpanded] = useState(false);
  const delivery = state.channel?.tiki_delivery;
  const hasDraft = delivery ? delivery.state === 'verified'
    : Boolean(state.channel?.remote_product_id && ['draft', 'published', 'unpublished'].includes(state.channel.publication_state));
  const showInformation = !hasDraft || expanded;
  useLayoutEffect(() => setExpanded(false), [productId, channelId, hasDraft, delivery?.request_id]);
  useLayoutEffect(() => setConfirmed(false), [spec, state.preview, productVersion, channelId, state.retryRequestId]);
  useEffect(() => { if (state.loaded) onConfigurationChange?.(channelId, spec, requirementsReady); }, [channelId, spec, state.loaded, requirementsReady, onConfigurationChange]);
  if (state.loading) return <LoadingState label="Đang tải thiết lập đăng bán Tiki…" />;
  if (!state.loaded) return <ErrorState error={state.error} retry={state.reload} />;
  const disabled = !canWrite || state.busy;
  const connected = state.channel?.connection_state === 'connected';
  const blockedReason = !canWrite ? 'Chỉ ADMIN có quyền gửi sản phẩm lên Tiki.'
    : !connected ? 'Cần kết nối lại gian hàng Tiki trước khi gửi sản phẩm.'
      : state.channel?.tiki_write_enabled === false ? 'Máy chủ chưa bật chức năng gửi sản phẩm Tiki. Bạn vẫn có thể chuẩn bị và lưu cấu hình.'
        : !state.preview?.ready && !state.channel?.can_create_draft && !state.channel?.can_publish && !state.channel?.can_unpublish ? 'Chưa đủ điều kiện gửi hoặc đang có yêu cầu cần theo dõi. Kiểm tra điều kiện và lịch sử gửi yêu cầu.' : '';
  return <section className="grid min-w-0 gap-4" aria-label="Cấu hình publication Tiki">
    {state.error ? <ErrorState error={state.error} retry={state.reload} /> : null}
    {!connected ? <div role="status" className="grid gap-2 rounded-control border border-outline-variant p-3 text-sm text-on-surface"><p>Kết nối Tiki cần được xác minh lại để tải danh mục và điều kiện đăng bán.</p><Button className="justify-self-start" variant="secondary" disabled={disabled} onClick={() => void state.reconnect()}>Kết nối lại Tiki</Button></div> : null}
    {hasDraft && <button type="button" aria-expanded={expanded} aria-controls={informationId} onClick={() => setExpanded(!expanded)}
      className="flex min-h-11 items-center justify-between gap-3 rounded-control border border-outline-variant px-3 text-left text-sm font-semibold text-on-surface hover:bg-surface-container-low focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary">
      Thông tin sản phẩm Tiki
      <span aria-hidden="true" className="material-symbols-outlined text-xl text-graphite">{expanded ? 'expand_less' : 'expand_more'}</span>
    </button>}
    <div id={informationId} hidden={!showInformation} className={showInformation ? 'grid min-w-0 gap-4' : undefined}>
      <TikiPublicationFields productId={productId} channelId={channelId} spec={spec} onChange={change} disabled={disabled} connected={connected} onDocumentsReadyChange={setRequirementsReady} />
      {showPrices ? <ChannelPriceManager productId={productId} canWrite={canWrite} channelCodes={['tiki']} onSaved={() => change(spec)} /> : null}
      <div className="flex flex-wrap gap-2">
        <Button variant="secondary" disabled={state.busy || !canWrite} onClick={() => void state.inspect(false)}>Kiểm tra điều kiện</Button>
        <Button disabled={disabled} loading={state.busy} onClick={() => void state.inspect(true)}>Lưu cấu hình tại OctoFlow</Button>
      </div>
    </div>
    <div className="grid gap-3 rounded-control border border-outline-variant p-3">
      {state.channel?.publication_state === 'published' && state.channel.inventory_sync_state !== 'verified' && (
        <p role="status" className="text-sm text-badge-blocked-text">Tiki đã bật bán. Tồn kho chưa được xác minh. Kiểm tra phân bổ và đơn hàng nếu số lượng chưa cập nhật.</p>
      )}
      {showStockPreview && (!hasDraft || state.channel?.can_publish) && <PublicationStockPreview productId={productId} channelId={channelId} />}
      {blockedReason ? <p role="status" className="text-sm text-graphite">{blockedReason}</p> : null}
      <label className="flex items-start gap-2 text-sm text-on-surface"><input type="checkbox" checked={confirmed} disabled={disabled} onChange={(event) => setConfirmed(event.target.checked)} className="mt-1" /><span>{state.retryRequestId ? 'Tôi xác nhận gửi lại, tự mở bán và đồng bộ tồn sau khi Tiki duyệt.' : hasDraft ? 'Tôi xác nhận thay đổi trạng thái bán trên Tiki.' : 'Tôi xác nhận nội dung và quyền sử dụng ảnh, chứng từ. Sau khi Tiki duyệt, OctoFlow sẽ tự mở bán và gửi toàn bộ tồn khả dụng theo phân bổ.'}</span></label>
      <div className="flex flex-wrap gap-2">
        {!hasDraft && <Button disabled={disabled || !connected || !requirementsReady || !confirmed || !state.preview?.ready} loading={state.busy} onClick={() => void state.submit()}>Gửi duyệt và tự đăng bán Tiki</Button>}
        {state.channel?.can_publish && <Button disabled={disabled || !connected || !confirmed} loading={state.busy} onClick={() => void state.submit('publish')}>Đăng bán Tiki</Button>}
        {state.channel?.can_unpublish ? <Button variant="secondary" disabled={disabled || !confirmed} loading={state.busy} onClick={() => void state.submit('unpublish')}>Ẩn khỏi Tiki sau khi rút phân bổ</Button> : null}
      </div>
    </div>
    {state.channel?.tiki_delivery ? <section aria-label="Tracking sản phẩm Tiki" className="grid min-w-0 gap-2 rounded-control border border-outline-variant bg-surface-container-low p-3 text-sm text-on-surface">
      <h5 className="font-semibold">Trạng thái đăng sản phẩm trên Tiki</h5>
      <p role="status" className="font-semibold">{({ queued: 'Đang chờ gửi đến Tiki', sending: 'Đang gửi đến Tiki', tracking: 'Đang theo dõi duyệt', verified: 'Đã xác minh trên Tiki', failed: 'Cần chỉnh sửa trước khi gửi lại', unknown: 'Đang kiểm tra kết quả lần gửi trước', superseded: 'Thông tin đã thay đổi — cần kiểm tra lại' } as Record<string, string>)[state.channel.tiki_delivery.state] ?? 'Đang cập nhật trạng thái'}</p>
      {state.channel.tiki_delivery.tracking_reason || state.channel.tiki_delivery.safe_error_code ? <div role="alert" className="grid gap-2 rounded-control border border-error/20 bg-error-container/30 p-3 leading-6">
        {state.channel.tiki_delivery.tracking_reason && state.channel.tiki_delivery.safe_error_code === 'TIKI_REQUEST_REJECTED'
          ? <strong>{tikiPublicationFailureMessage('TIKI_REQUEST_REJECTED')}</strong> : null}
        {state.channel.tiki_delivery.tracking_reason?.includes('is_warranty_applied') ? <strong>Cần bổ sung thông tin bảo hành</strong> : null}
        <p className="whitespace-pre-wrap break-words">{state.channel.tiki_delivery.tracking_reason ? tikiRejectionMessage(state.channel.tiki_delivery.tracking_reason) : tikiPublicationFailureMessage(state.channel.tiki_delivery.safe_error_code ?? '')}</p>
      </div> : null}
      <p className="text-caption text-graphite">Cập nhật lúc {new Date(state.channel.tiki_delivery.updated_at).toLocaleString('vi-VN')}.</p>
      <div className="flex flex-wrap items-start justify-between gap-3">
        <Button variant="secondary" disabled={state.busy} onClick={state.reload}>Cập nhật trạng thái Tiki</Button>
        <details className="min-w-0 text-caption text-graphite">
          <summary className="cursor-pointer py-2">Chi tiết hỗ trợ</summary>
          <div className="mt-2 grid gap-2 break-all">
            {state.channel.tiki_delivery.tracking_reason ? <p>Phản hồi gốc: {state.channel.tiki_delivery.tracking_reason}</p> : null}
            {state.channel.tiki_delivery.safe_error_code ? <p>Mã lỗi: <code>{state.channel.tiki_delivery.safe_error_code}</code></p> : null}
            {state.channel.tiki_delivery.track_id ? <p>Mã yêu cầu Tiki: <code>{state.channel.tiki_delivery.track_id}</code> · {state.channel.tiki_delivery.tracking_state}</p> : null}
            <p>Mã tham chiếu: <code>{state.channel.tiki_delivery.correlation_id}</code></p>
            {state.channel.tiki_delivery.http_status ? <p>Phản hồi Tiki: HTTP {state.channel.tiki_delivery.http_status}</p> : null}
            {state.channel.tiki_delivery.response_request_id ? <p>Mã đối soát Tiki: <code>{state.channel.tiki_delivery.response_request_id}</code></p> : null}
          </div>
        </details>
      </div>
    </section> : null}
    {state.notice ? <p role="status" className="text-sm text-on-surface">{state.notice}</p> : null}
    {state.preview ? <div className="grid gap-3">
      <p className="text-sm font-semibold text-on-surface">{state.preview.ready ? requirementsReady ? 'Thông tin đã sẵn sàng để gửi bản nháp. Tiki sẽ kiểm tra và duyệt sản phẩm.' : 'Bổ sung các thông tin bắt buộc và hoàn tất chứng từ trước khi gửi Tiki.' : 'Cần hoàn tất trước khi gửi'}</p>
      {state.preview.issues.length ? <>
        <ul className="grid gap-2 text-sm text-on-surface">{state.preview.issues.map((issue) => <li key={`${issue.code}:${issue.field}`} className="break-words">{issue.message}</li>)}</ul>
        <details className="text-caption text-graphite"><summary className="cursor-pointer">Chi tiết kiểm tra</summary><ul className="mt-2 grid gap-1">{state.preview.issues.map((issue) => <li key={`${issue.code}:${issue.field}`} className="break-words">{issue.code}</li>)}</ul></details>
      </> : null}
      {state.preview.tiki_product ? <ul className="grid gap-1 text-sm text-graphite" aria-label="Giá Tiki hiệu lực">{state.preview.tiki_product.variants.map((variant) => <li key={variant.sku}><code>{variant.sku}</code>{variant.color ? ` · Màu: ${variant.color}` : ''}{variant.size ? ` · Kích cỡ: ${variant.size}` : ''} · {variant.price || 'Chưa có giá'} {state.preview?.tiki_product?.currency} · {variant.source === 'channel_override' ? 'Giá riêng theo kênh' : 'Giá Core'}</li>)}</ul> : null}
    </div> : null}
  </section>;
}
