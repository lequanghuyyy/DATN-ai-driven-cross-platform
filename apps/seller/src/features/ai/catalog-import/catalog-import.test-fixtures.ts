import type {
  CatalogChange,
  CatalogContext,
  CatalogImportPort,
  CatalogPlan,
  CatalogResult,
  CatalogScope,
} from './catalog-import.types';

// Authored test-only data. Never imported by production entry points.
export const catalogContext: CatalogContext = {
  shopId: 'catalog-test-shop',
  sessionId: 'catalog-test-session',
  sessionRevision: '9007199254740993',
  reviewRevision: '7',
  canManage: true,
  ready: true,
  stale: false,
  loading: false,
  error: false,
};
export const catalogDecisions = [
  { id: 'catalog-decision-1', title: 'Áo navy · size M' },
  { id: 'catalog-decision-2', title: 'Áo đen · size L' },
];
export function catalogChange(decisionId = catalogDecisions[0]!.id): CatalogChange {
  return {
    metadataSourceId: 'test-metadata-source',
    coreFingerprint: '',
    sourceImageCount: 1,
    existingCore: null,
    decisionId,
    choiceIndex: 0,
    action: 'create',
    familyKey: 'test-family',
    productId: '',
    variantId: '',
    blocked: false,
    reasons: [],
    product: {
      name: 'Áo navy đã xác nhận',
      masterSku: 'INTERNAL-SHIRT',
      metadata: {
        'Thương hiệu': 'Octo test',
        'Mô tả': 'Metadata nội bộ đã chọn',
        'Tiền tệ': 'VND',
      },
      variants: [
        {
          sku: 'INTERNAL-NAVY-M',
          color: 'Navy',
          size: 'M',
          price: '250000 VND',
          barcode: null,
          metadata: { 'Hệ size': 'INT' },
        },
      ],
    },
    links: ['shopify', 'woocommerce', 'lazada', 'tiki'].map((platform, index) => ({
      snapshotId: `snapshot-test-${index}`,
      channelId: `channel-test-${index}`,
      platform,
      accountIdentity: `seller-test-${index}`,
      generation: '3',
      productId: `900719925474099300${index}`,
      variantId: `900719925474099400${index}`,
      sku: `NATIVE-${index}`,
      fingerprint: `test-fingerprint-${index}`,
      listingId: '',
      active: false,
      sourceMetadata: {},
      reasons: index === 3 ? ['Chưa đủ chứng cứ kho để kích hoạt; chỉ lưu liên kết danh mục.'] : [],
    })),
  };
}
export function catalogPlan(
  scope: CatalogScope = catalogContext,
  ids = [catalogDecisions[0]!.id],
): CatalogPlan {
  return {
    ...scope,
    id: 'preview-test-17',
    digest: 'test-catalog-digest-17',
    decisionIds: [...ids],
    changes: ids.map((id) => catalogChange(id)),
    expiresAt: new Date(Date.now() + 120000).toISOString(),
    repeated: false,
  };
}
export function catalogResult(plan: CatalogPlan): CatalogResult {
  return {
    ...plan,
    committedReviewRevision: String(BigInt(plan.reviewRevision) + 1n),
    previewId: plan.id,
    catalogOnly: true,
    changes: plan.changes.map((change) => ({
      ...structuredClone(change),
      productId: 'core-product-test',
      variantId: 'core-variant-test',
      links: change.links.map((link, index) => ({
        ...link,
        listingId: `core-listing-test-${index}`,
      })),
    })),
  };
}
export function catalogTestPort(): CatalogImportPort {
  return {
    history: async (scope) => ({ ...scope, items: [], nextAfter: null }),
    preview: async (scope, ids) => catalogPlan(scope, ids),
    commit: async (_scope, plan) => catalogResult(plan),
  };
}
