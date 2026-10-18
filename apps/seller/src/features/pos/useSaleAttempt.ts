import { useCallback, useRef, useState } from 'react';
import { ApiRequestError } from '../../core/api-error';
import { createOrder, type Order } from '../../api/orders';
import type { CartItem, PosSale } from './pos.types';

/**
 * One attempt at selling one basket.
 *
 * The key is derived FROM THE CART, not from the click, the clock or the render. That is the
 * whole point: `POST /api/v1/orders` sells stock on the server, so a second request with the
 * same basket is a second sale unless the backend recognises the key and replays the first
 * answer instead. A key minted per click defeats that guarantee completely — the retry after
 * a dropped connection would look like a new basket and sell the same shoes twice.
 *
 * The key is frozen for the life of an attempt and survives a FAILED one whose outcome is
 * unknown (a 503, a socket drop), because those may well have committed the order before the
 * response was lost. Pressing F9 again after a timeout must replay, not re-sell. It is
 * released when the sale is CONFIRMED, when the server definitively REFUSED it, and when the
 * cart itself changes into a genuinely different basket.
 */
export interface SaleAttempt {
  /** Stable for one basket. Send it on every retry; never regenerate it per click. */
  key: string;
  reference: string;
}

export interface SaleOutcome {
  kind: 'sold' | 'failed';
  sale?: PosSale;
  error?: unknown;
  /** 409 INSUFFICIENT_STOCK — another till took the units first. */
  stockConflict?: boolean;
  /**
   * True when the server may have committed this sale but the till cannot know: a dropped
   * socket, a timeout, or a 5xx. The key MUST survive so the next press replays instead of
   * selling a second time. False for a 4xx, which is a definitive refusal.
   */
  indeterminate: boolean;
}

/** Sorted so the same basket in a different click order fingerprints identically. */
const cartFingerprint = (items: readonly CartItem[]): string =>
  [...items]
    .map((item) => `${item.sku}x${item.qty}`)
    .sort()
    .join('_');

/**
 * The backend accepts `^[A-Za-z0-9._:-]{1,128}$` for an Idempotency-Key, so the raw basket
 * fingerprint cannot be embedded: it joins SKUs with a separator of our choosing and a
 * many-SKU cart would blow past 128 characters. Hashing the fingerprint keeps the property
 * that actually matters — a different basket hashes differently — while bounding the length
 * and the alphabet. FNV-1a is not a security primitive and does not need to be: a collision
 * merely makes two baskets share a key, which the server's own fingerprint check then turns
 * into a 409 rather than a silent second sale.
 */
function fingerprintDigest(fingerprint: string): string {
  let hash = 0x811c9dc5;
  for (let index = 0; index < fingerprint.length; index += 1) {
    hash ^= fingerprint.charCodeAt(index);
    hash = Math.imul(hash, 0x01000193);
  }
  return (hash >>> 0).toString(36);
}

const keyPattern = /^[A-Za-z0-9._:-]{1,128}$/;
const maxKeyLength = 128;

/**
 * Short, readable, and unique across every till that shares this database.
 *
 * `crypto.randomUUID` is not used: it is unavailable on insecure origins in some browsers,
 * and a till that cannot print a receipt reference cannot sell. The clock plus a per-attempt
 * counter plus a random suffix is the entropy source, which is honest — this is a receipt
 * number, not a security token. Two devices minting in the same millisecond still differ by
 * the random suffix, and `orders_reference_unique` is global, so the suffix is what keeps two
 * shops' receipts from colliding.
 */
function mintReference(now: number, nonce: number, entropy: string): string {
  const date = new Date(now).toISOString().slice(0, 10).replace(/-/g, '');
  const stamp = now.toString(36).toUpperCase();
  const counter = nonce.toString(36).toUpperCase();
  const suffix = entropy.slice(0, 6).toUpperCase();
  return `POS-${date}-${stamp}${counter}${suffix}`.slice(0, 64);
}

function mintAttempt(fingerprint: string, now: number, nonce: number): SaleAttempt {
  const entropy = Math.floor(Math.random() * 0x1_0000_0000).toString(36);
  const key = `pos-${fingerprintDigest(fingerprint)}-${now.toString(36)}-${nonce.toString(36)}-${entropy}`;
  // The arithmetic above already fits well inside 128, but a till must never send a key the
  // backend will reject as malformed, so the bound is enforced rather than assumed.
  return { key: key.slice(0, maxKeyLength), reference: mintReference(now, nonce, entropy) };
}

interface PendingSale {
  fingerprint: string;
  attempt: SaleAttempt;
}

/**
 * A pending attempt is written through web storage so an unresolved sale survives a page
 * reload, a WebView resume or a reconnect. On the next load the till finds the fingerprint
 * again and replays its key instead of minting a fresh one, which is the difference between a
 * retry and a second sale.
 *
 * The store is scoped to a per-TAB till id kept in `sessionStorage`. `sessionStorage` survives
 * a reload (so the pending sale is recovered) but is not shared between tabs, so two cashiers
 * in two tabs of the same origin cannot replay each other's key — that is the same failure as
 * two devices replaying each other, one level down. Both stores can be unavailable (private
 * mode, a locked WebView); the till must still sell, so every access is best-effort.
 */
const tillStorageKey = 'datt.pos.till.v1';

function tillId(): string {
  try {
    const existing = globalThis.sessionStorage?.getItem(tillStorageKey);
    if (existing) return existing;
    const id = `${Math.floor(Math.random() * 0x1_0000_0000).toString(36)}${Math.floor(Math.random() * 0x1_0000_0000).toString(36)}`;
    globalThis.sessionStorage?.setItem(tillStorageKey, id);
    return id;
  } catch {
    return 'single';
  }
}

function pendingStorageKey(): string {
  return `datt.pos.pending-sale.v1:${tillId()}`;
}

function readPending(): PendingSale | null {
  try {
    const raw = globalThis.localStorage?.getItem(pendingStorageKey());
    if (!raw) return null;
    const parsed: unknown = JSON.parse(raw);
    if (
      typeof parsed === 'object' && parsed !== null &&
      typeof (parsed as PendingSale).fingerprint === 'string' &&
      typeof (parsed as PendingSale).attempt?.key === 'string' &&
      typeof (parsed as PendingSale).attempt?.reference === 'string' &&
      keyPattern.test((parsed as PendingSale).attempt.key)
    ) {
      return { fingerprint: (parsed as PendingSale).fingerprint, attempt: (parsed as PendingSale).attempt };
    }
  } catch {
    // Corrupt or unavailable storage is not a reason to refuse a sale.
  }
  return null;
}

function writePending(pending: PendingSale | null): void {
  try {
    const key = pendingStorageKey();
    if (pending === null) globalThis.localStorage?.removeItem(key);
    else globalThis.localStorage?.setItem(key, JSON.stringify(pending));
  } catch {
    // Best-effort only.
  }
}

/**
 * Whether a failure leaves the transaction's result unknown.
 *
 * A 4xx is the server answering: it read the request and refused it, so nothing was sold. A
 * network failure (no response at all), a synthetic status 0, or a 5xx is not an answer; the
 * order may have committed before the reply was lost. The two need opposite reflexes — keep
 * the key and replay versus clear the basket — so they are classified here rather than at
 * every call site.
 */
function isIndeterminate(error: unknown): boolean {
  if (error instanceof ApiRequestError) return error.status === 0 || error.status >= 500;
  return true;
}

/**
 * Whether a definitive refusal should release the key rather than keep it for a replay.
 *
 * A 4xx means the transaction did NOT commit (the request was rejected before the sell, or
 * the transaction rolled back), so the next press is a fresh sale and needs a fresh key. The
 * one exception is IDEMPOTENCY_CONFLICT: it means an earlier order already exists under this
 * key, so minting a new one could sell a second time. That is kept.
 */
function releasesAttempt(error: unknown): boolean {
  if (!(error instanceof ApiRequestError)) return false;
  if (error.status < 400 || error.status >= 500) return false;
  return error.code !== 'IDEMPOTENCY_CONFLICT';
}

export function useSaleAttempt() {
  const [submitting, setSubmitting] = useState(false);
  const attemptRef = useRef<PendingSale | null>(readPending());
  // A counter alongside the clock, because `Date.now()` only has millisecond resolution.
  // Without it, clearing the till and rebuilding the same basket inside one millisecond mints
  // the previous customer's key — and the backend, correctly, REPLAYS their order to the new
  // one. A unique-per-attempt key is the property; the clock alone does not provide it.
  const minted = useRef(0);

  const attemptFor = useCallback((items: readonly CartItem[]): SaleAttempt => {
    const fingerprint = cartFingerprint(items);
    const held = attemptRef.current;
    if (held && held.fingerprint === fingerprint) return held.attempt;

    const now = Date.now();
    const attempt = mintAttempt(fingerprint, now, minted.current++);
    attemptRef.current = { fingerprint, attempt };
    writePending(attemptRef.current);
    return attempt;
  }, []);

  /**
   * No currency argument, deliberately. `CreateOrderInput` has no such field because the
   * backend does not accept one: it resolves each SKU to its variant and reads the currency
   * off `product_variants`, rejecting a basket that mixes currencies with a 400. A till
   * passing its own guess would either be ignored or, worse, mask a genuinely mixed basket.
   */
  const submit = useCallback(async (items: readonly CartItem[]): Promise<SaleOutcome> => {
    const attempt = attemptFor(items);
    setSubmitting(true);
    try {
      const order = await createOrder(
        {
          reference: attempt.reference,
          channel_code: 'pos',
          lines: items.map((item) => ({ sku: item.sku, quantity: item.qty })),
        },
        attempt.key,
      );
      // A confirmed sale completes the attempt. The next customer, even with an identical
      // basket, must mint a fresh key so the backend creates a NEW order instead of replaying
      // this one — reusing the key here is exactly the double-customer bug the backend cannot
      // detect on its own.
      attemptRef.current = null;
      writePending(null);
      return { kind: 'sold', sale: toSale(order, attempt.reference), indeterminate: false };
    } catch (error) {
      // An unknown outcome KEEPS the key; a definitive refusal releases it. See the notes on
      // `isIndeterminate` and `releasesAttempt` above.
      if (releasesAttempt(error)) {
        attemptRef.current = null;
        writePending(null);
      }
      const stockConflict = error instanceof ApiRequestError && error.code === 'INSUFFICIENT_STOCK';
      return { kind: 'failed', error, stockConflict, indeterminate: isIndeterminate(error) };
    } finally {
      setSubmitting(false);
    }
  }, [attemptFor]);

  /** Release the held key: a new basket, or the cashier abandoning the sale. */
  const reset = useCallback(() => {
    attemptRef.current = null;
    writePending(null);
  }, []);

  return { submit, submitting, reset };
}

function toSale(order: Order, reference: string): PosSale {
  return {
    orderId: order.id,
    // The server echoes the stored reference; falling back to the one we sent keeps the
    // receipt readable if a future version ever omits it.
    reference: order.reference ?? reference,
    status: order.status,
    currency: order.currency,
    // Read, not recomputed: `total_minor` is the sum of the generated `line_total_minor`
    // columns, and a client-side total that disagreed with the committed one would be a
    // till that takes the wrong money.
    totalMinor: order.total_minor,
    itemCount: order.item_count,
    replayed: false,
  };
}
