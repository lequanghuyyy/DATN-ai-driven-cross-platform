import { useEffect, useRef, useState } from 'react';
import { Button } from '../../../components/ui/Button';
import { Modal } from '../../../components/ui/Modal';
import { CatalogChanges } from './CatalogChanges';
import { CatalogCheckpoints, useCatalogCheckpoints } from './CatalogCheckpoints';
import { canImport, executablePlan, scopeKey, validPlan, validResult } from './catalog-import.guards';
import {
  CatalogImportError,
  type ApprovedCatalogDecision,
  type CatalogContext,
  type CatalogImportPort,
  type CatalogPlan,
  type CatalogResult,
} from './catalog-import.types';

const errors = {
  permission: 'Quyền đã thay đổi. Tải lại phiên và kiểm tra quyền trước khi nhập danh mục.',
  stale: 'Dữ liệu, kết nối hoặc phiên bản đã thay đổi. Tải lại phiên và xem trước lô mới.',
  conflict: 'Lô có xung đột SKU hoặc định danh. Quay lại đối chiếu các dòng bị chặn.',
  unavailable: 'Dịch vụ nhập danh mục chưa sẵn sàng. Không có lệnh nào được tự gửi lại.',
  uncertain:
    'Chưa xác nhận được kết quả nhập. Kiểm tra lịch sử trước khi thử lại. Nếu thử lại tại đây, OctoFlow sẽ kiểm tra đúng lần nhập này.',
  disabled:
    'Nhập danh mục đang tắt hoặc phiên không thuộc phạm vi được phép. Không có lệnh nào được tự gửi lại.',
};
interface Props {
  initialSelection?:string[]|undefined;
  context: CatalogContext;
  decisions: ApprovedCatalogDecision[];
  port?: CatalogImportPort | null;
  onRefresh?: () => void;
  accounts?: Record<string, string>;
}
export function CatalogImportPanel(props: Props) {
  const [completed, setCompleted] = useState<Record<string, string[]>>({});
  const [reload, setReload] = useState(0);
  const checkpoints = useCatalogCheckpoints(props.context, props.port, reload);
  const identity = JSON.stringify([props.context.shopId, props.context.sessionId]);
  const key = `${scopeKey(props.context)}:${JSON.stringify(props.decisions.map((row) => row.id).sort())}`;
  return (
    <div className="space-y-4">
      {checkpoints.loading ? <p role="status">Đang kiểm tra các lô danh mục đã nhập…</p> : null}
      {checkpoints.error ? (
        <div role="alert" className="space-y-3">
          <p>{checkpoints.error}</p>
          <Button
            variant="secondary"
            onClick={() => {
              props.onRefresh?.();
              setReload((value) => value + 1);
            }}
          >
            Tải lại lịch sử nhập
          </Button>
        </div>
      ) : null}
      <CatalogImportFlow
        key={`${key}:${reload}:${props.initialSelection?.join()}`}
        {...props}
        context={{
          ...props.context,
          loading: props.context.loading || checkpoints.loading,
          error: props.context.error || Boolean(checkpoints.error),
        }}
        initialCompleted={[
          ...new Set([
            ...(completed[identity] ?? []),
            ...checkpoints.items.flatMap((row) => row.completedDecisionIds),
          ]),
        ]}
        onCompleted={(ids) =>
          setCompleted((current) => ({
            ...current,
            [identity]: [...new Set([...(current[identity] ?? []), ...ids])],
          }))
        }
        onRefresh={() => {
          props.onRefresh?.();
          setReload((value) => value + 1);
        }}
      />
      {props.port && checkpoints.items.length > 0 &&
      !checkpoints.loading &&
      !checkpoints.error &&
      props.context.ready &&
      !props.context.stale &&
      !props.context.loading &&
      !props.context.error ? (
        <CatalogCheckpoints
          key={scopeKey(props.context)}
          items={checkpoints.items}
          shopId={props.context.shopId}
          sessionId={props.context.sessionId}
          accounts={props.accounts}
        />
      ) : null}
    </div>
  );
}
function CatalogImportFlow({
  context,
  decisions,
  port = null,
  initialSelection,
  initialCompleted,
  onCompleted,
  onRefresh,
  accounts,
}: Props & {
  initialCompleted: string[];
  onCompleted: (ids: string[]) => void;
}) {
  const [selected, setSelected] = useState<string[]>([]);
  const restored=useRef(false);
  const [plan, setPlan] = useState<CatalogPlan | null>(null);
  const [result, setResult] = useState<CatalogResult | null>(null);
  const completed = initialCompleted;
  const allImported = decisions.length > 0 && decisions.every(row => completed.includes(row.id));
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [affected, setAffected] = useState<string[]>([]);
  const [reason, setReason] = useState('');
  const [locked, setLocked] = useState(false);
  const [now, setNow] = useState(Date.now());
  const inFlight = useRef(false);
  const expiredControl = useRef<HTMLDivElement | null>(null);
  const operation = useRef<AbortController | null>(null);
  const keys = useRef(new Map<string, string>());
  const allowed = Boolean(port && canImport(context) && !locked);
  const current = useRef({ context, port, allowed });
  current.current = { context, port, allowed };
  const activePlan = plan && allowed && validPlan(plan, context, selected, now) ? plan : null;
  const canCommit = Boolean(activePlan && executablePlan(activePlan) && confirmed && !busy);
  useEffect(() => {
    if (plan && !activePlan && !busy) expiredControl.current?.querySelector('button')?.focus();
  }, [plan, Boolean(activePlan), busy]);
  useEffect(() => () => operation.current?.abort(), []);
  useEffect(() => {
    if(allowed&&!restored.current&&initialSelection){
      restored.current=true;
      setSelected(initialSelection.filter(id=>!initialCompleted.includes(id)&&decisions.some(d=>d.id===id)));
    }
    if (!allowed) {
      operation.current?.abort();
      inFlight.current = false;
      setBusy(false);
      setPlan(null);
      setConfirmed(false);
      setSelected([]);
    }
  }, [allowed]);
  useEffect(() => {
    if (!plan) return;
    const timer = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, [plan]);
  function keyFor(value: unknown) {
    const signature = JSON.stringify(value);
    if (!keys.current.has(signature)) keys.current.set(signature, crypto.randomUUID());
    return keys.current.get(signature)!;
  }
  async function run(kind: 'preview' | 'commit') {
    if (inFlight.current || !current.current.allowed || !port) return;
    const frozenScope = {
      shopId: context.shopId,
      sessionId: context.sessionId,
      sessionRevision: context.sessionRevision,
      reviewRevision: context.reviewRevision,
    };
    const frozenIds = [...selected];
    if (
      !frozenIds.length ||
      frozenIds.some((id) => !decisions.some((row) => row.id === id) || completed.includes(id))
    )
      return;
    if (kind === 'commit' && (!canCommit || !plan || !validPlan(plan, context, frozenIds))) return;
    const frozenPlan = plan ? structuredClone(plan) : null;
    const controller = new AbortController();
    operation.current = controller;
    inFlight.current = true;
    setBusy(true);
    setError('');
    try {
      const live = () =>
        !controller.signal.aborted &&
        current.current.allowed &&
        current.current.port === port &&
        scopeKey(current.current.context) === scopeKey(frozenScope);
      if (kind === 'preview') {
        const next = await port.preview(
          frozenScope,
          frozenIds,
          keyFor(['preview', frozenScope, frozenIds]),
          controller.signal,
        );
        if (!live()) return;
        if (!validPlan(next, frozenScope, frozenIds)) throw new CatalogImportError('stale');
        setPlan(structuredClone(next));
        setConfirmed(false);
        setNow(Date.now());
      } else if (frozenPlan) {
        const receipt = await port.commit(
          frozenScope,
          frozenPlan,
          keyFor(['commit', frozenScope, frozenPlan]),
          controller.signal,
        );
        if (!live()) return;
        if (!validResult(receipt, frozenPlan)) throw new CatalogImportError('uncertain');
        setResult(structuredClone(receipt));
        onCompleted(frozenIds);
        setSelected([]);
        setPlan(null);
        setConfirmed(false);
      }
    } catch (cause) {
      if (controller.signal.aborted) return;
      const code =
        cause instanceof CatalogImportError ? cause.code : kind === 'commit' ? 'uncertain' : 'unavailable';
      setError(errors[code]);
      setAffected(cause instanceof CatalogImportError ? cause.decisionIds : []);
      setReason(cause instanceof CatalogImportError ? cause.reason : '');
      setConfirmed(false);
      if (code === 'permission' || code === 'stale' || code === 'disabled') setLocked(true);
      if (code === 'permission' || code === 'stale' || code === 'conflict') setPlan(null);
    } finally {
      if (!controller.signal.aborted) {
        inFlight.current = false;
        setBusy(false);
      }
    }
  }
  return (
    <section
      aria-label="Nhập danh mục"
      className="min-w-0 space-y-4 rounded-card border border-outline-variant bg-pure-white p-4 text-body-sm sm:p-5"
    >
      <header className="flex items-start gap-3">
        <span aria-hidden="true" className="grid size-9 shrink-0 place-items-center rounded-control bg-carbon font-display font-bold text-pure-white">03</span>
        <div>
          <h3 className="font-display text-xl font-bold">Nhập sản phẩm vào OctoFlow</h3>
          <p className="mt-1 text-graphite">Biến thể mới có tồn ban đầu bằng 0. Tồn hiện có và dữ liệu trên kênh được giữ nguyên.</p>
        </div>
      </header>
      {!port ? (
        <p role="status">
          Nhập danh mục chưa sẵn sàng. Các kế hoạch đã duyệt được giữ ở đối chiếu; bạn có thể tiếp tục đối
          chiếu.
        </p>
      ) : null}
      {port && !canImport(context) ? (
        <p role="status">Chưa thể nhập: cần đúng shop, phiên hiện hành, quyền quản lý và dữ liệu mới nhất.</p>
      ) : null}
      {error && !activePlan ? (
        <div
          role="alert"
          className="space-y-2 rounded-control bg-error-container p-3 text-on-error-container"
        >
          <p>{error}</p>
          {reason ? <p className="text-caption">Cần kiểm tra lại lựa chọn trước khi nhập.</p> : null}
          {affected.length ? (
            <p className="break-all">Cần kiểm tra lại {affected.length} lựa chọn trong lô.</p>
          ) : null}
          {locked ? (
            <Button variant="secondary" onClick={onRefresh}>
              Tải lại phiên để kiểm tra
            </Button>
          ) : null}
        </div>
      ) : null}
      {busy ? (
        <p role="status" aria-live="polite">
          {plan ? 'Đang xác nhận kết quả nhập danh mục…' : 'Đang chuẩn bị bản xem trước…'}
        </p>
      ) : null}
      <fieldset disabled={!allowed || busy || Boolean(plan) || Boolean(result)} className="min-w-0">
        <legend className="sr-only">Sản phẩm đã xác nhận cách ghép</legend>
        {!decisions.length ? (
          <p>
            Hãy xác nhận cách ghép trước khi nhập sản phẩm.
          </p>
        ) : null}
        <div className="divide-y divide-outline-variant rounded-control border border-outline-variant empty:hidden">
        {decisions.map((row) => (
          <label key={row.id} className={'flex min-h-14 items-center gap-3 p-3 ' +
            (completed.includes(row.id) ? '' : selected.includes(row.id) ? 'cursor-pointer bg-surface-container-low' : 'cursor-pointer hover:bg-surface')}>
            <input
              type="checkbox"
              disabled={completed.includes(row.id) || (selected.length >= 32 && !selected.includes(row.id))}
              checked={selected.includes(row.id)}
              onChange={() => {
                if (completed.includes(row.id) || (selected.length >= 32 && !selected.includes(row.id)))
                  return;
                setError('');
                setResult(null);
                setSelected((ids) =>
                  ids.includes(row.id) ? ids.filter((id) => id !== row.id) : [...ids, row.id],
                );
              }}
            />
            <span className="min-w-0 flex-1 [overflow-wrap:anywhere]">
              <strong>{row.title}</strong>
              {row.channels && <span className="block text-caption text-graphite">{row.channels}</span>}
            </span>
            {completed.includes(row.id) ? <span className="text-caption font-semibold">Đã nhập danh mục</span>
              : row.variants ? <span className="text-caption font-semibold">{row.variants} biến thể</span> : null}
          </label>
        ))}
        </div>
      </fieldset>
      {!result && !allImported && (
        <div className="flex flex-wrap items-center justify-between gap-3">
          <p className="text-caption text-graphite">Bạn có thể kiểm tra lại giá và từng biến thể trước khi nhập.</p>
          <Button disabled={!allowed || busy || !selected.length || Boolean(plan)} onClick={() => void run('preview')}>
            Xem trước nhập danh mục ({selected.length})
          </Button>
        </div>
      )}
      {plan && !activePlan ? (
        <div ref={expiredControl} role="alert" className="space-y-3">
          <p>
            Bản xem trước không còn hiệu lực. Không gửi thêm lệnh; xem lịch sử nhập để kiểm tra kết quả và xem
            lại lô mới.
          </p>
          <Button
            variant="secondary"
            disabled={busy}
            onClick={() => {
              setPlan(null);
              setConfirmed(false);
            }}
          >
            Bỏ bản xem trước cũ
          </Button>
        </div>
      ) : null}
      {result ? (
        <section aria-label="Kết quả nhập danh mục" className="space-y-4">
          <h4 className="font-display text-lg font-bold">
            Đã nhập {result.decisionIds.length} nhóm vào danh mục
          </h4>
          <p>
            {result.repeated
              ? 'Đây là kết quả đã lưu. Không nhập lại.'
              : 'Sản phẩm đã có trong OctoFlow.'}{' '}
            Chưa bật đồng bộ mới.
          </p>
          <p>
            Tải lại kết quả đối chiếu trước khi chọn lô tiếp theo.
          </p>
          <CatalogChanges changes={result.changes} receipt accounts={accounts} gallery={result} />
          <Button variant="secondary" onClick={onRefresh}>
            Tải lại phiên để tiếp tục
          </Button>
        </section>
      ) : null}
      <Modal
        open={Boolean(activePlan)}
        title="Xác nhận nhập vào OctoFlow"
        className="min-w-0 max-w-4xl p-4 sm:p-6"
        onClose={() => {
          if (!inFlight.current) {
            setPlan(null);
            setConfirmed(false);
          }
        }}
        footer={
          <>
          <Button variant="secondary" disabled={busy} onClick={() => { setPlan(null); setConfirmed(false); }}>
            Quay lại
          </Button>
          <Button disabled={!canCommit} loading={busy} onClick={() => void run('commit')}>
            Nhập danh mục đã xem
          </Button>
          </>
        }
      >
        {activePlan ? (
          <div className="space-y-4 text-body-sm">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <p className="font-semibold">{activePlan.decisionIds.length} nhóm đã chọn</p>
              <p className="text-caption text-graphite">Hết hạn lúc {new Date(activePlan.expiresAt).toLocaleString('vi-VN', {
                timeZone: 'Asia/Ho_Chi_Minh', hour:'2-digit', minute:'2-digit', day:'2-digit', month:'2-digit', year:'2-digit',
              })} (VN)</p>
            </div>
            <CatalogChanges changes={activePlan.changes} accounts={accounts} />
            {!executablePlan(activePlan) ? (
              <p role="alert" className="text-badge-blocked-text">
                Chưa thể nhập nhóm này. Quay lại kiểm tra biến thể bị chặn hoặc liên kết đang hoạt động.
              </p>
            ) : null}
            {error && <p role="alert" className="rounded-control bg-error-container p-3 text-on-error-container">{error}</p>}
            <label className="flex min-h-11 cursor-pointer items-center gap-3 rounded-control bg-surface-container-low p-3">
              <input
                type="checkbox"
                checked={confirmed}
                disabled={busy || !executablePlan(activePlan)}
                onChange={(event) => setConfirmed(event.target.checked)}
              />
              <span>Tôi xác nhận nhập các sản phẩm đã chọn vào OctoFlow, chưa đồng bộ với kênh bán.</span>
            </label>
          </div>
        ) : null}
      </Modal>
    </section>
  );
}
