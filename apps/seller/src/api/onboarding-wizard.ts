import { ApiRequestError } from '../core/api-error';
import type { components } from './generated/openapi';
import { createApiClient } from './client';
import { unifiedResult as result } from './unified-orders';
import { getOnboardingSession, listOnboardingShops } from './onboarding';

import { listUnifiedOrders } from './unified-orders';
export type Schema = components['schemas'];
export const wizardApi = {
  async load(shop: string, session: string, signal: AbortSignal) {
    const [current, shops] = await Promise.all([
      getOnboardingSession(shop, session, signal),
      listOnboardingShops(signal),
    ]);
    if (current.id !== session || current.shop_id !== shop) throw new Error('Sai phạm vi');
    let canManage = shops.shops.find((item) => item.shop_id === shop)?.can_manage === true;
    async function pages<T>(
      read: (
        after?: string,
        asOf?: string,
        directoryRevision?: string,
      ) => Promise<{
        session_id: string;
        session_revision: string;
        as_of: string;
        items: T[];
        next_after: string;
        directory_revision?: string;
      }>,
      id: (item: T) => string,
      inventoryToken = false,
    ) {
      for (let attempt = 0; attempt < 2; attempt++) {
        const items: T[] = [],
          seen = new Set<string>(),
          ids = new Set<string>();
        let after: string | undefined, asOf: string | undefined, token: string | undefined;
        try {
          do {
            const page = await read(after, asOf, token);
            if (
              page.session_id !== session ||
              page.session_revision !== current.revision ||
              !page.as_of ||
              (asOf && page.as_of !== asOf)
            )
              throw new Error('Discovery sai phiên/revision/mốc đọc');
            if (inventoryToken) {
              if (!page.directory_revision) throw new Error('Thiếu directory revision');
              if (token && token !== page.directory_revision)
                throw new ApiRequestError(
                  { code: 'DIRECTORY_CHANGED', message: 'Danh sách thay đổi', request_id: '' },
                  409,
                );
              token = page.directory_revision;
            }
            asOf = page.as_of;
            for (const item of page.items) {
              if (ids.has(id(item))) throw new Error('Discovery trùng ID');
              ids.add(id(item));
              items.push(item);
            }
            after = page.next_after || undefined;
            if (after) {
              if (seen.has(after) || seen.size >= 200)
                throw new Error('Discovery cursor lặp/vượt giới hạn');
              seen.add(after);
            }
          } while (after);
          return items;
        } catch (e) {
          // Only restart read discovery. These arrays/tokens never survive a 409.
          if (!(
            inventoryToken &&
            attempt === 0 &&
            e instanceof ApiRequestError &&
            e.status === 409
          ))
            throw e;
        }
      }
      throw new Error('Discovery liên tục thay đổi; đọc lại thủ công');
    }
    let inventory: Schema['InventoryVariant'][] = [];
    try {
      inventory = canManage
        ? await pages(
            (after, as_of, directory_revision) =>
              result(
                createApiClient().GET('/api/v1/onboarding/sessions/{sessionID}/inventory', {
                  params: {
                    path: { sessionID: session },
                    query: { shop_id: shop, limit: 50, after, as_of, directory_revision },
                  },
                  signal,
                  cache: 'no-store',
                }),
              ),
            (i) => i.variant_id,
            true,
          )
        : [];
    } catch (e) {
      if (e instanceof ApiRequestError && e.status === 403) {
        canManage = false;
      } else throw e;
    }
    const checkpoints: Schema['SessionCheckpoint'][] = [];
    for (const kind of (canManage ? ['backfill', 'preview', 'execution'] : ['backfill']) as (
      'backfill' | 'preview' | 'execution'
    )[]) {
      const list = await pages(
        (after, as_of) =>
          result(
            createApiClient().GET('/api/v1/onboarding/sessions/{sessionID}/checkpoints', {
              params: {
                path: { sessionID: session },
                query: { shop_id: shop, kind, limit: 50, after, as_of },
              },
              signal,
              cache: 'no-store',
            }),
          ),
        (i) => i.id,
      );
      if (list.some((i) => i.kind !== kind || i.session_id !== session || !i.requires_detail_read))
        throw new Error('Checkpoint sai phạm vi/loại');
      checkpoints.push(...list);
    }
    const orders = await listUnifiedOrders(
      { shop_id: shop, session_id: session, limit: 1 },
      signal,
    );
    return {
      current,
      canManage,
      inventory,
      checkpoints,
      summary: orders.summary,
    };
  },
  backfill(
    sessionID: string,
    body: Schema['HistoricalBackfillInput'],
    key: string,
    signal: AbortSignal,
  ) {
    return result(
      createApiClient().POST('/api/v1/onboarding/sessions/{sessionID}/orders/backfill', {
        params: { path: { sessionID }, header: { 'Idempotency-Key': key } },
        body,
        signal,
      }),
    );
  },
  history(
    sessionID: string,
    jobID: string,
    shop: string,
    after: string | undefined,
    signal: AbortSignal,
  ) {
    return result(
      createApiClient().GET('/api/v1/onboarding/sessions/{sessionID}/orders/backfills/{jobID}', {
        params: {
          path: { sessionID, jobID },
          query: { shop_id: shop, limit: 50, ...(after ? { after } : {}) },
        },
        signal,
        cache: 'no-store',
      }),
    );
  },
  resumeHistory(
    sessionID: string,
    jobID: string,
    body: Schema['HistoricalResumeInput'],
    signal: AbortSignal,
  ) {
    return result(
      createApiClient().POST(
        '/api/v1/onboarding/sessions/{sessionID}/orders/backfills/{jobID}/resume',
        { params: { path: { sessionID, jobID } }, body, signal },
      ),
    );
  },
  preview(sessionID: string, body: Schema['CutoverInput'], key: string, signal: AbortSignal) {
    return result(
      createApiClient().POST('/api/v1/onboarding/sessions/{sessionID}/cutover/preview', {
        params: { path: { sessionID }, header: { 'Idempotency-Key': key } },
        body,
        signal,
      }),
    );
  },
  readPreview(sessionID: string, previewID: string, shop: string, signal: AbortSignal) {
    return result(
      createApiClient().GET(
        '/api/v1/onboarding/sessions/{sessionID}/cutover/previews/{previewID}',
        {
          params: { path: { sessionID, previewID }, query: { shop_id: shop } },
          signal,
          cache: 'no-store',
        },
      ),
    );
  },
  confirm(
    sessionID: string,
    body: Schema['HandoffConfirmInput'],
    key: string,
    signal: AbortSignal,
  ) {
    return result(
      createApiClient().POST('/api/v1/onboarding/sessions/{sessionID}/cutover/confirm', {
        params: { path: { sessionID }, header: { 'Idempotency-Key': key } },
        body,
        signal,
      }),
    );
  },
  execution(sessionID: string, executionID: string, shop: string, signal: AbortSignal) {
    return result(
      createApiClient().GET(
        '/api/v1/onboarding/sessions/{sessionID}/cutover/executions/{executionID}',
        {
          params: { path: { sessionID, executionID }, query: { shop_id: shop } },
          signal,
          cache: 'no-store',
        },
      ),
    );
  },
  resume(
    sessionID: string,
    executionID: string,
    body: Schema['HandoffResumeInput'],
    signal: AbortSignal,
  ) {
    return result(
      createApiClient().POST(
        '/api/v1/onboarding/sessions/{sessionID}/cutover/executions/{executionID}/resume',
        { params: { path: { sessionID, executionID } }, body, signal },
      ),
    );
  },
};
export type WizardApi = typeof wizardApi;
