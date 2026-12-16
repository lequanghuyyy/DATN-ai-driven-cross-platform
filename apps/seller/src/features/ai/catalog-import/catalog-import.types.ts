/** UI projections; the HTTP adapter uses generated OnboardingCatalog* schemas. */
export interface CatalogScope {
  shopId: string;
  sessionId: string;
  sessionRevision: string;
  reviewRevision: string;
}
export interface CatalogContext extends CatalogScope {
  canManage: boolean;
  ready: boolean;
  stale: boolean;
  loading: boolean;
  error: boolean;
}
export interface ApprovedCatalogDecision {
  id: string;
  title: string;
  variants?: number;
  channels?: string;
}
export interface CatalogVariant {
  sku: string;
  color: string;
  size: string;
  price: string | null;
  barcode: string | null;
  metadata: Record<string, string>;
}
export interface CatalogChange {
  priceSourceId?: string;
  metadataSourceId: string;
  coreFingerprint: string;
  sourceImageCount: number;
  existingCore: Record<string, string> | null;
  decisionId: string;
  choiceIndex: number;
  action: string;
  familyKey: string;
  productId: string;
  variantId: string;
  product: null | {
    name: string;
    masterSku: string;
    metadata: Record<string, string>;
    variants: CatalogVariant[];
  };
  links: {
    snapshotId: string;
    channelId: string;
    platform: string;
    accountIdentity: string;
    generation: string;
    productId: string;
    variantId: string;
    sku: string;
    fingerprint: string;
    listingId: string;
    active: boolean;
    sourceMetadata: Record<string, string>;
    reasons: string[];
  }[];
  blocked: boolean;
  reasons: string[];
}
export interface CatalogPlan extends CatalogScope {
  id: string;
  digest: string;
  decisionIds: string[];
  changes: CatalogChange[];
  expiresAt: string;
  repeated: boolean;
}
export interface CatalogResult extends CatalogScope {
  committedReviewRevision: string;
  previewId: string;
  digest: string;
  decisionIds: string[];
  changes: CatalogChange[];
  catalogOnly: boolean;
  repeated: boolean;
}
export interface CatalogImportPort {
  history(scope: CatalogScope, after: string | null, signal: AbortSignal): Promise<CatalogCheckpointPage>;
  preview(scope: CatalogScope, decisionIds: string[], key: string, signal: AbortSignal): Promise<CatalogPlan>;
  commit(scope: CatalogScope, plan: CatalogPlan, key: string, signal: AbortSignal): Promise<CatalogResult>;
}
export interface CatalogCheckpoint {
  previewId: string;
  digest: string;
  reviewRevision: string;
  decisionIds: string[];
  completedDecisionIds: string[];
  changes: CatalogChange[];
  committedAt: string;
}
export interface CatalogCheckpointPage extends CatalogScope {
  items: CatalogCheckpoint[];
  nextAfter: string | null;
}
export class CatalogImportError extends Error {
  constructor(
    public readonly code: 'permission' | 'stale' | 'conflict' | 'unavailable' | 'uncertain' | 'disabled',
    public readonly decisionIds: string[] = [],
    public readonly reason = '',
  ) {
    super(code);
  }
}
