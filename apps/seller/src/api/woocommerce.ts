import { createApiClient } from './client';
import type { components } from './generated/openapi';
import { ApiRequestError, parseApiError, type ApiError } from '../core/api-error';

export type WooCommerceStatus = components['schemas']['WooCommerceStatus'];
export type WooCommerceDiagnostics = components['schemas']['WooCommerceDiagnostic'];
export type WooCommerceMappingReport = components['schemas']['WooCommerceMappingReport'];
export type WooCommerceOrderReceipt = components['schemas']['WooCommerceOrderReceipt'];
export type WooCommerceWebhookReceipt = components['schemas']['WooCommerceWebhookReceipt'];
export type WooCommerceWebhookHealth = components['schemas']['WooCommerceWebhookHealth'];
export type WooCommerceRetryResult = components['schemas']['WooCommerceRetryResult'];
export type WooCommerceRetryAudit = components['schemas']['WooCommerceRetryAudit'];
export type WooCommerceReconciliationEvidence = components['schemas']['WooCommerceReconciliationEvidence'];
export type WooCommerceProductAction = components['schemas']['WooCommerceProductAction'];
export type WooCommerceProductSyncJob = components['schemas']['WooCommerceProductSyncJob'];
export type WooCommerceProductPublicationState = components['schemas']['WooCommerceProductPublicationState'];
export type WooCommerceOrderDetail = components['schemas']['WooCommerceOrderDetail'];
export type WooCommerceOrderLifecycle = components['schemas']['WooCommerceOrderLifecycleView'];

// The server words these for logs. The seller sees what happened and what to do next.
const messages: Record<string, string> = {
  WOOCOMMERCE_CHANNEL_NOT_FOUND: 'Không tìm thấy kênh WooCommerce này.',
  WOOCOMMERCE_CORE_SHOP_INVALID: 'Cần đúng một cửa hàng OctoFlow dùng tiền VND.',
  WOOCOMMERCE_CREDENTIALS_REJECTED: 'WooCommerce từ chối khoá API. Kiểm tra lại khoá trong cấu hình máy chủ.',
  WOOCOMMERCE_CURRENCY_MISMATCH: 'Cửa hàng WooCommerce và OctoFlow phải cùng dùng tiền VND.',
  WOOCOMMERCE_ENDPOINT_REJECTED: 'Địa chỉ cửa hàng không qua được kiểm tra an toàn. Kiểm tra địa chỉ trong cấu hình máy chủ.',
  WOOCOMMERCE_NOT_CONFIGURED: 'Kết nối WooCommerce đang tắt hoặc chưa đủ cấu hình trên máy chủ.',
  WOOCOMMERCE_NOT_CONNECTED: 'Hãy kết nối cửa hàng WooCommerce trước.',
  WOOCOMMERCE_OFFLINE: 'Không liên lạc được với cửa hàng WooCommerce.',
  WOOCOMMERCE_ORDER_BUSY: 'Đơn này đang được cập nhật. Thử lại sau ít giây.',
  WOOCOMMERCE_ORDER_DETAIL_FAILED: 'Chưa đọc được chi tiết đơn từ WooCommerce.',
  WOOCOMMERCE_ORDER_LIFECYCLE_DISABLED: 'Chưa bật cập nhật trạng thái đơn lên WooCommerce.',
  WOOCOMMERCE_ORDER_LIFECYCLE_NOT_RETRYABLE: 'Không thể gửi lại cập nhật này ở trạng thái hiện tại.',
  WOOCOMMERCE_ORDER_NOT_FOUND: 'Không tìm thấy đơn trên WooCommerce.',
  WOOCOMMERCE_ORDER_NOT_RETRYABLE: 'Đơn này không có lần nhận lỗi nào để thử lại.',
  WOOCOMMERCE_ORDER_PAYMENT_DISABLED: 'Chưa bật quyền cập nhật đơn trên WooCommerce.',
  WOOCOMMERCE_PAYMENT_NOT_ELIGIBLE: 'Chỉ xác nhận được đơn WooCommerce chưa thanh toán và còn hiệu lực.',
  WOOCOMMERCE_PAYMENT_READBACK_FAILED: 'WooCommerce chưa xác nhận trạng thái đã thanh toán. Hãy thử lại.',
  WOOCOMMERCE_PAYMENT_SYNC_FAILED: 'Chưa kiểm tra được xác nhận thanh toán trên WooCommerce. Hãy thử lại.',
  WOOCOMMERCE_PERMISSION_DENIED: 'Khoá API WooCommerce không đủ quyền đọc dữ liệu cần thiết.',
  WOOCOMMERCE_PRODUCT_ACTION_FAILED: 'Chưa lưu được thao tác với sản phẩm WooCommerce.',
  WOOCOMMERCE_PRODUCT_JOB_NOT_RETRYABLE: 'Chỉ thử lại được thao tác đã báo lỗi.',
  WOOCOMMERCE_PRODUCT_NOT_READY: 'Kiểm tra sản phẩm, SKU, giá, kết nối kênh và trạng thái tồn trước khi gửi.',
  WOOCOMMERCE_PRODUCT_OR_CHANNEL_NOT_FOUND: 'Không tìm thấy sản phẩm hoặc kết nối WooCommerce đã xác minh.',
  WOOCOMMERCE_PRODUCT_WRITE_DISABLED: 'Chưa bật quyền ghi sản phẩm và tồn kho lên WooCommerce.',
  WOOCOMMERCE_RATE_LIMITED: 'WooCommerce đang giới hạn số lần gọi. Thử lại sau ít phút.',
  WOOCOMMERCE_STORE_CONFLICT: 'Cửa hàng này đã được kết nối, hoặc không khớp với kênh WooCommerce đang có.',
  WOOCOMMERCE_TIMEOUT: 'WooCommerce phản hồi quá chậm. Hãy thử lại.',
};

function translated(error: ApiError): ApiError {
  if (!error.code.startsWith('WOOCOMMERCE_')) return error;
  return { ...error, message: messages[error.code] ?? 'Chưa hoàn tất thao tác với WooCommerce. Tải lại trang rồi thử lại.' };
}

export class WooCommerceApiError extends ApiRequestError {
  constructor(value: unknown, status = 0) {
    super(translated(parseApiError(value)), status);
    this.name = 'WooCommerceApiError';
  }
}

async function requestError(response: Response, error: unknown): Promise<never> {
  try {
    throw new WooCommerceApiError(error, response.status);
  } catch (cause) {
    if (cause instanceof WooCommerceApiError) throw cause;
    throw new Error('Không thể kết nối WooCommerce OctoFlow. Hãy thử lại sau.');
  }
}

export async function getWooCommerceStatus(signal?: AbortSignal): Promise<WooCommerceStatus> {
  const { data, error, response } = await createApiClient().GET('/api/v1/integrations/woocommerce/status', { signal, cache: 'no-store' });
  if (!response.ok || !data) return requestError(response, error);
  return data;
}

export async function getWooCommerceDiagnostics(signal?: AbortSignal): Promise<WooCommerceDiagnostics> {
  const { data, error, response } = await createApiClient().GET('/api/v1/integrations/woocommerce/diagnostics', { signal, cache: 'no-store' });
  if (!response.ok || !data) return requestError(response, error);
  return data;
}

export async function connectWooCommerceStore(): Promise<WooCommerceStatus> {
  const { data, error, response } = await createApiClient().POST('/api/v1/integrations/woocommerce/connect');
  if (!response.ok || !data) return requestError(response, error);
  return data;
}

export async function verifyWooCommerceStore(): Promise<WooCommerceStatus> {
  const { data, error, response } = await createApiClient().POST('/api/v1/integrations/woocommerce/verify');
  if (!response.ok || !data) return requestError(response, error);
  return data;
}

export async function disconnectWooCommerceStore(): Promise<WooCommerceStatus> {
  const { data, error, response } = await createApiClient().POST('/api/v1/integrations/woocommerce/disconnect');
  if (!response.ok || !data) return requestError(response, error);
  return data;
}

export async function previewWooCommerceMappings(): Promise<WooCommerceMappingReport> {
  const { data, error, response } = await createApiClient().POST('/api/v1/integrations/woocommerce/mappings/preview');
  if (!response.ok || !data) return requestError(response, error);
  return data;
}

export async function importWooCommerceMappings(): Promise<WooCommerceMappingReport> {
  const { data, error, response } = await createApiClient().POST('/api/v1/integrations/woocommerce/mappings/import');
  if (!response.ok || !data) return requestError(response, error);
  return data;
}

export async function refreshWooCommerceMappings(): Promise<WooCommerceMappingReport> {
  const { data, error, response } = await createApiClient().POST('/api/v1/integrations/woocommerce/mappings/refresh');
  if (!response.ok || !data) return requestError(response, error);
  return data;
}

export async function getWooCommerceMappingIssues(signal?: AbortSignal): Promise<{ issues: components['schemas']['WooCommerceMappingIssue'][] }> {
  const { data, error, response } = await createApiClient().GET('/api/v1/integrations/woocommerce/mappings/issues', { signal, cache: 'no-store' });
  if (!response.ok || !data) return requestError(response, error);
  return data;
}

export async function getWooCommerceOrders(channelId: string, signal?: AbortSignal): Promise<WooCommerceOrderReceipt[]> {
  const { data, error, response } = await createApiClient().GET('/api/v1/channels/{channelId}/woocommerce/orders', {
    params: { path: { channelId }, query: { limit: 200 } }, signal, cache: 'no-store',
  });
  if (!response.ok || !data) return requestError(response, error);
  return data.items;
}

export async function getWooCommerceOrderDetail(channelId: string, externalOrderId: string, signal?: AbortSignal): Promise<WooCommerceOrderDetail> {
  const { data, error, response } = await createApiClient().GET('/api/v1/channels/{channelId}/woocommerce/orders/{externalOrderId}', {
    params: { path: { channelId, externalOrderId } }, signal, cache: 'no-store',
  });
  if (!response.ok || !data) return requestError(response, error);
  return data;
}

export async function getWooCommerceOrderLifecycle(orderId: string, signal?: AbortSignal): Promise<WooCommerceOrderLifecycle> {
  const { data, error, response } = await createApiClient().GET('/api/v1/orders/{orderId}/woocommerce-lifecycle', {
    params: { path: { orderId } }, signal, cache: 'no-store',
  });
  if (!response.ok || !data) return requestError(response, error);
  return data;
}

export async function retryWooCommerceOrderLifecycle(orderId: string): Promise<void> {
  const { error, response } = await createApiClient().POST('/api/v1/orders/{orderId}/woocommerce-lifecycle/retry', {
    params: { path: { orderId } }, cache: 'no-store',
  });
  if (!response.ok) return requestError(response, error);
}

export async function getWooCommerceProductState(productId: string, signal?: AbortSignal): Promise<WooCommerceProductPublicationState> {
  const { data, error, response } = await createApiClient().GET('/api/v1/products/{productId}/woocommerce', {
    params: { path: { productId } }, signal, cache: 'no-store',
  });
  if (!response.ok || !data) return requestError(response, error);
  return data;
}

export async function getWooCommerceProductJobs(productId: string, signal?: AbortSignal): Promise<WooCommerceProductSyncJob[]> {
  const { data, error, response } = await createApiClient().GET('/api/v1/products/{productId}/woocommerce/jobs', {
    params: { path: { productId } }, signal, cache: 'no-store',
  });
  if (!response.ok || !data) return requestError(response, error);
  return data.items;
}

export async function queueWooCommerceProductAction(productId: string, input: WooCommerceProductAction, idempotencyKey: string): Promise<WooCommerceProductSyncJob> {
  const { data, error, response } = await createApiClient().POST('/api/v1/products/{productId}/woocommerce/actions', {
    params: { path: { productId }, header: { 'Idempotency-Key': idempotencyKey } }, body: input, cache: 'no-store',
  });
  if (!response.ok || !data) return requestError(response, error);
  return data;
}

export async function retryWooCommerceProductJob(jobId: string, idempotencyKey: string): Promise<WooCommerceProductSyncJob> {
  const { data, error, response } = await createApiClient().POST('/api/v1/integrations/woocommerce/product-sync/{jobId}/retry', {
    params: { path: { jobId }, header: { 'Idempotency-Key': idempotencyKey } }, body: { confirm: true }, cache: 'no-store',
  });
  if (!response.ok || !data) return requestError(response, error);
  return data;
}

export async function getWooCommerceWebhookReceipts(channelId: string, signal?: AbortSignal): Promise<WooCommerceWebhookReceipt[]> {
  const { data, error, response } = await createApiClient().GET('/api/v1/channels/{channelId}/woocommerce/webhook-receipts', {
    params: { path: { channelId } }, signal, cache: 'no-store',
  });
  if (!response.ok || !data) return requestError(response, error);
  return data.items;
}

export async function getWooCommerceRetryAudit(channelId: string, signal?: AbortSignal): Promise<WooCommerceRetryAudit[]> {
  const { data, error, response } = await createApiClient().GET('/api/v1/channels/{channelId}/woocommerce/retry-audit', {
    params: { path: { channelId } }, signal, cache: 'no-store',
  });
  if (!response.ok || !data) return requestError(response, error);
  return data.items;
}

export async function getWooCommerceWebhookHealth(channelId: string, signal?: AbortSignal): Promise<WooCommerceWebhookHealth> {
  const { data, error, response } = await createApiClient().GET('/api/v1/channels/{channelId}/woocommerce/webhook-health', {
    params: { path: { channelId } }, signal, cache: 'no-store',
  });
  if (!response.ok || !data) return requestError(response, error);
  return data;
}

export async function getWooCommerceReconciliationEvidence(channelId: string, signal?: AbortSignal): Promise<WooCommerceReconciliationEvidence[]> {
  const { data, error, response } = await createApiClient().GET('/api/v1/channels/{channelId}/woocommerce/reconciliation', {
    params: { path: { channelId } }, signal, cache: 'no-store',
  });
  if (!response.ok || !data) return requestError(response, error);
  return data.items;
}

export async function retryWooCommerceOrder(channelId: string, externalOrderId: string): Promise<WooCommerceRetryResult> {
  const { data, error, response } = await createApiClient().POST('/api/v1/channels/{channelId}/woocommerce/orders/{externalOrderId}/retry', {
    params: { path: { channelId, externalOrderId } }, body: { confirm: true },
  });
  if (!response.ok || !data) return requestError(response, error);
  return data;
}
