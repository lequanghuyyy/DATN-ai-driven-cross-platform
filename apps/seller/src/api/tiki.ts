import { apiFetch } from './client';
import { ApiRequestError, parseApiError } from '../core/api-error';

export type TikiConnection = {
  channel_id: string; seller_id: string; sid: string; seller_name: string;
  operation_models: string[] | null; status: 'connected' | 'disconnected' | 'error';
  last_verified_at?: string; products_read_verified_at?: string; last_error_code?: string;
};
export type TikiStatus = {
  enabled: boolean; configured: boolean; environment: 'production'; connection: TikiConnection | null;
  capabilities: Record<string, { state: 'verified' | 'not_verified' | 'unsupported'; reason?: string }>;
  write_enabled: boolean; product_write_enabled: boolean; inventory_write_enabled: boolean;
  order_write_enabled: boolean; order_import_enabled: boolean;
};
export type TikiProduct = {
  product_id: string; sku: string; original_sku: string; name: string; price: number; active: number | null;
  inventory?: { inventory_type?: string; fulfillment_type?: string; warehouse_stocks?: Array<{
    warehouse_id: number; quantity?: number; quantity_available?: number; quantity_reserved?: number; quantity_sellable?: number;
  }> };
};
export type TikiCatalog = {
  data: TikiProduct[]; paging: { total: number; current_page: number; last_page: number; per_page: number }; source: 'tiki_live';
};
export type TikiMappingCandidate = {
  product_id: string; tiki_sku: string; seller_sku: string; core_variant_id?: string; status: string; reason?: string;
};
export type TikiMappingReport = {
  fingerprint: string; eligible: number; imported: number; candidates: TikiMappingCandidate[]; issues: TikiMappingCandidate[];
};
async function request<T>(path: string, method = 'GET', signal?: AbortSignal, body?: unknown): Promise<T> {
  const response = await apiFetch(path, { method, signal, cache: 'no-store',
    ...(body === undefined ? {} : { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }),
  });
  if (!response.ok) throw new ApiRequestError(parseApiError(await response.json()), response.status);
  return response.json() as Promise<T>;
}
const channelPath = (id: string) => `/api/v1/channels/${encodeURIComponent(id)}/tiki`;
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
