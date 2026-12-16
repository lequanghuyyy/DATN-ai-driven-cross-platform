import type { components } from '../../../api/generated/openapi';
import { getOnboardingSession, listOnboardingShops, listReviewDecisions } from '../../../api/onboarding';
import {
  commitOnboardingCatalog,
  listOnboardingCatalogBatches,
  previewOnboardingCatalog,
} from '../../../api/onboarding-catalog';
import { ApiRequestError } from '../../../core/api-error';
import {
  CatalogImportError,
  type CatalogChange,
  type CatalogImportPort,
  type CatalogPlan,
  type CatalogScope,
} from './catalog-import.types';
import { executablePlan, sameIds, scopeKey, validPlan, validResult } from './catalog-import.guards';

type WirePlan = components['schemas']['OnboardingCatalogPreview'];
function changes(rows: components['schemas']['OnboardingCatalogChange'][]): CatalogChange[] {
  return rows.map((row) => {
    if (row.existing_core?.price_minor != null && !Number.isSafeInteger(row.existing_core.price_minor))
      throw new CatalogImportError('stale');
    if (
      row.create?.variants.some(
        (variant) => variant.price_minor !== undefined && !Number.isSafeInteger(variant.price_minor),
      )
    )
      throw new CatalogImportError('stale');
    const parent = row.create;
    const product = parent
      ? {
          name: parent.name,
          masterSku: parent.master_sku,
          metadata: Object.fromEntries(
            Object.entries(parent)
              .filter(([key]) => !['name', 'master_sku', 'variants'].includes(key))
              .map(([key, value]) => [
                key,
                typeof value === 'object' ? JSON.stringify(value) : String(value),
              ]),
          ),
          variants: parent.variants.map((variant) => ({
            sku: variant.sku,
            color: variant.color,
            size: variant.size,
            price: variant.price_minor === undefined ? null : `${variant.price_minor} ${parent.currency}`,
            barcode: variant.barcode ?? null,
            metadata: Object.fromEntries(
              Object.entries(variant)
                .filter(([key]) => !['sku', 'color', 'size', 'price_minor', 'barcode'].includes(key))
                .map(([key, value]) => [
                  key,
                  typeof value === 'object' ? JSON.stringify(value) : String(value),
                ]),
            ),
          })),
        }
      : null;
    return {
      metadataSourceId: row.metadata_source_id,
      ...(row.price_source_id ? { priceSourceId: row.price_source_id } : {}),
      coreFingerprint: row.core_fingerprint,
      sourceImageCount: row.source_image_urls.length,
      existingCore: row.existing_core
        ? {
            'Tên sản phẩm': row.existing_core.name,
            'SKU Core': row.existing_core.sku,
            'SKU cha': row.existing_core.master_sku,
            Màu: row.existing_core.color,
            Size: row.existing_core.size,
            'Thương hiệu': row.existing_core.brand,
            'Mô tả': row.existing_core.description,
            Giá:
              row.existing_core.price_minor === null
                ? 'Chưa có'
                : `${row.existing_core.price_minor} ${row.existing_core.currency}`,
            Barcode: row.existing_core.barcode ?? 'Chưa có',
          }
        : null,
      decisionId: row.decision_id,
      choiceIndex: row.choice_index,
      action: row.action,
      familyKey: row.family_key,
      productId: row.product_id,
      variantId: row.variant_id,
      product,
      blocked: row.blocked,
      reasons: row.reason_codes,
      links: row.links.map((link) => ({
        snapshotId: link.snapshot_id,
        channelId: link.channel_id,
        platform: link.platform,
        accountIdentity: link.account_identity,
        generation: link.generation,
        productId: link.external_product_id,
        variantId: link.external_variant_id,
        sku: link.external_sku,
        fingerprint: link.fingerprint,
        listingId: link.listing_id,
        active: link.active,
        sourceMetadata: Object.fromEntries(
          Object.entries(link.source_metadata ?? {})
            .filter(
              ([key]) =>
                !/(token|secret|password|credential|fingerprint|authorization|cookie|(^|_)sid$|api_key|signature)/i.test(
                  key,
                ),
            )
            .sort(([a], [b]) => a.localeCompare(b)),
        ),
        reasons: link.reason_codes,
      })),
    };
  });
}
function input(scope: CatalogScope, ids: string[]) {
  return {
    shop_id: scope.shopId,
    session_revision: scope.sessionRevision,
    review_revision: scope.reviewRevision,
    decision_ids: [...ids],
  };
}
async function permission(scope: CatalogScope, signal: AbortSignal, write = true) {
  const directory = await listOnboardingShops(signal);
  if (!directory.shops.some((shop) => shop.shop_id === scope.shopId && (!write || shop.can_manage === true)))
    throw new CatalogImportError('permission');
}
function fail(cause: unknown, commit = false): never {
  if (cause instanceof CatalogImportError) throw cause;
  if (cause instanceof ApiRequestError) {
    if (cause.status === 401 || cause.status === 403) throw new CatalogImportError('permission');
    if (cause.status === 404) throw new CatalogImportError('disabled');
    const ids = Array.isArray(cause.details?.decision_ids)
      ? cause.details.decision_ids.filter((id): id is string => typeof id === 'string')
      : [];
    if (cause.status === 409)
      throw new CatalogImportError(
        /STALE|SOURCE_CHANGED|REVIEW_REQUIRED/.test(cause.code) ? 'stale' : 'conflict',
        ids,
        cause.code,
      );
  }
  throw new CatalogImportError(commit ? 'uncertain' : 'unavailable');
}
export function createCatalogImportPort(): CatalogImportPort {
  const previews = new Map<string, { wire: WirePlan; view: CatalogPlan }>();
  return {
    async history(scope, after, signal) {
      try {
        await permission(scope, signal, false);
        const session = await getOnboardingSession(scope.shopId, scope.sessionId, signal);
        if (
          session.id !== scope.sessionId ||
          session.shop_id !== scope.shopId ||
          session.revision !== scope.sessionRevision
        )
          throw new CatalogImportError('stale');
        const page = await listOnboardingCatalogBatches(scope.sessionId, scope.shopId, after, signal);
        if (page.session_revision !== scope.sessionRevision || page.review_revision !== scope.reviewRevision)
          throw new CatalogImportError('stale');
        const items = page.items.map((row) => {
          const receipt = row.receipt;
          if (
            !receipt.catalog_only ||
            !receipt.preview_id ||
            !receipt.digest ||
            !/^[1-9][0-9]{0,19}$/.test(receipt.review_revision) ||
            BigInt(receipt.review_revision) > BigInt(scope.reviewRevision) ||
            !Number.isFinite(Date.parse(row.committed_at)) ||
            !receipt.changes.length
          )
            throw new CatalogImportError('stale');
          const decisionIds = [...new Set(receipt.changes.map((change) => change.decision_id))];
          return {
            previewId: receipt.preview_id,
            digest: receipt.digest,
            reviewRevision: receipt.review_revision,
            decisionIds,
            completedDecisionIds: decisionIds.filter((id) =>
              receipt.changes
                .filter((change) => change.decision_id === id)
                .every((change) => !change.blocked),
            ),
            changes: changes(receipt.changes),
            committedAt: row.committed_at,
          };
        });
        return { ...scope, items, nextAfter: page.next_after ?? null };
      } catch (cause) {
        return fail(cause);
      }
    },
    async preview(scope, ids, key, signal) {
      try {
        if (!ids.length || ids.length > 32 || new Set(ids).size !== ids.length)
          throw new CatalogImportError('stale');
        await permission(scope, signal);
        const session = await getOnboardingSession(scope.shopId, scope.sessionId, signal);
        if (
          session.id !== scope.sessionId ||
          session.shop_id !== scope.shopId ||
          session.revision !== scope.sessionRevision ||
          session.status !== 'REVIEW_READY'
        )
          throw new CatalogImportError('stale');
        let after: string | undefined;
        const approved = new Set<string>();
        const cursors = new Set<string>();
        for (let index = 0; index < 100; index += 1) {
          const page = await listReviewDecisions(scope.sessionId, scope.shopId, after, signal);
          if (
            page.session_revision !== scope.sessionRevision ||
            page.review_revision !== scope.reviewRevision
          )
            throw new CatalogImportError('stale');
          page.items.filter((row) => row.status === 'APPROVED').forEach((row) => approved.add(row.id));
          if (ids.every((id) => approved.has(id))) break;
          if (!page.next_after || cursors.has(page.next_after)) throw new CatalogImportError('stale');
          cursors.add(page.next_after);
          after = page.next_after;
        }
        if (!ids.every((id) => approved.has(id))) throw new CatalogImportError('stale');
        const wire = await previewOnboardingCatalog(scope.sessionId, input(scope, ids), key, signal);
        const view: CatalogPlan = {
          ...scope,
          id: wire.id,
          digest: wire.digest,
          sessionRevision: wire.session_revision,
          reviewRevision: wire.review_revision,
          decisionIds: [...wire.decision_ids],
          changes: changes(wire.changes),
          expiresAt: wire.expires_at,
          repeated: wire.repeated,
        };
        if (!validPlan(view, scope, ids)) throw new CatalogImportError('stale');
        previews.set(`${scopeKey(scope)}:${wire.id}`, {
          wire: structuredClone(wire),
          view: structuredClone(view),
        });
        return view;
      } catch (cause) {
        return fail(cause);
      }
    },
    async commit(scope, plan, key, signal) {
      try {
        const stored = previews.get(`${scopeKey(scope)}:${plan.id}`);
        if (
          !stored ||
          JSON.stringify(stored.view) !== JSON.stringify(plan) ||
          !validPlan(plan, scope, stored.wire.decision_ids) ||
          !executablePlan(plan)
        )
          throw new CatalogImportError('stale');
        await permission(scope, signal);
        // Do not reject a bumped review epoch before replay: a lost successful response
        // must be recoverable using exactly the original payload and idempotency key.
        const wire = await commitOnboardingCatalog(
          scope.sessionId,
          {
            ...input(scope, stored.wire.decision_ids),
            preview_id: stored.wire.id,
            digest: stored.wire.digest,
            confirm_catalog_only: true,
          },
          key,
          signal,
        );
        const result = {
          ...scope,
          committedReviewRevision: wire.review_revision,
          previewId: wire.preview_id,
          digest: wire.digest,
          decisionIds: [...new Set(wire.changes.map((row) => row.decision_id))],
          changes: changes(wire.changes),
          catalogOnly: wire.catalog_only,
          repeated: wire.repeated,
        };
        if (!sameIds(result.decisionIds, plan.decisionIds) || !validResult(result, plan))
          throw new CatalogImportError('uncertain');
        return result;
      } catch (cause) {
        return fail(cause, true);
      }
    },
  };
}
export const catalogImportPort = createCatalogImportPort();
