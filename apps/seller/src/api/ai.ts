import { createApiClient } from './client';
import { ApiRequestError, parseApiError } from '../core/api-error';

/**
 * What the core recorded. Every field is a stored fact read from a row the rest of the API
 * wrote — `category` comes from products.category and is never parsed out of a SKU.
 */
export type AiObservation = {
  variant_id: string;
  sku: string;
  category: string;
  on_hand: number;
  reserved: number;
  safety_buffer: number;
  units_sold: number;
  priced_lines: number;
};

/** The provider's claim. Absent whenever `ready` is false — never a zero-filled stand-in. */
export type AiForecast = {
  variant_id: string;
  sku: string;
  horizon_days: number;
  expected_units: number;
  lower_units: number;
  upper_units: number;
  confidence: number;
  rationale: string;
};

export type AiRecommendation = {
  horizon_days: number;
  window_days: number;
  /** Empty when `ready` is false. */
  provider: string;
  model: string;
  /** True only when a provider answered this request. */
  ready: boolean;
  reason?: 'no_ai_provider_configured';
  generated_at: string;
  source: 'core-database';
  category_options: string[];
  observations: AiObservation[];
  /** Empty whenever `ready` is false. */
  forecasts: AiForecast[];
};

export interface AiQuery {
  category?: string;
  horizon_days?: number;
}

export async function getAiRecommendations(query: AiQuery = {}, signal?: AbortSignal): Promise<AiRecommendation> {
  const client = createApiClient();
  const params = {
    ...(query.category ? { category: query.category } : {}),
    ...(query.horizon_days ? { horizon_days: query.horizon_days } : {}),
  };
  const { data, error, response } = await client.GET('/api/v1/ai/recommendations', {
    params: { query: params }, signal, cache: 'no-store',
  });
  if (!response.ok) {
    // A 502 here means the provider WAS reached and failed. That is surfaced as an error
    // rather than returned as an empty forecast list, because a caller that cannot tell an
    // outage from a quiet week will act on the outage as if it were the week.
    if (error && typeof error === 'object') throw new ApiRequestError(parseApiError(error), response.status);
    throw new Error(`Không kết nối được dịch vụ dự báo (HTTP ${response.status}).`);
  }
  if (!data) throw new Error('Phản hồi dự báo không đúng định dạng.');
  return data as unknown as AiRecommendation;
}

export type AiFeatureKey = 'demand_forecast' | 'replenishment' | 'price_review';

export type AiFeatureConfig = {
  key: AiFeatureKey;
  label: string;
  /** Empty when `ready` is false. */
  provider: string;
  /** Empty when `ready` is false. */
  model: string;
  /** True only when credentials for this feature are configured. */
  ready: boolean;
  reason?: 'no_ai_provider_configured';
  /** Models this deployment could actually call. Empty rather than guessed. */
  candidates: string[];
};

export type AiFeatureRegistry = {
  source: 'process-environment';
  features: AiFeatureConfig[];
};

/**
 * Reads the per-feature model registry from the Go API.
 *
 * Separate from the forecast because it has to be answerable when there is no forecast to
 * read: the screen needs this state precisely in the case where predictions are unavailable.
 */
export async function getAiFeatures(signal?: AbortSignal): Promise<AiFeatureRegistry> {
  const client = createApiClient();
  const { data, error, response } = await client.GET('/api/v1/ai/features', { signal, cache: 'no-store' });
  if (!response.ok) {
    if (error && typeof error === 'object') throw new ApiRequestError(parseApiError(error), response.status);
    throw new Error(`Không kết nối được registry AI (HTTP ${response.status}).`);
  }
  if (!data) throw new Error('Phản hồi registry AI không đúng định dạng.');
  return data as unknown as AiFeatureRegistry;
}
