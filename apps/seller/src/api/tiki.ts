import { apiFetch } from './client';
import { ApiRequestError, parseApiError } from '../core/api-error';
import type { components } from './generated/openapi';
import { notifyChannelChanged } from './channel-changes';

export type TikiConnection = {
  channel_id: string; seller_id: string; sid: string; seller_name: string;
  operation_models: string[] | null; status: 'connected' | 'disconnected' | 'error';
  last_verified_at?: string; products_read_verified_at?: string; last_error_code?: string;
};
export type TikiStatus = {
  enabled: boolean; configured: boolean; environment: 'production'; connection: TikiConnection | null;
  capabilities: Record<string, { state: 'verified' | 'not_verified' | 'unsupported' | 'supported'; reason?: string }>;
  write_enabled: boolean; product_write_enabled: boolean; inventory_write_enabled: boolean;
  order_write_enabled: boolean; order_import_enabled: boolean;
  price_write_enabled?: boolean;
  queue_consume_enabled?: boolean;
};
export type TikiProduct = components['schemas']['TikiProduct'];
export type TikiPublicationSpec = components['schemas']['TikiPublicationSpec'];
export type TikiPublicationOptions = components['schemas']['TikiPublicationOptions'];
export type TikiPublicationChoice = components['schemas']['TikiPublicationChoice'];
export type TikiPublicationAttribute = components['schemas']['TikiPublicationAttribute'];
export type TikiCatalog = components['schemas']['TikiCatalog'];
export type TikiMappingCandidate = components['schemas']['TikiMappingCandidate'];
export type TikiMappingReport = components['schemas']['TikiMappingReport'];
async function request<T>(path: string, method = 'GET', signal?: AbortSignal, body?: unknown): Promise<T> {
  const response = await apiFetch(path, { method, signal, cache: 'no-store',
    ...(body === undefined ? {} : { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }),
  });
  if (!response.ok) throw new ApiRequestError(parseApiError(await response.json()), response.status);
  const data = await response.json() as T;
  if (method !== 'GET' && !path.endsWith('/mappings/preview')) {
    const channelId = path.match(/\/channels\/([^/]+)\//)?.[1] ?? (data as { connection?: { channel_id?: string } }).connection?.channel_id;
    if (channelId) notifyChannelChanged({ channelId, kind: path.includes('/orders') ? 'orders' : path.includes('/mappings/') ? 'mapping' : 'connection' });
  }
  return data;
}
const channelPath = (id: string) => `/api/v1/channels/${encodeURIComponent(id)}/tiki`;
export function getTikiPublicationOptions(id: string, query: { resource: 'setup' | 'categories' | 'attributes' | 'values' | 'documents' | 'brand'; q?: string; category_id?: string; brand_id?: string; attribute_id?: string; cross_border?: string }, signal?: AbortSignal) {
  return request<TikiPublicationOptions>(`${channelPath(id)}/publication-options?${new URLSearchParams(query)}`, 'GET', signal);
}
export const getTikiStatus = (signal?: AbortSignal, channelId?: string) =>
  request<TikiStatus>(`/api/v1/integrations/tiki/status${channelId ? `?channel_id=${encodeURIComponent(channelId)}` : ''}`, 'GET', signal);
export const connectTiki = () => request<{ connection: TikiConnection }>('/api/v1/integrations/tiki/connect', 'POST');
export const verifyTiki = (id: string) => request<{ status: string }>(`${channelPath(id)}/verify`, 'POST');
export const disconnectTiki = (id: string) => request<{ status: string }>(`${channelPath(id)}/disconnect`, 'POST');
export const getTikiCatalog = (id: string, page = 1, signal?: AbortSignal) =>
  request<TikiCatalog>(`${channelPath(id)}/products?page=${page}`, 'GET', signal);
export const previewTikiMappings = (id: string) => request<TikiMappingReport>(`${channelPath(id)}/mappings/preview`, 'POST');
export const importTikiMappings = (id: string, fingerprint: string) =>
  request<TikiMappingReport>(`${channelPath(id)}/mappings/import`, 'POST', undefined, { fingerprint });
export const verifyTikiInventoryScope = (channelId: string, listingId: string, warehouseId: string) =>
  request<{ status: string; source: 'tiki_live' }>(`${channelPath(channelId)}/listings/${encodeURIComponent(listingId)}/verify-inventory`, 'POST', undefined, { warehouse_id: warehouseId, confirm: true });
export type TikiOrderIntake = components['schemas']['TikiOrderIntake'];
export type TikiQueueConfiguration = components['schemas']['TikiQueueConfiguration'];
export const getTikiOrderIntake = (id: string, page = 1, signal?: AbortSignal) =>
  request<TikiOrderIntake>(`${channelPath(id)}/orders?page=${page}`, 'GET', signal);
export const configureTikiOrders = (id: string, configuration: TikiQueueConfiguration) =>
  request<{ status: string }>(`${channelPath(id)}/orders/configure`, 'POST', undefined, configuration);
export const retryTikiOrderReceipt = (id: string, receiptId: string) =>
  request<{ status: string }>(`${channelPath(id)}/orders/receipts/${encodeURIComponent(receiptId)}/retry`, 'POST');
export const backfillTikiOrders = (id: string, input: { request_key: string; created_from: string; created_to: string }) =>
  request<{ id: string; status: 'queued' | 'recorded' }>(`${channelPath(id)}/orders/backfill`, 'POST', undefined, input);
