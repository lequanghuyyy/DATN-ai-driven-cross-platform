import { useCallback, useRef, useState } from 'react';
import { ApiRequestError } from '../../core/api-error';
import { createOrder, type CreateOrderInput, type Order } from '../../api/orders';
import type { CartItem, PosSale } from './pos.types';

export interface SaleAttempt {
  key: string;
  reference: string;
}

export type SaleAttemptStatus = 'new' | 'submitting' | 'indeterminate' | 'confirmed' | 'rejected' | 'blocked';

export interface SaleOutcome {
  kind: 'sold' | 'failed';
  sale?: PosSale;
  error?: unknown;
  stockConflict?: boolean;
  indeterminate: boolean;
  blocked?: boolean;
}

interface PendingSaleV2 {
  version: 2;
  ownerUserId: string;
  createdAt: number;
  updatedAt: number;
  phase: 'submitting' | 'indeterminate';
  attempt: SaleAttempt;
  request: CreateOrderInput;
  cart: CartItem[];
}

interface SaleAttemptView {
  status: SaleAttemptStatus;
  pendingCart: CartItem[] | null;
  reference: string | null;
  blockedReason: string | null;
}

interface InitialState {
  storageKey: string | null;
  record: PendingSaleV2 | null;
  view: SaleAttemptView;
}

const keyPattern = /^[A-Za-z0-9._:-]{1,128}$/;
const referencePattern = /^[A-Za-z0-9._:-]{1,64}$/;
const tillStorageKey = 'datt.pos.till.v1';
const pendingStoragePrefix = 'datt.pos.pending-sale.v2';
const legacyPendingStoragePrefix = 'datt.pos.pending-sale.v1';
// The server keeps replay rows for 30 days. Stop automatic retries before that boundary so a
// local record can never outlive the server record that makes replay safe.
const maxPendingAgeMs = 28 * 24 * 60 * 60 * 1000;

function fingerprintDigest(value: string): string {
  let hash = 0x811c9dc5;
  for (let index = 0; index < value.length; index += 1) {
    hash ^= value.charCodeAt(index);
    hash = Math.imul(hash, 0x01000193);
  }
  return (hash >>> 0).toString(36);
}

function mintReference(now: number, nonce: number, entropy: string): string {
  const date = new Date(now).toISOString().slice(0, 10).replace(/-/g, '');
  return `POS-${date}-${now.toString(36).toUpperCase()}${nonce.toString(36).toUpperCase()}${entropy.slice(0, 6).toUpperCase()}`.slice(0, 64);
}

function mintAttempt(request: Omit<CreateOrderInput, 'reference'>, now: number, nonce: number): SaleAttempt {
  const entropy = Math.floor(Math.random() * 0x1_0000_0000).toString(36);
  const identity = JSON.stringify(request.lines);
  const key = `pos-${fingerprintDigest(identity)}-${now.toString(36)}-${nonce.toString(36)}-${entropy}`;
  return { key: key.slice(0, 128), reference: mintReference(now, nonce, entropy) };
}

function cloneCart(items: readonly CartItem[]): CartItem[] {
  return items.map((item) => ({ ...item }));
}

function sameCart(left: readonly CartItem[], right: readonly CartItem[]): boolean {
  return JSON.stringify(left) === JSON.stringify(right);
}

function hasOneCurrency(items: readonly CartItem[]): boolean {
  return items.length > 0 && new Set(items.map((item) => item.currency)).size === 1;
}

function validCartItem(value: unknown): value is CartItem {
  if (typeof value !== 'object' || value === null) return false;
  const item = value as CartItem;
  return typeof item.sku === 'string' && item.sku.length > 0
    && typeof item.name === 'string'
    && typeof item.variant === 'string'
    && typeof item.currency === 'string' && item.currency.length > 0
    && Number.isSafeInteger(item.unitPrice) && item.unitPrice >= 0
    && Number.isSafeInteger(item.qty) && item.qty > 0
    && Number.isSafeInteger(item.maxQty) && item.maxQty > 0;
}

function validPending(value: unknown): value is PendingSaleV2 {
  if (typeof value !== 'object' || value === null) return false;
  const pending = value as PendingSaleV2;
  if (pending.version !== 2 || typeof pending.ownerUserId !== 'string' || pending.ownerUserId === '') return false;
  if (!Number.isFinite(pending.createdAt) || !Number.isFinite(pending.updatedAt)) return false;
  if (pending.phase !== 'submitting' && pending.phase !== 'indeterminate') return false;
  if (!pending.attempt || !keyPattern.test(pending.attempt.key) || !referencePattern.test(pending.attempt.reference)) return false;
  if (!pending.request || pending.request.reference !== pending.attempt.reference || pending.request.channel_code !== 'pos') return false;
  if (!Array.isArray(pending.request.lines) || !Array.isArray(pending.cart) || pending.request.lines.length !== pending.cart.length) return false;
  if (!pending.cart.every(validCartItem) || !hasOneCurrency(pending.cart)) return false;
  return pending.request.lines.every((line, index) => (
    typeof line?.sku === 'string'
    && Number.isSafeInteger(line.quantity) && line.quantity > 0
    && line.sku === pending.cart[index]?.sku
    && line.quantity === pending.cart[index]?.qty
  ));
}

function loadTillId(): string {
  const storage = globalThis.sessionStorage;
  if (!storage) throw new Error('Thiết bị không cung cấp sessionStorage cho POS.');
  const existing = storage.getItem(tillStorageKey);
  if (existing) return existing;
  const id = `${Date.now().toString(36)}-${Math.floor(Math.random() * 0x1_0000_0000).toString(36)}`;
  storage.setItem(tillStorageKey, id);
  if (storage.getItem(tillStorageKey) !== id) throw new Error('Không thể lưu định danh phiên POS.');
  return id;
}

function writePending(storageKey: string, pending: PendingSaleV2): void {
  const storage = globalThis.localStorage;
  if (!storage) throw new Error('Thiết bị không cung cấp localStorage cho POS.');
  const encoded = JSON.stringify(pending);
  storage.setItem(storageKey, encoded);
  if (storage.getItem(storageKey) !== encoded) throw new Error('Không thể xác minh giao dịch chờ trong bộ nhớ thiết bị.');
}

function verifyPending(storageKey: string, pending: PendingSaleV2): void {
  const storage = globalThis.localStorage;
  if (!storage || storage.getItem(storageKey) !== JSON.stringify(pending)) {
    throw new Error('Giao dịch chờ không còn được lưu nguyên vẹn trên thiết bị.');
  }
}

function removePending(storageKey: string): void {
  const storage = globalThis.localStorage;
  if (!storage) throw new Error('Thiết bị không cung cấp localStorage cho POS.');
  storage.removeItem(storageKey);
  if (storage.getItem(storageKey) !== null) throw new Error('Không thể giải phóng giao dịch đã kết thúc khỏi bộ nhớ thiết bị.');
}

function blocked(reason: string, record: PendingSaleV2 | null = null, storageKey: string | null = null): InitialState {
  return {
    storageKey,
    record,
    view: { status: 'blocked', pendingCart: null, reference: record?.attempt.reference ?? null, blockedReason: reason },
  };
}

function initialize(ownerUserId: string): InitialState {
  if (!ownerUserId) return blocked('Không xác định được tài khoản đang vận hành POS.');
  let tillId: string;
  try {
    tillId = loadTillId();
  } catch (error) {
    return blocked(error instanceof Error ? error.message : 'Không thể khởi tạo bộ nhớ giao dịch POS.');
  }
  const storageKey = `${pendingStoragePrefix}:${tillId}`;
  try {
    const storage = globalThis.localStorage;
    if (!storage) return blocked('Thiết bị không cung cấp localStorage cho POS.', null, storageKey);
    if (storage.getItem(`${legacyPendingStoragePrefix}:${tillId}`) !== null) {
      return blocked('Có giao dịch chờ từ phiên bản POS cũ nhưng thiếu payload để phát lại an toàn. Hãy đối chiếu đơn theo reference trước khi tiếp tục.', null, storageKey);
    }
    const raw = storage.getItem(storageKey);
    if (raw === null) {
      return { storageKey, record: null, view: { status: 'new', pendingCart: null, reference: null, blockedReason: null } };
    }
    const parsed: unknown = JSON.parse(raw);
    if (!validPending(parsed)) return blocked('Dữ liệu giao dịch chờ bị hỏng; POS đã khóa để tránh bán trùng.', null, storageKey);
    if (parsed.ownerUserId !== ownerUserId) {
      return blocked('POS còn giao dịch chưa đối soát của tài khoản khác. Tài khoản đó phải xử lý giao dịch trước khi bán tiếp.', parsed, storageKey);
    }
    if (Date.now() - parsed.createdAt > maxPendingAgeMs) {
      return blocked('Giao dịch chờ đã vượt thời hạn replay an toàn của server. Cần đối chiếu đơn thủ công trước khi tiếp tục.', parsed, storageKey);
    }
    return {
      storageKey,
      record: parsed,
      view: { status: 'indeterminate', pendingCart: cloneCart(parsed.cart), reference: parsed.attempt.reference, blockedReason: null },
    };
  } catch (error) {
    return blocked(error instanceof Error ? error.message : 'Không đọc được bộ nhớ giao dịch POS.', null, storageKey);
  }
}

function isIndeterminate(error: unknown): boolean {
  if (error instanceof ApiRequestError) return error.status === 0 || error.status >= 500;
  return true;
}

function isIdempotencyConflict(error: unknown): boolean {
  return error instanceof ApiRequestError && error.code === 'IDEMPOTENCY_CONFLICT';
}

export function useSaleAttempt(ownerUserId: string) {
  const initialRef = useRef<InitialState | null>(null);
  if (initialRef.current === null) initialRef.current = initialize(ownerUserId);
  const initial = initialRef.current;
  const [view, setView] = useState<SaleAttemptView>(initial.view);
  const viewRef = useRef(view);
  const ownerRef = useRef(ownerUserId);
  const recordRef = useRef<PendingSaleV2 | null>(initial.record);
  const storageKeyRef = useRef<string | null>(initial.storageKey);
  const inFlightRef = useRef<Promise<SaleOutcome> | null>(null);
  const minted = useRef(0);

  const updateView = useCallback((next: SaleAttemptView) => {
    viewRef.current = next;
    setView(next);
  }, []);

  const failBlocked = useCallback((reason: string, error: unknown = new Error(reason)): SaleOutcome => {
    updateView({
      status: 'blocked',
      pendingCart: recordRef.current ? cloneCart(recordRef.current.cart) : null,
      reference: recordRef.current?.attempt.reference ?? null,
      blockedReason: reason,
    });
    return { kind: 'failed', error, indeterminate: true, blocked: true };
  }, [updateView]);

  const runSubmit = useCallback(async (items: readonly CartItem[]): Promise<SaleOutcome> => {
    if (ownerUserId !== ownerRef.current) return failBlocked('Tài khoản POS đã thay đổi trong khi giao dịch đang mở.');
    if (viewRef.current.status === 'blocked') {
      return { kind: 'failed', error: new Error(viewRef.current.blockedReason ?? 'POS đang bị khóa.'), indeterminate: true, blocked: true };
    }

    const storageKey = storageKeyRef.current;
    if (!storageKey) return failBlocked('POS không có bộ nhớ bền vững để bảo vệ giao dịch này.');

    let pending = recordRef.current;
    if (pending) {
      if (!sameCart(items, pending.cart)) {
        return { kind: 'failed', error: new Error('Phải đối soát giao dịch đang chờ bằng đúng giỏ đã gửi.'), indeterminate: true, blocked: true };
      }
      pending = { ...pending, phase: 'submitting', updatedAt: Date.now() };
    } else {
      if (items.length === 0) return { kind: 'failed', error: new Error('Giỏ hàng đang trống.'), indeterminate: false };
      if (!hasOneCurrency(items)) return { kind: 'failed', error: new Error('Giỏ hàng có nhiều loại tiền và không thể xác nhận.'), indeterminate: false };
      const cart = cloneCart(items);
      const baseRequest = { channel_code: 'pos', lines: cart.map((item) => ({ sku: item.sku, quantity: item.qty })) } satisfies Omit<CreateOrderInput, 'reference'>;
      const attempt = mintAttempt(baseRequest, Date.now(), minted.current++);
      pending = {
        version: 2,
        ownerUserId,
        createdAt: Date.now(),
        updatedAt: Date.now(),
        phase: 'submitting',
        attempt,
        request: { ...baseRequest, reference: attempt.reference },
        cart,
      };
    }

    try {
      writePending(storageKey, pending);
    } catch (error) {
      return failBlocked(error instanceof Error ? error.message : 'Không lưu được giao dịch chờ.', error);
    }
    recordRef.current = pending;
    updateView({ status: 'submitting', pendingCart: cloneCart(pending.cart), reference: pending.attempt.reference, blockedReason: null });

    // Retries use the stored request byte-for-byte rather than rebuilding it from mutable UI
    // state. Refuse the POST if durable storage no longer contains that exact operation.
    try {
      verifyPending(storageKey, pending);
    } catch (error) {
      return failBlocked(error instanceof Error ? error.message : 'Không xác minh được giao dịch chờ.', error);
    }

    try {
      const order = await createOrder(pending.request, pending.attempt.key);
      try {
        removePending(storageKey);
        recordRef.current = null;
        updateView({ status: 'confirmed', pendingCart: null, reference: order.reference ?? pending.attempt.reference, blockedReason: null });
      } catch (storageError) {
        updateView({
          status: 'blocked',
          pendingCart: cloneCart(pending.cart),
          reference: pending.attempt.reference,
          blockedReason: storageError instanceof Error ? storageError.message : 'Không giải phóng được giao dịch đã xác nhận.',
        });
        return {
          kind: 'sold',
          sale: toSale(order, pending.attempt.reference),
          error: storageError,
          indeterminate: false,
          blocked: true,
        };
      }
      return { kind: 'sold', sale: toSale(order, pending.attempt.reference), indeterminate: false };
    } catch (error) {
      if (isIdempotencyConflict(error)) {
        return failBlocked('Server báo Idempotency-Key đã gắn với payload khác. Không được tạo key mới trước khi đối chiếu đơn.', error);
      }
      if (isIndeterminate(error)) {
        const indeterminate = { ...pending, phase: 'indeterminate' as const, updatedAt: Date.now() };
        recordRef.current = indeterminate;
        try {
          writePending(storageKey, indeterminate);
        } catch {
          // The verified "submitting" record remains sufficient for a safe replay after reload.
        }
        updateView({ status: 'indeterminate', pendingCart: cloneCart(indeterminate.cart), reference: indeterminate.attempt.reference, blockedReason: null });
        return { kind: 'failed', error, indeterminate: true };
      }

      try {
        removePending(storageKey);
        recordRef.current = null;
        updateView({ status: 'rejected', pendingCart: null, reference: pending.attempt.reference, blockedReason: null });
      } catch (storageError) {
        return failBlocked(storageError instanceof Error ? storageError.message : 'Không giải phóng được giao dịch bị từ chối.', storageError);
      }
      const stockConflict = error instanceof ApiRequestError && error.code === 'INSUFFICIENT_STOCK';
      return { kind: 'failed', error, stockConflict, indeterminate: false };
    }
  }, [failBlocked, ownerUserId, updateView]);

  const submit = useCallback((items: readonly CartItem[]): Promise<SaleOutcome> => {
    if (inFlightRef.current) return inFlightRef.current;
    const task = runSubmit(items);
    inFlightRef.current = task;
    void task.then(
      () => { if (inFlightRef.current === task) inFlightRef.current = null; },
      () => { if (inFlightRef.current === task) inFlightRef.current = null; },
    );
    return task;
  }, [runSubmit]);

  const reset = useCallback((): boolean => {
    if (recordRef.current || ['submitting', 'indeterminate', 'blocked'].includes(viewRef.current.status)) return false;
    updateView({ status: 'new', pendingCart: null, reference: null, blockedReason: null });
    return true;
  }, [updateView]);

  return {
    submit,
    reset,
    submitting: view.status === 'submitting',
    status: view.status,
    pendingCart: view.pendingCart,
    reference: view.reference,
    blockedReason: view.blockedReason,
  };
}

function toSale(order: Order, reference: string): PosSale {
  return {
    orderId: order.id,
    reference: order.reference ?? reference,
    status: order.status,
    paymentStatus: order.payment_status,
    currency: order.currency,
    totalMinor: order.total_minor,
    itemCount: order.item_count,
    replayed: false,
  };
}
