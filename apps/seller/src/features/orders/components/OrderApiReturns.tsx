import { useEffect, useState } from 'react';
import { ErrorState, LoadingState } from '../../../components/common/ScreenState';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import { Modal } from '../../../components/ui/Modal';
import { cancelOrderReturn, createOrderReturn, getOrderReturns, inspectOrderReturn, receiveOrderReturn, rejectOrderReturn, type OrderReturn, type ReturnsSummary } from '../../../api/orders';

const statusLabel: Record<OrderReturn['status'], string> = { requested: 'Đã yêu cầu', received: 'Đã tiếp nhận', completed: 'Đã kiểm tra', rejected: 'Đã từ chối', cancelled: 'Đã hủy' };
async function createKey(value: unknown): Promise<string> {
  const bytes = new TextEncoder().encode(JSON.stringify(value));
  const digest = await crypto.subtle.digest('SHA-256', bytes);
  return `return-ui-${[...new Uint8Array(digest)].map((part) => part.toString(16).padStart(2, '0')).join('')}`;
}

export function OrderApiReturns({ orderId, orderStatus }: { orderId: string; orderStatus: string }) {
  const [summary, setSummary] = useState<ReturnsSummary | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [attempt, setAttempt] = useState(0);
  const [quantities, setQuantities] = useState<Record<string, number>>({});
  const [reason, setReason] = useState('');
  const [busy, setBusy] = useState(false);
  const [inspectTarget, setInspectTarget] = useState<OrderReturn | null>(null);
  const [sellable, setSellable] = useState<Record<string, number>>({});
  const [condition, setCondition] = useState<Record<string, string>>({});
  const [closeTarget, setCloseTarget] = useState<{ orderReturn: OrderReturn; action: 'cancel'|'reject' } | null>(null);
  const [closeReason, setCloseReason] = useState('');

  useEffect(() => {
    const controller = new AbortController(); setSummary(null); setError(null);
    void getOrderReturns(orderId, controller.signal).then(setSummary).catch((err: unknown) => { if (!controller.signal.aborted) setError(err); });
    return () => controller.abort();
  }, [orderId, attempt]);

  const refresh = async () => { const next = await getOrderReturns(orderId); setSummary(next); };
  const createRequest = async () => {
    if (!summary) return;
    const items = summary.returnable_items.flatMap((item) => {
      const quantity = quantities[item.order_item_id] ?? 0;
      return quantity > 0 ? [{ order_item_id: item.order_item_id, quantity }] : [];
    });
    if (items.length === 0 || !reason.trim()) return;
    setBusy(true); setError(null);
    try { await createOrderReturn(orderId, { reason: reason.trim(), items }, await createKey({ orderId, reason: reason.trim(), items })); setReason(''); setQuantities({}); await refresh(); }
    catch (err) { setError(err); } finally { setBusy(false); }
  };
  const receive = async (ret: OrderReturn) => {
    setBusy(true); setError(null);
    try { await receiveOrderReturn(ret.id, `return-receive-${ret.id}`); await refresh(); }
    catch (err) { setError(err); } finally { setBusy(false); }
  };
  const inspect = async () => {
    if (!inspectTarget) return;
    setBusy(true); setError(null);
    const items = inspectTarget.items.map((item) => ({ return_item_id: item.id, sellable_quantity: sellable[item.id] ?? 0, condition_note: condition[item.id]?.trim() ?? '' }));
    try { await inspectOrderReturn(inspectTarget.id, { items }, `return-inspect-${inspectTarget.id}`); setInspectTarget(null); setSellable({}); setCondition({}); await refresh(); }
    catch (err) { setError(err); } finally { setBusy(false); }
  };
  const closeReturn = async () => {
    if(!closeTarget||!closeReason.trim())return;setBusy(true);setError(null);
    try { const key=await createKey({returnId:closeTarget.orderReturn.id,action:closeTarget.action,reason:closeReason.trim()});const input={reason:closeReason.trim()};
      if(closeTarget.action==='cancel')await cancelOrderReturn(closeTarget.orderReturn.id,input,key);else await rejectOrderReturn(closeTarget.orderReturn.id,input,key);
      setCloseTarget(null);setCloseReason('');await refresh();
    } catch(err){setError(err);}finally{setBusy(false);}
  };

  return <Card className="grid gap-4 p-5" aria-label="Trả hàng sau bán">
    <div><h2 className="font-display text-lg font-bold text-on-surface">Trả hàng sau bán</h2><p className="mt-1 font-body text-body-sm text-on-surface-variant">Tiếp nhận và kiểm tra hàng đã giao. Chỉ số lượng đủ điều kiện bán lại mới được cộng về kho; không tự động hoàn tiền.</p></div>
    {summary === null && !error ? <LoadingState label="Đang tải thông tin trả hàng…" /> : null}
    {error && summary === null ? <ErrorState error={error} retry={() => setAttempt((value) => value + 1)} /> : null}
    {error && summary !== null ? <p role="alert" className="rounded-control bg-error-container p-3 font-body text-body-sm text-on-error-container">{error instanceof Error ? error.message : 'Thao tác trả hàng thất bại.'}</p> : null}
    {summary ? <>
      {summary.returns.length === 0 ? <p className="font-body text-caption text-graphite">Chưa có yêu cầu trả hàng.</p> : null}
      {summary.returns.map((ret) => <section key={ret.id} className="grid gap-3 rounded-card border border-outline-variant/60 p-4" aria-label={`Yêu cầu trả hàng ${ret.id}`}>
        <div className="flex flex-wrap items-center justify-between gap-2"><strong className="font-body text-body-sm text-on-surface">{statusLabel[ret.status]}</strong><span className="font-body text-caption text-graphite">{new Intl.DateTimeFormat('vi-VN',{dateStyle:'medium',timeStyle:'short'}).format(new Date(ret.created_at))}</span></div>
        <p className="font-body text-body-sm text-on-surface-variant">Lý do: {ret.reason}</p>
        <ul className="grid gap-2 font-body text-caption text-on-surface-variant">{ret.items.map((item) => <li key={item.id}>{item.name} · {item.sku}: yêu cầu {item.requested_quantity}, đủ điều kiện nhập lại {item.sellable_quantity}{item.condition_note ? ` · ${item.condition_note}` : ''}</li>)}</ul>
        <ol className="grid gap-1 border-t border-outline-variant/50 pt-2 font-body text-[11px] text-graphite">{ret.history.map((event) => <li key={event.id}>{event.from_status ? `${statusLabel[event.from_status as OrderReturn['status']]} → ` : ''}{statusLabel[event.to_status as OrderReturn['status']]} · {new Intl.DateTimeFormat('vi-VN',{dateStyle:'short',timeStyle:'short'}).format(new Date(event.changed_at))} · nhân viên {event.actor_user_id}</li>)}</ol>
        {ret.status === 'requested' ? <div className="flex flex-wrap gap-2"><Button size="sm" variant="secondary" disabled={busy} onClick={() => void receive(ret)}>Ghi nhận đã nhận hàng</Button><Button size="sm" variant="ghost" disabled={busy} onClick={() => {setCloseReason('');setCloseTarget({orderReturn:ret,action:'cancel'});}}>Hủy yêu cầu</Button></div> : null}
        {ret.status === 'received' ? <div className="flex flex-wrap gap-2"><Button size="sm" disabled={busy} onClick={() => { setInspectTarget(ret); setSellable(Object.fromEntries(ret.items.map((item) => [item.id, 0]))); }}>Kiểm tra hàng trả</Button><Button size="sm" variant="ghost" disabled={busy} onClick={() => {setCloseReason('');setCloseTarget({orderReturn:ret,action:'reject'});}}>Từ chối hàng trả</Button></div> : null}
      </section>)}
      {orderStatus === 'delivered' ? <div className="grid gap-3 border-t border-outline-variant/60 pt-4"><h3 className="font-body text-body-sm font-semibold text-on-surface">Tạo yêu cầu trả một phần</h3>
        {summary.returnable_items.map((item) => <label key={item.order_item_id} className="grid grid-cols-[1fr_6rem] items-center gap-3 font-body text-caption text-on-surface"><span>{item.name} · {item.sku}<small className="block text-graphite">Đã bán {item.sold_quantity} · còn được yêu cầu trả {item.remaining_quantity}</small></span><input aria-label={`Số lượng trả ${item.sku}`} type="number" min={0} max={item.remaining_quantity} value={quantities[item.order_item_id] ?? 0} disabled={busy||item.remaining_quantity===0} onChange={(event) => setQuantities((old) => ({ ...old, [item.order_item_id]: Math.max(0,Math.min(item.remaining_quantity,Number(event.target.value)||0)) }))} className="min-h-10 w-full rounded-control border border-outline-variant px-2 text-center" /></label>)}
        <label className="grid gap-2 font-body text-caption font-semibold text-on-surface">Lý do trả hàng<textarea value={reason} maxLength={500} onChange={(event) => setReason(event.target.value)} disabled={busy} rows={2} className="rounded-control border border-outline-variant p-3 font-normal" /></label>
        <Button size="sm" className="justify-self-start" loading={busy} disabled={busy||!reason.trim()||!Object.values(quantities).some((quantity)=>quantity>0)} onClick={() => void createRequest()}>Tạo yêu cầu trả hàng</Button>
      </div> : <p className="font-body text-caption text-graphite">Chỉ đơn đã giao mới đủ điều kiện tạo yêu cầu trả hàng.</p>}
    </> : null}
    <Modal open={inspectTarget!==null} onClose={() => !busy&&setInspectTarget(null)} title="Kiểm tra hàng trả" description="Nhập số lượng còn đủ điều kiện bán lại cho từng dòng. Phần còn lại được ghi nhận là không thể nhập lại kho; khoản hoàn tiền không được tự động xác nhận."
      footer={<><Button variant="secondary" disabled={busy} onClick={() => setInspectTarget(null)}>Quay lại</Button><Button loading={busy} loadingLabel="Đang lưu kiểm tra…" onClick={() => void inspect()}>Hoàn tất kiểm tra</Button></>}>
      <div className="grid gap-4">{inspectTarget?.items.map((item) => <div key={item.id} className="grid gap-2 rounded-control border border-outline-variant/60 p-3"><strong className="font-body text-caption text-on-surface">{item.name} · {item.sku} · nhận {item.requested_quantity}</strong><label className="grid grid-cols-[1fr_6rem] items-center gap-2 font-body text-caption">Đủ điều kiện bán lại<input aria-label={`SL bán lại ${item.sku}`} type="number" min={0} max={item.requested_quantity} value={sellable[item.id]??0} onChange={(event)=>setSellable((old)=>({...old,[item.id]:Math.max(0,Math.min(item.requested_quantity,Number(event.target.value)||0))}))} className="min-h-10 rounded-control border border-outline-variant px-2 text-center" /></label><label className="grid gap-1 font-body text-caption">Ghi chú tình trạng (bắt buộc nếu có hàng hỏng)<input maxLength={500} value={condition[item.id]??''} onChange={(event)=>setCondition((old)=>({...old,[item.id]:event.target.value}))} className="min-h-10 rounded-control border border-outline-variant px-3" /></label></div>)}</div>
    </Modal>
    <Modal open={closeTarget!==null} onClose={() => !busy&&setCloseTarget(null)} title={closeTarget?.action==='cancel'?'Hủy yêu cầu trả hàng':'Từ chối hàng trả'} description="Thao tác này không thay đổi tồn kho và không xác nhận hoàn tiền. Hãy ghi rõ lý do để lưu vào lịch sử."
      footer={<><Button variant="secondary" disabled={busy} onClick={() => setCloseTarget(null)}>Quay lại</Button><Button variant="danger" loading={busy} disabled={busy||!closeReason.trim()} onClick={() => void closeReturn()}>Xác nhận</Button></>}>
      <label className="grid gap-2 font-body text-caption font-semibold text-on-surface">Lý do<textarea value={closeReason} maxLength={500} onChange={(event)=>setCloseReason(event.target.value)} rows={3} className="rounded-control border border-outline-variant p-3 font-normal" /></label>
    </Modal>
  </Card>;
}
