import { useEffect, useRef, useState } from 'react';
import { Button } from '../../../components/ui/Button';
import { Select } from '../../../components/ui/Select';
import { Modal } from '../../../components/ui/Modal';
import { href } from '../../../app/routes';
import { NewProductReview } from './NewProductReview';
import { AiProductPairs } from './AiProductPairs';
import { ListingReviewGroups } from './ListingReviewGroups';
import { DecisionEditor } from './ListingComparison';
import { ReviewDecisionForm } from './ReviewDecisionForm';
import { CatalogImportPanel } from '../catalog-import/CatalogImportPanel';
import { ProductSheet, type ProductLine } from '../ProductSheet';
import { OnboardingWizard } from '../onboarding-wizard/OnboardingWizard';
import { wizardApi } from '../../../api/onboarding-wizard';
import { catalogImportPort } from '../catalog-import/catalog-import.http';
import type { CatalogImportPort } from '../catalog-import/catalog-import.types';
import { unifiedHref } from '../../orders/unified/unified-orders.logic';
import { sourceStatusLabel } from './listing-review.adapter';
import { RelatedOrdersPanel } from './RelatedOrdersPanel';
import {
  assertPage,
  listingReviewPort,
  reasonText,
  vietnamTime,
} from './listing-review.adapter';
import {
  ReviewError,
  type BatchPreview,
  type DecisionInput,
  type ListingReviewPort,
  type ReviewGroup,
  type ReviewPage,
  type ReviewQuery,
  type ReviewSession,
  type SessionRef,
  type Shop,
} from './listing-review.types';

const statusLabels = {
  CREATED: 'Đã tạo',
  SCANNING: 'Đang quét',
  PAUSED: 'Tạm dừng',
  BLOCKED: 'Bị chặn',
  REVIEW_READY: 'Sẵn sàng đối chiếu',
  CANCELLED: 'Đã hủy',
};
const messages = {
  active_session: 'Tài khoản đã có lượt quét đang mở. Tiếp tục lượt đó, hoặc mở và hủy lượt cũ trước khi quét lại.',
  history_protected: 'Chưa thể xóa phiên. Hãy kiểm tra các lượt nhập đơn và chuyển giao chưa hoàn tất rồi tải lại lịch sử.',
  permission: 'Bạn không còn quyền trong phạm vi này. Chọn lại shop hoặc liên hệ quản trị viên.',
  stale: 'Dữ liệu hoặc kết nối đã thay đổi. Tải lại phiên và xem lại quyết định trước khi duyệt.',
  unavailable: 'Dịch vụ đối chiếu chưa sẵn sàng. Thử tải lại sau.',
  failed: 'Không tải được dữ liệu. Các quyết định chưa được gửi lại tự động.',
  disabled:
    'Chức năng onboarding đang tắt hoặc phiên không có trong phạm vi được phép. Không có lệnh nào được gửi lại tự động.',
  scope:
    'Chưa xác minh được quyền quản lý gian hàng. Vui lòng tải lại hoặc liên hệ quản trị viên.',
  conflict:
    'Chứng cứ hoặc nhóm có xung đột. Kiểm tra lý do, chọn lại nhóm hoặc bổ sung xác minh; không tự vượt qua luật chặn.',
};
function initialLocation() {
  const params = new URLSearchParams(window.location.search);
  return {
    shop: params.get('reviewShop') ?? '',
    session: params.get('reviewSession') ?? '',
  };
}
function remember(shop: string, session: string) {
  const url = new URL(window.location.href);
  if (url.searchParams.get('reviewShop') !== shop || url.searchParams.get('reviewSession') !== session) {
    for (const key of ['historyJob', 'cutoverPreview', 'handoffExecution']) url.searchParams.delete(key);
  }
  url.searchParams.set('section', 'listing-review');
  if (shop) url.searchParams.set('reviewShop', shop);
  else url.searchParams.delete('reviewShop');
  if (session) url.searchParams.set('reviewSession', session);
  else url.searchParams.delete('reviewSession');
  window.history.replaceState(null, '', url);
}
function sameIds(first: string[], second: string[]) {
  return (
    new Set(first).size === first.length &&
    first.length === second.length &&
    first.every((id) => second.includes(id))
  );
}

export function ListingReviewPanel({
  port = listingReviewPort,
  catalogPort = port === listingReviewPort ? catalogImportPort : null,
}: {
  port?: ListingReviewPort | null;
  catalogPort?: CatalogImportPort | null;
}) {
  const [shops, setShops] = useState<Shop[]>([]);
  const [shopId, setShopId] = useState(() => initialLocation().shop);
  const [sessionId, setSessionId] = useState(() => initialLocation().session);
  const [session, setSession] = useState<ReviewSession | null>(null);
  const [resultTab, setResultTab] = useState<'ai' | 'catalog' | undefined>(() =>
    initialLocation().session && new URLSearchParams(window.location.search).get('reviewSearch') ? 'catalog' : undefined);
  const [entryTab, setEntryTab] = useState<'scan' | 'history'>('scan');
  const [rescan, setRescan] = useState<{shopId:string;channelIds:string[];sessions:ReviewSession[]}|null>(null);
  const [history, setHistory] = useState<ReviewSession[]>([]);
  const [historyAfter, setHistoryAfter] = useState<string | null>(null);
  const [historyNext, setHistoryNext] = useState<string | null>(null);
  const [page, setPage] = useState<ReviewPage | null>(null);
  const [query, setQuery] = useState<ReviewQuery>({
    query: new URLSearchParams(window.location.search).get('reviewSearch')?.slice(0,200) ?? '',
    status: 'all',
    page: 1,
  });
  const [sourceIds, setSourceIds] = useState<string[]>([]);
  const [approvedSelection,setApprovedSelection]=useState<{session:string;revision:string;ids:string[]}|null>(null);
  const [selected, setSelected] = useState<string[]>([]);
  const [family,setFamily]=useState<{ids:string[];targets?:string[];session:string;revision:string;review:string}|null>(null);
  const [editor, setEditor] = useState<ReviewGroup | null>(null);
  const [preview, setPreview] = useState<BatchPreview | null>(null);
  const [confirmBatch, setConfirmBatch] = useState(false);
  const [cancelTarget, setCancelTarget] = useState<SessionRef | null>(null);
  const [removeTarget, setRemoveTarget] = useState<ReviewSession | null>(null);
  const [pickedScans, setPickedScans] = useState<ReviewSession[]>([]);
  const [batchRemoval, setBatchRemoval] = useState<ReviewSession[]>([]);
  const [progressText, setProgressText] = useState('');
  useEffect(() => {
    setPickedScans([]);
    setBatchRemoval([]);
    setRemoveTarget(null);
  }, [shopId, entryTab, sessionId]);
  const [loading, setLoading] = useState(Boolean(port));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [formError, setFormError] = useState('');
  const [notice, setNotice] = useState('');
  const [tick, setTick] = useState(0);
  const operation = useRef<AbortController | null>(null);
  const commandKeys = useRef(new Map<string, string>());
  const mounted = useRef(true);
  const metrics = useRef({ started: performance.now(), edits: 0, elapsed: 0 });
  const shop = shops.find((item) => item.id === shopId);
  const selectable = history.filter(item => item.shopId === shopId && item.canManage);
  const pickedIds = new Set(pickedScans.map(item => item.id));
  const pageIds = new Set(selectable.map(item => item.id));
  const pickedHere = selectable.filter(item => pickedIds.has(item.id)).length;
  const pendingStops = batchRemoval.filter(item => item.status !== 'CANCELLED').length;
  function togglePage(checked: boolean) {
    setPickedScans(current => [...current.filter(item => !pageIds.has(item.id)), ...(checked ? selectable : [])]);
  }
  async function selectAllScans(signal: AbortSignal) {
    if (!port?.removeHistory || !shop?.canManage) throw new ReviewError('permission');
    const cursors = new Set<string>();
    const items = new Map<string, ReviewSession>();
    let after: string | null = null;
    do {
      const page = await port.history(shopId, after, signal);
      if (signal.aborted) throw new ReviewError('failed');
      for (const item of page.sessions) {
        if (item.shopId !== shopId) throw new ReviewError('permission');
        if (item.canManage) items.set(item.id, item);
      }
      after = page.next;
      if (after && cursors.has(after)) throw new ReviewError('stale');
      if (after) cursors.add(after);
    } while (after);
    return [...items.values()];
  }
  async function removeBatch(signal: AbortSignal) {
    if (!port?.removeHistory || !shop?.canManage || !batchRemoval.length ||
      batchRemoval.some(item => item.shopId !== shopId || !item.canManage)) throw new ReviewError('permission');
    const removed = new Set<string>();
    let protectedCount = 0;
    try {
      for (const [i, item] of batchRemoval.entries()) {
        if (signal.aborted) break;
        setProgressText(`Đang xóa phiên ${i + 1} / ${batchRemoval.length}`);
        const target = {shopId, sessionId: item.id, revision: item.revision};
        try {
          await port.removeHistory(target, commandKey(['remove', target]), signal);
          removed.add(item.id);
        } catch (cause) {
          if (!(cause instanceof ReviewError)) throw cause;
          if (cause.code === 'history_protected') protectedCount++;
          else if (cause.code !== 'stale') throw cause;
        }
      }
    } finally {
      if (!signal.aborted) {
        setHistory(rows => rows.filter(item => !removed.has(item.id)));
        setPickedScans([]);
        setBatchRemoval([]);
        setProgressText('');
        const left = batchRemoval.length - removed.size;
        setNotice(`Đã xóa ${removed.size} / ${batchRemoval.length} phiên khỏi lịch sử.` +
          (protectedCount ? ` Giữ lại ${protectedCount} phiên có dữ liệu đang xử lý.` : '') +
          (left > protectedCount ? ' Kiểm tra lại các phiên còn lại trước khi chọn lại.' : ''));
        setHistoryAfter(null);
        refresh();
      }
    }
  }
  const removing = !sessionId && entryTab === 'history' && shop?.canManage && removeTarget?.canManage
    ? history.find(item => item.id === removeTarget.id && item.shopId === shopId &&
        item.revision === removeTarget.revision && item.canManage) : undefined;
  const selectedChannelIds = shop?.sources.filter((source) => sourceIds.includes(source.id)).map((source) => source.channelId) ?? [];
  const activeScans = history.filter((item) =>
    item.status !== 'CANCELLED' && item.channelIds?.some((id) => selectedChannelIds.includes(id)),
  );
  const editable = Boolean(
    port &&
      shop?.canManage &&
      session?.canManage &&
      !session.stale &&
      !busy &&
      !loading &&
      !error &&
      session.status !== 'CANCELLED' && session.progress.some((source) => source.complete),
  );
  const ref: SessionRef | null = session
    ? {
        shopId,
        sessionId: session.id,
        revision: session.revision,
        ...(session.reviewRevision !== undefined ? { reviewRevision: session.reviewRevision } : {}),
      }
    : null;
  const canCancel = Boolean(
    port &&
      shop?.canRead &&
      shop.canManage &&
      session?.canManage &&
      session.shopId === shopId &&
      session.id === sessionId &&
      !session.stale &&
      session.status !== 'CANCELLED' &&
      !busy &&
      !loading &&
      !error,
  );
  const canConfirmCancel = Boolean(
    canCancel &&
      cancelTarget &&
      ref &&
      cancelTarget.shopId === ref.shopId &&
      cancelTarget.sessionId === ref.sessionId &&
      cancelTarget.revision === ref.revision,
  );
  // A confirmation is valid only for the reviewed session epoch. Polling requires a fresh confirmation.
  useEffect(() => {
    if (!canConfirmCancel) setCancelTarget(null);
  }, [canConfirmCancel]);
  const refresh = () => setTick((current) => current + 1);
  function commandKey(input: unknown) {
    const payload = JSON.stringify(input);
    const existing = commandKeys.current.get(payload);
    if (existing) return existing;
    const key = crypto.randomUUID();
    commandKeys.current.set(payload, key);
    return key;
  }
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
      operation.current?.abort();
    };
  }, []);

  useEffect(() => {
    if (!port) return;
    const controller = new AbortController();
    setLoading(true);
    setError('');
    void port
      .shops(controller.signal)
      .then((rows) => {
        if (!controller.signal.aborted) {
          setShops(rows);
          const readable=rows.filter((row)=>row.canRead);
          if (!initialLocation().shop && readable.length===1 && readable[0]) {
            setShopId(readable[0].id);
            remember(readable[0].id,initialLocation().session);
          }
        }
      })
      .catch((cause) => {
        if (!controller.signal.aborted)
          setError(messages[cause instanceof ReviewError ? cause.code : 'unavailable']);
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, [port]);

  useEffect(() => {
    if (!port || !shop?.canRead) return;
    const controller = new AbortController();
    setLoading(true);
    setError('');
    if(!port.grouping)setSelected([]);
    setPreview(null);
    setEditor(null);
    async function read() {
      const historyPage = await port!.history(shopId, historyAfter, controller.signal);
      if (controller.signal.aborted) return;
      if (historyPage.sessions.some((item) => item.shopId !== shopId)) throw new ReviewError('permission');
      setHistory(historyPage.sessions);
      setHistoryNext(historyPage.next);
      if (sessionId) {
        const current = await port!.session(shopId, sessionId, controller.signal);
        if (controller.signal.aborted) return;
        if (current.shopId !== shopId || current.id !== sessionId) throw new ReviewError('permission');
        setSession(current);
        if (current.stale) throw new ReviewError('stale');
        if (current.status !== 'CANCELLED' && current.progress.some((source) => source.complete)) {
          const groups = assertPage(
            {
              shopId,
              sessionId,
              revision: current.revision,
              ...(current.reviewRevision !== undefined ? { reviewRevision: current.reviewRevision } : {}),
            },
            await port!.groups(
              {
                shopId,
                sessionId,
                revision: current.revision,
                ...(current.reviewRevision !== undefined ? { reviewRevision: current.reviewRevision } : {}),
              },
              query,
              controller.signal,
            ),
          );
          if (!controller.signal.aborted) {
            if(groups.saved)setSelected(prev=>prev.filter(id=>groups.saved!.some(g=>g.id===id&&g.batchEligible)));
            setPage(groups);
          }
        }
      }
    }
    void read()
      .catch((cause) => {
        if (controller.signal.aborted) return;
        setError(messages[cause instanceof ReviewError ? cause.code : 'failed']);
        setPage(null);
        setEditor(null);
        setPreview(null);
        setSession((current) =>
          cause instanceof ReviewError && cause.code === 'stale' && current
            ? { ...current, stale: true }
            : null,
        );
        setHistory([]);
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, [port, shop, shopId, sessionId, historyAfter, query, tick]);

  useEffect(() => {
    if ((!['CREATED','SCANNING'].includes(session?.status??'') && page?.grouping?.state!=='running' && page?.grouping?.state!=='waiting') || error||loading||busy||family||editor||preview) return;
    const timer = window.setInterval(refresh, 10000);
    return () => window.clearInterval(timer);
  }, [session?.status, error,page?.grouping?.state,loading,busy,family,editor,preview]);

  function openSession(id: string) {
    setResultTab(undefined);
    setFormError('');
    setFamily(null);
    setSession(null);
    setPage(null);
    setSelected([]);
    setEditor(null);
    setPreview(null);
    setError('');
    setNotice('');
    setSessionId(id);
    setQuery({ query: '', status: 'all', page: 1 });
    remember(shopId, id);
    metrics.current = { started: performance.now(), edits: 0, elapsed: 0 };
  }
  async function run<T>(work: (signal: AbortSignal) => Promise<T>): Promise<T> {
    operation.current?.abort();
    const controller = new AbortController();
    operation.current = controller;
    setBusy(true);
    setError('');
    setNotice('');
    try {
      const value = await work(controller.signal);
      if (controller.signal.aborted || !mounted.current) throw new Error('cancelled');
      return value;
    } catch (cause) {
      if (!controller.signal.aborted && mounted.current) {
        setError(messages[cause instanceof ReviewError ? cause.code : 'failed']);
        setSelected([]);
        setPreview(null);
        setEditor(null);
        setPage(null);
        if (cause instanceof ReviewError && cause.code === 'permission') {
          setSession(null);
          setHistory([]);
        } else setSession((current) => (current ? { ...current, stale: true } : null));
      }
      throw cause;
    } finally {
      if (mounted.current && !controller.signal.aborted) setBusy(false);
    }
  }
  async function accept(work: (signal: AbortSignal) => Promise<ReviewSession>) {
    const current = await run(work);
    if (current.shopId !== shopId || (sessionId && current.id !== sessionId)) {
      setSession(null);
      setPage(null);
      setError(messages.permission);
      throw new ReviewError('permission');
    }
    commandKeys.current.clear();
    setSession(current);
    setSessionId(current.id);
    remember(shopId, current.id);
    if(!port?.grouping)setSelected([]);
    refresh();
  }
  async function start() {
    if (!port || !shop?.canManage || !sourceIds.length) return;
    setFormError('');
    const input = {
      shopId,
      channelIds: shop.sources
        .filter((source) => sourceIds.includes(source.id) && source.canRead)
        .map((source) => source.channelId),
    };
    if (!input.channelIds.length || input.channelIds.length > 8) {
      setFormError('Chọn từ 1 đến 8 kết nối có quyền đọc.');
      return;
    }
    if (activeScans.length) {
      setRescan({...input, sessions: activeScans});
      return;
    }
    try {
      await accept((signal) => port.start({ ...input, idempotencyKey: commandKey(['start', input]) }, signal));
    } catch (cause) {
      if (cause instanceof ReviewError && cause.code === 'active_session') {
        setError('');
        setFormError(messages.active_session);
        setHistoryAfter(null);
        refresh();
        return;
      }
      throw cause;
    }
    metrics.current = { started: performance.now(), edits: 0, elapsed: 0 };
  }
  async function previewBatch() {
    if (!port || !ref || !editable || !selected.length) return;
    const result = await run((signal) => port.preview(ref, selected, signal));
    if (
      result.sessionId !== ref.sessionId ||
      result.revision !== ref.revision ||
      !sameIds(result.groupIds, selected) ||
      !result.digest ||
      !Number.isFinite(Date.parse(result.expiresAt)) ||
      Date.parse(result.expiresAt) <= Date.now()
    ) {
      setError(messages.stale);
      setSelected([]);
      return;
    }
    setPreview(result);
    setConfirmBatch(false);
  }
  function quiet(work: Promise<unknown>) {
    void work.catch(() => {});
  }

  const catalog = shop && port ? (
    <>
      {page && page.grouping?.state !== 'running' && page.grouping?.state !== 'waiting' ? (
        <ListingReviewGroups
          key={`${shopId}:${sessionId}`}
          page={page}
          query={query}
          shop={shop}
          busy={busy}
          loading={loading}
          editable={editable}
          selected={selected}
          setSelected={setSelected}
          setQuery={setQuery}
          setEditor={setEditor}
          onPreview={() => quiet(previewBatch())}
          wireEditing={port.wireEditing}
          onGroup={page.productPool && port.buildCandidates && port.decideChoices ? (ids)=>{
            if(!ref || !editable) return;
            if(page.grouping?.families && ref.reviewRevision){
              setFamily({ids,session:ref.sessionId,revision:ref.revision,review:ref.reviewRevision});return;
            }
            quiet(accept(async signal=>{
              const next=await port.buildCandidates!(ref,ids,commandKey(['family',ref,ids]),signal,true);
              if(!next.reviewRevision || next.id!==ref.sessionId || next.revision!==ref.revision || next.shopId!==ref.shopId) throw new ReviewError('stale');
              setFamily({ids,session:next.id,revision:next.revision,review:next.reviewRevision});
              return next;
            }));
          }:undefined}
          onBuild={
            port.buildCandidates
              ? (group) => {
                  if (editable && ref && port.buildCandidates)
                    quiet(
                      accept((signal) =>
                        port.buildCandidates!(
                          ref,
                          group.listings.map((row) => row.snapshotId),
                          commandKey(['build', ref, group.id]),
                          signal,
                        ),
                      ),
                    );
                }
              : undefined
          }
          metrics={metrics}
        />
      ) : null}
      {session && page && ref && (!page.productPool || (page.saved??page.groups).some(group=>group.decision?.status==='APPROVED')) ? (
        <CatalogImportPanel
          port={catalogPort}
          onRefresh={refresh}
          accounts={Object.fromEntries(
            shop.sources.map(source => [source.channelId,
              shop.sources.some(other => other.id !== source.id && other.name === source.name)
                ? [source.name, source.seller].join(' · ') : source.name]),
          )}
          context={{
            shopId,
            sessionId: session.id,
            sessionRevision: session.revision,
            reviewRevision: session.reviewRevision ?? '',
            canManage: Boolean(shop.canRead && shop.canManage && session.canManage),
            ready:
              session.id === sessionId &&
              session.shopId === shopId &&
              session.status !== 'CANCELLED' && session.progress.some((source) => source.complete),
            stale: session.stale,
            loading: loading || busy,
            error: Boolean(error),
          }}
          initialSelection={approvedSelection?.session===session.id && approvedSelection.revision===session.reviewRevision ?approvedSelection.ids:undefined}
          decisions={(page.saved??page.groups).flatMap((group) =>
            group.decision?.status === 'APPROVED'
              ? [{ id: group.decision.id, title: group.title,
                variants: group.decision.choices.filter(choice => choice.kind !== 'skip').length,
                channels: [...new Set(group.listings.map(row => shop.sources.find(s => s.id === row.sourceId)?.name).filter(Boolean))].join(' · ') }]
              : [],
          )}
        />
      ) : null}
      {session && page && ref && port === listingReviewPort ? <RelatedOrdersPanel key={`${session.id}:${session.revision}:${query.page}:${query.query}:${query.status}`} context={ref} sources={shop.sources} listings={page.groups.flatMap((group)=>group.listings)} enabled={Boolean(shop.canManage && session.canManage && !session.stale)} /> : null}
      {session && shop && port === listingReviewPort && session.ordersFrom && session.ordersTo ? (
        <details className="rounded-card border border-line p-5">
        <summary className="cursor-pointer font-semibold">Nhập lịch sử đơn, kiểm kê và chuyển giao đồng bộ</summary>
        <p className="my-3">Các thao tác vận hành cần xem chứng cứ và xác nhận riêng. Kiểm tra đơn theo sản phẩm không nhập lịch sử hoặc cấp quyền đồng bộ.</p>
        <OnboardingWizard shop={shopId} session={session.id} revision={session.revision}
          enabled={Boolean(shop.canManage && session.canManage && !session.stale && !loading && !busy && !error)}
          port={wizardApi} />
        </details>
      ) : null}
    </>
  ) : null;

  return (
    <section aria-label="Đối chiếu sản phẩm" className="min-w-0 space-y-6 font-body text-body-sm">
      <header className="rounded-card border border-line bg-surface-container-low p-5 sm:p-6">
        <p className="text-caption font-semibold uppercase tracking-widest text-graphite">Danh mục đa kênh</p>
        <h2 className="mt-2 font-display text-2xl font-bold">Nhập sản phẩm từ kênh bán</h2>
        <p className="mt-3 max-w-3xl text-graphite">
          OctoFlow tìm các bản đăng cùng sản phẩm để bạn kiểm tra trước khi nhập. Tồn trên kênh được giữ nguyên.
        </p>
        <ol
          aria-label="Các bước đối chiếu"
          className="mt-5 grid gap-3 border-t border-line pt-4 sm:grid-cols-3"
        >
          {['Chọn kênh bán', 'Kiểm tra sản phẩm', 'Xem trước và nhập'].map((label, index) => (
            <li key={label} className="flex items-center gap-3">
              <span className="font-mono text-lg font-semibold text-secondary">0{index + 1}</span>
              <span className="font-semibold">{label}</span>
            </li>
          ))}
        </ol>
        {!port ? (
          <div className="mt-4 rounded-control border border-outline-variant bg-surface p-4" role="status">
            <strong>Quét các kênh chưa sẵn sàng</strong>
            <p className="mt-1">
              Chức năng đang chờ dịch vụ đối chiếu. Bạn vẫn có thể tạo và đăng sản phẩm bằng luồng hiện có.
            </p>
            <Button className="mt-3" disabled>
              Quét các kênh
            </Button>
          </div>
        ) : null}
        <a className="mt-4 inline-block font-semibold underline" href={href({ name: 'products' })}>
          Mở danh mục / tạo sản phẩm
        </a>
      </header>
      {port ? (
        <>
          {loading ? (
            <p role="status" aria-live="polite">
              Đang tải phiên đối chiếu…
            </p>
          ) : null}
          {notice ? (
            <p role="status" className="rounded-control bg-badge-progress-bg p-4 text-badge-progress-text">
              {notice}
            </p>
          ) : null}
          {error ? (
            <div role="alert" className="rounded-control bg-error-container p-4 text-on-error-container">
              <p>{error}</p>
              <Button
                variant="secondary"
                className="mt-3"
                onClick={shops.length ? refresh : () => window.location.reload()}
                disabled={busy}
              >
                Tải lại phiên
              </Button>
            </div>
          ) : null}
          {shops.filter((item)=>item.canRead).length!==1 ? (
          <Select
            label="Gian hàng OctoFlow"
            value={shopId}
            disabled={busy || loading}
            onChange={(event) => {
              setShopId(event.target.value);
              setSourceIds([]);
              setHistory([]);
              setSession(null);
              setSessionId('');
              setPage(null);
              setHistoryAfter(null);
              setSelected([]);
              setError('');
              setFormError('');
              remember(event.target.value, '');
            }}
          >
            <option value="">Chọn gian hàng có quyền truy cập</option>
            {shops.map((item) => (
              <option value={item.id} key={item.id} disabled={!item.canRead}>
                {item.name}
                {!item.canRead ? ' · Không có quyền đọc' : ''}
              </option>
            ))}
          </Select>
          ) : null}
          {!loading && !shops.length && !error ? (
            <p>Chưa có shop được cấp quyền. Liên hệ quản trị viên để kiểm tra quyền onboarding.</p>
          ) : null}
          {shop ? (
            <>
              {!shop.canManage||session&&!session.canManage ? <p role="note">
                Quyền:{' '}
                {shop.canManage && (!session || session.canManage)
                  ? 'Xem và quản lý phiên'
                  : 'Chỉ xem — không thể quét, sửa hoặc duyệt'}
                .
              </p> : null}
              {!sessionId && <div role="tablist" aria-label="Quét và lịch sử" className="flex gap-6 border-b border-line">
                {(['scan','history'] as const).map(tab=><button key={tab} type="button" role="tab"
                  disabled={busy} tabIndex={entryTab===tab?0:-1}
                  onKeyDown={event=>{
                    if(!['ArrowLeft','ArrowRight','Home','End'].includes(event.key))return;
                    event.preventDefault();
                    const next=event.key==='Home'?'scan':event.key==='End'?'history':tab==='scan'?'history':'scan';
                    setEntryTab(next);setHistoryAfter(null);
                    document.getElementById('review-'+next+'-tab')?.focus();
                  }}
                  id={'review-'+tab+'-tab'} aria-controls={'review-'+tab+'-panel'} aria-selected={entryTab===tab}
                  className={'min-h-11 border-b-2 px-1 font-semibold '+(entryTab===tab?'border-carbon text-carbon':'border-transparent text-graphite')}
                  onClick={()=>{setEntryTab(tab);setHistoryAfter(null);}}>
                  {tab==='scan'?'Quét sản phẩm':'Lịch sử quét'}
                </button>)}
              </div>}
              {!sessionId && entryTab==='scan' ? (
                <form
                  role="tabpanel" id="review-scan-panel" aria-labelledby="review-scan-tab"
                  className="space-y-4 rounded-card border border-line p-5"
                  onSubmit={(event) => {
                    event.preventDefault();
                    quiet(start());
                  }}
                >
                  <fieldset disabled={!shop.canManage || busy || loading} className="space-y-3">
                    <legend className="mb-3 font-semibold">Chọn tài khoản kênh</legend>
                    {shop.sources.map((source) => (
                      <label
                        key={source.id}
                        className="flex items-start gap-3 rounded-control bg-surface-container-low p-3"
                      >
                        <input
                          type="checkbox"
                          disabled={!source.canRead}
                          checked={sourceIds.includes(source.id)}
                          onChange={() => {
                            setFormError('');
                            setSourceIds((current) =>
                              current.includes(source.id)
                                ? current.filter((id) => id !== source.id)
                                : [...current, source.id],
                            );
                          }}
                        />
                        <span className="min-w-0 break-words">
                          <strong>{source.name}</strong> · {source.seller}
                          <span className="block text-caption">
                            {source.canRead
                              ? 'Có thể yêu cầu quét'
                              : reasonText(source.reason ?? 'READ_PERMISSION_REQUIRED')}
                          </span>
                        </span>
                      </label>
                    ))}
                    {!shop.sources.length ? (
                      <p>Chưa có kết nối hỗ trợ. Kiểm tra kết nối ở mục Kênh bán.</p>
                    ) : null}
                  </fieldset>
                  {activeScans.length ? (
                    <div role="note" className="space-y-3 rounded-control bg-surface-container-low p-4">
                      <p className="font-semibold">Tài khoản đã có lượt quét đang mở</p>
                      <p>Bấm quét lại để lấy sản phẩm mới. Bạn cũng có thể tiếp tục xem kết quả cũ.</p>
                      {activeScans.map((item) => (
                        <Button key={item.id} variant="secondary" disabled={busy || loading} onClick={() => openSession(item.id)}>
                          {item.status === 'REVIEW_READY' ? 'Xem sản phẩm đã quét' : 'Tiếp tục lượt quét'}
                          {' · '}{vietnamTime(item.updatedAt)}
                        </Button>
                      ))}
                    </div>
                  ) : null}
                  {formError ? (
                    <p role="alert" className="text-error">
                      {formError}
                    </p>
                  ) : null}
                  <Button
                    type="submit"
                    disabled={!shop.canManage || !sourceIds.length || loading || busy}
                    loading={busy}
                  >
                    {activeScans.length?'Quét lại và đối chiếu':port.grouping?'Quét và đối chiếu':'Quét các kênh'}
                  </Button>
                </form>
              ) : sessionId ? (
                <Button variant="secondary" onClick={() => {
                  setEntryTab('scan');
                  setHistoryAfter(null);
                  setSourceIds(shop.sources.filter(source=>session?.progress.some(progress=>progress.sourceId===source.id)).map(source=>source.id));
                  openSession('');
                }} disabled={busy}>
                  Về chọn kênh và lịch sử
                </Button>
              ) : null}
              {!sessionId && entryTab==='history' ? (
                <section role="tabpanel" id="review-history-panel" aria-labelledby="review-history-tab" aria-label="Lịch sử quét" className="space-y-3">
                  <h3 className="font-display text-lg font-bold">Lịch sử quét</h3>
                  {shop.canManage && port.removeHistory && (selectable.length > 0 || pickedScans.length > 0) && (
                    <div className="flex flex-wrap items-center gap-x-5 gap-y-2 rounded-control bg-surface-container-low px-4 py-2 text-body-sm">
                      <label className="flex min-h-10 cursor-pointer items-center gap-3 font-semibold">
                        <input type="checkbox" className="size-4 accent-primary" disabled={busy || loading || !selectable.length}
                          ref={el => { if (el) el.indeterminate = pickedHere > 0 && pickedHere < selectable.length; }}
                          checked={pickedHere > 0 && pickedHere === selectable.length}
                          onChange={event => togglePage(event.target.checked)} />
                        {historyAfter || historyNext ? 'Chọn cả trang' : 'Chọn tất cả'}
                      </label>
                      {(historyAfter || historyNext) && <button type="button" className="min-h-10 font-semibold underline underline-offset-4"
                        disabled={busy || loading} onClick={() => quiet(run(selectAllScans).then(setPickedScans))}>
                        Chọn tất cả các trang
                      </button>}
                      {pickedScans.length > 0 && <div className="ml-auto flex items-center gap-3">
                        <button type="button" className="min-h-10" disabled={busy} onClick={() => setPickedScans([])}>Bỏ chọn</button>
                        <Button size="sm" variant="danger" disabled={busy || loading}
                          onClick={() => setBatchRemoval(pickedScans)}>Xóa {pickedScans.length} phiên</Button>
                      </div>}
                    </div>
                  )}
                  {!loading && !history.length && !error ? (
                    <p>Chưa có phiên quét trong trang lịch sử này.</p>
                  ) : null}
                  {[...history].sort((a, b) => Number(a.status === 'CANCELLED') - Number(b.status === 'CANCELLED') || b.updatedAt.localeCompare(a.updatedAt)).map((item) => (
                    <div
                      key={item.id}
                      className={`flex flex-wrap items-center gap-3 rounded-card border p-4 ${pickedIds.has(item.id) ? 'border-primary bg-surface-container-low' : 'border-line'}`}
                    >
                      {shop.canManage && port.removeHistory && item.canManage && (
                        <input type="checkbox" className="size-4 cursor-pointer accent-primary" disabled={busy || loading}
                          aria-label={'Chọn phiên quét ' + vietnamTime(item.updatedAt)}
                          checked={pickedIds.has(item.id)}
                          onChange={() => setPickedScans(items => pickedIds.has(item.id)
                            ? items.filter(row => row.id !== item.id) : [...items, item])} />
                      )}
                      <div className="min-w-0 flex-1 basis-56">
                        <p>
                          {statusLabels[item.status]} · {vietnamTime(item.updatedAt)} (VN)
                        </p>
                        {item.channelIds?.length ? (
                          <p className="mt-1 text-caption text-graphite">{item.channelIds.map((id) => shop.sources.find((source) => source.channelId === id)?.name ?? 'Tài khoản kênh').join(' · ')}</p>
                        ) : null}
                      </div>
                      <div className="flex items-center gap-2">
                        <Button variant="secondary" onClick={() => openSession(item.id)} disabled={busy}>Mở phiên</Button>
                        {shop.canManage && item.canManage && port.removeHistory && (
                          <Button variant="ghost" className="text-error" disabled={busy || loading}
                            aria-label={'Xóa phiên quét ' + vietnamTime(item.updatedAt)}
                            onClick={() => setRemoveTarget(item)}>Xóa</Button>
                        )}
                      </div>
                    </div>
                  ))}
                  <div className="flex flex-wrap gap-3">
                    {historyAfter ? (
                      <Button variant="secondary" disabled={busy || loading} onClick={() => setHistoryAfter(null)}>
                        Lịch sử mới nhất
                      </Button>
                    ) : null}
                    {historyNext ? (
                      <Button variant="secondary" disabled={busy || loading} onClick={() => setHistoryAfter(historyNext)}>
                        Lịch sử cũ hơn
                      </Button>
                    ) : null}
                  </div>
                </section>
              ) : null}
              {session ? (
                <>
                  <details open={session.status!=='REVIEW_READY'||!page?.grouping} className="space-y-3">
                    <summary className="cursor-pointer font-semibold">{session.progress.map(p=>shop.sources.find(s=>s.id===p.sourceId)?.name).join(' · ')} — Chi tiết lượt quét</summary>
                  <section aria-label="Tiến độ từng kênh" className="space-y-4">
                    <h3 className="font-display text-lg font-bold">{statusLabels[session.status]}</h3>
                    <p className="break-all text-caption text-graphite">
                      Cập nhật{' '}
                      {vietnamTime(session.updatedAt)} (VN)
                    </p>
                    {session.ordersFrom && session.ordersTo ? <p>Phiên cũ có kèm đọc đơn. Danh mục đã đọc đủ có thể đối chiếu độc lập; kiểm tra đơn theo sản phẩm ở phần Đơn hàng liên quan.</p> : <p>Phạm vi: danh mục sản phẩm. Đơn hàng được kiểm tra riêng khi bạn chọn một bản đăng.</p>}
                    <div className="grid gap-3 sm:grid-cols-2">
                      {session.progress.map((progress) => {
                        const source = shop.sources.find((item) => item.id === progress.sourceId);
                        return (
                          <article
                            className="min-w-0 rounded-card border border-line p-4"
                            key={progress.sourceId}
                          >
                            <h4 className="break-words font-semibold">
                              {source?.name ?? 'Tài khoản kênh'} · {source?.seller}
                            </h4>
                            <p>
                              {sourceStatusLabel(progress.status)} · {progress.pages} trang · {progress.listings} bản đăng
                            </p>
                            <p className="mt-1 text-caption">
                              {progress.complete
                                ? 'Đã đọc đủ danh mục trong phạm vi'
                                : 'Chưa đầy đủ, không coi dữ liệu thiếu là 0'}{' '}
                              · {progress.readAt ? vietnamTime(progress.readAt) : 'Chưa rõ thời điểm'} (VN)
                            </p>
                            {session.ordersFrom && progress.ordersComplete !== undefined ? (
                              <p className="mt-2 text-caption">
                                Đơn trong khoảng chọn: {progress.ordersComplete ? 'Đã đọc đủ' : 'Chưa đầy đủ'}{' '}
                                ·{' '}
                                {progress.ordersReady
                                  ? 'Có chứng cứ đối soát'
                                  : 'Chưa đủ chứng cứ chuyển giao'}
                              </p>
                            ) : null}
                            {progress.reasons.map((reason) => (
                              <p key={reason} className="mt-2 text-badge-blocked-text">
                                {reasonText(reason)}
                              </p>
                            ))}
                            {progress.canRetry ? (
                              <Button
                                variant="secondary"
                                className="mt-3"
                                disabled={
                                  !session.canManage ||
                                  !shop.canManage ||
                                  session.stale ||
                                  busy ||
                                  loading ||
                                  Boolean(error)
                                }
                                onClick={() => {
                                  if (ref)
                                    quiet(
                                      accept((signal) =>
                                        port.retrySource(
                                          ref,
                                          progress.scopeId,
                                          commandKey(['retry-source', ref, progress.scopeId]),
                                          signal,
                                        ),
                                      ),
                                    );
                                }}
                              >
                                Thử lại {source?.name}
                              </Button>
                            ) : null}
                          </article>
                        );
                      })}
                    </div>
                    <div className="flex flex-wrap gap-3">
                      {session.status === 'PAUSED' || session.status === 'BLOCKED' ? (
                        <Button
                          disabled={
                            !session.canManage ||
                            !shop.canManage ||
                            session.stale ||
                            busy ||
                            loading ||
                            Boolean(error)
                          }
                          onClick={() => {
                            if (ref)
                              quiet(
                                accept((signal) =>
                                  port.command(
                                    ref,
                                    session.status === 'PAUSED' ? 'resume' : 'retry',
                                    commandKey(['command', ref, session.status]),
                                    signal,
                                  ),
                                ),
                              );
                          }}
                        >
                          {session.status === 'PAUSED' ? 'Tiếp tục phiên' : 'Thử lại phiên'}
                        </Button>
                      ) : null}
                      {session.status !== 'CANCELLED' ? (
                        <Button
                          variant="secondary"
                          disabled={!canCancel}
                          onClick={() => {
                            if (canCancel && ref) setCancelTarget({ ...ref });
                          }}
                        >
                          Hủy phiên
                        </Button>
                      ) : null}
                      <Button variant="ghost" disabled={busy || loading} onClick={refresh}>
                        Cập nhật tiến độ
                      </Button>
                    </div>
                  </section></details>
                  {session.coreEmpty && session.catalogEmpty && session.status !== 'CANCELLED' && session.progress.some((source) => source.complete) ? (
                    <p role="status">
                      Cả Danh mục OctoFlow và danh mục đã quét đều trống.{' '}
                      <a className="underline" href={href({ name: 'products' })}>
                        Tạo sản phẩm đầu tiên
                      </a>
                      .
                    </p>
                  ) : null}
                  {session.ordersFrom && session.ordersTo ? <a className="inline-block break-words font-semibold underline" href={unifiedHref({ shopId, sessionId: session.id, channelId: '', state: '', status: '', source: 'all', from: session.ordersFrom, to: session.ordersTo, search: '', sku: '', datasetRevision: '', unresolvedOnly: false })}>Xem chứng cứ đơn của phiên cũ</a> : null}
                </>
              ) : null}
              {page && session && ref && port.grouping && <div className="flex flex-wrap items-center justify-between gap-3 border-y border-line py-3">
                <p role="status" className="text-body-sm font-semibold">
                 {page.grouping?.state==='ready'?'Đã đối chiếu các kênh':page.grouping?.state==='running'?`Đang đối chiếu · ${page.grouping.progress}/${page.grouping.total||'…'} lượt so sánh`:page.grouping?.state==='waiting'?'Đang chờ đọc đủ sản phẩm trên các kênh':page.grouping?.state==='partial'?'Một số sản phẩm chưa có gợi ý AI. Bạn có thể ghép thủ công.':page.grouping?.state==='failed'?'Đối chiếu bị gián đoạn. Danh mục đã đọc vẫn được giữ.':page.grouping?.state==='cancelled'?'Đã dừng đối chiếu':'Tìm sản phẩm trùng trên các kênh đã quét'}
                </p>
                {page.grouping?.state!=='ready'&& <Button disabled={!editable} onClick={()=>{
                  const action=['waiting','running'].includes(page.grouping?.state??'')?'cancel':'start';
                  quiet(accept(signal=>port.grouping!(ref,action,commandKey(['grouping',action,ref]),signal)));
                }}>{['waiting','running'].includes(page.grouping?.state??'')?'Dừng đối chiếu':page.grouping?'Tiếp tục đối chiếu':'Đối chiếu toàn danh mục'}</Button>}
              </div>}
              {page?.productPool && page.grouping?.state === 'ready' && ref?.reviewRevision && port.decideChoices ? (
                <AiProductPairs key={sessionId + page.grouping.version} pool={page.productPool} grouping={page.grouping}
                  tab={resultTab} changeTab={setResultTab} sources={shop.sources} disabled={!editable}
                  open={(ids, targets) => setFamily({ids, targets, session:ref.sessionId, revision:ref.revision, review:ref.reviewRevision!})}>
                  {catalog}
                </AiProductPairs>
              ) : catalog}
            </>
          ) : null}
        </>
      ) : null}
      {family && ref && shop && page?.productPool && port?.decideChoices && family.session===ref.sessionId && family.revision===ref.revision && family.review===ref.reviewRevision && page.reviewRevision===family.review && page.sessionId===family.session && (
        <NewProductReview key={family.session+family.review} pool={page.productPool} ids={family.ids} targets={family.targets} sources={shop.sources}
          disabled={!editable} close={()=>setFamily(null)} save={async draft=>{
            if (!editable) throw new ReviewError('stale');
            await accept(signal=>port.decideChoices!(ref,draft,commandKey(['new-product',ref,draft]),signal));
            setResultTab('catalog');
            setQuery({query:draft.choices[0]?.metadata_override?.name ?? '',status:'all',page:1});
            setNotice('Đã lưu nhóm. Chọn các nhóm muốn nhập rồi bấm Xem trước.');
          }}/>
      )}
      {editor && port && ref && shop && port.wireEditing ? (
        <ReviewDecisionForm
          key={`${editor.id}:${ref.revision}:${ref.reviewRevision}`}
          group={editor}
          sources={shop.sources}
          disabled={!editable}
          close={() => setEditor(null)}
          search={(text) => run((signal) => port.searchCore(ref, text, signal))}
          lookupCore={
            port.lookupCore ? (id) => run((signal) => port.lookupCore!(ref, id, signal)) : undefined
          }
          save={async (draft) => {
            if (!editable || !port.decideChoices) throw new ReviewError('stale');
            await accept((signal) =>
              port.decideChoices!(ref, draft, commandKey(['wire-decision', ref, editor.id, draft]), signal),
            );
            metrics.current.edits += 1;
            metrics.current.elapsed = Math.round((performance.now() - metrics.current.started) / 1000);
            setNotice('Đã lưu lựa chọn. Chọn nhóm để xem trước và xác nhận.');
          }}
        />
      ) : null}
      {editor && port && ref && shop && !port.wireEditing ? (
        <DecisionEditor
          key={`${editor.id}:${ref.revision}`}
          group={editor}
          sources={shop.sources}
          disabled={!editable}
          close={() => setEditor(null)}
          search={(text) => run((signal) => port.searchCore(ref, text, signal))}
          save={async (draft) => {
            if (!editable) throw new ReviewError('stale');
            const input: DecisionInput = {
              ...ref,
              ...draft,
              groupId: editor.id,
              members: editor.listings.map((listing) => ({
                snapshotId: listing.snapshotId,
                fingerprint: listing.fingerprint,
              })),
              idempotencyKey: commandKey(['decide', ref, editor.id, draft]),
              approval: 'catalog_only',
              high: false,
            };
            await accept((signal) => port.decide(input, signal));
            metrics.current.edits += 1;
            metrics.current.elapsed = Math.round((performance.now() - metrics.current.started) / 1000);
            setNotice('Đã lưu quyết định đã lưu. Chưa ghi danh mục hoặc kích hoạt đồng bộ.');
          }}
        />
      ) : null}
      <Modal
        open={Boolean(preview)}
        onClose={() => {
          if (!busy) setPreview(null);
        }}
        title={page?.grouping?'Xem trước nhóm đã chọn':'Xác nhận phạm vi lô duyệt'}
        className="min-w-0 max-w-4xl p-4 sm:p-6"
        description="Kiểm tra bản đăng theo từng biến thể. Bạn sẽ nhập sản phẩm ở bước tiếp theo."
        footer={
          <Button
            loading={busy}
            disabled={
              !editable ||
              !confirmBatch ||
              !preview ||
              preview.blockers.length > 0 ||
              Date.parse(preview.expiresAt) <= Date.now()
            }
            onClick={() => {
              if (
                port &&
                ref &&
                preview &&
                sameIds(preview.groupIds, selected) &&
                Number.isFinite(Date.parse(preview.expiresAt)) &&
                Date.parse(preview.expiresAt) > Date.now()
              )
                quiet(
                  accept(async(signal) => {
                    const next=await port.approve(ref, preview, commandKey(['approve', ref, preview.digest]), signal);
                    if(preview.wire&&next.reviewRevision)setApprovedSelection({session:next.id,revision:next.reviewRevision,ids:preview.wire.decision_ids});
                    return next;
                  }),
                );
            }}
          >
            {page?.grouping?'Xác nhận cách ghép':'Xác nhận duyệt quyết định'}
          </Button>
        }
      >
        {preview ? (
          <div className="space-y-4 break-words text-body-sm">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <p className="font-semibold">{preview.groupIds.length} nhóm đã chọn</p>
              <p className="text-caption text-graphite">Hết hạn lúc {vietnamTime(preview.expiresAt)} (VN)</p>
            </div>
            {preview.changes.every((line): line is ProductLine => typeof line !== 'string')
              ? <ProductSheet lines={preview.changes} />
              : <>
                {preview.groupIds.map(id => <p key={id} className="font-semibold">
                  {(page?.saved ?? page?.groups)?.find(group => group.id === id)?.title ?? 'Nhóm sản phẩm đã chọn'}
                </p>)}
                {preview.changes.map((line, i) => typeof line === 'string' && <p key={i}>{line}</p>)}
              </>}
            {preview.blockers.map((blocker) => (
              <p role="alert" key={blocker}>
                {reasonText(blocker)}
              </p>
            ))}
            {error && <p role="alert" className="text-badge-blocked-text">{error}</p>}
            <label className="flex min-h-11 cursor-pointer items-center gap-3 rounded-control bg-surface-container-low p-3">
              <input
                type="checkbox"
                checked={confirmBatch}
                disabled={busy}
                onChange={(event) => setConfirmBatch(event.target.checked)}
              />
              Tôi đã kiểm tra các bản đăng và biến thể trong nhóm đã chọn.
            </label>
          </div>
        ) : null}
      </Modal>
      <Modal
        open={Boolean(rescan)}
        onClose={()=>{if(!busy)setRescan(null);}}
        title="Quét lại sản phẩm mới nhất?"
        description="Các lượt quét cũ dưới đây sẽ kết thúc và được giữ trong lịch sử, kể cả kênh khác trong cùng lượt. Lượt mới chỉ đọc lại các tài khoản đã chọn. Các nhóm chưa nhập cần kiểm tra lại."
        footer={<>
          <Button variant="secondary" disabled={busy} onClick={()=>setRescan(null)}>Giữ kết quả cũ</Button>
          <Button loading={busy} disabled={busy||loading||!shop?.canManage} onClick={()=>{
            if(!rescan||!port||rescan.shopId!==shopId)return;
            const target=rescan;
            quiet(accept(async signal=>{
              for(const old of target.sessions){
                await port.command({shopId:target.shopId,sessionId:old.id,revision:old.revision},'cancel',commandKey(['rescan-cancel',old.id,old.revision]),signal);
              }
              return port.start({shopId:target.shopId,channelIds:target.channelIds,
                idempotencyKey:commandKey(['rescan-start',target])},signal);
            }).catch(cause=>{
              setFormError('Chưa quét lại được. '+messages[cause instanceof ReviewError?cause.code:'failed']);
            }).finally(()=>{setRescan(null);setHistoryAfter(null);refresh();}));
          }}>Xác nhận quét lại</Button>
        </>}
      >
        <ul className="space-y-2 text-body-sm">{rescan?.sessions.map(old=><li key={old.id}>{old.channelIds?.map(id=>shop?.sources.find(s=>s.channelId===id)?.name).join(' · ')} · {vietnamTime(old.updatedAt)}</li>)}</ul>
      </Modal>
      <Modal open={batchRemoval.length > 0 && Boolean(shop?.canManage && port?.removeHistory)}
        title={`Xóa ${batchRemoval.length} phiên khỏi lịch sử?`}
        description={pendingStops ? `${pendingStops} phiên chưa hủy sẽ bị dừng và giải phóng tài khoản kênh.` : 'Các phiên đã chọn đều đã hủy.'}
        onClose={() => { if (!busy) setBatchRemoval([]); }}
        footer={<>
          <Button variant="secondary" disabled={busy} onClick={() => setBatchRemoval([])}>Giữ lại</Button>
          <Button variant="danger" loading={busy} disabled={loading || busy}
            onClick={() => quiet(run(removeBatch))}>Xác nhận xóa {batchRemoval.length} phiên</Button>
        </>}>
        <ul className="max-h-52 divide-y divide-line overflow-y-auto text-body-sm">{batchRemoval.map(item =>
          <li className="py-2" key={item.id}>{vietnamTime(item.updatedAt)} (VN) · {statusLabels[item.status]}
            <p className="text-caption text-graphite">{item.channelIds?.map(id => shop?.sources.find(s => s.channelId === id)?.name ?? 'Tài khoản kênh').join(' · ')}</p>
          </li>)}</ul>
        <p className="mt-3 text-body-sm">Cả gian hàng sẽ không còn thấy các phiên này trong lịch sử. Sản phẩm, ảnh, đơn hàng đã nhập và tồn kho được giữ nguyên.</p>
        {progressText && <p role="status">{progressText}</p>}
      </Modal>
      <Modal
        open={Boolean(removing && port?.removeHistory)}
        title="Xóa phiên khỏi lịch sử?"
        description={removing?.status === 'CANCELLED'
          ? 'Phiên này sẽ biến mất khỏi lịch sử của cả gian hàng.'
          : 'Thao tác này sẽ dừng phiên, giải phóng tài khoản kênh và xóa phiên khỏi lịch sử của cả gian hàng.'}
        onClose={() => { if (!busy) setRemoveTarget(null); }}
        footer={<>
          <Button variant="secondary" disabled={busy} onClick={() => setRemoveTarget(null)}>Giữ lại</Button>
          <Button className="bg-error text-white" loading={busy} disabled={!removing || loading}
            onClick={() => {
              if (!removing || !port?.removeHistory || busy) return;
              const target = {shopId, sessionId: removing.id, revision: removing.revision};
              const remove = port.removeHistory;
              quiet(run(signal => remove(target, commandKey(['remove', target]), signal)).then(() => {
                setHistory(items => items.filter(item => item.id !== target.sessionId));
                setPickedScans(items => items.filter(item => item.id !== target.sessionId));
                if (history.length === 1 && historyAfter) setHistoryAfter(null);
                setNotice('Đã xóa phiên khỏi lịch sử quét.');
                refresh();
              }).finally(() => setRemoveTarget(null)));
            }}>Xác nhận xóa</Button>
        </>}>
        {removing && <div className="space-y-2 text-body-sm">
          <p className="font-semibold">{vietnamTime(removing.updatedAt)} (VN) · {statusLabels[removing.status]}</p>
          <p>{removing.channelIds?.map(id => shop?.sources.find(s => s.channelId === id)?.name ?? 'Tài khoản kênh').join(' · ')}</p>
          <p>Sản phẩm, ảnh, đơn hàng đã nhập và tồn kho được giữ nguyên. Bạn không thể khôi phục phiên từ màn hình này.</p>
        </div>}
      </Modal>
      <Modal
        open={canConfirmCancel}
        onClose={() => {
          if (!busy) setCancelTarget(null);
        }}
        title="Hủy phiên quét?"
        description="Dừng công việc của phiên này, giữ dữ liệu đã lưu đã đọc để đối soát."
        footer={
          <Button
            loading={busy}
            disabled={!canConfirmCancel}
            onClick={() => {
              if (canConfirmCancel && port && cancelTarget)
                quiet(
                  accept((signal) =>
                    port.command(cancelTarget, 'cancel', commandKey(['cancel', cancelTarget]), signal),
                  ).finally(() => setCancelTarget(null)),
                );
            }}
          >
            Xác nhận hủy phiên
          </Button>
        }
      >
        <p className="text-body-sm">Kiểm tra đúng phiên và tài khoản trước khi hủy.</p>
      </Modal>
    </section>
  );
}
