import { useEffect, useRef, useState } from 'react';
import { Button } from '../../../components/ui/Button';
import { Input } from '../../../components/ui/Input';
import { Select } from '../../../components/ui/Select';
import { ScopeSummary, UnifiedOrderEvidence } from './UnifiedOrderEvidence';
import { HistorySkuReview } from './HistorySkuReview';
import {
  assertOrder,
  assertPage,
  onboardingHref,
  originalAmount,
  queryKey,
  readUnifiedQuery,
  sameSummary,
  scopeKey,
  unifiedHref,
  unifiedOrderHref,
  validQuery,
} from './unified-orders.logic';
import {
  UnifiedOrdersError,
  type OrderDirectory,
  type UnifiedOrder,
  type UnifiedOrderPage,
  type UnifiedOrderQuery,
  type UnifiedOrdersPort,
} from './unified-orders.types';

const messages = {
  permission: 'Không còn quyền trong shop hoặc tài khoản này. Dữ liệu và thao tác cũ đã khóa.',
  stale: 'Phạm vi hoặc phiên bản dữ liệu đã thay đổi. Tải lại trước khi xuất hoặc xem báo cáo.',
  disabled: 'Dịch vụ đơn thống nhất đang tắt hoặc không thuộc phạm vi được phép.',
  unavailable:
    'Chưa tải được dữ liệu. Không thay bằng đơn mẫu hoặc coi khoảng trống là không có đơn.',
  invalid: 'Bộ lọc chưa hợp lệ. Chọn shop và khoảng ngày nguồn đúng thứ tự.',
};
interface Props {
  kind?: 'orders' | 'reports';
  id?: string;
  port?: UnifiedOrdersPort | null;
}
export function UnifiedOrdersWorkspace(props: Props) {
  const routeKey = `${props.kind}:${props.id ?? ''}:${location.search}`;
  return <Workspace key={routeKey} {...props} />;
}
function localTime(iso: string) {
  const time = Date.parse(iso);
  return Number.isFinite(time) ? new Date(time + 7 * 3600000).toISOString().slice(0, 16) : '';
}
function utcTime(value: string) {
  const date = new Date(`${value}:00+07:00`);
  return value && Number.isFinite(date.valueOf()) ? date.toISOString() : '';
}
function Workspace({ kind = 'orders', id, port = null }: Props) {
  const [directory, setDirectory] = useState<OrderDirectory | null>(null);
  const [query, setQuery] = useState<UnifiedOrderQuery>(() => readUnifiedQuery());
  const [draft, setDraft] = useState(query);
  const [page, setPage] = useState<UnifiedOrderPage | null>(null);
  const [detail, setDetail] = useState<UnifiedOrder | null>(null);
  const [detailRevision, setDetailRevision] = useState('');
  const [cursorStack, setCursorStack] = useState<(string | null)[]>([null]);
  const [loading, setLoading] = useState(Boolean(port));
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [exporting, setExporting] = useState(false);
  const [tick, setTick] = useState(0);
  const [lineKey, setLineKey] = useState('');
  const exportController = useRef<AbortController | null>(null);
  const exportingRef = useRef(false);
  const seen = useRef<{
    datasetRevision: string;
    cursors: Map<string | null, string[]>;
  } | null>(null);
  const shop = directory?.shops.find((row) => row.id === query.shopId && row.canRead);
  const cursor = cursorStack[cursorStack.length - 1] ?? null;
  const key = queryKey(query);
  useEffect(() => {
    setDirectory(null);
    setPage(null);
    setDetail(null);
    setDetailRevision('');
    setLineKey('');
    setError('');
    setLoading(Boolean(port));
    if (!port) return;
    const request = new AbortController();
    setDirectory(null);
    setLoading(true);
    setError('');
    void port
      .directory(request.signal)
      .then((value) => {
        if (!request.signal.aborted) setDirectory(value);
      })
      .catch((cause) => {
        if (!request.signal.aborted) {
          setLoading(false);
          setError(messages[cause instanceof UnifiedOrdersError ? cause.code : 'unavailable']);
        }
      });
    return () => request.abort();
  }, [port, tick]);
  useEffect(() => {
    exportController.current?.abort();
    exportingRef.current = false;
    setExporting(false);
    setNotice('');
    setLineKey('');
    if (!port || !directory) return;
    const request = new AbortController();
    setPage(null);
    setDetail(null);
    setError('');
    if (!query.shopId) {
      setLoading(false);
      return;
    }
    if (
      !shop ||
      (query.channelId && !shop.channels.some((channel) => channel.id === query.channelId))
    ) {
      setLoading(false);
      setError(messages.permission);
      return;
    }
    if (!validQuery(query)) {
      setLoading(false);
      setError(messages.invalid);
      return;
    }
    if (query.unresolvedOnly && !directory.canFilterUnresolved) {
      setLoading(false);
      setError(messages.invalid);
      return;
    }
    setLoading(true);
    void (async () => {
      if (id) {
        const legacyCore = new URLSearchParams(location.search).get('legacy_core_id');
        if (legacyCore && port.resolve) {
          const resolved = assertOrder(
            query,
            await port.resolve(query, legacyCore, '', request.signal),
          );
          if (request.signal.aborted) return;
          if (
            !shop.channels.some((channel) => channel.id === resolved.channelId) ||
            (query.channelId && query.channelId !== resolved.channelId)
          )
            throw new UnifiedOrdersError('permission');
          history.replaceState(null, '', unifiedOrderHref(query, resolved));
          window.dispatchEvent(new PopStateEvent('popstate'));
          return;
        }
        const value = await port.detail(query, id, request.signal);
        if (request.signal.aborted) return;
        if (scopeKey(value) !== scopeKey(query) || !value.datasetRevision)
          throw new UnifiedOrdersError('permission');
        const order = assertOrder(query, value.order);
        if (
          !shop.channels.some((channel) => channel.id === order.channelId) ||
          (query.channelId && query.channelId !== order.channelId)
        )
          throw new UnifiedOrdersError('permission');
        if (order.id !== id) {
          history.replaceState(null, '', unifiedOrderHref(query, order));
          window.dispatchEvent(new PopStateEvent('popstate'));
          return;
        }
        if (
          !shop.channels.some((channel) => channel.id === order.channelId) ||
          (query.channelId && query.channelId !== order.channelId)
        )
          throw new UnifiedOrdersError('permission');
        setDetail(order);
        setDetailRevision(value.datasetRevision);
        return;
      }
      let value = assertPage(query, await port.list(query, cursor, request.signal));
      if (request.signal.aborted) return;
      if (
        value.orders.some(
          (order) => !shop.channels.some((channel) => channel.id === order.channelId),
        )
      )
        throw new UnifiedOrdersError('permission');
      const prior = seen.current;
      if (
        cursor &&
        (!prior ||
          prior.datasetRevision !== value.datasetRevision ||
          (prior.cursors.has(value.nextCursor) && value.nextCursor !== null))
      )
        throw new UnifiedOrdersError('stale');
      if (
        cursor &&
        prior &&
        value.orders.some((order) =>
          [...prior.cursors.entries()].some(
            ([readCursor, ids]) => readCursor !== cursor && ids.includes(order.id),
          ),
        )
      )
        throw new UnifiedOrdersError('stale');
      if (!cursor)
        seen.current = {
          datasetRevision: value.datasetRevision,
          cursors: new Map(),
        };
      seen.current!.cursors.set(
        cursor,
        value.orders.map((order) => order.id),
      );
      if (value.nextCursor === cursor && cursor !== null) throw new UnifiedOrdersError('stale');
      if (kind === 'reports') {
        const report = await port.report(query, value.datasetRevision, request.signal);
        if (request.signal.aborted) return;
        if (
          queryKey(report.query) !== key ||
          report.datasetRevision !== value.datasetRevision ||
          !sameSummary(report.summary, value.summary) ||
          JSON.stringify(report.coverage) !== JSON.stringify(value.coverage)
        )
          throw new UnifiedOrdersError('stale');
        value = {
          ...value,
          summary: report.summary,
          coverage: report.coverage,
        };
      }
      setPage(value);
    })()
      .catch((cause) => {
        if (!request.signal.aborted) {
          setPage(null);
          setDetail(null);
          setError(messages[cause instanceof UnifiedOrdersError ? cause.code : 'unavailable']);
        }
      })
      .finally(() => {
        if (!request.signal.aborted) setLoading(false);
      });
    return () => {
      request.abort();
      exportController.current?.abort();
    };
  }, [port, directory, key, cursor, kind, id, tick]);
  useEffect(() => () => exportController.current?.abort(), []);
  async function download() {
    if (!port || !page || loading || error || exportingRef.current || !shop) return;
    const frozen = page;
    const request = new AbortController();
    exportController.current = request;
    exportingRef.current = true;
    setExporting(true);
    setNotice('');
    try {
      const blob = await port.download(query, frozen.datasetRevision, request.signal);
      if (request.signal.aborted) return;
      const url = URL.createObjectURL(blob),
        anchor = document.createElement('a');
      anchor.href = url;
      anchor.download = 'orders-unified.csv';
      anchor.click();
      window.setTimeout(() => URL.revokeObjectURL(url), 0);
      setNotice(
        'Đã xuất CSV server trong đúng bộ lọc và phiên bản dữ liệu đã xem. CSV gồm một dòng/đơn logic và tổng gốc; giá/SKU từng dòng xem ở chi tiết đơn.',
      );
    } catch (cause) {
      if (!request.signal.aborted)
        setNotice(
          `Chưa xuất CSV: ${messages[cause instanceof UnifiedOrdersError ? cause.code : 'unavailable']}`,
        );
    } finally {
      if (!request.signal.aborted) {
        exportingRef.current = false;
        setExporting(false);
      }
    }
  }
  function apply() {
    if (!port || !directory || loading || exporting) return;
    const changed = { ...draft, datasetRevision: '' };
    setDraft(changed);
    setQuery(changed);
    setPage(null);
    setDetail(null);
    setCursorStack([null]);
    seen.current = null;
    history.replaceState(null, '', unifiedHref(changed, kind, id));
  }
  return (
    <section
      aria-label={
        id
          ? 'Chi tiết đơn thống nhất'
          : kind === 'reports'
            ? 'Báo cáo đơn thống nhất'
            : 'Đơn hàng thống nhất'
      }
      className="mx-auto min-w-0 max-w-6xl space-y-6 py-6 font-body text-body-sm"
    >
      <header className="space-y-3 rounded-card border border-line bg-surface-container-low p-5 sm:p-6">
        <p className="text-caption font-semibold uppercase tracking-widest text-graphite">
          Sổ đơn có nguồn chứng cứ
        </p>
        <h1 className="font-display text-2xl font-bold">
          {id
            ? 'Chi tiết một đơn logic'
            : kind === 'reports'
              ? 'Báo cáo đơn theo phạm vi'
              : 'Đơn hàng · lịch sử và hiện hành'}
        </h1>
        <p>
          Giữ giá và SKU tại nguồn, không bán lại khi xem. Tổng tiền tách theo tiền tệ; khoảng trống
          không phải doanh số bằng 0.
        </p>
        <nav
          aria-label="Điều hướng phạm vi"
          className="flex flex-wrap gap-4 font-semibold underline"
        >
          <a
            href={unifiedHref({
              ...query,
              datasetRevision: page?.datasetRevision || detailRevision || query.datasetRevision,
            })}
          >
            Danh sách thống nhất
          </a>
          <a
            href={unifiedHref(
              {
                ...query,
                datasetRevision: page?.datasetRevision || detailRevision || query.datasetRevision,
              },
              'reports',
            )}
          >
            Báo cáo cùng bộ lọc
          </a>
          {query.sessionId && query.shopId ? (
            <a href={onboardingHref(query)}>Về phiên onboarding</a>
          ) : null}
          <a href={kind === 'reports' ? '/reports' : '/orders'}>
            {kind === 'reports' ? 'Báo cáo vận hành hiện tại' : 'Đơn hàng vận hành hiện tại'}
          </a>
        </nav>
      </header>
      {!port ? (
        <div role="status" className="space-y-2 rounded-control border border-line p-4">
          <h2 className="font-semibold">Đơn thống nhất chưa sẵn sàng</h2>
          <p>
            Đang chờ dịch vụ đọc chung, export và báo cáo được xác nhận. Chưa có dữ liệu trong phạm
            vi này để hiển thị hoặc xuất. Các luồng vận hành hiện tại vẫn truy cập từ liên kết trên.
          </p>
        </div>
      ) : null}
      {error ? (
        <div
          role="alert"
          className="space-y-3 rounded-control bg-error-container p-4 text-on-error-container"
        >
          <p>{error}</p>
          <Button
            variant="secondary"
            onClick={() => {
              seen.current = null;
              setCursorStack([null]);
              const fresh = { ...query, datasetRevision: '' };
              setQuery(fresh);
              setDraft(fresh);
              history.replaceState(null, '', unifiedHref(fresh, kind, id));
              setTick((value) => value + 1);
            }}
          >
            Tải lại phạm vi
          </Button>
        </div>
      ) : null}
      {loading ? <p role="status">Đang đọc đơn trong đúng phạm vi…</p> : null}
      {notice ? (
        <p role="status" className="break-words rounded-control border border-line p-4">
          {notice}
        </p>
      ) : null}
      <form
        aria-label="Bộ lọc đơn thống nhất"
        className="grid gap-4 rounded-card border border-line p-4 sm:grid-cols-2 lg:grid-cols-3"
        onSubmit={(event) => {
          event.preventDefault();
          apply();
        }}
      >
        <Select
          label="Shop"
          value={draft.shopId}
          disabled={!port || !directory || loading || exporting}
          onChange={(event) =>
            setDraft((current) => ({
              ...current,
              shopId: event.target.value,
              sessionId: '',
              channelId: '',
            }))
          }
        >
          <option value="">Chọn shop có quyền đọc</option>
          {directory?.shops
            .filter((row) => row.canRead)
            .map((row) => (
              <option key={row.id} value={row.id}>
                {row.name}
              </option>
            ))}
        </Select>
        <Select
          label="Tài khoản kênh"
          value={draft.channelId}
          disabled={!port || !directory || loading || exporting}
          onChange={(event) =>
            setDraft((current) => ({
              ...current,
              channelId: event.target.value,
            }))
          }
        >
          <option value="">Tất cả tài khoản được phép</option>
          {directory?.shops
            .find((row) => row.id === draft.shopId && row.canRead)
            ?.channels.map((row) => (
              <option key={row.id} value={row.id}>
                {row.name} · {row.account}
              </option>
            ))}
        </Select>
        <Select
          label="Trạng thái mở/đóng"
          value={draft.state}
          disabled={!port || !directory || loading || exporting}
          onChange={(event) => setDraft((current) => ({ ...current, state: event.target.value }))}
        >
          <option value="">Mọi trạng thái</option>
          {directory?.states.map((row) => (
            <option key={row.value} value={row.value}>
              {row.label}
            </option>
          ))}
        </Select>
        <Input
          label="Ngày nguồn từ (giờ VN)"
          type="datetime-local"
          value={localTime(draft.from)}
          disabled={!port || !directory || loading || exporting}
          onChange={(event) =>
            setDraft((current) => ({
              ...current,
              from: utcTime(event.target.value),
            }))
          }
        />
        <Input
          label="Ngày nguồn đến (không gồm, giờ VN)"
          type="datetime-local"
          value={localTime(draft.to)}
          disabled={!port || !directory || loading || exporting}
          onChange={(event) =>
            setDraft((current) => ({
              ...current,
              to: utcTime(event.target.value),
            }))
          }
        />
        <Input
          label="Tìm mã đơn hoặc tham chiếu nguồn"
          value={draft.search}
          disabled={!port || !directory || loading || exporting}
          onChange={(event) => setDraft((current) => ({ ...current, search: event.target.value }))}
        />
        <Input
          label="SKU Core hoặc SKU nguồn lúc mua"
          value={draft.sku}
          disabled={!port || !directory || loading || exporting}
          onChange={(event) => setDraft((current) => ({ ...current, sku: event.target.value }))}
        />
        <Input
          label="Trạng thái tại nguồn"
          value={draft.status}
          disabled={!port || !directory || loading || exporting}
          onChange={(event) => setDraft((current) => ({ ...current, status: event.target.value }))}
        />
        <Select
          label="Nhóm đơn"
          value={draft.source}
          disabled={!port || !directory || loading || exporting}
          onChange={(event) =>
            setDraft((current) => ({
              ...current,
              source: event.target.value as UnifiedOrderQuery['source'],
            }))
          }
        >
          <option value="all">Lịch sử và hiện hành</option>
          <option value="history">Đơn lịch sử</option>
          <option value="core_with_history">Core có chứng cứ lịch sử</option>
          <option value="live">Core hiện hành</option>
          <option value="pos">Bán tại quầy</option>
        </Select>
        <label className="flex items-center gap-3">
          <input
            type="checkbox"
            disabled={!port || loading || exporting || !directory?.canFilterUnresolved}
            checked={draft.unresolvedOnly}
            onChange={(event) =>
              setDraft((current) => ({
                ...current,
                unresolvedOnly: event.target.checked,
              }))
            }
          />
          Chỉ đơn còn dòng chưa nối SKU
          {directory && !directory.canFilterUnresolved ? (
            <span className="text-caption text-graphite">Chờ hỗ trợ lọc từ dịch vụ</span>
          ) : null}
        </label>
        <Button type="submit" disabled={!port || !directory || loading || exporting}>
          Áp dụng bộ lọc
        </Button>
        {query.sessionId ? (
          <p className="break-all text-caption text-graphite sm:col-span-2">
            Phiên onboarding: {query.sessionId}. Đổi shop sẽ xóa phạm vi phiên cũ.
          </p>
        ) : null}
      </form>
      {port && !loading && !error && detail ? (
        <>
          <a className="inline-block font-semibold underline" href={unifiedHref(query)}>
            Về danh sách cùng phạm vi
          </a>
          <UnifiedOrderEvidence order={detail} onLink={port ? setLineKey : undefined} />
          {detail.canOperate && detail.commandOrderId ? (
            <a
              className="inline-block font-semibold underline"
              href={`/orders/${encodeURIComponent(detail.commandOrderId)}`}
            >
              Mở nghiệp vụ Core hiện có · kiểm lại quyền từng lệnh
            </a>
          ) : null}
        </>
      ) : null}
      {port && !loading && !error && page ? (
        <>
          <ScopeSummary summary={page.summary} coverage={page.coverage} />
          <div className="flex flex-wrap items-center justify-between gap-3">
            <p>
              {page.summary.total} đơn logic trong phạm vi · {page.orders.length} đơn trên trang{' '}
              {cursorStack.length}. Một URL cho mỗi đơn, kể cả khi có cả nguồn lịch sử và Core.
            </p>
            <Button
              disabled={exporting || page.summary.total === '0'}
              loading={exporting}
              onClick={() => void download()}
            >
              Xuất CSV cùng phạm vi
            </Button>
          </div>
          {kind === 'orders' ? (
            <section aria-label="Danh sách đơn logic" className="space-y-3">
              {!page.orders.length ? (
                <p role="status">
                  Không có đơn phù hợp trong phần dữ liệu đã đọc. Xem coverage trước khi kết luận.
                </p>
              ) : null}
              {page.orders.map((order) => (
                <article
                  key={order.id}
                  className="grid min-w-0 gap-3 rounded-card border border-line p-4 sm:grid-cols-[1fr_auto]"
                >
                  <div className="min-w-0 space-y-2">
                    <a
                      className="break-words font-display text-lg font-bold underline"
                      href={unifiedOrderHref(query, order)}
                    >
                      Đơn {order.number}
                    </a>
                    <p>
                      {order.channelName} · {order.account}
                    </p>
                    <p>
                      {order.sources.join(' + ')} · {order.state} · {order.classification}
                    </p>
                    <p>
                      {order.canOperate && order.commandOrderId
                        ? 'Có quyền vận hành do server cấp; kiểm lại từng lệnh'
                        : 'Chỉ xem · không có quyền vận hành được xác minh'}
                    </p>
                    {order.lines.some((line) => line.unresolved) ? (
                      <p className="text-badge-blocked-text">
                        Còn dòng chưa nối SKU — giữ toàn bộ đơn
                      </p>
                    ) : null}
                  </div>
                  <div className="min-w-0 space-y-2 sm:text-right">
                    <p className="break-words font-mono font-semibold">
                      {originalAmount(order.money.total, order.money.currency)}
                    </p>
                    <p>{order.sourceAt ?? 'Chưa rõ ngày nguồn'}</p>
                    <p>{order.test ? 'Dữ liệu thử nghiệm' : ''}</p>
                  </div>
                </article>
              ))}
            </section>
          ) : (
            <p role="note">
              Báo cáo dùng cùng phiên bản dữ liệu, bộ lọc và quy tắc một đơn logic với danh
              sách/export. Không trộn với KPI vận hành POS hoặc tự cung cấp dữ liệu dự báo.
            </p>
          )}
          {kind === 'orders' ? (
            <nav
              aria-label="Phân trang đơn thống nhất"
              className="flex flex-wrap items-center justify-between gap-3"
            >
              <Button
                variant="secondary"
                disabled={loading || exporting || cursorStack.length === 1}
                onClick={() => setCursorStack((current) => current.slice(0, -1))}
              >
                Trang trước
              </Button>
              <p>Trang {cursorStack.length}</p>
              <Button
                variant="secondary"
                disabled={loading || exporting || !page.nextCursor}
                onClick={() => {
                  if (page.nextCursor && !cursorStack.includes(page.nextCursor))
                    setCursorStack((current) => [...current, page.nextCursor]);
                }}
              >
                Trang sau
              </Button>
            </nav>
          ) : null}
        </>
      ) : null}
      {lineKey && detail && port && !loading && !error ? (
        <HistorySkuReview
          key={`${scopeKey(query)}:${detail.id}:${detail.observationId}:${detail.fingerprint}:${detail.revision}:${lineKey}`}
          order={detail}
          lineKey={lineKey}
          port={port}
          close={() => setLineKey('')}
          saved={(order, revision) => {
            setDetail(order);
            setDetailRevision(revision);
          }}
        />
      ) : null}
    </section>
  );
}
