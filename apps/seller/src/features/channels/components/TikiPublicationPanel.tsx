import { useEffect, useLayoutEffect, useState } from 'react';
import type { TikiPublicationSpec } from '../../../api/tiki';
import { Button } from '../../../components/ui/Button';
import { Input } from '../../../components/ui/Input';
import { ErrorState, LoadingState } from '../../../components/common/ScreenState';
import { ChannelPriceManager } from '../../products/components/ChannelPriceManager';
import { useTikiPublication } from './useTikiPublication';
import { TikiPublicationFields } from './TikiPublicationFields';
import { tikiPublicationFailureMessage } from './tiki-publication.messages';

export function TikiPublicationPanel({ productId, productVersion, channelId, canWrite, onConfigurationChange, showPrices = true }: {
  productId: string; productVersion: number; channelId: string; canWrite: boolean;
  onConfigurationChange?: (channelId: string, spec: TikiPublicationSpec) => void;
  showPrices?: boolean;
}) {
  const state = useTikiPublication(productId, productVersion, channelId);
  const { spec, change } = state;

  const [confirmed, setConfirmed] = useState(false);
  const [documentsReady, setDocumentsReady] = useState(false);
  useLayoutEffect(() => setConfirmed(false), [spec, state.preview, productVersion, channelId, state.retryRequestId]);
  useEffect(() => { if (state.loaded) onConfigurationChange?.(channelId, spec); }, [channelId, spec, state.loaded, onConfigurationChange]);
  if (state.loading) return <LoadingState label="Đang tải thiết lập đăng bán Tiki…" />;
  if (!state.loaded) return <ErrorState error={state.error} retry={state.reload} />;
  const disabled = !canWrite || state.busy;
  const connected = state.channel?.connection_state === 'connected';
  const blockedReason = !canWrite ? 'Chỉ ADMIN có quyền gửi sản phẩm lên Tiki.'
    : !connected ? 'Cần kết nối lại gian hàng Tiki trước khi gửi sản phẩm.'
      : state.channel?.tiki_write_enabled === false ? 'Máy chủ chưa bật chức năng gửi sản phẩm Tiki. Bạn vẫn có thể chuẩn bị và lưu cấu hình.'
        : !state.preview?.ready && !state.channel?.can_create_draft && !state.channel?.can_publish && !state.channel?.can_unpublish ? 'Chưa đủ điều kiện gửi hoặc đang có yêu cầu cần theo dõi. Kiểm tra điều kiện và lịch sử bên dưới.' : '';
  return <section className="grid min-w-0 gap-4" aria-label="Cấu hình publication Tiki">
    <p className="rounded-control border border-outline-variant bg-surface-container-low p-3 text-sm text-on-surface">
      Sản phẩm được tạo ở trạng thái chưa bán, tồn ban đầu bằng 0. Sau khi Tiki duyệt, xác minh kho rồi bật bán và phân bổ tồn.
      Luồng hiện tại hỗ trợ một SKU và một kho lấy hàng.
    </p>
    {state.error ? <ErrorState error={state.error} retry={state.reload} /> : null}
    {!connected ? <div role="status" className="grid gap-2 rounded-control border border-outline-variant p-3 text-sm text-on-surface"><p>Kết nối Tiki cần được xác minh lại để tải danh mục và điều kiện đăng bán.</p><Button className="justify-self-start" variant="secondary" disabled={disabled} onClick={() => void state.reconnect()}>Kết nối lại Tiki</Button></div> : null}
    <TikiPublicationFields productId={productId} channelId={channelId} spec={spec} onChange={change} disabled={disabled} connected={connected} onDocumentsReadyChange={setDocumentsReady} />
    <fieldset disabled={disabled} className="grid min-w-0 gap-3">
      <details className="rounded-control border border-outline-variant p-3">
        <summary className="cursor-pointer font-semibold text-on-surface">Chứng từ bổ sung</summary>
        <div className="mt-3 grid gap-2">
        {spec.certificates.map((certificate, index) => <div key={index} className="grid gap-2 sm:grid-cols-2">
          <Input label={`Document ID ${index + 1}`} value={certificate.document_id ?? ''} onChange={(e) => change({ ...spec, certificates: spec.certificates.map((value, i) => i === index ? { ...value, document_id: e.target.value } : value) })} />
          <label className="grid gap-1 text-sm text-on-surface">Loại chứng từ {index + 1}
            <select value={certificate.type} className="min-h-11 rounded-control border border-outline-variant bg-surface px-3" onChange={(e) => change({ ...spec, certificates: spec.certificates.map((value, i) => i === index ? { ...value, type: e.target.value as 'brand' | 'category' } : value) })}><option value="category">Category</option><option value="brand">Brand</option></select>
          </label>
          <Input label={`URL chứng từ ${index + 1}`} value={certificate.url} onChange={(e) => change({ ...spec, certificates: spec.certificates.map((value, i) => i === index ? { ...value, url: e.target.value } : value) })} />
          <Button variant="ghost" onClick={() => change({ ...spec, certificates: spec.certificates.filter((_, i) => i !== index) })}>Xóa chứng từ {index + 1}</Button>
        </div>)}
        <Button className="justify-self-start" variant="secondary" disabled={spec.certificates.length >= 20} onClick={() => change({ ...spec, certificates: [...spec.certificates, { type: 'category', url: '' }] })}>Thêm chứng từ</Button>
        </div>
      </details>
    </fieldset>
    {showPrices ? <ChannelPriceManager productId={productId} canWrite={canWrite} channelCodes={['tiki']} onSaved={() => change(spec)} /> : null}
    <div className="flex flex-wrap gap-2">
      <Button variant="secondary" disabled={state.busy || !canWrite} onClick={() => void state.inspect(false)}>Kiểm tra điều kiện</Button>
      <Button disabled={disabled} loading={state.busy} onClick={() => void state.inspect(true)}>Lưu cấu hình tại OctoFlow</Button>
    </div>
    <div className="grid gap-3 rounded-control border border-outline-variant p-3">
      {blockedReason ? <p role="status" className="text-sm text-graphite">{blockedReason}</p> : null}
      <label className="flex items-start gap-2 text-sm text-on-surface"><input type="checkbox" checked={confirmed} disabled={disabled} onChange={(event) => setConfirmed(event.target.checked)} className="mt-1" /><span>{state.retryRequestId ? 'Tôi xác nhận nội dung, quyền sử dụng ảnh/chứng từ và gửi lại bản nháp đến Tiki.' : 'Tôi xác nhận nội dung, quyền sử dụng ảnh/chứng từ và thao tác gửi đến Tiki.'}</span></label>
      <div className="flex flex-wrap gap-2">
        <Button disabled={disabled || !connected || !documentsReady || !confirmed || !state.preview?.ready} loading={state.busy} onClick={() => void state.submit()}>Tạo bản nháp Tiki</Button>
        <Button disabled={disabled || !connected || !state.channel?.can_publish || !confirmed} loading={state.busy} onClick={() => void state.submit('publish')}>Đăng bán Tiki</Button>
        {state.channel?.can_unpublish ? <Button variant="secondary" disabled={disabled || !confirmed} loading={state.busy} onClick={() => void state.submit('unpublish')}>Ngừng bán Tiki khi đã rút phân bổ</Button> : null}
      </div>
      {!state.channel?.can_publish ? <p className="text-caption text-graphite">Đăng bán khả dụng sau khi Tiki duyệt sản phẩm và kho/tồn ban đầu được xác minh.</p> : null}
    </div>
    {state.channel?.tiki_delivery ? <section aria-label="Tracking sản phẩm Tiki" className="grid min-w-0 gap-2 rounded-control border border-outline-variant bg-surface-container-low p-3 text-sm text-on-surface">
      <h5 className="font-semibold">Theo dõi yêu cầu Tiki</h5>
      {state.channel.tiki_delivery.tracking_reason ? <div role="alert" className="grid gap-1"><strong>Lý do từ Tiki</strong><p className="whitespace-pre-wrap break-words">{state.channel.tiki_delivery.tracking_reason}</p></div> : null}
      <p role="status">{({ queued: 'Đang chờ kiểm tra và gửi', sending: 'Đang gửi', tracking: 'Đang theo dõi duyệt', verified: 'Đã đọc lại và xác minh', failed: 'Thất bại', unknown: 'Chưa xác minh được kết quả lần gửi trước', superseded: 'Thông tin đã thay đổi — cần kiểm tra lại' } as Record<string, string>)[state.channel.tiki_delivery.state] ?? state.channel.tiki_delivery.state}</p>
      {state.channel.tiki_delivery.track_id ? <p className="break-all">Track ID: <code>{state.channel.tiki_delivery.track_id}</code> · {state.channel.tiki_delivery.tracking_state}</p> : null}
      <p className="break-all">Correlation: <code>{state.channel.tiki_delivery.correlation_id}</code></p>
      {state.channel.tiki_delivery.safe_error_code ? <div role="alert" className="grid gap-1 break-words"><p>{tikiPublicationFailureMessage(state.channel.tiki_delivery.safe_error_code)}</p><code>{state.channel.tiki_delivery.safe_error_code}</code></div> : null}
      {state.channel.tiki_delivery.http_status ? <p>Phản hồi Tiki: HTTP {state.channel.tiki_delivery.http_status}</p> : null}
      {state.channel.tiki_delivery.response_request_id ? <p className="break-all">Mã đối soát Tiki: <code>{state.channel.tiki_delivery.response_request_id}</code></p> : null}
      <p>Cập nhật: {new Date(state.channel.tiki_delivery.updated_at).toLocaleString('vi-VN')}. Chi tiết nằm trong lịch sử publication chung.</p>
      <Button className="justify-self-start" variant="secondary" disabled={state.busy} onClick={state.reload}>Làm mới tracking Tiki</Button>
    </section> : null}
    {state.notice ? <p role="status" className="text-sm text-on-surface">{state.notice}</p> : null}
    {state.preview ? <div className="grid gap-3">
      <p className="text-sm font-semibold text-on-surface">{state.preview.ready ? documentsReady ? 'Thông tin đã sẵn sàng để gửi bản nháp. Tiki sẽ kiểm tra và duyệt sản phẩm.' : 'Thông tin sản phẩm đã đủ; cần xác minh yêu cầu chứng từ Tiki.' : 'Cần hoàn tất trước khi gửi'}</p>
      {state.preview.issues.length ? <>
        <ul className="grid gap-2 text-sm text-on-surface">{state.preview.issues.map((issue) => <li key={`${issue.code}:${issue.field}`} className="break-words">{issue.message}</li>)}</ul>
        <details className="text-caption text-graphite"><summary className="cursor-pointer">Chi tiết kiểm tra</summary><ul className="mt-2 grid gap-1">{state.preview.issues.map((issue) => <li key={`${issue.code}:${issue.field}`} className="break-words">{issue.code}</li>)}</ul></details>
      </> : null}
      {state.preview.tiki_product ? <ul className="grid gap-1 text-sm text-graphite" aria-label="Giá Tiki hiệu lực">{state.preview.tiki_product.variants.map((variant) => <li key={variant.sku}><code>{variant.sku}</code> · {variant.price || 'Chưa có giá'} {state.preview?.tiki_product?.currency} · {variant.source === 'channel_override' ? 'Giá riêng theo kênh' : 'Giá Core'}</li>)}</ul> : null}
    </div> : null}
  </section>;
}
