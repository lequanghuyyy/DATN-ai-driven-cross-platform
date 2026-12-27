import type { AllocationPlanPreview } from './allocations';
import type { components, paths } from './generated/openapi';
import { apiFetch, createApiClient } from './client';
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

/**
 * Advice for a person, never applied automatically. The default is 0: a buffer costs more lost sales than it
 * saves unless sync is slow and an oversell is very expensive (docs/ai/buffer/RESULTS.md).
 */
export type AiBufferSuggestion = {
  units: number;
  cap_units: number;
  source: 'dynamic' | 'disabled' | 'no_forecast' | 'forecast_invalid' | 'forecast_stale' | 'no_stock' | 'bad_input';
  reason: string;
  valid_until: string;
  /** The sync delay the policy was given, and where it came from: measured:<channel>, configured, off or none. */
  delay_seconds?: number;
  delay_source?: string;
};

/** A forecast the output guard refused, with the reason. */
export type AiRejection = { sku: string; reason: string };

/** A SKU the provider declined to forecast. */
export type AiOmission = { sku: string; reason: string };

/** The provider's claim. Absent whenever `ready` is false — never a zero-filled stand-in. */
export type AiForecast = {
  variant_id: string;
  sku: string;
  horizon_days: number;
  expected_units: number;
  lower_units: number;
  upper_units: number;
  /** Hosted models: their stated confidence. The local service: nominal coverage of [lower, upper], not a probability of being right. */
  confidence: number;
  rationale: string;
  method?: string;
  /** 95th-percentile demand over the horizon, when the provider gives one. */
  q95_units?: number;
  buffer_suggestion?: AiBufferSuggestion;
};

export type AiRecommendation = {
  horizon_days: number;
  window_days: number;
  /** Empty when `ready` is false. */
  provider: string;
  model: string;
  /** True only when a provider answered this request. */
  ready: boolean;
  reason?: 'no_ai_provider_configured' | 'unverified_sales' | 'selected_method_not_supported_by_provider';
  generated_at: string;
  source: 'core-database';
  category_options: string[];
  observations: AiObservation[];
  allocation_variants?: AiObservation[];
  /** Empty whenever `ready` is false. */
  forecasts: AiForecast[];
  model_version?: string;
  /** The method the seller selected for this feature (auto, ses, naive). What answered is in `provider`/`model`. */
  requested_method?: string;
  /** Audit row for this request; absent when the audit write failed. */
  run_id?: string;
  as_of?: string;
  /** Set when the primary provider failed and a fallback answered. */
  fallback_from?: string;
  simulated_training_data?: boolean;
  /** Forecasts the output guard refused. Optional so an older API response still parses. */
  rejected?: AiRejection[];
  omitted?: AiOmission[];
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
    throw new Error('Không kết nối được dự báo. Hãy thử lại sau.');
  }
  if (!data) throw new Error('Dữ liệu dự báo nhận về không hợp lệ.');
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
    throw new Error('Không kết nối được danh sách mô hình AI. Hãy thử lại sau.');
  }
  if (!data) throw new Error('Dữ liệu danh sách mô hình AI nhận về không hợp lệ.');
  return data as unknown as AiFeatureRegistry;
}

/** A feature that pushed a window over the threshold. */
export type AiExplanation = { feature: string; value?: number; robust_z?: number; rule_threshold?: number };

export type AiWindowScore = {
  end: string;
  /** A ranking score, not a probability. */
  score: number;
  over_threshold: boolean;
  /** True after two consecutive scored windows over the threshold. */
  alarm: boolean;
  explanation: AiExplanation[];
};

export type AiChannelHealth = {
  code: string;
  name: string;
  type: string;
  environment: string;
  status: 'alarm' | 'watch' | 'ok' | 'idle';
  /** Filled by the channel_profile monitor: the rule that fired, the recent window and the channel's own 7-day baseline. */
  reasons?: string[];
  profile?: AiChannelProfile;
  baseline?: AiChannelProfile;
  active_windows: number;
  idle_windows: number;
  peak_score: number;
  latest?: AiWindowScore;
  series: AiWindowScore[];
};

export type AiSyncHealth = {
  /** The monitor the seller selected: iforest or channel_profile. */
  method?: string;
  /** True only when a monitor answered. */
  ready: boolean;
  reason?: 'no_sync_monitor_configured';
  generated_at: string;
  minutes: number;
  window_seconds: number;
  model?: string;
  version?: string;
  threshold?: number;
  /** True when the monitor was trained on simulated logs. */
  simulated_training_data: boolean;
  channels: AiChannelHealth[];
};

/**
 * Reads the Sync Health Monitor's verdict per channel. Read-only on the server: an alarm is information for
 * a person and never retries, pauses or rewrites anything.
 */
export async function getAiSyncHealth(minutes = 30, signal?: AbortSignal): Promise<AiSyncHealth> {
  const client = createApiClient();
  const { data, error, response } = await client.GET('/api/v1/ai/sync-health', {
    params: { query: { minutes } }, signal, cache: 'no-store',
  });
  if (!response.ok) {
    if (error && typeof error === 'object') throw new ApiRequestError(parseApiError(error), response.status);
    throw new Error('Không kết nối được dịch vụ giám sát đồng bộ. Hãy thử lại sau.');
  }
  if (!data) throw new Error('Dữ liệu giám sát đồng bộ nhận về không hợp lệ.');
  return data as unknown as AiSyncHealth;
}

/** Measured delivery behaviour of one channel. The latency fields are null until enough delivered updates back them. */
export type AiChannelProfile = {
  code: string;
  attempts: number;
  failed: number;
  fail_rate: number;
  latency_samples: number;
  latency_p50_ms: number | null;
  latency_p95_ms: number | null;
};

export type AiSettingKey = 'demand_forecast' | 'daily_sku_forecast' | 'allocation' | 'sync_monitor' | 'buffer' | 'stock_mode';

/** One choice of a feature. `available` is false when this deployment cannot run it; `reason` is a code. */
export type AiOption = { key: string; label: string; description: string; available: boolean; reason?: string };

export type AiFeatureSetting = {
  key: AiSettingKey;
  label: string;
  question: string;
  default: string;
  selected: string;
  /** False while nobody has chosen and the default applies. */
  saved: boolean;
  params: Record<string, unknown>;
  /** False when the SELECTED option cannot run here; `reason` says why. */
  ready: boolean;
  reason?: string;
  options: AiOption[];
  updated_at?: string;
  updated_by?: string;
};

export type AiSettings = { features: AiFeatureSetting[] };

export type AiSettingEvent = {
  id: number;
  feature: string;
  previous: string;
  selected: string;
  params: Record<string, unknown>;
  changed_by?: string;
  changed_by_email?: string;
  changed_at: string;
};

export async function aiJson<T>(path: string, init: RequestInit, fallback: string): Promise<T> {
  const response = await apiFetch(path, { cache: 'no-store', ...init });
  let body: unknown;
  try {
    body = await response.json();
  } catch {
    body = undefined;
  }
  if (!response.ok) {
    if (body && typeof body === 'object') {
      try {
        throw new ApiRequestError(parseApiError(body), response.status);
      } catch (error) {
        if (error instanceof ApiRequestError) throw error;
      }
    }
    throw new Error(fallback);
  }
  if (!body) throw new Error(fallback);
  return body as T;
}

/** The catalogue of methods per feature, with the saved choice. */
export async function getAiSettings(signal?: AbortSignal): Promise<AiSettings> {
  return aiJson<AiSettings>('/api/v1/ai/settings', { signal }, 'Không đọc được lựa chọn mô hình AI. Hãy thử lại sau.');
}

/**
 * Administrators only. Saving a choice decides which advisory method is asked and writes no stock, with one exception
 * that has to be picked on purpose: stock_mode/auto lets the morning pass start the allocation plans its advice calls for.
 */
export async function setAiSetting(feature: AiSettingKey, option: string, params?: Record<string, unknown>): Promise<AiFeatureSetting> {
  return aiJson<AiFeatureSetting>(`/api/v1/ai/settings/${encodeURIComponent(feature)}`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(params && Object.keys(params).length > 0 ? { option, params } : { option }),
  }, 'Không lưu được lựa chọn mô hình AI. Hãy thử lại sau.');
}

export async function getAiSettingHistory(feature?: AiSettingKey, limit = 20, signal?: AbortSignal): Promise<AiSettingEvent[]> {
  const query = new URLSearchParams({ limit: String(limit), ...(feature ? { feature } : {}) });
  const body = await aiJson<{ events: AiSettingEvent[] }>(`/api/v1/ai/settings/history?${query.toString()}`, { signal }, 'Không đọc được lịch sử thay đổi.');
  return body.events;
}

export type AiAllocationStrategy = 'fixed' | 'recent_share' | 'recency_weighted';

export type AiProposalItem = {
  code: string;
  listing_id: string;
  weight: number;
  share: number;
  implied_quota: number;
  units_28d: number;
  state?: 'idle' | 'ok' | 'watch' | 'alarm';
  excluded: boolean;
  reason: string;
};

/**
 * Advice only: nothing in this answer has changed stock or any channel quantity. `preview_request` is the body for
 * the existing allocation preview, which is how a seller looks at the proposal as a real plan.
 */
export type AiAllocationProposal = {
  id?: string;
  variant_id: string;
  sku: string;
  strategy: string;
  requested_strategy: string;
  available_to_sell: number;
  pos_dedicated_quota: number;
  online_budget: number;
  demand_source: 'forecast' | 'observed' | 'none';
  forecast_units: number;
  horizon_days: number;
  cover_days: number | null;
  items: AiProposalItem[];
  weights: Record<string, number>;
  preview_request?: { variant_id: string; listing_ids: string[]; weights?: Record<string, number> };
  warnings: string[];
  advisory: string;
};

export async function proposeAiAllocation(variantId: string, strategy?: AiAllocationStrategy): Promise<AiAllocationProposal> {
  return aiJson<AiAllocationProposal>('/api/v1/ai/allocation/proposals', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(strategy ? { variant_id: variantId, strategy } : { variant_id: variantId }),
  }, 'Không tạo được đề xuất chia hàng. Hãy thử lại sau.');
}

/** `distribution`/`dispersion` say how the spread was drawn (Poisson, or negative binomial with that alpha); older rows lack them. */
export type AiSkuForecastDistribution = { expected: number; p10: number; p50: number; p90: number; distribution?: 'poisson' | 'nb2'; dispersion?: number };

export type AiSkuForecastMethod = 'mean7' | 'poisson' | 'lgbm_nb';

/** One stored 24-hour forecast, exactly as published before its period, with the units sold once known. */
export type AiSkuForecastRow = Pick<components['schemas']['AISkuForecastRow'],
  'requested_method' | 'model_version' | 'model_sha256' | 'schema_version' | 'fallback_reason' | 'distribution' | 'dispersion'
> & {
  id?: string;
  variant_id: string;
  sku: string;
  status: 'ok' | 'insufficient_history';
  error?: string;
  method?: AiSkuForecastMethod;
  expected: number;
  p10: number;
  p50: number;
  p90: number;
  periods_usable: number;
  needed?: number;
  low_confidence: boolean;
  catch_up?: boolean;
  /** Alternative forecasts for comparison. The stock rule uses the published forecast. */
  shadow: {
    mean7?: AiSkuForecastDistribution | null; poisson?: AiSkuForecastDistribution | null;
    mean7_nb?: AiSkuForecastDistribution | null; lgbm_nb?: AiSkuForecastDistribution | null;
  };
  actual_provisional?: number;
  actual_units?: number;
  labeled_at?: string;
};

/** Every stored forecast of one 08:00 → 08:00 period (Asia/Ho_Chi_Minh). */
export type AiSkuForecastPeriod = {
  date: string;
  period_start: string;
  period_end: string;
  current: boolean;
  previous_date: string;
  next_date?: string;
  items: AiSkuForecastRow[];
};

// Follow full pages even when the API has no total. Pin subsequent reads to the first
// business day so crossing 08:00 or changing settings cannot produce a mixed approval.
async function readPeriod<T extends AiSkuForecastPeriod | AiStockModeReport>(
  path: string, date: string | undefined, signal: AbortSignal | undefined, fallback: string,
): Promise<T> {
  const limit = 500;
  const seen = new Set<string>();
  let report: T | undefined;
  for (let offset = 0; ; offset += limit) {
    const query = new URLSearchParams();
    const day: string | undefined = report?.date ?? date;
    if (day) query.set('date', day);
    query.set('limit', String(limit));
    query.set('offset', String(offset));
    const page = await aiJson<T>(`/api/v1/ai/${path}?${query}`, { method: 'GET', signal }, fallback);
    const count = page.items.length;
    if ((day && page.date !== day) || (report && (
      page.period_start !== report.period_start || page.period_end !== report.period_end || page.current !== report.current ||
      ('setting' in page && 'setting' in report && JSON.stringify(page.setting) !== JSON.stringify(report.setting))
    ))) throw new Error(fallback);
    for (const row of page.items) {
      if (seen.has(row.variant_id)) throw new Error(fallback);
      seen.add(row.variant_id);
    }
    if (!report) report = page;
    else if ('summary' in report && 'summary' in page) {
      report.items.push(...page.items);
      for (const key of Object.keys(report.summary) as (keyof AiStockModeReport['summary'])[]) {
        report.summary[key] += page.summary[key];
      }
    } else if (!('summary' in report) && !('summary' in page)) report.items.push(...page.items);
    if (count < limit) return report;
  }
}

export async function getAiSkuForecasts(date?: string, signal?: AbortSignal): Promise<AiSkuForecastPeriod> {
  return readPeriod<AiSkuForecastPeriod>('sku-forecasts', date, signal, 'Không tải được dự báo 24 giờ. Hãy thử lại sau.');
}

/** One 08:00 → 08:00 period of a SKU: units sold on its participating listings and the forecast stored for it, if any. */
export type AiSkuHistoryPoint = {
  date: string;
  sold: number;
  /** The period still running: sold is the count so far. */
  partial?: boolean;
  /** The requested period, always the last point. */
  target?: boolean;
  forecast?: Omit<AiSkuForecastRow, 'variant_id' | 'sku'>;
};

/** The history one 24-hour forecast was computed from, then the period itself. Oldest first. */
export type AiSkuForecastHistory = {
  demo_batch?: string;
  variant_id: string;
  sku: string;
  date: string;
  period_start: string;
  period_end: string;
  current: boolean;
  points: AiSkuHistoryPoint[];
};

export type AiSimulatedHistory = AiSkuForecastHistory & { source_last_sale: string };
export type AiRestockOption = components['schemas']['AIRestockOption'];
const restockPath = '/api/v1/ai/sku-forecasts/simulated-restock';

export function getAiSimulatedRestock(signal: AbortSignal) {
  return aiJson<components['schemas']['AIRestockList']>(restockPath, { method: 'GET', signal }, 'Không tải được các SKU đang giả lập.');
}

export function setAiSimulatedRestock(id: string, enabled: boolean, confirmProduction: boolean) {
  return aiJson<components['schemas']['AIRestockList']>(restockPath, {
    method: 'PUT', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ id, enabled, confirm_production: confirmProduction }),
  }, 'Không lưu được lựa chọn phân bổ giả lập.');
}

export type AiSkuSimulation = {
  restock?: Record<string, AiRestockOption>;
  generated_at: string;
  period: AiSkuForecastPeriod;
  histories: Record<string, AiSimulatedHistory>;
};

const simulationSkusPath = '/api/v1/ai/sku-forecasts/simulation-skus';
type SimulationSkus = paths[typeof simulationSkusPath]['get']['responses'][200]['content']['application/json'];
export type AiSimulationSku = SimulationSkus['items'][number];

export function getAiSimulationSkus(signal: AbortSignal) {
  return aiJson<SimulationSkus>(simulationSkusPath, { method: 'GET', signal }, 'Không tải được danh sách SKU đủ điều kiện giả lập.');
}

export function simulateAiSkuForecasts(sku: string | undefined, signal: AbortSignal) {
  const query = sku ? '?' + new URLSearchParams({ sku }).toString() : '';
  return aiJson<AiSkuSimulation>('/api/v1/ai/sku-forecasts/simulate' + query,
    { method: 'POST', signal }, 'Không chạy được dự báo giả lập. Hãy thử lại.');
}

export async function getAiSkuForecastHistory(variantId: string, date?: string, signal?: AbortSignal): Promise<AiSkuForecastHistory> {
  const query = new URLSearchParams({ variant_id: variantId });
  if (date) query.set('date', date);
  return aiJson<AiSkuForecastHistory>(`/api/v1/ai/sku-forecasts/history?${query.toString()}`, { method: 'GET', signal }, 'Không tải được lịch sử bán. Hãy thử lại sau.');
}

/** Advice for the next 24 hours of one SKU: at most one pair of listings exchanging quota. Changes nothing. */
export type AiSkuTransfer = {
  id?: string;
  variant_id: string;
  sku: string;
  period_start: string;
  period_end: string;
  approval_until: string;
  reference_only: boolean;
  reference_reason?: string;
  available_to_sell: number;
  pos_dedicated_quota: number;
  online_budget: number;
  quota_total: number;
  forecast?: {
    status: string;
    method?: string;
    expected?: number;
    p10?: number;
    p50?: number;
    p90?: number;
    periods_usable: number;
    low_confidence: boolean;
    needed?: number;
    shadow?: { mean7?: { expected: number } | null; poisson?: { expected: number } | null };
  };
  decision: {
    action: 'transfer' | 'keep_current' | 'blocked';
    reason?: string;
    mu: number;
    source?: string;
    dest?: string;
    units: number;
    gain: number;
    best_gain: number;
    threshold: number;
    risk_after?: Record<string, number>;
    periods_used: number;
  };
  channels: { listing_id: string; channel: string; quota: number; quota_after: number; share: number; expected_units: number; short_risk: number; healthy: boolean }[];
  advisory: string;
  /** Present once the proposal is stored; tells where it is in its life. */
  forecast_id?: string;
  status?: 'proposed' | 'previewed' | 'rejected' | 'executing' | 'completed' | 'plan_failed' | 'plan_blocked';
  plan_id?: string;
  plan_status?: string;
  rejected_at?: string;
  reject_reason?: string;
};

export async function proposeAiSkuTransfer(variantId: string): Promise<AiSkuTransfer> {
  return aiJson<AiSkuTransfer>('/api/v1/ai/sku-transfer/proposals', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ variant_id: variantId }),
  }, 'Không tạo được gợi ý 24 giờ. Hãy thử lại sau.');
}

/** Projects the stored pair as an allocation plan. The server supplies the pair and quantity; nothing is executed. */
export async function previewAiSkuTransfer(proposalId: string): Promise<AllocationPlanPreview> {
  return aiJson<AllocationPlanPreview>(`/api/v1/ai/sku-transfer/proposals/${encodeURIComponent(proposalId)}/preview`, {
    method: 'POST',
  }, 'Không xem trước được phân bổ. Hãy tạo gợi ý mới rồi thử lại.');
}

export async function rejectAiSkuTransfer(proposalId: string, reason: string): Promise<AiSkuTransfer> {
  return aiJson<AiSkuTransfer>(`/api/v1/ai/sku-transfer/proposals/${encodeURIComponent(proposalId)}/reject`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ reason }),
  }, 'Không từ chối được gợi ý này. Hãy làm mới rồi thử lại.');
}

/* ── Stock mode: shared or split stock, per SKU ───────────────────────────────────────────────────────────────────── */

// Derived from the generated contract, so a change to these answers in openapi.json fails typecheck here.
export type AiStockMode = 'shared' | 'split';
export type AiStockModeChannel = components['schemas']['AIStockModeChannel'];
/** One SKU's advice for a period: the mode it is in now, the mode the rule recommends and every figure the rule used. */
export type AiStockModeItem = components['schemas']['AIStockModeItem'];
export type AiStockModeReport = components['schemas']['AIStockModeReport'];
export type AiStockModeApplyAll = components['schemas']['AIStockModeApplyAll'];

/** Reads stored advice only; omitting `date` asks for the period running now. */
export async function getAiStockModes(date?: string, signal?: AbortSignal): Promise<AiStockModeReport> {
  return readPeriod<AiStockModeReport>('stock-mode', date, signal, 'Không tải được gợi ý chế độ tồn kho. Hãy thử lại sau.');
}

/** Recomputes the running period's advice from the stock as it is now. Writes advice only, never stock. */
export async function refreshAiStockModes(): Promise<AiStockModeReport> {
  return aiJson<AiStockModeReport>('/api/v1/ai/stock-mode/refresh', { method: 'POST' }, 'Không tính lại được gợi ý. Hãy thử lại sau.');
}

export type AiStockModeApproval = components['schemas']['AIStockModeApproval'];
export type AiStockModeSelection = components['schemas']['AIStockModeSelection'];

/** The batch endpoint accepts one SKU too. Never infer the set to approve from the live report. */
export async function applySelectedAiStockModes(approval: AiStockModeApproval): Promise<AiStockModeApplyAll> {
  const variants = new Set(approval.items.map((item) => item.variant_id));
  if (!variants.size || variants.size > 200 || variants.size !== approval.items.length) {
    throw new ApiRequestError({ code: 'VALIDATION_ERROR', message: 'Chọn từ 1 đến 200 SKU khác nhau.', request_id: '' });
  }
  const endpoint = '/api/v1/ai/stock-mode/apply-selected' satisfies keyof paths;
  return aiJson<AiStockModeApplyAll>(endpoint, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(approval),
  }, 'Chưa xác nhận được kết quả. Hãy kiểm tra trạng thái trước khi thử lại.');
}
