import type { components } from '../../../api/generated/openapi';
import type { ProductLine } from '../ProductSheet';

/** UI view models. HTTP payloads use generated AI03-15 types.
 * No endpoint, credential, raw image URL or business writer belongs in this module. */
export type Platform = 'shopify' | 'woocommerce' | 'lazada' | 'tiki';
export type ReviewStatus = 'suggested' | 'possible' | 'linked' | 'approved' | 'review' | 'conflict' | 'no_match' | 'skipped';
export type SessionStatus = 'CREATED' | 'SCANNING' | 'PAUSED' | 'BLOCKED' | 'REVIEW_READY' | 'CANCELLED';
export interface Source {
  id: string;
  channelId: string;
  name: string;
  seller: string;
  platform: Platform;
  environment: string;
  canRead: boolean;
  reason: string | null;
}
export interface Shop {
  id: string;
  name: string;
  canRead: boolean;
  canManage: boolean;
  sources: Source[];
}
export interface SourceProgress {
  /** Session-specific scope ID; different from the reusable source/connection key. */
  scopeId: string;
  sourceId: string;
  sourceLabel?: string;
  pages: string;
  listings: string;
  status: string;
  complete: boolean;
  ordersComplete?: boolean;
  ordersReady?: boolean;
  readAt: string | null;
  reasons: string[];
  canRetry: boolean;
}
export interface ReviewSession {
  channelIds?: string[];
  id: string;
  shopId: string;
  revision: string;
  reviewRevision?: string;
  status: SessionStatus;
  updatedAt: string;
  ordersFrom: string;
  ordersTo: string;
  progress: SourceProgress[];
  canManage: boolean;
  stale: boolean;
  coreEmpty: boolean;
  catalogEmpty: boolean;
}
export interface Listing {
  runId?:string;
  snapshotId: string;
  fingerprint: string;
  sourceId: string;
  productId: string | null;
  variantId: string | null;
  requestId: string | null;
  sku: string | null;
  title: string;
  color: string | null;
  size: string | null;
  price: string | null;
  currency: string | null;
  stock: number | null;
  status: string;
  observedAt: string;
  reasons: string[];
  /** Only a controlled, same-origin image service may populate this. */
  imagePath: string | null;
  imageReason: string | null;
}
export interface Candidate {
  channelLabel?: string;
  id: string;
  setId: string;
  targetId: string;
  targetKind?: 'core' | 'snapshot';
  sourceId?: string;
  modelVersion?: string | null;
  scoreKind?: string;
  core?: { productId: string; currency: string; price: string | null; stock: number; barcode: string | null };
  title: string;
  sku: string;
  color: string | null;
  size: string | null;
  rank: number;
  scores: { method: string; value: number }[];
  reasons: string[];
  eligible: boolean;
  fingerprint: string | null;
}
export interface ReviewGroup {
  anchors?:string[];
  id: string;
  title: string;
  status: ReviewStatus;
  listings: Listing[];
  candidates: Candidate[];
  reasons: string[];
  aiAvailable: boolean;
  canDecide: boolean;
  canCreate: boolean;
  canSplit: boolean;
  /** Must be server supplied; a score never enables approval. */
  batchEligible: boolean;
  decisionLabel: string | null;
  decision?: components['schemas']['OnboardingReviewDecision'];
  suggestedTarget?: components['schemas']['OnboardingReviewTarget'] | null;
  metadataSourceId?: string;
}
export interface ProductPool {
  missingSku?: Listing[];
  options?:Record<string,string[]>;
  unavailable?: string[];
  listings: Listing[];
  suggestions: string[][];
  candidates: Candidate[];
}
export interface ReviewPage {
  grouping?:components['schemas']['OnboardingGrouping'];
  saved?:ReviewGroup[];
  productPool?: ProductPool;
  sessionId: string;
  revision: string;
  reviewRevision?: string;
  groups: ReviewGroup[];
  page: number;
  totalPages: number;
  totalGroups: string;
  totalListings: string;
}
export interface ReviewQuery {
  query: string;
  status: ReviewStatus | 'all';
  page: number;
}
export interface SessionRef {
  shopId: string;
  sessionId: string;
  revision: string;
  reviewRevision?: string;
}
export interface DecisionInput extends SessionRef {
  groupId: string;
  action: 'link' | 'create' | 'skip' | 'split';
  members: { snapshotId: string; fingerprint: string }[];
  target: {
    id: string;
    candidateId: string | null;
    setId: string | null;
    fingerprint: string | null;
  } | null;
  metadata: { title: string; sku: string; sourceSnapshotId: string } | null;
  splitSnapshotIds: string[];
  idempotencyKey: string;
  approval: 'catalog_only';
  high: false;
}
export interface BatchPreview {
  sessionId: string;
  revision: string;
  digest: string;
  groupIds: string[];
  expiresAt: string;
  changes: string[] | ProductLine[];
  blockers: string[];
  wire?: components['schemas']['OnboardingReviewPreview'];
}
export type WireDecisionDraft = Pick<
  components['schemas']['OnboardingReviewDecisionInput'],
  'action' | 'choices' | 'supersedes_ids' | 'reason'
>;
export interface ListingReviewPort {
  wireEditing?: boolean;
  grouping?(ref:SessionRef,action:'start'|'cancel',key:string,signal:AbortSignal):Promise<ReviewSession>;
  shops(signal: AbortSignal): Promise<Shop[]>;
  removeHistory?(ref: SessionRef, key: string, signal: AbortSignal): Promise<void>;
  history(
    shopId: string,
    after: string | null,
    signal: AbortSignal,
  ): Promise<{ sessions: ReviewSession[]; next: string | null }>;
  session(shopId: string, sessionId: string, signal: AbortSignal): Promise<ReviewSession>;
  start(
    input: {
      shopId: string;
      channelIds: string[];
      ordersFrom?: string;
      ordersTo?: string;
      idempotencyKey: string;
    },
    signal: AbortSignal,
  ): Promise<ReviewSession>;
  command(
    ref: SessionRef,
    action: 'resume' | 'retry' | 'cancel',
    idempotencyKey: string,
    signal: AbortSignal,
  ): Promise<ReviewSession>;
  retrySource(ref: SessionRef, scopeId: string, idempotencyKey: string, signal: AbortSignal): Promise<ReviewSession>;
  groups(ref: SessionRef, query: ReviewQuery, signal: AbortSignal): Promise<ReviewPage>;
  buildCandidates?(ref: SessionRef, sourceIds: string[], key: string, signal: AbortSignal, newProduct?: boolean): Promise<ReviewSession>;
  decideChoices?(ref: SessionRef, draft: WireDecisionDraft, key: string, signal: AbortSignal): Promise<ReviewSession>;
  searchCore(ref: SessionRef, query: string, signal: AbortSignal): Promise<Candidate[]>;
  lookupCore?(ref: SessionRef, variantId: string, signal: AbortSignal): Promise<Candidate>;
  decide(input: DecisionInput, signal: AbortSignal): Promise<ReviewSession>;
  preview(ref: SessionRef, groupIds: string[], signal: AbortSignal): Promise<BatchPreview>;
  /** Staging review only. The final catalog commit is AI03-17, intentionally absent. */
  approve(ref: SessionRef, preview: BatchPreview, idempotencyKey: string, signal: AbortSignal): Promise<ReviewSession>;
}
export class ReviewError extends Error {
  constructor(
    public readonly code: 'permission' | 'stale' | 'unavailable' | 'failed' | 'disabled' | 'scope' | 'conflict' | 'active_session' | 'history_protected',
  ) {
    super(code);
  }
}
