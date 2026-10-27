import { createApiClient } from './client';
import { ApiRequestError, parseApiError } from '../core/api-error';

export interface ShopifyStatus {
  enabled: boolean;
  connected: boolean;
  shop_domain?: string;
  shop_name?: string;
  shop_plan_name?: string;
  partner_development: boolean;
  api_version?: string;
  shop_currency?: string;
  core_currency?: string;
  currency_compatible: boolean;
  environment: string;
  channel_status: string;
  channel_id?: string;
  mapping_count: number;
  unmapped_count: number;
  conflict_count: number;
  stale_mapping_count: number;
  pushed_quantity: number;
  reported_quantity: number;
  drift_count: number;
  last_verified_at?: string;
  last_successful_sync?: string;
  last_error?: string;
  webhook_status: string;
  webhook_url_configured: boolean;
  write_enabled: boolean;
  product_write_enabled: boolean;
  location_configured: boolean;
}
export interface ShopifyProductPush {
  product_id: string;
  title: string;
  status: 'DRAFT';
  variant_count: number;
}
export interface ShopifyMappingImport {
  remote_variants: number;
  mapped: number;
  unmapped: number;
  conflicts: number;
  stale: number;
  issues: Array<{
    sku?: string;
    product_title?: string;
    external_product_id?: string;
    external_variant_id?: string;
    reason: string;
  }>;
}

async function throwRequestError(response: Response, error: unknown): Promise<never> {
  if (error && typeof error === 'object') throw new ApiRequestError(parseApiError(error), response.status);
  if (response.headers.get('content-type')?.includes('application/json')) {
    const body: unknown = await response.json();
    if (typeof body === 'object' && body !== null && 'error' in body && typeof body.error === 'string') {
      throw new Error(body.error);
    }
  }
  throw new Error('Không kết nối được máy chủ Shopify. Hãy thử lại sau.');
}

export async function getShopifyStatus(signal?: AbortSignal): Promise<ShopifyStatus> {
  const client = createApiClient();
  const { data, error, response } = await client.GET('/api/v1/integrations/shopify/status', { signal, cache: 'no-store' });
  if (!response.ok || !data) return throwRequestError(response, error);
  return data as unknown as ShopifyStatus;
}

export async function connectShopifyStore(): Promise<ShopifyStatus> {
  const client = createApiClient();
  const { data, error, response } = await client.POST('/api/v1/integrations/shopify/connect');
  if (!response.ok || !data) return throwRequestError(response, error);
  return data as unknown as ShopifyStatus;
}

export async function verifyShopifyStore(): Promise<ShopifyStatus> {
  const client = createApiClient();
  const { data, error, response } = await client.POST('/api/v1/integrations/shopify/verify');
  if (!response.ok || !data) return throwRequestError(response, error);
  return data as unknown as ShopifyStatus;
}

export async function verifyShopifyCapabilities(signal?: AbortSignal): Promise<import('./channels').ShopifyCapabilityReport> {
  const client = createApiClient();
  const { data, error, response } = await client.POST('/api/v1/integrations/shopify/verify-capabilities', { signal });
  if (!response.ok || !data) return throwRequestError(response, error);
  return data as unknown as import('./channels').ShopifyCapabilityReport;
}

export async function importShopifyMappings(): Promise<ShopifyMappingImport> {
  const client = createApiClient();
  const { data, error, response } = await client.POST('/api/v1/integrations/shopify/mappings/import');
  if (!response.ok || !data) return throwRequestError(response, error);
  return data as unknown as ShopifyMappingImport;
}

export async function pushShopifyProduct(productId: string): Promise<ShopifyProductPush> {
  const client = createApiClient();
  const { data, error, response } = await client.POST('/api/v1/integrations/shopify/products/{productId}/push', {
    params: { path: { productId } },
  });
  if (!response.ok || !data) return throwRequestError(response, error);
  return data as ShopifyProductPush;
}
