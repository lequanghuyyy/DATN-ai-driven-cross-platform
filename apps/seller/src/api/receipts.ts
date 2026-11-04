import { createApiClient } from './client';
import { ApiRequestError, parseApiError } from '../core/api-error';

export interface ReceiptItem {
  id: string;
  receipt_id: string;
  variant_id: string;
  sku: string;
  product_name: string;
  expected_quantity: number;
  unit_cost_minor: number | null;
  received_quantity: number;
  accepted_quantity: number;
  rejected_quantity: number;
  remaining_quantity: number;
  created_at: string;
}

export interface ReceiptEventItem {
  id: string;
  receipt_item_id: string;
  variant_id: string;
  sku: string;
  accepted_quantity: number;
  rejected_quantity: number;
  rejection_reason?: string;
  on_hand_before: number;
  on_hand_after: number;
}

export interface ReceiptEvent {
  id: string;
  receipt_id: string;
  batch_number: number;
  actor_user_id?: string;
  actor_email: string;
  note: string;
  created_at: string;
  items: ReceiptEventItem[];
}

export interface ReceiptSummary {
  id: string;
  receipt_number: string;
  supplier_name: string;
  reference_number?: string;
  status: 'DRAFT' | 'PARTIALLY_RECEIVED' | 'RECEIVED' | 'CANCELLED' | string;
  note?: string;
  created_by_user_id?: string;
  created_by_email: string;
  cancelled_reason?: string;
  version: number;
  created_at: string;
  updated_at: string;
  received_at?: string | null;
  item_count: number;
  total_expected: number;
  total_received: number;
}

export interface Receipt {
  id: string;
  receipt_number: string;
  supplier_name: string;
  reference_number?: string;
  status: 'DRAFT' | 'PARTIALLY_RECEIVED' | 'RECEIVED' | 'CANCELLED' | string;
  note?: string;
  created_by_user_id?: string;
  created_by_email: string;
  cancelled_reason?: string;
  version: number;
  created_at: string;
  updated_at: string;
  received_at?: string | null;
  item_count: number;
  total_expected: number;
  total_received: number;
  items: ReceiptItem[];
  events: ReceiptEvent[];
}

export interface CreateItemInput {
  sku: string;
  expected_quantity: number;
  unit_cost_minor?: number;
}

export interface CreateReceiptRequest {
  receipt_number?: string;
  supplier_name: string;
  reference_number?: string;
  note?: string;
  items: CreateItemInput[];
}

export interface ReceiveItemInput {
  sku: string;
  accepted_quantity: number;
  rejected_quantity: number;
  rejection_reason?: string;
  expected_inventory_version?: number;
}

export interface ReceiveRequest {
  note?: string;
  items: ReceiveItemInput[];
}

export interface UpdateReceiptRequest {
  supplier_name: string;
  reference_number?: string;
  note?: string;
  expected_version?: number;
  items: CreateItemInput[];
}

export interface ReceivePreviewItem {
  sku: string;
  product_name: string;
  variant_id: string;
  expected_quantity: number;
  received_quantity_before: number;
  accepted_quantity: number;
  rejected_quantity: number;
  rejection_reason?: string;
  remaining_before: number;
  remaining_after: number;
  current_on_hand: number;
  projected_on_hand: number;
  inventory_version: number;
  valid: boolean;
  errors: string[];
}

export interface ReceivePreviewResult {
  receipt_id: string;
  receipt_number: string;
  supplier_name: string;
  receipt_status: 'DRAFT' | 'PARTIALLY_RECEIVED' | 'RECEIVED' | 'CANCELLED' | string;
  total_skus: number;
  total_accepted: number;
  total_rejected: number;
  total_remaining_after: number;
  items: ReceivePreviewItem[];
  valid: boolean;
  errors: string[];
}

export interface ReceiptAuditEntry {
  id: string;
  receipt_id: string;
  action: string;
  actor_user_id?: string;
  actor_email: string;
  changes: any;
  created_at: string;
}

export interface CancelReceiptRequest {
  reason: string;
}

export interface ReceiptsQuery {
  limit?: number;
  cursor?: string;
  status?: 'DRAFT' | 'PARTIALLY_RECEIVED' | 'RECEIVED' | 'CANCELLED' | 'all';
  query?: string;
}

export async function listReceipts(query: ReceiptsQuery = {}, signal?: AbortSignal): Promise<{ items: ReceiptSummary[]; nextCursor?: string }> {
  const client = createApiClient();
  const { data, error, response } = await client.GET('/api/v1/receipts', {
    params: {
      query: {
        limit: query.limit,
        cursor: query.cursor,
        status: query.status === 'all' ? undefined : (query.status as 'DRAFT' | 'PARTIALLY_RECEIVED' | 'RECEIVED' | 'CANCELLED' | undefined),
        query: query.query,
      },
    },
    signal,
    cache: 'no-store',
  });

  if (!response.ok) {
    if (error && typeof error === 'object') {
      throw new ApiRequestError(parseApiError(error));
    }
    throw new Error('Không kết nối được máy chủ. Hãy thử lại sau.');
  }
  if (!data) throw new Error('Dữ liệu danh sách phiếu nhập nhận về không hợp lệ.');
  return {
    items: data.items,
    nextCursor: data.next_cursor,
  };
}

export async function getReceipt(receiptId: string, signal?: AbortSignal): Promise<Receipt> {
  const client = createApiClient();
  const { data, error, response } = await client.GET('/api/v1/receipts/{receiptId}', {
    params: { path: { receiptId } },
    signal,
    cache: 'no-store',
  });

  if (!response.ok) {
    if (error && typeof error === 'object') {
      throw new ApiRequestError(parseApiError(error));
    }
    throw new Error('Không kết nối được máy chủ. Hãy thử lại sau.');
  }
  if (!data) throw new Error('Dữ liệu chi tiết phiếu nhập nhận về không hợp lệ.');
  return data;
}

export async function createReceipt(input: CreateReceiptRequest, idempotencyKey: string, signal?: AbortSignal): Promise<Receipt> {
  const client = createApiClient();
  const { data, error, response } = await client.POST('/api/v1/receipts', {
    params: { header: { 'Idempotency-Key': idempotencyKey } },
    body: input,
    signal,
  });

  if (!response.ok) {
    if (error && typeof error === 'object') {
      throw new ApiRequestError(parseApiError(error));
    }
    throw new Error('Không kết nối được máy chủ. Hãy thử lại sau.');
  }
  if (!data) throw new Error('Dữ liệu tạo phiếu nhập nhận về không hợp lệ.');
  return data;
}

export async function receiveReceipt(receiptId: string, input: ReceiveRequest, idempotencyKey: string, signal?: AbortSignal): Promise<Receipt> {
  const client = createApiClient();
  const { data, error, response } = await client.POST('/api/v1/receipts/{receiptId}/receive', {
    params: {
      path: { receiptId },
      header: { 'Idempotency-Key': idempotencyKey },
    },
    body: input,
    signal,
  });

  if (!response.ok) {
    if (error && typeof error === 'object') {
      throw new ApiRequestError(parseApiError(error));
    }
    throw new Error('Không kết nối được máy chủ. Hãy thử lại sau.');
  }
  if (!data) throw new Error('Dữ liệu nhận hàng nhận về không hợp lệ.');
  return data;
}

export async function cancelReceipt(receiptId: string, input: CancelReceiptRequest, idempotencyKey: string, signal?: AbortSignal): Promise<Receipt> {
  const client = createApiClient();
  const { data, error, response } = await client.POST('/api/v1/receipts/{receiptId}/cancel', {
    params: {
      path: { receiptId },
      header: { 'Idempotency-Key': idempotencyKey },
    },
    body: input,
    signal,
  });

  if (!response.ok) {
    if (error && typeof error === 'object') {
      throw new ApiRequestError(parseApiError(error));
    }
    throw new Error('Không kết nối được máy chủ. Hãy thử lại sau.');
  }
  if (!data) throw new Error('Dữ liệu hủy phiếu nhập nhận về không hợp lệ.');
  return data;
}

export async function updateReceipt(
  receiptId: string,
  input: UpdateReceiptRequest,
  idempotencyKey: string,
  signal?: AbortSignal
): Promise<Receipt> {
  const client = createApiClient();
  const { data, error, response } = await client.PUT('/api/v1/receipts/{receiptId}', {
    params: {
      path: { receiptId },
      header: { 'Idempotency-Key': idempotencyKey },
    },
    body: input,
    signal,
  });

  if (!response.ok) {
    if (error && typeof error === 'object') {
      throw new ApiRequestError(parseApiError(error));
    }
    throw new Error('Không kết nối được máy chủ. Hãy thử lại sau.');
  }
  if (!data) throw new Error('Dữ liệu cập nhật phiếu nhập nhận về không hợp lệ.');
  return data;
}

export async function previewReceiveReceipt(
  receiptId: string,
  input: ReceiveRequest,
  signal?: AbortSignal
): Promise<ReceivePreviewResult> {
  const client = createApiClient();
  const { data, error, response } = await client.POST('/api/v1/receipts/{receiptId}/receive/preview', {
    params: {
      path: { receiptId },
    },
    body: input,
    signal,
  });

  if (!response.ok) {
    if (error && typeof error === 'object') {
      throw new ApiRequestError(parseApiError(error));
    }
    throw new Error('Không kết nối được máy chủ. Hãy thử lại sau.');
  }
  if (!data) throw new Error('Dữ liệu xem trước nhận hàng không hợp lệ.');
  return data;
}

export async function listReceiptAudit(
  receiptId: string,
  signal?: AbortSignal
): Promise<ReceiptAuditEntry[]> {
  const client = createApiClient();
  const { data, error, response } = await client.GET('/api/v1/receipts/{receiptId}/audit', {
    params: {
      path: { receiptId },
    },
    signal,
    cache: 'no-store',
  });

  if (!response.ok) {
    if (error && typeof error === 'object') {
      throw new ApiRequestError(parseApiError(error));
    }
    throw new Error('Không kết nối được máy chủ. Hãy thử lại sau.');
  }
  if (!data) throw new Error('Dữ liệu nhật ký chỉnh sửa không hợp lệ.');
  return data as ReceiptAuditEntry[];
}
