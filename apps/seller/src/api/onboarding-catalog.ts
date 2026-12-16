import type { components } from './generated/openapi';
import { createApiClient } from './client';
import { ApiRequestError, parseApiError } from '../core/api-error';

async function result<T>(request: Promise<{ data?: T; error?: unknown; response: Response }>) {
  const { data, error, response } = await request;
  if (!response.ok) {
    // Catalog conflicts intentionally carry affected decision IDs instead of request_id.
    if (response.status === 409 && error && typeof error === 'object' && 'error' in error) {
      const problem = (error as components['schemas']['OnboardingCatalogProblem']).error;
      if (
        typeof problem?.code === 'string' &&
        Array.isArray(problem.decision_ids) &&
        problem.decision_ids.every((id) => typeof id === 'string')
      ) {
        throw new ApiRequestError(
          {
            code: problem.code,
            message: problem.message,
            request_id: '',
            details: { decision_ids: problem.decision_ids },
          },
          409,
        );
      }
    }
    let parsed = {
      code: 'CATALOG_REQUEST_FAILED',
      message: 'Không thể thực hiện yêu cầu nhập danh mục.',
      request_id: '',
    };
    try {
      parsed = parseApiError(error);
    } catch {
      /* Feature-off routes may return plain 404. */
    }
    throw new ApiRequestError(parsed, response.status);
  }
  if (data === undefined)
    throw new ApiRequestError(
      {
        code: 'CATALOG_RESPONSE_INVALID',
        message: 'Chưa nhận được kết quả danh mục hợp lệ.',
        request_id: '',
      },
      response.status,
    );
  return data;
}
export function previewOnboardingCatalog(
  sessionID: string,
  body: components['schemas']['OnboardingCatalogPreviewInput'],
  key: string,
  signal: AbortSignal,
) {
  return result(
    createApiClient().POST('/api/v1/onboarding/sessions/{sessionID}/catalog/preview', {
      params: { path: { sessionID }, header: { 'Idempotency-Key': key } },
      body,
      signal,
    }),
  );
}
export function commitOnboardingCatalog(
  sessionID: string,
  body: components['schemas']['OnboardingCatalogCommitInput'],
  key: string,
  signal: AbortSignal,
) {
  return result(
    createApiClient().POST('/api/v1/onboarding/sessions/{sessionID}/catalog/commit', {
      params: { path: { sessionID }, header: { 'Idempotency-Key': key } },
      body,
      signal,
    }),
  );
}
export function listOnboardingCatalogBatches(
  sessionID: string,
  shopId: string,
  after: string | null,
  signal: AbortSignal,
) {
  return result(
    createApiClient().GET('/api/v1/onboarding/sessions/{sessionID}/catalog/batches', {
      params: { path: { sessionID }, query: { shop_id: shopId, limit: 100, ...(after ? { after } : {}) } },
      signal,
      cache: 'no-store',
    }),
  );
}
