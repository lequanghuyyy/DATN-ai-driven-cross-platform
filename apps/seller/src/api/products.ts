import type { components } from './generated/openapi';
import { createApiClient } from './client';
import { ApiRequestError, parseApiError } from '../core/api-error';
import { pageOf, type Page } from './list';

export type ProductSummary = components['schemas']['ProductSummary'];
export type ProductDetail = components['schemas']['ProductDetail'];

export interface ProductQuery {
  limit?: number;
  cursor?: string;
  status?: ProductSummary['status'];
  q?: string;
}

export async function listProducts(query: ProductQuery = {}, signal?: AbortSignal): Promise<Page<ProductSummary>> {
  const client = createApiClient();
  const { data, error, response } = await client.GET('/api/v1/products', {
    params: { query },
    signal,
    cache: 'no-store',
  });

  if (!response.ok) {
    if (error && typeof error === 'object') {
      throw new ApiRequestError(parseApiError(error));
    }
    throw new Error(`Không kết nối được API (HTTP ${response.status}).`);
  }
  if (!data) throw new Error('Phản hồi danh mục sản phẩm không đúng định dạng.');
  // The list response is keyed `products`, not `items`. A client that assumed `items`
  // would silently show an empty catalogue rather than fail, so the key is explicit.
  return pageOf<ProductSummary>(data as unknown as Record<string, unknown>, 'products');
}

export async function getProduct(productId: string, signal?: AbortSignal): Promise<ProductDetail> {
  const client = createApiClient();
  const { data, error, response } = await client.GET('/api/v1/products/{productId}', {
    params: { path: { productId } },
    signal,
    cache: 'no-store',
  });

  if (!response.ok) {
    if (error && typeof error === 'object') {
      throw new ApiRequestError(parseApiError(error));
    }
    throw new Error(`Không kết nối được API (HTTP ${response.status}).`);
  }
  if (!data) throw new Error('Phản hồi chi tiết sản phẩm không đúng định dạng.');
  return data;
}