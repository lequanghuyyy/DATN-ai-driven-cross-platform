import { useEffect, useRef, useState } from 'react';
import { getAllocationExecution, type AllocationExecution, type AllocationPlanPreview } from '../../../api/allocations';
import { Button } from '../../../components/ui/Button';
import { allocationIssueMessage, allocationPhaseLabel } from '../../inventory/allocation.presentation';
import { approvePlan, preparePlan, type Preview, type Variant } from './scenarioApi';
import { names } from './scenarioData';

const modeName = (mode: string) => mode === 'shared' ? 'Tồn chung' : 'Chia riêng';
const panel = 'mt-4 min-w-0 rounded-card border border-outline-variant bg-pure-white p-3 sm:p-5';

export function ScenarioApproval({ variant, report, refresh }: { variant: Variant; report?: Preview; refresh: () => void }) {
  const count = variant.channels.length;
  const production = variant.channels.filter(c => c.environment === 'production').map(c => names[c.code]).join(' và ');
  const [plan, setPlan] = useState<AllocationPlanPreview>();
  const [running, setRunning] = useState(false);
  const [execution, setExecution] = useState<AllocationExecution>();
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [confirmed, setConfirmed] = useState(false);
  const [restore, setRestore] = useState(false);
  const [expired, setExpired] = useState(false);
  const lock = useRef(false);
  const pending = useRef<AbortController | null>(null);
  const output = useRef<HTMLDivElement>(null);

  useEffect(() => () => pending.current?.abort(), []);
  useEffect(() => {
    if (!plan?.id) return;
    output.current?.scrollIntoView?.({ block: 'nearest' });
    const timer = setTimeout(() => setExpired(true), Math.max(0, Date.parse(plan.created_at) + 300000 - Date.now()));
    return () => clearTimeout(timer);
  }, [plan]);

  async function prepare(shared: boolean) {
    if (lock.current) return;
    lock.current = true;
    const controller = new AbortController();
    pending.current = controller;
    setBusy(true);
    setConfirmed(false);
    setExpired(false);
    setRestore(shared);
    setError('');
    try {
      const p = await preparePlan(variant, shared ? undefined : report, controller.signal);
      const mode = shared ? 'shared' : report?.recommendation;
      if (p.variant_id !== variant.variant_id || p.sku !== variant.sku || p.stock_mode !== mode ||
          count < 2 || count > 4 || p.items.length !== count || !variant.channels.every(c => p.items.some(i =>
            i.listing_id === c.listing_id && i.channel_id === c.channel_id && i.channel_code === c.code &&
            i.proposed_quantity === (mode === 'shared' ? variant.budget :
              report?.detail.channels.find(row => row.listing_id === c.listing_id)?.quota_if_split)))) {
        throw Error('Kế hoạch khác kết quả đã xem. Tải lại kho và tính lại.');
      }
      setPlan(p);
    } catch (e) {
      if (!controller.signal.aborted) setError(e instanceof Error ? e.message : 'Không tạo được kế hoạch.');
    } finally {
      lock.current = false;
      setBusy(false);
    }
  }

  async function approve() {
    if (!plan?.can_execute || !plan.id || !plan.stock_mode || lock.current || expired || !confirmed || running) return;
    lock.current = true;
    setBusy(true);
    setError('');
    try {
      setExecution(await approvePlan(plan.id, variant.sku, plan.stock_mode));
      setRunning(true);
    } catch (e) {
      // Never resubmit a write on a timeout. Look up its durable plan first.
      try {
        const status = await getAllocationExecution(plan.id);
        if (status.status !== 'projected') {
          setExecution(status);
          setRunning(true);
          return;
        }
      } catch {
        setError('Chưa rõ kết quả duyệt. Kiểm tra mã kế hoạch trong phần phân bổ trước khi thao tác tiếp.');
        setRunning(true);
        return;
      }
      setError(e instanceof Error ? e.message : 'Không duyệt được kế hoạch.');
      setExpired(true);
    } finally {
      setBusy(false);
      lock.current = false;
    }
  }

  useEffect(() => {
    if (!running || !plan || (execution && execution.status !== 'applying')) return;
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout>;
    async function poll(id: string) {
      try {
        const current = await getAllocationExecution(id, controller.signal);
        if (controller.signal.aborted) return;
        setExecution(current);
        setError('');
        if (current.status !== 'applying') return;
      } catch {
        if (controller.signal.aborted) return;
        setError('Đang thử đọc lại tiến trình. Không gửi lại lệnh duyệt.');
      }
      timer = setTimeout(() => void poll(id), 2500);
    }
    timer = setTimeout(() => void poll(plan.id), 1500);
    return () => { controller.abort(); clearTimeout(timer); };
  }, [running, plan, execution?.status]);

  if (variant.virtual || !variant.execution_enabled) return null;
  if (!report?.review_key && !variant.restorable) {
    if (!report) return null;
    return <p className="mt-3 text-graphite" role="status">
      {report.reason === 'cost_rule' && report.recommendation === variant.mode && !report.detail.resplit
        ? 'AI đề xuất giữ nguyên. Không cần lập kế hoạch thay đổi tồn.'
        : 'Chỉ có thể xem mô phỏng. Kiểm tra mô hình, chế độ tồn và điều kiện phân bổ.'}
    </p>;
  }
  const complete = execution?.status === 'completed' && plan?.items.every(item =>
    execution.steps.some(s => s.listing_id === item.listing_id && s.final_observed_quantity === item.proposed_quantity && s.final_verified_at));
  const stopped = execution && execution.status !== 'applying';
  return <div className={panel} ref={output} aria-label="Duyệt phân bổ thực tế" role="region">
    <h2 className="font-display text-lg font-semibold">Phân bổ thực tế · {variant.sku}</h2>
    {!plan ? <>
      <p className="mt-1 text-graphite">Đọc tồn trực tiếp từ {count} kênh để lập kế hoạch. Chỉ cập nhật sau khi quản trị viên xác nhận.</p>
      <div className="mt-3 flex flex-wrap gap-2">
        {report?.review_key && <Button disabled={busy} onClick={() => void prepare(false)}>Tạo kế hoạch phân bổ thực tế</Button>}
        {variant.restorable && !(report?.review_key && report.recommendation === 'shared') && <Button variant="secondary" disabled={busy} onClick={() => void prepare(true)}>Lập kế hoạch về tồn chung</Button>}
      </div>
      {busy && <p role="status">Đang kiểm tra tồn trên {count} kênh…</p>}
    </> : <>
      <p className="mt-2 font-semibold">{modeName(variant.mode)} → {modeName(plan.stock_mode!)} · {variant.budget} chiếc online</p>
      <p className="mt-1 text-graphite">{restore ? 'Trở về tồn chung theo số lượng mới nhất.' : 'Đề xuất dựa trên lịch sử bán mô phỏng.'}</p>
      <div className="my-3 overflow-x-auto">
        <table className="w-full whitespace-nowrap text-right text-caption tabular-nums sm:text-body-sm">
          <thead><tr><th className="text-left">Kênh</th><th><span className="sm:hidden">Trước</span><span className="hidden sm:inline">Đọc từ kênh</span></th><th className="px-2 sm:px-3">Sau duyệt</th><th>{running ? 'Đọc lại' : 'Thay đổi'}</th></tr></thead>
          <tbody>{plan.items.map(item => {
            const c = variant.channels.find(c => c.listing_id === item.listing_id)!;
            const step = execution?.steps.find(s => s.listing_id === item.listing_id);
            return <tr key={c.listing_id} className="border-t border-outline-variant">
              <th className="py-2 pr-1 text-left sm:pr-3">{names[c.code]}<span className={c.environment === 'production' ? 'block text-caption text-error' : 'block text-caption text-graphite'}>{c.environment}</span></th>
              <td>{item.issues.some(i => i.startsWith('REMOTE_')) ? '—' : item.reported_quantity ?? '—'}</td>
              <td className="px-2 font-bold sm:px-3">{item.proposed_quantity}</td>
              <td>{running ? step?.final_observed_quantity ?? '—' : item.delta == null ? '—' : (item.delta > 0 ? '+' : '') + item.delta}</td>
            </tr>;
          })}</tbody>
        </table>
      </div>
      {plan.id && <p className="break-all text-caption text-graphite">Mã kế hoạch · {plan.id}</p>}
      {plan.issues.length > 0 && <p role="alert" className="mt-2 text-error">{plan.issues.map(allocationIssueMessage).join(' · ')}</p>}
      {running ? <div className="mt-3" role="status">
        <strong>{complete ? `Đã xác minh đủ ${count} kênh` : stopped ? `Chưa xác minh đủ ${count} kênh. Đối soát tồn trước khi tiếp tục.` : execution ? allocationPhaseLabel(execution.phase) : 'Đang kiểm tra trạng thái…'}</strong>
        {execution?.last_error && <p className="text-error">{execution.last_error}</p>}
        {stopped && <div className="mt-3"><Button variant="secondary" onClick={refresh}>Tải lại kho và liên kết</Button></div>}
      </div> : <>
        {plan.can_execute && !expired && <label className="mt-3 flex gap-3 rounded-control bg-badge-blocked-bg p-3 text-badge-blocked-text">
          <input type="checkbox" className="size-5 shrink-0 accent-carbon" checked={confirmed} disabled={busy} onChange={e => setConfirmed(e.target.checked)} />
          <span>Tôi xác nhận thay đổi tồn thật của {variant.sku} trên cả {count} kênh{production && `, gồm ${production} production`}. Kế hoạch có hiệu lực 5 phút.</span>
        </label>}
        {expired && <p role="status">Kế hoạch không còn hiệu lực. Hãy tải lại dữ liệu.</p>}
        <div className="mt-3 flex flex-wrap justify-end gap-2">
          <Button variant="secondary" disabled={busy} onClick={() => { setPlan(undefined); setError(''); }}>Hủy</Button>
          {plan.can_execute && !expired && <Button disabled={!confirmed || busy} loading={busy} loadingLabel="Đang gửi…" onClick={() => void approve()}>Duyệt và đẩy tồn lên {count} kênh</Button>}
        </div>
      </>}
    </>}
    {error && <p role="alert" className="mt-3 text-error">{error}</p>}
  </div>;
}
