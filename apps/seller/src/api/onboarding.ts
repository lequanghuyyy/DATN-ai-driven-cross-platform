import type { components, operations } from './generated/openapi';
import { createApiClient } from './client';
import { ApiRequestError, parseApiError } from '../core/api-error';

export type OnboardingSession = components['schemas']['OnboardingSession'];
export type OnboardingScope = components['schemas']['OnboardingScope'];
export type Snapshot = components['schemas']['OnboardingSnapshot'];
export type SnapshotPage = components['schemas']['OnboardingSnapshotPage'];
export type ReviewCandidate = components['schemas']['OnboardingReviewCandidate'];
export type ReviewChoice = components['schemas']['OnboardingReviewChoice'];
export type ReviewDecision = components['schemas']['OnboardingReviewDecision'];
export type ReviewPreview = components['schemas']['OnboardingReviewPreview'];
export type ReviewVersions = { shop_id: string; session_revision: string; review_revision: string };
export function getProductSetup(productID:string,signal?:AbortSignal){
 return result(createApiClient().GET('/api/v1/onboarding/products/{productID}/setup',{params:{path:{productID}},signal,cache:'no-store'}));
}
export function listOnboardingShops(signal?: AbortSignal) {
  return result(createApiClient().GET('/api/v1/onboarding/shops', { signal, cache: 'no-store' }));
}

async function result<T>(request: Promise<{ data?: T; error?: unknown; response: Response }>): Promise<T> {
  const { data, error, response } = await request;
  if (!response.ok) {
    let parsed = {
      code: 'ONBOARDING_REQUEST_FAILED',
      message: 'Không thể thực hiện yêu cầu onboarding.',
      request_id: '',
    };
    try {
      parsed = parseApiError(error);
    } catch {
      /* Some disabled routes return a plain 404. */
    }
    throw new ApiRequestError(parsed, response.status);
  }
  if (data === undefined)
    throw new ApiRequestError(
      { code: 'ONBOARDING_RESPONSE_INVALID', message: 'Phản hồi onboarding không hợp lệ.', request_id: '' },
      response.status,
    );
  return data;
}

export function listOnboardingSessions(
  query: NonNullable<operations['listOnboardingSessions']['parameters']['query']>,
  signal?: AbortSignal,
) {
  return result(createApiClient().GET('/api/v1/onboarding/sessions', { params: { query }, signal, cache: 'no-store' }));
}
export function getOnboardingSession(shopId: string, sessionID: string, signal?: AbortSignal) {
  return result(
    createApiClient().GET('/api/v1/onboarding/sessions/{sessionID}', {
      params: { path: { sessionID }, query: { shop_id: shopId } },
      signal,
      cache: 'no-store',
    }),
  );
}
export function createOnboardingSession(
  body: components['schemas']['OnboardingSessionCreate'],
  key: string,
  signal?: AbortSignal,
) {
  return result(
    createApiClient().POST('/api/v1/onboarding/sessions', {
      body,
      params: { header: { 'Idempotency-Key': key } },
      signal,
    }),
  );
}
export function commandOnboardingSession(
  sessionID: string,
  action: 'resume' | 'retry' | 'cancel' | 'remove',
  body: components['schemas']['OnboardingSessionCommand'],
  key: string,
  signal?: AbortSignal,
) {
  const options = { params: { path: { sessionID }, header: { 'Idempotency-Key': key } }, body, signal };
  const client = createApiClient();
  if (action === 'resume') return result(client.POST('/api/v1/onboarding/sessions/{sessionID}/resume', options));
  if (action === 'retry') return result(client.POST('/api/v1/onboarding/sessions/{sessionID}/retry', options));
  if (action === 'remove') return result(client.POST('/api/v1/onboarding/sessions/{sessionID}/remove', options));
  return result(client.POST('/api/v1/onboarding/sessions/{sessionID}/cancel', options));
}
export function getOnboardingSnapshots(
  shopId: string,
  sessionID: string,
  scopeID: string,
  after: string | undefined,
  signal?: AbortSignal,
) {
  return result(
    createApiClient().GET('/api/v1/onboarding/sessions/{sessionID}/sources/{scopeID}/snapshots', {
      params: { path: { sessionID, scopeID }, query: { shop_id: shopId, limit: 100, ...(after ? { after } : {}) } },
      signal,
      cache: 'no-store',
    }),
  );
}
export function retryOnboardingSource(
  sessionID: string,
  scopeID: string,
  body: components['schemas']['OnboardingSessionCommand'],
  key: string,
  signal?: AbortSignal,
) {
  return result(
    createApiClient().POST('/api/v1/onboarding/sessions/{sessionID}/sources/{scopeID}/retry', {
      params: { path: { sessionID, scopeID }, header: { 'Idempotency-Key': key } },
      body,
      signal,
    }),
  );
}
export function listReviewCandidates(
  sessionID: string,
  query: NonNullable<operations['listOnboardingReviewCandidates']['parameters']['query']>,
  signal?: AbortSignal,
) {
  return result(
    createApiClient().GET('/api/v1/onboarding/sessions/{sessionID}/review/candidates', {
      params: { path: { sessionID }, query },
      signal,
      cache: 'no-store',
    }),
  );
}
export function buildReviewCandidates(
  sessionID: string,
  body: components['schemas']['OnboardingReviewBuildInput'],
  key: string,
  signal?: AbortSignal,
) {
  return result(
    createApiClient().POST('/api/v1/onboarding/sessions/{sessionID}/review/candidates/build', {
      params: { path: { sessionID }, header: { 'Idempotency-Key': key } },
      body,
      signal,
    }),
  );
}
export function listReviewDecisions(sessionID: string, shopId: string, after?: string, signal?: AbortSignal) {
  return result(
    createApiClient().GET('/api/v1/onboarding/sessions/{sessionID}/review/decisions', {
      params: { path: { sessionID }, query: { shop_id: shopId, limit: 100, ...(after ? { after } : {}) } },
      signal,
      cache: 'no-store',
    }),
  );
}
export function saveReviewDecision(
  sessionID: string,
  body: components['schemas']['OnboardingReviewDecisionInput'],
  key: string,
  signal?: AbortSignal,
) {
  return result(
    createApiClient().POST('/api/v1/onboarding/sessions/{sessionID}/review/decisions', {
      params: { path: { sessionID }, header: { 'Idempotency-Key': key } },
      body,
      signal,
    }),
  );
}
export function previewReviewDecisions(
  sessionID: string,
  body: components['schemas']['OnboardingReviewPreviewInput'],
  key: string,
  signal?: AbortSignal,
) {
  return result(
    createApiClient().POST('/api/v1/onboarding/sessions/{sessionID}/review/preview', {
      params: { path: { sessionID }, header: { 'Idempotency-Key': key } },
      body,
      signal,
    }),
  );
}
export function approveReviewDecisions(
  sessionID: string,
  body: components['schemas']['OnboardingReviewApproveInput'],
  key: string,
  signal?: AbortSignal,
) {
  return result(
    createApiClient().POST('/api/v1/onboarding/sessions/{sessionID}/review/approve', {
      params: { path: { sessionID }, header: { 'Idempotency-Key': key } },
      body,
      signal,
    }),
  );
}

export function checkRelatedOrders(sessionID: string, body: components['schemas']['RelatedOrderInput'], key: string, signal?: AbortSignal) {
  return result(createApiClient().POST('/api/v1/onboarding/sessions/{sessionID}/related-orders/check', {
    body, params: {path: {sessionID},header: {'Idempotency-Key':key}}, signal,
  }));
}

export function controlGrouping(sessionID:string,body:NonNullable<operations['controlOnboardingGrouping']['requestBody']>['content']['application/json'],key:string,signal:AbortSignal){
 return result(createApiClient().POST('/api/v1/onboarding/sessions/{sessionID}/review/grouping',{params:{path:{sessionID},header:{'Idempotency-Key':key}},body,signal}))
}

export function listProductGroups(sessionID:string,query:operations['listOnboardingProductGroups']['parameters']['query'],signal:AbortSignal){
 return result(createApiClient().GET('/api/v1/onboarding/sessions/{sessionID}/review/product-groups',{params:{path:{sessionID},query},signal,cache:'no-store'}))
}
