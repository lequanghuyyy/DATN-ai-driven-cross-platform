import { createApiClient } from './client';
import { ApiRequestError, parseApiError } from '../core/api-error';
import { runtimeCSRF } from '../features/auth/auth-runtime';

export type EbayConnection = {
  channel_id: string;
  seller_user_id: string;
  seller_username?: string;
  display_name?: string;
  registration_marketplace_id?: string;
  marketplace_id: string;
  environment: 'sandbox';
  connection_status: 'connected' | 'reauthorization_required' | 'error';
  granted_scopes: string[];
  last_verified_at?: string;
  last_error_code?: string;
  access_token_expires_at?: string;
  refresh_token_expires_at?: string;
  mapping_count: number;
};

export type EbayStatus = {
  enabled: boolean;
  environment: 'sandbox';
  marketplace_id: string;
  inventory_write_enabled: boolean;
  product_publish_enabled: boolean;
  order_write_enabled: boolean;
  connections: EbayConnection[];
};

export type EbayCapabilityStatus = 'VERIFIED' | 'GRANTED_UNTESTED' | 'NOT_GRANTED' | 'NOT_REQUESTED'
  | 'NOT_CONFIGURED' | 'NOT_SUPPORTED' | 'FAILED' | 'DENIED';

export type EbayCapability = {
  capability_key: string;
  operation: string;
  required_scopes: string[];
  granted_scopes: string[];
  verification_status: EbayCapabilityStatus;
  http_status?: number;
  request_id?: string;
  safe_error_code?: string;
  evidence_reference: string;
  verified_at: string;
};

export type EbayVerificationRun = {
  id: string;
  channel_id: string;
  seller_user_id: string;
  marketplace_id: string;
  environment: 'sandbox';
  seller_registration_completed?: boolean;
  status: 'VERIFIED' | 'FAILED' | 'DENIED';
  safe_error_code?: string;
  verified_at: string;
};

export type EbayInventoryItem = {
  sku: string;
  condition?: string;
  availability?: { shipToLocationAvailability?: { quantity?: number } };
  product?: { title?: string; description?: string; imageUrls?: string[] };
};
export type EbayInventoryItemsPage = { inventoryItems: EbayInventoryItem[]; total: number; limit: number; offset: number; next?: string };
export type EbayOffer = { offerId: string; sku: string; marketplaceId: string; format?: string; status?: string; categoryId?: string; merchantLocationKey?: string; listingDescription?: string; availableQuantity?: number; pricingSummary?: { price?: { value?: string; currency?: string } }; listingPolicies?: { fulfillmentPolicyId?: string; paymentPolicyId?: string; returnPolicyId?: string }; listing?: { listingId?: string; listingStatus?: string } };
export type EbayOffersPage = { offers: EbayOffer[]; total: number; limit: number; offset: number; next?: string };
export type EbayMappingCandidate = {
  external_sku: string; title?: string; canonical_sku?: string; core_variant_id?: string; marketplace_id?: string;
  offer_id?: string; listing_id?: string; offer_status?: string; merchant_location_key?: string;
  listed: boolean; status: 'eligible' | 'already_mapped' | 'imported' | 'issue'; reason?: string;
};
export type EbayMappingPlan = { items: EbayMappingCandidate[]; eligible: number; already_mapped: number; conflicts: number; unmapped: number; imported?: number };
export type EbayOrder = {
  orderId: string;
  creationDate?: string;
  lastModifiedDate?: string;
  orderFulfillmentStatus?: string;
  orderPaymentStatus?: string;
  cancelStatus?: { cancelState?: string; cancelRequests?: Array<{ cancelRequestState?: string; cancelReason?: string }> };
  core_import_status?: 'processing' | 'imported' | 'quarantined' | 'skipped' | 'failed';
  core_import_error?: string;
  core_order_id?: string;
  pricingSummary?: { total?: { value?: string; currency?: string } };
  lineItems?: Array<{ lineItemId?: string; sku?: string; quantity?: number; lineItemCost?: { value?: string; currency?: string } }>;
};
export type EbayOrderIngestionSummary = {
  imported: number; processing: number; quarantined: number; skipped: number; failed: number;
  last_successful_poll_at?: string; last_error_code?: string;
};
export type EbayOrdersPage = { orders: EbayOrder[]; total: number; limit: number; offset: number; next?: string; ingestion_summary?: EbayOrderIngestionSummary };
export type EbayOrderFailure = {
  id: string; channel_id: string; external_order_id?: string; fingerprint: string; safe_error_code: string;
  first_seen_at: string; last_seen_at: string; recovery_status: 'open' | 'retrying' | 'resolved' | 'blocked';
  retry_count: number; latest_result_code?: string; latest_attempt_state?: 'retrying' | 'recovered' | 'retryable' | 'blocked';
  latest_attempt_at?: string; resolved_at?: string; metadata?: Record<string, unknown>;
};
export type EbayOrderFailurePage = { failures: EbayOrderFailure[]; limit: number; offset: number };
export type EbayOperationalStatus = {
  orders_imported: number; orders_processing: number; orders_quarantined: number; orders_failed: number;
  malformed_failures_open: number; last_successful_order_poll?: string; last_order_poll_error?: string;
  pending_sync_jobs: number; blocked_sync_jobs: number; last_verified_readback?: string;
};

async function fail(response: Response, error: unknown): Promise<never> {
  if (error && typeof error === 'object') throw new ApiRequestError(parseApiError(error), response.status);
  throw new Error('Không thể đọc dữ liệu eBay Sandbox. Hãy kiểm tra kết nối và thử lại.');
}

function arrayOrEmpty<T>(value: unknown): T[] {
  return Array.isArray(value) ? value as T[] : [];
}

export async function getEbayStatus(signal?: AbortSignal): Promise<EbayStatus> {
  const { data, error, response } = await createApiClient().GET('/api/v1/integrations/ebay/status', { signal, cache: 'no-store' });
  if (!response.ok || !data) return fail(response, error);
  return data as unknown as EbayStatus;
}

export async function startEbayOAuth(): Promise<{ authorization_url: string; expires_in_seconds: number; environment: 'sandbox' }> {
  const { data, error, response } = await createApiClient().POST('/api/v1/integrations/ebay/oauth/start', { params: { header: { 'X-CSRF-Token': runtimeCSRF() } } });
  if (!response.ok || !data?.authorization_url) return fail(response, error);
  const url = new URL(data.authorization_url);
  if (url.protocol !== 'https:' || url.hostname !== 'auth.sandbox.ebay.com') throw new Error('Máy chủ trả về địa chỉ ủy quyền eBay không hợp lệ.');
  return data as unknown as { authorization_url: string; expires_in_seconds: number; environment: 'sandbox' };
}

export async function verifyEbayChannel(channelId: string): Promise<EbayVerificationRun> {
  const { data, error, response } = await createApiClient().POST('/api/v1/channels/{channelId}/ebay/verify', { params: { path: { channelId }, header: { 'X-CSRF-Token': runtimeCSRF() } } });
  if (!response.ok || !data) return fail(response, error);
  return data as unknown as EbayVerificationRun;
}

export async function getEbayCapabilities(channelId: string, signal?: AbortSignal): Promise<EbayCapability[]> {
  const { data, error, response } = await createApiClient().GET('/api/v1/channels/{channelId}/ebay/capabilities', { params: { path: { channelId } }, signal, cache: 'no-store' });
  if (!response.ok) return fail(response, error);
  return arrayOrEmpty<EbayCapability>(data);
}

export async function getEbayVerifications(channelId: string, signal?: AbortSignal): Promise<{ verifications: EbayVerificationRun[] }> {
  const { data, error, response } = await createApiClient().GET('/api/v1/channels/{channelId}/ebay/verifications', { params: { path: { channelId } }, signal, cache: 'no-store' });
  if (!response.ok) return fail(response, error);
  const payload = (data ?? {}) as unknown as { verifications?: unknown };
  return { verifications: arrayOrEmpty<EbayVerificationRun>(payload.verifications) };
}

export async function getEbayInventoryItems(channelId: string, query: { limit?: number; offset?: number } = {}, signal?: AbortSignal): Promise<EbayInventoryItemsPage> {
  const { data, error, response } = await createApiClient().GET('/api/v1/channels/{channelId}/ebay/inventory-items', { params: { path: { channelId }, query }, signal, cache: 'no-store' });
  if (!response.ok) return fail(response, error);
  const page = (data ?? {}) as unknown as Partial<EbayInventoryItemsPage>;
  return {
    inventoryItems: arrayOrEmpty<EbayInventoryItem>(page.inventoryItems),
    total: typeof page.total === 'number' ? page.total : 0,
    limit: typeof page.limit === 'number' ? page.limit : query.limit ?? 25,
    offset: typeof page.offset === 'number' ? page.offset : query.offset ?? 0,
    ...(typeof page.next === 'string' && page.next ? { next: page.next } : {}),
  };
}

export async function getEbayOffers(channelId: string, sku: string, query: { limit?: number; offset?: number } = {}, signal?: AbortSignal): Promise<EbayOffersPage> {
  const { data, error, response } = await createApiClient().GET('/api/v1/channels/{channelId}/ebay/offers', { params: { path: { channelId }, query: { sku, ...query } }, signal, cache: 'no-store' });
  if (!response.ok) return fail(response, error);
  const page = (data ?? {}) as unknown as Partial<EbayOffersPage>;
  return {
    offers: arrayOrEmpty<EbayOffer>(page.offers),
    total: typeof page.total === 'number' ? page.total : 0,
    limit: typeof page.limit === 'number' ? page.limit : query.limit ?? 25,
    offset: typeof page.offset === 'number' ? page.offset : query.offset ?? 0,
    ...(typeof page.next === 'string' && page.next ? { next: page.next } : {}),
  };
}

export async function getEbayOffer(channelId: string, offerId: string, signal?: AbortSignal): Promise<EbayOffer> {
  const { data, error, response } = await createApiClient().GET('/api/v1/channels/{channelId}/ebay/offers/{offerId}', { params: { path: { channelId, offerId } }, signal, cache: 'no-store' });
  if (!response.ok || !data) return fail(response, error);
  return data as unknown as EbayOffer;
}

export async function previewEbayMappings(channelId: string, skus: string[], signal?: AbortSignal): Promise<EbayMappingPlan> {
  const { data, error, response } = await createApiClient().POST('/api/v1/channels/{channelId}/ebay/mappings/preview', {
    params: { path: { channelId }, header: { 'X-CSRF-Token': runtimeCSRF() } }, body: { skus }, signal, cache: 'no-store',
  });
  if (!response.ok) return fail(response, error);
  const plan = (data ?? {}) as unknown as Partial<EbayMappingPlan>;
  return { ...plan, items: arrayOrEmpty<EbayMappingCandidate>(plan.items), eligible: plan.eligible ?? 0, already_mapped: plan.already_mapped ?? 0, conflicts: plan.conflicts ?? 0, unmapped: plan.unmapped ?? 0 };
}

export async function importEbayMappings(channelId: string, skus: string[], signal?: AbortSignal): Promise<EbayMappingPlan> {
  const { data, error, response } = await createApiClient().POST('/api/v1/channels/{channelId}/ebay/mappings/import', {
    params: { path: { channelId }, header: { 'X-CSRF-Token': runtimeCSRF() } }, body: { skus }, signal, cache: 'no-store',
  });
  if (!response.ok) return fail(response, error);
  const plan = (data ?? {}) as unknown as Partial<EbayMappingPlan>;
  return { ...plan, items: arrayOrEmpty<EbayMappingCandidate>(plan.items), eligible: plan.eligible ?? 0, already_mapped: plan.already_mapped ?? 0, conflicts: plan.conflicts ?? 0, unmapped: plan.unmapped ?? 0 };
}

export async function getEbayOrders(channelId: string, query: { modified_from?: string; modified_to?: string; limit?: number; offset?: number } = {}, signal?: AbortSignal): Promise<EbayOrdersPage> {
  const { data, error, response } = await createApiClient().GET('/api/v1/channels/{channelId}/ebay/orders', { params: { path: { channelId }, query }, signal, cache: 'no-store' });
  if (!response.ok) return fail(response, error);
  const page = (data ?? {}) as unknown as Partial<EbayOrdersPage>;
  return { ...page, orders: arrayOrEmpty<EbayOrder>(page.orders), total: page.total ?? 0, limit: page.limit ?? query.limit ?? 25, offset: page.offset ?? query.offset ?? 0 };
}

export async function getEbayOrderFailures(channelId: string, query: { status?: EbayOrderFailure['recovery_status']; limit?: number; offset?: number } = {}, signal?: AbortSignal): Promise<EbayOrderFailurePage> {
  const { data, error, response } = await createApiClient().GET('/api/v1/channels/{channelId}/ebay/order-failures', { params: { path: { channelId }, query }, signal, cache: 'no-store' });
  if (!response.ok) return fail(response, error);
  const page = (data ?? {}) as unknown as Partial<EbayOrderFailurePage>;
  return { failures: arrayOrEmpty<EbayOrderFailure>(page.failures), limit: page.limit ?? query.limit ?? 50, offset: page.offset ?? query.offset ?? 0 };
}

export async function getEbayOperationalStatus(channelId: string, signal?: AbortSignal): Promise<EbayOperationalStatus> {
  const { data, error, response } = await createApiClient().GET('/api/v1/channels/{channelId}/ebay/operational-status', { params: { path: { channelId } }, signal, cache: 'no-store' });
  if (!response.ok || !data) return fail(response, error);
  return data as unknown as EbayOperationalStatus;
}

export async function retryEbayOrderFailure(channelId: string, failureId: string): Promise<{ failure: EbayOrderFailure; recovered: boolean }> {
  const { data, error, response } = await createApiClient().POST('/api/v1/channels/{channelId}/ebay/order-failures/{failureId}/retry', {
    params: { path: { channelId, failureId }, header: { 'X-CSRF-Token': runtimeCSRF() } }, cache: 'no-store',
  });
  if (!response.ok || !data) return fail(response, error);
  return data as unknown as { failure: EbayOrderFailure; recovered: boolean };
}
