import { useEffect, useRef, useState } from 'react';
import { checkRelatedOrders } from '../../../api/onboarding';
import { vietnamWindow } from './listing-review.adapter';
import type { components } from '../../../api/generated/openapi';
import type { SessionRef } from './listing-review.types';
export type RelatedOrderPage = components['schemas']['RelatedOrderPage'];
export function useRelatedOrders(context: SessionRef) {
    const [page, setPage] = useState<RelatedOrderPage | null>(null);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    const request = useRef<AbortController | null>(null);
    const keys = useRef(new Map<string, string>());
    useEffect(() => () => request.current?.abort(), []);
    function reset() { request.current?.abort(); setPage(null); setError(''); setBusy(false); }
    async function check(snapshot: string, from: string, to: string, after?: string) {
        request.current?.abort();
        const controller = new AbortController();
        request.current = controller;
        setBusy(true);
        setError('');
        setPage(null);
        try {
            const range = vietnamWindow(from, to);
            const input = { shop_id: context.shopId, snapshot_id: snapshot, orders_from: range.ordersFrom, orders_to: range.ordersTo, ...(after ? { after } : {}) };
            const fingerprint = JSON.stringify([context, input]);
            let key = keys.current.get(fingerprint);
            if (!key) {
                key = crypto.randomUUID();
                keys.current.set(fingerprint, key);
            }
            const result = await checkRelatedOrders(context.sessionId, input, key, controller.signal);
            if (controller.signal.aborted)
                return;
            if (result.snapshot_id !== snapshot || result.orders_from !== input.orders_from && Date.parse(result.orders_from) !== Date.parse(input.orders_from) || Date.parse(result.orders_to) !== Date.parse(input.orders_to))
                throw new Error('Phạm vi phản hồi đã thay đổi. Tải lại phiên.');
            setPage(result);
            if (result.status === 'BLOCKED')
                keys.current.delete(fingerprint);
        }
        catch (cause) {
            if (!controller.signal.aborted)
                setError(cause instanceof Error && !('status' in cause) ? cause.message : 'Không đọc được đơn trong phạm vi đã chọn. Kiểm tra quyền hoặc tải lại phiên.');
        }
        finally {
            if (!controller.signal.aborted)
                setBusy(false);
        }
    }
    return { page, busy, error, check, reset };
}
