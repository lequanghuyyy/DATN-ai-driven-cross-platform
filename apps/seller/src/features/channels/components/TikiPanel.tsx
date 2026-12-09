import { useEffect, useState } from 'react';
import { connectTiki, disconnectTiki, getTikiCatalog, getTikiStatus, importTikiMappings, previewTikiMappings, verifyTiki, type TikiCatalog, type TikiMappingReport, type TikiStatus } from '../../../api/tiki';
import { listChannelMappings, type Channel, type ChannelMappingPage } from '../../../api/channels';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import { LoadingState } from '../../../components/common/ScreenState';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { ChannelProductsWorkspace } from './ChannelProductsWorkspace';
import { channelCapabilityMessage } from '../channel-messages';
import { useChannelChanges } from '../../shared/useChannelChanges';

const capabilityNames: Record<string, string> = {
  publication_preflight: 'Cấu hình và preflight publication nội bộ', price_write: 'Ghi giá Tiki', active_write: 'Bật/tắt bán Tiki',
  seller_read: 'Danh tính gian hàng', catalog_read: 'Đọc danh mục', products_read: 'Đọc danh mục', sku_mapping: 'Liên kết SKU',
  inventory_read: 'Đọc tồn theo kho', inventory_write: 'Ghi tồn kho', order_import: 'Nhập đơn qua event queue',
  product_write: 'Gửi Product Request', order_write: 'Xử lý vận đơn',
};
export function TikiPanel({ channel, tab, canManage, onUpdated, onSettings }: {
  channel: Channel; tab: 'products' | 'settings'; canManage: boolean; onUpdated: () => void; onSettings?: () => void;
}) {
  const [status, setStatus] = useState<TikiStatus | null>(null);
  const [catalog, setCatalog] = useState<TikiCatalog | null>(null);
  const [mapping, setMapping] = useState<TikiMappingReport | null>(null);
  const [mappingConfirmed, setMappingConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [message, setMessage] = useState('');
  const [attempt, setAttempt] = useState(0);
  useChannelChanges(channel.id, (change) => {
    if (change.kind === 'connection') setAttempt((value) => value + 1);
  });
  const [refreshRevision, setRefreshRevision] = useState(0);
  const [savedIssues, setSavedIssues] = useState<ChannelMappingPage | null>(null);
  const [issuesError, setIssuesError] = useState(false);
  useEffect(() => {
    const controller = new AbortController();
    setSavedIssues(null); setIssuesError(false);
    void listChannelMappings(channel.id, { limit: 50 }, controller.signal).then((page) => {
      if (!controller.signal.aborted) setSavedIssues(page);
    }).catch(() => { if (!controller.signal.aborted) setIssuesError(true); });
    return () => controller.abort();
  }, [channel.id, refreshRevision]);
  useEffect(() => {
    const controller = new AbortController();
    setLoading(true); setStatus(null); setError('');
    void getTikiStatus(controller.signal, channel.id).then((value) => {
      if (!controller.signal.aborted) setStatus(value);
    }).catch((cause: unknown) => {
      if (!controller.signal.aborted) setError(cause instanceof Error ? cause.message : 'Không đọc được trạng thái Tiki.');
    }).finally(() => { if (!controller.signal.aborted) setLoading(false); });
    return () => controller.abort();
  }, [channel.id, attempt]);
  const run = async (action: () => Promise<void>) => {
    if (busy) return;
    setBusy(true); setError(''); setMessage('');
    try { await action(); }
    catch (cause) { setCatalog(null); setMapping(null); setError(cause instanceof Error ? cause.message : 'Thao tác Tiki chưa hoàn tất.'); }
    finally { setBusy(false); }
  };
  const connectionAction = (kind: 'connect' | 'verify' | 'disconnect') => {
    if (!canManage) return;
    void run(async () => {
      if (kind === 'connect') await connectTiki();
      else if (kind === 'verify') await verifyTiki(channel.id);
      else await disconnectTiki(channel.id);
      setCatalog(null); setMapping(null); setStatus(await getTikiStatus(undefined, channel.id));
      setMessage(kind === 'disconnect' ? 'Đã ngắt kết nối và xóa token mã hóa khỏi máy chủ.' : 'Đã xác minh thao tác qua Tiki API.');
      onUpdated();
      setRefreshRevision((value) => value + 1);
    });
  };
  const map = (importing: boolean) => {
    if (!canManage || importing && !mapping) return;
    const fingerprint = mapping?.fingerprint;
    void run(async () => {
      const result = importing ? await importTikiMappings(channel.id, fingerprint!) : await previewTikiMappings(channel.id);
      setMapping(result);
      setMappingConfirmed(importing);
      if (importing) {
        setMessage(`Đã xác nhận ${result.imported} liên kết. Mapping mới chưa tham gia phân bổ; không thay đổi tồn Core.`);
        setStatus(await getTikiStatus(undefined, channel.id));
        setRefreshRevision((value) => value + 1);
        onUpdated();
      }
    });
  };
  const connected = status?.enabled && status.connection?.status === 'connected';
  return <div className="grid min-w-0 gap-5">
    {loading ? <LoadingState label="Đang đọc trạng thái Tiki…" /> : null}
    {error ? <div role="alert" className="rounded-control border border-error/40 p-3 text-sm text-error"><p>{error}</p><Button size="sm" variant="ghost" onClick={() => setAttempt((value) => value + 1)}>Đọc lại trạng thái</Button></div> : null}
    {message ? <p role="status" className="text-sm text-on-surface">{message}</p> : null}
    {tab === 'settings' && status ? <Card className="grid min-w-0 gap-5 p-5 sm:p-6">
      <div className="flex flex-wrap items-center justify-between gap-3"><h2 className="font-display text-xl font-bold text-on-surface">Gian hàng Tiki · In-house App</h2>
        <StatusBadge tone={connected ? 'success' : status?.connection?.status === 'error' ? 'danger' : 'neutral'}>{connected ? 'Đã xác minh danh tính' : status?.connection?.status === 'error' ? 'Cần xác minh lại' : 'Chưa kết nối'}</StatusBadge></div>
      <dl className="grid min-w-0 gap-4 sm:grid-cols-2">
        <Field label="Seller ID" value={status?.connection?.seller_id ?? '—'} /><Field label="Tên gian hàng" value={status?.connection?.seller_name ?? '—'} />
        <Field label="SID (Tiki đã deprecated)" value={status?.connection?.sid || 'Không cung cấp'} /><Field label="Mô hình vận hành" value={status?.connection?.operation_models?.join(', ') || 'Chưa cung cấp'} />
        <Field label="Credentials tại máy chủ" value={status?.configured ? 'Đã cấu hình' : 'Chưa cấu hình'} /><Field label="Xác minh gần nhất" value={formatTime(status?.connection?.last_verified_at)} />
        <Field label="Đồng bộ thành công gần nhất" value={formatTime(channel.last_sync)} /><Field label="Kết nối" value="Client Credentials · Basic · không callback/refresh token" />
      </dl>
      <p className="text-sm text-graphite">Xác minh danh tính không chứng minh quyền ghi. Gửi sản phẩm, bật bán và ghi tồn vẫn cần hoàn thiện các điều kiện preflight. {status.price_write_enabled ? 'Ghi giá đã bật tại server; worker chỉ xử lý SKU được ghép và đọc lại kết quả.' : 'Ghi giá đang tắt; giá riêng được lưu tại OctoFlow.'} {status?.order_import_enabled ? 'Nhập đơn dùng queue đã được ADMIN phê duyệt và InboundService; đơn thiếu điều kiện được lưu quarantine để retry.' : 'Nhập đơn đang tắt tại máy chủ.'}</p>
      <ul className="grid gap-2 text-sm text-on-surface">{Object.entries(status.capabilities).map(([key, value]) => <li key={key} className="flex flex-wrap justify-between gap-2 border-b border-outline-variant/50 py-2"><span>{capabilityNames[key] ?? key}{value.reason ? <code className="mt-1 block break-all text-xs text-graphite">{value.reason}</code> : null}</span><StatusBadge tone={value.state === 'verified' ? 'success' : 'neutral'}>{value.state === 'verified' ? 'Đã xác minh' : value.state === 'supported' ? value.reason === 'LOCAL_CONFIGURATION_ONLY' ? 'Cấu hình nội bộ' : 'Có điều kiện' : value.state === 'unsupported' ? 'Chưa hỗ trợ' : 'Chưa xác minh'}</StatusBadge></li>)}</ul>
      {canManage ? <div className="flex flex-wrap gap-2">
        <Button disabled={!status?.enabled || !status.configured} loading={busy} onClick={() => connectionAction('connect')}>Kết nối lại Tiki</Button>
        <Button variant="secondary" disabled={!connected} loading={busy} onClick={() => connectionAction('verify')}>Kiểm tra kết nối Tiki</Button>
        <Button variant="ghost" disabled={!status?.connection || status.connection.status === 'disconnected'} loading={busy} onClick={() => connectionAction('disconnect')}>Ngắt kết nối Tiki</Button>
      </div> : null}
    </Card> : tab === 'products' ? <>
      <ChannelProductsWorkspace channel={channel} canManage={canManage} canPublish={Boolean(canManage && status?.product_write_enabled && status.capabilities.product_write?.state === 'verified')} canConfigure={status?.capabilities.publication_preflight?.state === 'supported'} publishBlockedReason={channelCapabilityMessage(status?.capabilities.product_write?.reason)} onSettings={onSettings} refreshRevision={refreshRevision} />
      <Card className="grid min-w-0 gap-4 p-4 sm:p-5">
        <h3 className="font-display text-lg font-bold text-on-surface">Catalog thật và liên kết SKU Tiki</h3>
        <p className="text-sm text-graphite">Ghép chính xác original_sku với Core SKU, không ghép tên. Tiki product ID và Tiki SKU là định danh riêng. Đọc catalog không sửa tồn kho.</p>
        <div className="flex flex-wrap gap-2">
          <Button variant="secondary" disabled={!connected} loading={busy} onClick={() => void run(async () => { setMapping(null); setCatalog(await getTikiCatalog(channel.id)); })}>Đọc catalog Tiki</Button>
          {canManage ? <Button variant="secondary" disabled={!connected} loading={busy} onClick={() => map(false)}>Xem trước liên kết Tiki</Button> : null}
          {canManage && mapping ? <Button disabled={!connected || mappingConfirmed || mapping.eligible === 0 && mapping.issues.length === 0} loading={busy} onClick={() => map(true)}>Xác nhận {mapping.eligible} liên kết SKU</Button> : null}
        </div>
        {catalog ? <div className="grid min-w-0 gap-3">
          <p className="text-sm text-graphite">{catalog.paging.total} sản phẩm · Trang {catalog.paging.current_page}/{Math.max(1, catalog.paging.last_page)} · Nguồn Tiki API</p>
          {catalog.data.length === 0 ? <p className="text-sm text-graphite">Trang catalog không có sản phẩm.</p> : null}
          <div className="grid gap-3 sm:grid-cols-2">{catalog.data.map((product) => <article key={product.product_id} className="min-w-0 rounded-control border border-outline-variant p-3 text-sm text-on-surface">
            <h4 className="break-words font-semibold">{product.name || product.product_id}</h4>
            <dl className="mt-2 grid gap-2"><Field label="Seller SKU" value={product.original_sku || 'Thiếu SKU'} /><Field label="Tiki product ID / SKU" value={`${product.product_id} / ${product.sku}`} /><Field label="Giá Tiki (chưa xác minh tiền tệ)" value={product.price ?? 'Chưa cung cấp'} /><Field label="Loại tồn" value={product.inventory?.inventory_type || 'Chưa cung cấp'} /></dl>
            {product.inventory?.warehouse_stocks?.map((warehouse) => <p key={warehouse.warehouse_id} className="mt-2 break-words text-xs text-graphite">Kho {warehouse.warehouse_id}: khả dụng {warehouse.quantity_available ?? '—'} · sellable {warehouse.quantity_sellable ?? '—'} · reserved {warehouse.quantity_reserved ?? '—'}</p>)}
          </article>)}</div>
          <div className="flex flex-wrap gap-2">
            <Button variant="ghost" size="sm" disabled={busy || catalog.paging.current_page <= 1} onClick={() => void run(async () => setCatalog(await getTikiCatalog(channel.id, catalog.paging.current_page - 1)))}>Trang trước</Button>
            <Button variant="ghost" size="sm" disabled={busy || catalog.paging.current_page >= catalog.paging.last_page} onClick={() => void run(async () => setCatalog(await getTikiCatalog(channel.id, catalog.paging.current_page + 1)))}>Trang sau</Button>
          </div>
        </div> : null}
        {mapping ? <div className="grid min-w-0 gap-3">
          <p role="status" className="text-sm text-on-surface">{mapping.eligible} SKU hợp lệ · {mapping.issues.length} cần xử lý. Mapping mới mặc định excluded khỏi allocation.</p>
          <p className="text-xs text-graphite">Chỉ ghép với mẫu mã Core đã có, không tạo sản phẩm hoặc đăng bán. Preview hết hạn: {formatTime(mapping.expires_at)}. Nếu dữ liệu thay đổi, cần xem trước lại.</p>
          {mapping.candidates.length + mapping.issues.length > 100 ? <p className="text-xs text-graphite">Hiển thị 100/{mapping.candidates.length + mapping.issues.length} kết quả. Xác nhận áp dụng cho toàn bộ {mapping.eligible} SKU hợp lệ và ghi nhận các liên kết cần xử lý.</p> : null}
          <ul className="max-h-96 space-y-2 overflow-auto text-sm text-on-surface" aria-label="Kết quả xem trước liên kết Tiki">{[...mapping.candidates, ...mapping.issues].slice(0, 100).map((item) => <li key={`${item.product_id}:${item.reason ?? 'match'}`} className="break-all rounded-control border border-outline-variant/50 p-3">
             <strong>{item.seller_sku || 'Thiếu Seller SKU'}</strong> · Tiki {item.product_id} / {item.tiki_sku || '—'}<br />Core {item.core_variant_id ?? 'Chưa tìm thấy'} · {item.reason ? mappingReason(item.reason) : item.status === 'already_mapped' ? 'Đã có liên kết' : 'Khớp duy nhất'}
             <br />Trạng thái remote: {item.active_state ?? 'unknown'} · {item.verified ? 'Identity đã xác minh' : 'Identity chưa xác minh'}
             {item.warnings?.map((warning) => <p key={warning}>{mappingReason(warning)}</p>)}
             {item.recovery ? <p>{item.recovery}</p> : null}
          </li>)}</ul>
        </div> : null}
        {issuesError ? <p role="alert">Chưa tải được issues đã lưu. <Button size="sm" variant="ghost" onClick={() => setRefreshRevision((value) => value + 1)}>Tải lại issues</Button></p> : null}
        {savedIssues && savedIssues.issueCount > 0 ? <section className="grid gap-2" aria-label="Issues Tiki đã lưu">
          <h4 className="font-semibold">{savedIssues.issueCount} vấn đề đã lưu</h4>
          <p className="text-xs text-graphite">Sửa SKU/trạng thái tại Tiki hoặc danh mục Core, rồi xem trước và xác nhận lại. Không tự chuyển identity sang mẫu mã khác.</p>
          {savedIssues.issues.map((issue) => <div key={issue.external_variant_id} className="rounded-control border border-outline-variant p-3 text-sm">
            <strong>{issue.sku || issue.external_product_id}</strong> · {mappingReason(issue.reason)}
            {issue.recovery ? <p>{issue.recovery}</p> : null}
          </div>)}
          {savedIssues.nextIssueCursor ? <Button variant="ghost" onClick={() => void run(async () => {
            const page = await listChannelMappings(channel.id, { limit: 50, issue_cursor: savedIssues.nextIssueCursor ?? undefined });
            setSavedIssues((current) => current ? { ...page, issues: [...current.issues, ...page.issues] } : page);
          })}>Xem thêm issues</Button> : null}
        </section> : null}
      </Card>
    </> : null}
  </div>;
}
function Field({ label, value }: { label: string; value: string }) { return <div className="min-w-0"><dt className="text-xs text-graphite">{label}</dt><dd className="mt-1 break-words text-sm font-semibold text-on-surface [overflow-wrap:anywhere]">{value}</dd></div>; }
function formatTime(value?: string) { return value ? new Date(value).toLocaleString('vi-VN', { timeZone: 'Asia/Ho_Chi_Minh' }) : 'Chưa có bằng chứng'; }
function mappingReason(reason: string) {
  return ({ missing_or_invalid_sku: 'Thiếu hoặc sai Seller SKU', duplicate_remote_sku: 'Seller SKU trùng trên Tiki', core_sku_missing: 'Chưa có Core SKU', duplicate_core_sku: 'Core SKU không duy nhất', core_variant_inactive: 'Mẫu mã Core ngừng hoạt động', mapping_conflict: 'Xung đột hoặc định danh remote đã thay đổi', external_sku_changed: 'SKU đã đổi so với identity được lưu', remote_product_missing: 'Sản phẩm không còn trong catalog đầy đủ', remote_inactive: 'Sản phẩm remote inactive; mapping không kích hoạt bán', remote_unknown: 'Chưa biết active/inactive của sản phẩm remote', verification_lost: 'Mapping đã mất verification; cần xác nhận lại' } as Record<string, string>)[reason] ?? 'Cần kiểm tra liên kết';
}
