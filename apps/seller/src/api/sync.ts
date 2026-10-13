import { createApiClient } from './client';
import { ApiRequestError, parseApiError } from '../core/api-error';
import { pageOf, type Page } from './list';

export type SyncEvent = {
  id: number;
  event_id: string;
  channel_code?: string;
  variant_id: string;
  sku: string;
  operation: string;
  source: string;
  before: { on_hand: number; reserved: number; safety_buffer: number; available_to_sell: number };
  after: { on_hand: number; reserved: number; safety_buffer: number; available_to_sell: number };
  version: number;
  correlation_id?: string;
  occurred_at: string;
  state: 'pending' | 'delivered' | 'failed' | 'dead';
  attempts: number;
  last_error?: string;
  delivered_at?: string;
  delivered_channels: string[];
};

export type SyncJob = {
  id: string;
  channel_id: string;
  channel_code: string;
  event_id?: string;
  kind: string;
  status: 'queued' | 'running' | 'succeeded' | 'failed' | 'dead';
  attempts: number;
  last_error?: string;
  latency_ms?: number | null;
  queued_at: string;
  started_at?: string;
  finished_at?: string;
};

export type SyncMetrics = {
  events_by_state: Record<string, number>;
  delivered: number;
  sync_latency_p50_ms: number;
  sync_latency_p95_ms: number;
  sync_latency_max_ms: number;
  channel_id?: string;
};

export interface SyncQuery {
  limit?: number;
  cursor?: string;
  state?: SyncEvent['state'];
  channel_id?: string;
}

export async function listSyncEvents(query: SyncQuery = {}, signal?: AbortSignal): Promise<Page<SyncEvent>> {
  const client = createApiClient();
  const { data, error, response } = await client.GET('/api/v1/sync-events', {
    params: { query }, signal, cache: 'no-store',
  });
  if (!response.ok) {
    if (error && typeof error === 'object') throw new ApiRequestError(parseApiError(error), response.status);
    throw new Error(`Không kết nối được API (HTTP ${response.status}).`);
  }
  if (!data) throw new Error('Phản hồi nhật ký sự kiện không đúng định dạng.');
  return pageOf<SyncEvent>(data as unknown as Record<string, unknown>, 'events');
}

export async function listSyncJobs(query: SyncQuery = {}, signal?: AbortSignal): Promise<Page<SyncJob>> {
  const client = createApiClient();
  const { data, error, response } = await client.GET('/api/v1/sync-jobs', {
    params: { query }, signal, cache: 'no-store',
  });
  if (!response.ok) {
    if (error && typeof error === 'object') throw new ApiRequestError(parseApiError(error), response.status);
    throw new Error(`Không kết nối được API (HTTP ${response.status}).`);
  }
  if (!data) throw new Error('Phản hồi danh sách giao hàng không đúng định dạng.');
  return pageOf<SyncJob>(data as unknown as Record<string, unknown>, 'jobs');
}

export async function getSyncMetrics(channelId: string | undefined, signal?: AbortSignal): Promise<SyncMetrics> {
  const client = createApiClient();
  const { data, error, response } = await client.GET('/api/v1/sync/metrics', {
    params: { query: channelId ? { channel_id: channelId } : {} }, signal, cache: 'no-store',
  });
  if (!response.ok) {
    if (error && typeof error === 'object') throw new ApiRequestError(parseApiError(error), response.status);
    throw new Error(`Không kết nối được API (HTTP ${response.status}).`);
  }
  if (!data) throw new Error('Phản hồi số đo đồng bộ không đúng định dạng.');
  return data;
}

/**
 * Opens the dispatcher's SSE stream and calls `onEvent` whenever it publishes.
 *
 * Returns a handle rather than an EventSource so the caller owns the lifetime: a stream left
 * open after the screen unmounts keeps a connection and a reconnect loop alive with nobody
 * reading them.
 *
 * A push only says "something was delivered". It never carries the updated row, because the
 * dispatcher writes the job state and the event state in its own transaction and a payload
 * assembled before that commit would be stale by the time it arrives. The caller re-reads.
 */
export function openSyncStream(onEvent: () => void): { close: () => void } {
  if (typeof EventSource === 'undefined') return { close: () => undefined };
  const source = new EventSource('/api/v1/sync/stream', { withCredentials: false });
  const handle = (message: MessageEvent<string>) => {
    if (!message.data) return;
    try {
      const payload = JSON.parse(message.data) as { type?: string };
      if (payload.type === 'ping') return;
      onEvent();
    } catch {
      // A frame this client cannot parse is not a reason to tear down the stream; the next
      // one may be the one that matters, and a reconnect costs a full round trip.
    }
  };
  source.addEventListener('event', handle as EventListener);
  source.addEventListener('message', handle as EventListener);
  return { close: () => source.close() };
}

/**
 * Reads one recorded stock change.
 *
 * Used when the ledger row the reader is looking at has scrolled off the page: the list is a
 * page of 50, and a Sync Center whose detail view is limited to what is currently on screen
 * answers "which order?" only until the reader scrolls.
 */
export async function getSyncEvent(eventId: string, signal?: AbortSignal): Promise<SyncEvent> {
  const client = createApiClient();
  const { data, error, response } = await client.GET('/api/v1/sync-events/{eventId}', {
    params: { path: { eventId } }, signal, cache: 'no-store',
  });
  if (!response.ok) {
    if (error && typeof error === 'object') throw new ApiRequestError(parseApiError(error), response.status);
    throw new Error(`Không kết nối được sự kiện (HTTP ${response.status}).`);
  }
  if (!data) throw new Error('Phản hồi sự kiện không đúng định dạng.');
  return data as unknown as SyncEvent;
}
