import type {
  CatalogChange,
  CatalogContext,
  CatalogPlan,
  CatalogResult,
  CatalogScope,
} from './catalog-import.types';

export const sameIds = (a: string[], b: string[]) =>
  a.length > 0 &&
  a.length === b.length &&
  new Set(a).size === a.length &&
  new Set(b).size === b.length &&
  a.every((id) => b.includes(id));
export function scopeKey(scope: CatalogScope) {
  return JSON.stringify([scope.shopId, scope.sessionId, scope.sessionRevision, scope.reviewRevision]);
}
export function canImport(context: CatalogContext) {
  return (
    context.canManage &&
    context.ready &&
    !context.stale &&
    !context.loading &&
    !context.error &&
    Boolean(context.shopId && context.sessionId) &&
    /^[1-9][0-9]{0,19}$/.test(context.sessionRevision) &&
    /^[1-9][0-9]{0,19}$/.test(context.reviewRevision)
  );
}
export function validPlan(plan: CatalogPlan, scope: CatalogScope, selected: string[], now = Date.now()) {
  return (
    scopeKey(plan) === scopeKey(scope) &&
    sameIds(plan.decisionIds, selected) &&
    Boolean(plan.id && plan.digest) &&
    Number.isFinite(Date.parse(plan.expiresAt)) &&
    Date.parse(plan.expiresAt) > now &&
    plan.changes.length > 0 &&
    plan.decisionIds.every((id) => plan.changes.some((change) => change.decisionId === id)) &&
    plan.changes.every(
      (change) =>
        plan.decisionIds.includes(change.decisionId) &&
        Number.isInteger(change.choiceIndex) &&
        change.choiceIndex >= 0 &&
        (!change.priceSourceId || (change.action === 'create' &&
          change.links.some(link => link.snapshotId === change.priceSourceId))) &&
        change.links.every((link) =>
          Boolean(
            link.snapshotId && link.channelId && link.accountIdentity && link.generation && link.fingerprint,
          ),
        ),
    ) &&
    new Set(plan.changes.map((change) => `${change.decisionId}:${change.choiceIndex}`)).size ===
      plan.changes.length
  );
}
export function executablePlan(plan: CatalogPlan) {
  return plan.changes.every(
    (change) =>
      !change.blocked &&
      change.links.every(
        (link) =>
          !link.active || Boolean(link.listingId && link.reasons.includes('EXISTING_MAPPING_PRESERVED')),
      ),
  );
}
function sameMetadata(first: Record<string, string>, second: Record<string, string>) {
  const keys = Object.keys(first);
  return (
    keys.length === Object.keys(second).length &&
    keys.every((key) => Object.prototype.hasOwnProperty.call(second, key) && first[key] === second[key])
  );
}
function sameProduct(first: CatalogChange['product'], second: CatalogChange['product']) {
  if (first === null || second === null) return first === second;
  const variants = new Map(first.variants.map((variant) => [variant.sku, variant]));
  return (
    first.name === second.name &&
    first.masterSku === second.masterSku &&
    sameMetadata(first.metadata, second.metadata) &&
    first.variants.length === second.variants.length &&
    variants.size === first.variants.length &&
    new Set(second.variants.map((variant) => variant.sku)).size === second.variants.length &&
    second.variants.every((variant) => {
      const before = variants.get(variant.sku);
      return (
        before &&
        before.color === variant.color &&
        before.size === variant.size &&
        before.price === variant.price &&
        before.barcode === variant.barcode &&
        sameMetadata(before.metadata, variant.metadata)
      );
    })
  );
}
type CatalogLink = CatalogChange['links'][number];
function nativeIdentity(link: CatalogLink) {
  return JSON.stringify([
    link.platform,
    link.channelId,
    link.accountIdentity,
    link.productId,
    link.variantId,
  ]);
}
function sameLinks(before: CatalogLink[], received: CatalogLink[]) {
  const originals = new Map(before.map((link) => [nativeIdentity(link), link]));
  if (
    before.length !== received.length ||
    originals.size !== before.length ||
    new Set(received.map(nativeIdentity)).size !== received.length
  )
    return false;
  return received.every((link) => {
    const original = originals.get(nativeIdentity(link));
    return (
      original &&
      Boolean(link.listingId) &&
      original.active === link.active &&
      (!original.listingId || original.listingId === link.listingId) &&
      original.snapshotId === link.snapshotId &&
      original.generation === link.generation &&
      original.sku === link.sku &&
      original.fingerprint === link.fingerprint &&
      sameMetadata(original.sourceMetadata, link.sourceMetadata)
    );
  });
}
export function validResult(result: CatalogResult, plan: CatalogPlan) {
  return (
    scopeKey(result) === scopeKey(plan) &&
    result.previewId === plan.id &&
    result.digest === plan.digest &&
    /^[1-9][0-9]{0,19}$/.test(result.committedReviewRevision) &&
    BigInt(result.committedReviewRevision) > BigInt(plan.reviewRevision) &&
    result.catalogOnly === true &&
    sameIds(result.decisionIds, plan.decisionIds) &&
    sameIds(
      result.changes.map((change) => `${change.decisionId}:${change.choiceIndex}`),
      plan.changes.map((change) => `${change.decisionId}:${change.choiceIndex}`),
    ) &&
    result.changes.every((change) => {
      const original = plan.changes.find(
        (row) => row.decisionId === change.decisionId && row.choiceIndex === change.choiceIndex,
      );
      return (
        original &&
        !change.blocked &&
        (change.action === 'skip' || Boolean(change.productId && change.variantId)) &&
        change.action === original.action &&
        change.familyKey === original.familyKey &&
        sameProduct(original.product, change.product) &&
        change.metadataSourceId === original.metadataSourceId &&
        change.priceSourceId === original.priceSourceId &&
        JSON.stringify(change.existingCore) === JSON.stringify(original.existingCore) &&
        (!original.coreFingerprint || change.coreFingerprint === original.coreFingerprint) &&
        (!original.productId || original.productId === change.productId) &&
        (!original.variantId || original.variantId === change.variantId) &&
        sameLinks(original.links, change.links)
      );
    })
  );
}
