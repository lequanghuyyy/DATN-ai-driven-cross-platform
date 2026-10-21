import { createApiClient } from './client';
import { ApiRequestError, parseApiError } from '../core/api-error';
import { pageOf, type Page } from './list';

export type Channel = {
  id: string;
  code: string;
  name: string;
  type: string;
  environment: string;
  status: string;
  last_error?: string;
  last_sync?: string;
  mapping_count: number;
};

export type ChannelMapping = {
  id: string;
  channel_id: string;
  variant_id: string;
  external_sku: string;
  external_product_id?: string;
  external_variant_id?: string;
  canonical_sku: string;
  listed: boolean;
  variant_is_active: boolean;
  pushed_version: number;
  target_quantity?: number | null;
  target_version: number;
  target_at?: string;
  pushed_on_hand?: number | null;
  reported_on_hand?: number | null;
  pushed_quantity?: number | null;
  reported_quantity?: number | null;
  quantity_basis: 'legacy' | 'ats';
  legacy_on_hand?: number | null;
  core_on_hand?: number | null;
  core_reserved?: number | null;
  core_safety_buffer?: number | null;
  core_version?: number | null;
  drifted: boolean;
  push_state: 'never' | 'unknown' | 'superseded' | 'current';
};

export interface ChannelQuery {
  limit?: number;
  cursor?: string;
}

export async function listChannels(query: ChannelQuery = {}, signal?: AbortSignal): Promise<Page<Channel>> {
  const client = createApiClient();
  const { data, error, response } = await client.GET('/api/v1/channels', {
    params: { query }, signal, cache: 'no-store',
  });
  if (!response.ok) {
    if (error && typeof error === 'object') throw new ApiRequestError(parseApiError(error), response.status);
    throw new Error(`Không kết nối được API (HTTP ${response.status}).`);
  }
  if (!data) throw new Error('Phản hồi danh sách kênh bán không đúng định dạng.');
  return pageOf<Channel>(data as unknown as Record<string, unknown>, 'channels');
}

export async function getChannel(channelId: string, signal?: AbortSignal): Promise<Channel> {
  const client = createApiClient();
  const { data, error, response } = await client.GET('/api/v1/channels/{channelId}', {
    params: { path: { channelId } }, signal, cache: 'no-store',
  });
  if (!response.ok) {
    if (error && typeof error === 'object') throw new ApiRequestError(parseApiError(error), response.status);
    throw new Error(`Không kết nối được API (HTTP ${response.status}).`);
  }
  if (!data) throw new Error('Phản hồi chi tiết kênh bán không đúng định dạng.');
  return data;
}

export async function listChannelMappings(
  channelId: string,
  query: ChannelQuery = {},
  signal?: AbortSignal,
): Promise<Page<ChannelMapping>> {
  const client = createApiClient();
  const { data, error, response } = await client.GET('/api/v1/channels/{channelId}/mappings', {
    params: { path: { channelId }, query }, signal, cache: 'no-store',
  });
  if (!response.ok) {
    if (error && typeof error === 'object') throw new ApiRequestError(parseApiError(error), response.status);
    throw new Error(`Không kết nối được API (HTTP ${response.status}).`);
  }
  if (!data) throw new Error('Phản hồi ánh xạ SKU không đúng định dạng.');
  return pageOf<ChannelMapping>(data as unknown as Record<string, unknown>, 'mappings');
}
