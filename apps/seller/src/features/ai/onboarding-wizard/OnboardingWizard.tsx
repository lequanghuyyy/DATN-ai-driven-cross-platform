import { useEffect, useRef, useState } from 'react';
import { wizardApi, type WizardApi, type Schema } from '../../../api/onboarding-wizard';
import { Button } from '../../../components/ui/Button';
import { Input } from '../../../components/ui/Input';
import { Modal } from '../../../components/ui/Modal';
import {
  validPlan,
  samePlan,
  quantity,
  scopedExecution,
  matchesSelection,
  handoffWindow,
} from './wizard.guards';
import { ApiRequestError } from '../../../core/api-error';
type Data = Awaited<ReturnType<WizardApi['load']>>;
function remember(name: string, id: string) {
  const u = new URL(location.href);
  if (id) u.searchParams.set(name, id);
  else u.searchParams.delete(name);
  history.replaceState(null, '', u);
}
function dateInput(iso: string) {
  return new Date(Date.parse(iso) + 7 * 3600000).toISOString().slice(0, 19);
}
function utc(value: string) {
  return new Date(value + '+07:00').toISOString();
}
export function OnboardingWizard(props: {
  shop: string;
  session: string;
  revision: string;
  enabled: boolean;
  port?: WizardApi | null;
}) {
  return <Wizard key={`${props.shop}:${props.session}:${props.revision}`} {...props} />;
}
function Wizard({
  shop,
  session,
  revision,
  enabled,
  port = wizardApi,
}: Parameters<typeof OnboardingWizard>[0]) {
  const [data, setData] = useState<Data | null>(null),
    [error, setError] = useState(''),
    [busy, setBusy] = useState(false);
  const [counts, setCounts] = useState<Record<string, string>>({}),
    [targets, setTargets] = useState<Record<string, string>>({});
  const [previewZeros, setPreviewZeros] = useState<string[]>([]);
  const [scope, setScope] = useState(''),
    [from, setFrom] = useState(''),
    [to, setTo] = useState('');
  const [job, setJob] = useState<Schema['HistoricalReport'] | null>(null),
    [plan, setPlan] = useState<Schema['CutoverPreview'] | null>(null),
    [execution, setExecution] = useState<Schema['HandoffExecution'] | null>(null);
  const [consent, setConsent] = useState(false),
    [zeros, setZeros] = useState<string[]>([]),
    [dialog, setDialog] = useState(false),
    [windowFrom, setWindowFrom] = useState('');
  const [clock, setClock] = useState(Date.now());
  const pending = useRef(false),
    controller = useRef<AbortController | null>(null),
    keys = useRef(new Map<string, string>()),
    alive = useRef(true);
  const allowed = Boolean(
    port &&
    enabled &&
    data?.canManage &&
    data.current.revision === revision &&
    data.current.status !== 'CANCELLED',
  );
  const key = (body: unknown) => {
    const s = JSON.stringify(body);
    if (!keys.current.has(s)) keys.current.set(s, crypto.randomUUID());
    return keys.current.get(s)!;
  };
  function fail(cause: unknown) {
    if (cause instanceof ApiRequestError && [401, 403, 404, 410].includes(cause.status))
      setData(null);
    setPlan(null);
    setDialog(false);
    setConsent(false);
    setError(
      cause instanceof ApiRequestError
        ? `${cause.status === 404 ? 'Chức năng đang tắt hoặc checkpoint không thuộc quyền.' : cause.status === 409 ? 'Kế hoạch đã cũ, đọc lại và tạo preview mới.' : cause.status === 403 ? 'Không còn quyền thao tác.' : 'Chưa xác nhận được kết quả; không tự gửi lại.'} ${cause.code}`
        : cause instanceof Error
          ? cause.message
          : 'Mất kết nối. Tải lại trạng thái server trước khi tiếp tục.',
    );
  }
  async function run(action: (signal: AbortSignal) => Promise<void>) {
    if (pending.current || !port) return;
    pending.current = true;
    setBusy(true);
    setError('');
    const c = new AbortController();
    controller.current = c;
    try {
      await action(c.signal);
    } catch (e) {
      if (!c.signal.aborted && alive.current) fail(e);
    } finally {
      if (alive.current && !c.signal.aborted && controller.current === c) {
        pending.current = false;
        setBusy(false);
      }
    }
  }
  async function authority(signal: AbortSignal) {
    if (!allowed || !port) throw new Error('Quyền chưa xác minh');
    const fresh = await port.load(shop, session, signal);
    if (
      !fresh.canManage ||
      fresh.current.revision !== revision ||
      fresh.current.status === 'CANCELLED'
    ) {
      setData(fresh);
      throw new Error('Quyền hoặc phiên thay đổi. Tải lại phiên.');
    }
    return fresh;
  }
  function acceptJob(value: Schema['HistoricalReport']) {
    if (
      value.job.session_id !== session ||
      !data?.current.scopes.some((s) => s.id === value.job.scope_id)
    )
      throw new Error('Checkpoint sai phiên/kênh');
    setJob(value);
  }
  useEffect(() => {
    alive.current = true;
    if (port)
      void run(async (signal) => {
        const value = await port.load(shop, session, signal);
        if (signal.aborted) return;
        setData(value);
        setFrom(dateInput(value.current.orders_from ?? ''));
        setTo(dateInput(value.current.orders_to ?? ''));
        const p = new URLSearchParams(location.search);
        const jobId = p.get('historyJob'),
          planId = p.get('cutoverPreview'),
          execId = p.get('handoffExecution');
        if (jobId) {
          const report = await port.history(session, jobId, shop, undefined, signal);
          if (
            report.job.session_id !== session ||
            !value.current.scopes.some((s) => s.id === report.job.scope_id)
          )
            throw new Error('Checkpoint sai phạm vi');
          setJob(report);
        }
        if (planId) {
          const p = await port.readPreview(session, planId, shop, signal);
          if (p.shop_id !== shop || p.session_id !== session)
            throw new Error('Preview sai phạm vi');
          setPlan(p);
        }
        if (execId)
          setExecution(
            scopedExecution(
              await port.execution(session, execId, shop, signal),
              shop,
              session,
              undefined,
              execId,
            ),
          );
      });
    return () => {
      alive.current = false;
      pending.current = false;
      controller.current?.abort();
    };
  }, [port, enabled]);
  useEffect(() => {
    const t = setInterval(() => setClock(Date.now()), 1000);
    return () => clearInterval(t);
  }, []);
  useEffect(() => {
    if (!enabled) {
      setDialog(false);
      setConsent(false);
      setPlan(null);
    }
  }, [enabled]);
  const [selectedVariants, setSelectedVariants] = useState<string[]>([]);
  const variants = (data?.inventory ?? []).filter((c) => selectedVariants.includes(c.variant_id));
  const links = variants.flatMap((c) => c.listings).filter((l) => l.in_write_scope);
  let reviewedWindow: ReturnType<typeof handoffWindow> | null = null;
  try {
    if (plan && windowFrom) reviewedWindow = handoffWindow(utc(windowFrom), plan.expires_at, clock);
  } catch {
    /* Invalid/expired windows require a new explicit choice. */
  }
  const canConfirm = Boolean(
    allowed &&
    !busy &&
    plan &&
    validPlan(plan, shop, session, revision, clock) &&
    consent &&
    reviewedWindow &&
    plan.rows.filter((r) => r.reviewable).length &&
    plan.rows
      .filter((r) => r.reviewable)
      .flatMap((r) => r.targets)
      .filter((t) => t.tiki_zero_consent_required)
      .every((t) => zeros.includes(t.listing_id)),
  );
  const invalidate = () => {
    setPlan(null);
    setConsent(false);
    setDialog(false);
    setZeros([]);
  };
  return (
    <section
      aria-label="Nhập đơn và chuyển giao"
      className="space-y-5 rounded-card border border-line p-4 sm:p-6"
    >
      <header>
        <p className="text-caption font-semibold uppercase tracking-widest text-graphite">
          Từ nhập dữ liệu đến vận hành
        </p>
        <h2 className="font-display text-xl font-bold">Nhập đơn → kiểm kê → chuyển giao</h2>
        <p>
          Nhập lịch sử không tự trừ tồn. Duyệt danh mục chưa có nghĩa đã đồng bộ. Không tự quét, dự
          báo hoặc phân bổ.
        </p>
      </header>
      <ol className="flex flex-wrap gap-3" aria-label="Các bước onboarding">
        {[
          'Chọn kênh',
          'Quét thủ công',
          'Đối chiếu',
          'Duyệt danh mục riêng',
          'Nhập đơn',
          'Kiểm kê',
          'Xác nhận chuyển giao',
        ].map((s) => (
          <li key={s}>{s}</li>
        ))}
      </ol>
      {!port ? <p role="status">Chưa có dịch vụ wizard.</p> : null}
      {busy ? <p role="status">Đang đọc/kiểm tra chứng cứ server…</p> : null}
      {error ? (
        <p role="alert" className="break-words text-error">
          {error}
        </p>
      ) : null}
      <Button
        variant="secondary"
        disabled={!port || busy}
        onClick={() =>
          void run(async (signal) => {
            const d = await port!.load(shop, session, signal);
            if (!signal.aborted) {
              setData(d);
              invalidate();
            }
          })
        }
      >
        Đọc lại quyền và tiến độ
      </Button>
      {data ? (
        <>
          <p>
            Shop {shop} · Phiên {session} · Revision {data.current.revision} · Người tạo phiên{' '}
            {data.current.created_by}
          </p>
          <p>{allowed ? 'Có quyền quản lý đã xác minh' : 'Chỉ xem / chưa đủ quyền quản lý'}</p>
          <nav className="flex flex-wrap gap-4 underline">
            <a
              href={`/orders?view=unified&shop=${encodeURIComponent(shop)}&session=${encodeURIComponent(session)}`}
            >
              Orders và dòng chờ đối chiếu
            </a>
            <a href="/inventory">Kho</a>
          </nav>
          <section aria-label="Coverage và số đơn" className="space-y-2">
            <h3 className="font-semibold">Số liệu server · {data.summary.dataset_revision}</h3>
            <p>
              Tổng {data.summary.total_count} · Lịch sử {data.summary.history_count} · Mở{' '}
              {data.summary.open_count} · Lỗi/chờ đối soát {data.summary.blocked_count}
            </p>
            {data.summary.coverage.map((c) => (
              <article key={c.job_id} className="break-words border border-line p-3">
                Kênh {c.channel_id} · {c.status} · {c.reason}
                <p>
                  Yêu cầu {c.requested_from} → {c.requested_to}
                </p>
                {c.observed.map((o, i) => (
                  <p key={i}>
                    {o.covered_from ?? 'Chưa rõ'} → {o.covered_to ?? 'Chưa rõ'} ·{' '}
                    {o.source_complete ? 'Đủ theo nguồn' : 'Còn khoảng trống'} · {o.reason}
                  </p>
                ))}
              </article>
            ))}
          </section>
          <section aria-label="Nhập lịch sử" className="space-y-3">
            <section aria-label="Lịch sử và checkpoint" className="space-y-2">
              <h3 className="font-semibold">Checkpoint server · tự chọn đúng bản để đọc lại</h3>
              <p>RECORDED chỉ là preview đã lưu, chưa được duyệt. Không tự mở bản mới nhất.</p>
              {data.checkpoints.map((c) => (
                <article key={`${c.kind}:${c.id}`} className="break-all border border-line p-3">
                  <p>
                    {c.kind} · {c.id} · {c.status} · Revision {c.revision} · Cập nhật {c.updated_at}{' '}
                    · {c.stale ? 'Cần kiểm tra lại' : 'Metadata hiện tại'}
                  </p>
                  <Button
                    variant="secondary"
                    disabled={busy}
                    onClick={() =>
                      void run(async (signal) => {
                        const suffix =
                          c.kind === 'backfill'
                            ? 'orders/backfills'
                            : c.kind === 'preview'
                              ? 'cutover/previews'
                              : 'cutover/executions';
                        const expected = `/api/v1/onboarding/sessions/${encodeURIComponent(session)}/${suffix}/${encodeURIComponent(c.id)}?shop_id=${encodeURIComponent(shop)}`;
                        if (
                          c.session_id !== session ||
                          c.detail_url !== expected ||
                          !c.requires_detail_read
                        )
                          throw new Error('Checkpoint URL sai phạm vi');
                        invalidate();
                        if (c.kind === 'backfill') {
                          const r = await port!.history(session, c.id, shop, undefined, signal);
                          if (r.job.id !== c.id) throw new Error('Job không khớp');
                          acceptJob(r);
                          remember('historyJob', c.id);
                        } else if (c.kind === 'preview') {
                          const p = await port!.readPreview(session, c.id, shop, signal);
                          if (p.id !== c.id || p.shop_id !== shop || p.session_id !== session)
                            throw new Error('Preview không khớp');
                          setPlan(p);
                          setWindowFrom(dateInput(new Date().toISOString()));
                          remember('cutoverPreview', c.id);
                        } else {
                          const e = scopedExecution(
                            await port!.execution(session, c.id, shop, signal),
                            shop,
                            session,
                            undefined,
                            c.id,
                          );
                          if (e.id !== c.id) throw new Error('Execution không khớp');
                          setExecution(e);
                          remember('handoffExecution', c.id);
                        }
                      })
                    }
                  >
                    Đọc chi tiết {c.kind} {c.id}
                  </Button>
                </article>
              ))}
            </section>
            <h3 className="font-display text-lg font-bold">5. Nhập lịch sử chỉ đọc</h3>
            <label className="block">
              Kênh nhập đơn
              <select
                className="block min-h-10 w-full rounded-control border border-line p-2"
                value={scope}
                disabled={!allowed || busy}
                onChange={(e) => setScope(e.target.value)}
              >
                <option value="">Chọn phạm vi</option>
                {data.current.scopes.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.platform} · {s.channel_id} · {s.status} · {s.safe_error_code}
                  </option>
                ))}
              </select>
            </label>
            <div className="grid gap-3 sm:grid-cols-2">
              <Input
                label="Từ ngày (giờ VN)"
                type="datetime-local"
                value={from}
                disabled={!allowed || busy}
                onChange={(e) => setFrom(e.target.value)}
              />
              <Input
                label="Đến ngày không gồm (giờ VN)"
                type="datetime-local"
                value={to}
                disabled={!allowed || busy}
                onChange={(e) => setTo(e.target.value)}
              />
            </div>
            <p>
              Khoảng ngày nằm trong phiên; quyền lịch sử thực tế do nguồn quyết định. Đổi giới hạn
              phiên ở bước chọn kênh bằng phiên quét mới.
            </p>
            <Button
              disabled={!allowed || busy || !scope || !from || !to}
              onClick={() =>
                void run(async (signal) => {
                  await authority(signal);
                  const a = utc(from),
                    b = utc(to);
                  if (
                    Date.parse(a) < Date.parse(data.current.orders_from ?? '') ||
                    Date.parse(b) > Date.parse(data.current.orders_to ?? '') ||
                    Date.parse(a) >= Date.parse(b)
                  )
                    throw new Error('Khoảng ngày ngoài phiên hoặc sai thứ tự');
                  const body = {
                    shop_id: shop,
                    scope_id: scope,
                    expected_revision: revision,
                    orders_from: a,
                    orders_to: b,
                  };
                  const j = await port!.backfill(session, body, key(body), signal);
                  if (signal.aborted) return;
                  if (j.session_id !== session || j.scope_id !== scope)
                    throw new Error('Job sai phạm vi');
                  remember('historyJob', j.id);
                  acceptJob(await port!.history(session, j.id, shop, undefined, signal));
                })
              }
            >
              Nhập một trang lịch sử
            </Button>
            {job ? (
              <div className="space-y-2">
                <p>
                  Checkpoint {job.job.id} · {job.job.status} · {job.job.reason} · {job.total_orders}{' '}
                  đơn · {job.job.page_count} trang
                </p>
                <p>COMPLETE chỉ xác nhận phân trang nguồn, không cấp quyền tiếp quản.</p>
                {job.orders.map((o) => (
                  <p key={o.registry_id} className="break-all">
                    {o.order?.external_order_id ?? o.registry_id} · {o.classification} ·{' '}
                    {o.unresolved_lines.length} dòng chưa nối · {o.reason}
                  </p>
                ))}
                {job.coverage.map((c, i) => (
                  <p key={i}>
                    Nguồn {c.covered_from ?? 'Chưa rõ'} → {c.covered_to ?? 'Chưa rõ'} ·{' '}
                    {c.source_complete ? 'Đủ theo nguồn' : 'Còn khoảng trống'} · {c.reason}
                  </p>
                ))}
                {job.next_after ? (
                  <Button
                    variant="secondary"
                    disabled={busy}
                    onClick={() =>
                      void run(async (signal) =>
                        acceptJob(
                          await port!.history(session, job.job.id, shop, job.next_after, signal),
                        ),
                      )
                    }
                  >
                    Xem trang đơn tiếp
                  </Button>
                ) : null}
                <Button
                  variant="secondary"
                  disabled={!allowed || busy || !['PENDING', 'PARTIAL'].includes(job.job.status)}
                  onClick={() =>
                    void run(async (signal) => {
                      await authority(signal);
                      const fresh = await port!.history(
                        session,
                        job.job.id,
                        shop,
                        undefined,
                        signal,
                      );
                      if (
                        fresh.job.session_id !== session ||
                        fresh.job.id !== job.job.id ||
                        fresh.job.revision !== job.job.revision
                      )
                        throw new Error('Checkpoint cũ, tải lại');
                      await port!.resumeHistory(
                        session,
                        job.job.id,
                        { shop_id: shop, expected_revision: fresh.job.revision },
                        signal,
                      );
                      acceptJob(await port!.history(session, job.job.id, shop, undefined, signal));
                    })
                  }
                >
                  Tiếp tục / thử lại một trang nguồn
                </Button>
              </div>
            ) : (
              <p>Chưa đọc checkpoint lịch sử. URL chỉ giữ ID; trạng thái luôn đọc lại server.</p>
            )}
          </section>
          <section aria-label="Kiểm kê" className="space-y-3">
            <h3 className="font-display text-lg font-bold">6. Kiểm đếm kho Core</h3>
            <p>
              Đếm hàng thực có tại kho Core, gồm hàng chờ giao chưa xuất. Không cộng tồn sàn/FBL. Ví
              dụ đếm 50, nghĩa vụ chưa phản ánh 3 thì dự kiến 47 do server tính; đã hạch toán không
              trừ lần hai.
            </p>
            {!data.inventory.length ? (
              <p>
                Chưa có SKU trong danh sách Core đúng phạm vi. Duyệt danh mục hoặc đọc lại
                discovery.
              </p>
            ) : null}
            {data.inventory.map((c) => (
              <div key={c.variant_id}>
                <label className="flex gap-2">
                  <input
                    type="checkbox"
                    checked={selectedVariants.includes(c.variant_id)}
                    disabled={!allowed || busy || !c.active}
                    onChange={(e) => {
                      invalidate();
                      setSelectedVariants((v) =>
                        e.target.checked
                          ? [...v, c.variant_id]
                          : v.filter((id) => id !== c.variant_id),
                      );
                    }}
                  />
                  Chọn SKU {c.sku}
                </label>
                <p>
                  {c.name} · Version {c.inventory_version} · {c.issues.join(' · ')}
                </p>
                <Input
                  label={`Số đếm ${c.sku}`}
                  type="number"
                  min={0}
                  max={2000000000}
                  value={counts[c.variant_id] ?? ''}
                  disabled={!allowed || busy || !selectedVariants.includes(c.variant_id)}
                  onChange={(e) => {
                    invalidate();
                    setCounts((v) => ({ ...v, [c.variant_id]: e.target.value }));
                  }}
                />
              </div>
            ))}
            {links.map((l) => (
              <div key={l.listing_id}>
                <Input
                  key={l.listing_id}
                  label={`Quota đề xuất ${l.platform} · ${l.external_sku || l.external_variant_id}`}
                  type="number"
                  min={0}
                  value={targets[l.listing_id] ?? ''}
                  disabled={!allowed || busy}
                  onChange={(e) => {
                    invalidate();
                    setTargets((v) => ({ ...v, [l.listing_id]: e.target.value }));
                  }}
                />
                {l.platform === 'tiki' ? (
                  <label className="flex gap-2">
                    <input
                      type="checkbox"
                      disabled={!allowed || busy}
                      checked={previewZeros.includes(l.listing_id)}
                      onChange={(e) => {
                        invalidate();
                        setPreviewZeros((v) =>
                          e.target.checked
                            ? [...v, l.listing_id]
                            : v.filter((id) => id !== l.listing_id),
                        );
                      }}
                    />
                    Đưa bước zero của {l.external_sku} vào kế hoạch xem trước, chưa gửi lệnh sàn
                  </label>
                ) : null}
              </div>
            ))}
            <p>
              Để trống chưa phải số 0. Quota ngoài phạm vi được giữ nguyên; số tồn hỏng/giữ riêng
              cần luồng đối soát có thẩm quyền, chưa tự điều chỉnh ở đây.
            </p>
            <Button
              disabled={!allowed || busy || !variants.length}
              onClick={() =>
                void run(async (signal) => {
                  await authority(signal);
                  const body: Schema['CutoverInput'] = {
                    shop_id: shop,
                    expected_revision: revision,
                    counts: variants.map((c) => ({
                      variant_id: c.variant_id,
                      physical_count: quantity(counts[c.variant_id] ?? ''),
                      count_basis: 'core_physical_including_unshipped',
                    })),
                    targets: links
                      .filter(
                        (l) => targets[l.listing_id] !== undefined && targets[l.listing_id] !== '',
                      )
                      .map((l) => ({
                        listing_id: l.listing_id,
                        quantity: quantity(targets[l.listing_id]!),
                        tiki_zero_consent: previewZeros.includes(l.listing_id),
                      })),
                  };
                  const p = await port!.preview(session, body, key(body), signal);
                  if (signal.aborted) return;
                  if (!matchesSelection(p, body))
                    throw new Error('Preview không khớp đúng SKU/số đếm/quota đã chọn');
                  if (
                    p.shop_id !== shop ||
                    p.session_id !== session ||
                    p.session_revision !== revision
                  )
                    throw new Error('Preview sai phiên');
                  setPlan(p);
                  if (
                    execution?.status === 'VERIFIED' &&
                    execution.phase === 'DONE' &&
                    execution.preview_id !== p.id
                  ) {
                    setExecution(null);
                    remember('handoffExecution', '');
                  }
                  setConsent(false);
                  setZeros([]);
                  setWindowFrom(dateInput(new Date().toISOString()));
                  remember('cutoverPreview', p.id);
                })
              }
            >
              Xem trước kiểm kê và quota
            </Button>
          </section>
          {plan ? (
            <section aria-label="Kế hoạch trước sau" className="space-y-3">
              <h3 className="font-display text-lg font-bold">
                7. Kế hoạch server ·{' '}
                {plan.stale ? 'STALE' : plan.reviewable ? 'Có thể xem xét' : 'BLOCKED'}
              </h3>
              <p className="break-all">
                Người duyệt {plan.actor_id} · Shop {plan.shop_id} · Phiên {plan.session_id} · Tạo{' '}
                {plan.created_at} · Hết hạn {plan.expires_at} · Digest {plan.digest}
              </p>
              {plan.issues.map((s, i) => (
                <p key={i} className="text-error">
                  {s}
                </p>
              ))}
              {plan.rows.map((r) => (
                <article
                  key={r.variant_id}
                  className="space-y-2 rounded-control border border-line p-3"
                >
                  <h4 className="font-semibold">
                    {r.sku} · {r.reviewable ? 'Đủ điều kiện xem xét' : 'BLOCKED'}
                  </h4>
                  <p>
                    Đếm {r.physical_count ?? 'Chưa đếm'} · Tồn trước {r.current_on_hand} → sau{' '}
                    {r.projected_on_hand} · ATS {r.current_ats} → {r.projected_ats}
                  </p>
                  <p>
                    Đã bán {r.accounted_open_sold} · Đã giữ {r.accounted_open_held} · Nghĩa vụ chưa
                    phản ánh {r.unreflected_open} · Reserved {r.reserved} · Buffer {r.safety_buffer}{' '}
                    · POS {r.pos_remaining} · Chưa phân bổ {r.unallocated}
                  </p>
                  {r.issues.map((s, i) => (
                    <p key={i} className="text-error">
                      {s}
                    </p>
                  ))}
                  {r.obligations.map((o, i) => (
                    <p key={i} className="break-all">
                      Dòng {o.line_id}: {o.quantity} · {o.accounted} · {o.reason} · Chứng cứ{' '}
                      {o.evidence_ids.join(', ')}
                    </p>
                  ))}
                  {r.targets.map((t) => (
                    <div key={t.listing_id} className="break-words border-t border-line pt-2">
                      <p>
                        {t.platform} · {t.external_sku} ·{' '}
                        {t.in_write_scope ? 'Trong phạm vi' : 'Giữ ngoài phạm vi'} · Hiện{' '}
                        {t.current_quantity ?? 'Chưa rõ'} · Đọc lại{' '}
                        {t.observed_quantity ?? 'Chưa rõ'} · Đang gửi {t.in_flight_quantity} →{' '}
                        {t.proposed_quantity ?? t.preserved_quantity}
                      </p>
                      <p>{t.issues.join(' · ')}</p>
                      {t.tiki_zero_consent_required ? (
                        <label className="flex gap-2">
                          <input
                            type="checkbox"
                            disabled={!allowed || busy}
                            checked={zeros.includes(t.listing_id)}
                            onChange={(e) => {
                              setConsent(false);
                              setZeros((v) =>
                                e.target.checked
                                  ? [...v, t.listing_id]
                                  : v.filter((id) => id !== t.listing_id),
                              );
                            }}
                          />
                          Cho phép chuyển về zero riêng: {t.external_sku}
                        </label>
                      ) : null}
                    </div>
                  ))}
                </article>
              ))}
              {plan.coverage.map((c) => (
                <p key={c.scope_id} className="break-all">
                  Nguồn {c.channel_id}: {c.covered_from ?? 'Chưa rõ'} → {c.covered_to ?? 'Chưa rõ'}{' '}
                  · Đọc lại {c.observed_at ?? 'Chưa có'} · {c.reason}
                </p>
              ))}
              <Input
                label="Bắt đầu cửa sổ chuyển giao (giờ VN)"
                type="datetime-local"
                step={1}
                value={windowFrom}
                disabled={!allowed || busy}
                onChange={(e) => {
                  setWindowFrom(e.target.value);
                  setConsent(false);
                }}
              />
              <p>
                Kết thúc cửa sổ đã chọn:{' '}
                {reviewedWindow?.window_to ?? 'Chọn lại giờ bắt đầu hợp lệ'}. Preview hết hạn{' '}
                {plan.expires_at}. Server kiểm giờ và TTL; không xác nhận kế hoạch cũ.
              </p>
              <label className="flex gap-2">
                <input
                  type="checkbox"
                  checked={consent}
                  disabled={!allowed || busy || !validPlan(plan, shop, session, revision, clock)}
                  onChange={(e) => setConsent(e.target.checked)}
                />
                Tôi đã xem phạm vi SKU đủ điều kiện, nghĩa vụ và mọi listing dùng ngân sách; đồng ý
                tác động Core và kiểm soát checkout tạm thời.
              </label>
              <Button disabled={!canConfirm} onClick={() => setDialog(true)}>
                Xem xác nhận chuyển giao riêng
              </Button>
            </section>
          ) : null}
          {execution ? (
            <section aria-label="Theo dõi chuyển giao" className="space-y-2">
              <h3 className="font-display text-lg font-bold">
                {execution.status === 'VERIFIED' && execution.phase === 'DONE'
                  ? 'ACTIVE'
                  : execution.status === 'PARTIAL'
                    ? 'PARTIAL'
                    : execution.status === 'BLOCKED'
                      ? 'BLOCKED'
                      : execution.status}
              </h3>
              <p>
                Execution {execution.id} · Revision {execution.revision} · {execution.phase} ·{' '}
                {execution.reason} · Core {execution.core_applied ? 'đã áp dụng' : 'chưa áp dụng'}
              </p>
              <p>Chỉ ACTIVE sau server VERIFIED/DONE; HTTP202 không chứng minh đã đồng bộ.</p>
              <p className="break-all">
                Kết quả chỉ thuộc preview {execution.preview_id}, không đại diện mọi SKU hoặc kênh
                của phiên.
              </p>
              {execution.steps.map((s, i) => (
                <p key={i} className="break-all">
                  Listing {s.listing_id} · {s.phase} → {s.target_quantity} · Đọc lại{' '}
                  {s.observed_quantity ?? 'Chưa có'} · {s.status} · Lần {s.attempts}
                </p>
              ))}
              <Button
                variant="secondary"
                disabled={busy}
                onClick={() =>
                  void run(async (signal) =>
                    setExecution(
                      scopedExecution(
                        await port!.execution(session, execution.id, shop, signal),
                        shop,
                        session,
                        undefined,
                        execution.id,
                      ),
                    ),
                  )
                }
              >
                Đọc lại execution
              </Button>
              <Button
                disabled={!allowed || busy || !['PARTIAL', 'BLOCKED'].includes(execution.status)}
                onClick={() =>
                  void run(async (signal) => {
                    await authority(signal);
                    const e = scopedExecution(
                      await port!.execution(session, execution.id, shop, signal),
                      shop,
                      session,
                      undefined,
                      execution.id,
                    );
                    if (e.revision !== execution.revision) throw new Error('Execution cũ, đọc lại');
                    setExecution(
                      scopedExecution(
                        await port!.resume(
                          session,
                          e.id,
                          { shop_id: shop, expected_execution_revision: e.revision },
                          signal,
                        ),
                        shop,
                        session,
                        e.preview_id,
                        e.id,
                      ),
                    );
                  })
                }
              >
                Tiếp tục execution hiện hành
              </Button>
            </section>
          ) : (
            <p role="status">
              Chưa có bằng chứng chuyển giao. Nhập dữ liệu chỉ phục vụ IMPORT_ONLY, không xác nhận
              đồng bộ.
            </p>
          )}
        </>
      ) : null}
      <Modal
        open={dialog && canConfirm}
        title="Xác nhận chuyển giao đúng kế hoạch đã xem"
        description="Tác động Core/đơn mở và kiểm soát checkout riêng với duyệt danh mục. Provider thiếu sẽ BLOCKED."
        onClose={() => {
          if (!busy) setDialog(false);
        }}
        footer={
          <Button
            disabled={!canConfirm}
            loading={busy}
            onClick={() =>
              void run(async (signal) => {
                await authority(signal);
                const p = await port!.readPreview(session, plan!.id, shop, signal);
                if (!validPlan(p, shop, session, revision) || !samePlan(plan!, p))
                  throw new Error('Kế hoạch đã cũ; tạo preview mới');
                const body: Schema['HandoffConfirmInput'] = {
                  shop_id: shop,
                  expected_revision: revision,
                  preview_id: p.id,
                  digest: p.digest,
                  variant_ids: p.rows.filter((r) => r.reviewable).map((r) => r.variant_id),
                  ...handoffWindow(utc(windowFrom), p.expires_at),
                  control_all_budget_listings: true,
                  confirm_core_effects: true,
                  confirm_open_orders: true,
                  tiki_zero_listing_ids: zeros,
                };
                let response: Schema['HandoffExecution'];
                const replacing =
                  execution && !(execution.status === 'VERIFIED' && execution.phase === 'DONE')
                    ? execution
                    : null;
                if (execution && !replacing) {
                  if (execution.preview_id === p.id)
                    throw new Error('Kế hoạch này đã hoàn tất; tạo preview mới trước khi xác nhận');
                  setExecution(null);
                  remember('handoffExecution', '');
                }
                if (replacing) {
                  const fresh = scopedExecution(
                    await port!.execution(session, replacing.id, shop, signal),
                    shop,
                    session,
                    undefined,
                    replacing.id,
                  );
                  if (
                    fresh.revision !== replacing.revision ||
                    !['PARTIAL', 'BLOCKED'].includes(fresh.status)
                  )
                    throw new Error('Execution thay đổi; đọc lại trước khi xác nhận thay thế');
                  response = await port!.resume(
                    session,
                    fresh.id,
                    { shop_id: shop, expected_execution_revision: fresh.revision, reconfirm: body },
                    signal,
                  );
                } else response = await port!.confirm(session, body, key(body), signal);
                const e = scopedExecution(response, shop, session, p.id, replacing?.id);
                if (signal.aborted) return;
                setExecution(e);
                remember('handoffExecution', e.id);
                setDialog(false);
                setConsent(false);
              })
            }
          >
            Xác nhận tác động đã xem
          </Button>
        }
      >
        <p className="break-all">
          Người duyệt {plan?.actor_id} · Shop {shop} · Phiên {session} · Preview {plan?.id} · Hết
          hạn {plan?.expires_at} · Cửa sổ đã xem {reviewedWindow?.window_from} →{' '}
          {reviewedWindow?.window_to}
        </p>
      </Modal>
    </section>
  );
}
