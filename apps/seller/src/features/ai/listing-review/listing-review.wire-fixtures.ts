// Authored HTTP fixtures used only by Vitest and the isolated browser test entry.
import type { components } from '../../../api/generated/openapi';
import type { OnboardingSession, ReviewChoice, ReviewDecision } from '../../../api/onboarding';
import type { Shop } from './listing-review.types';

export const wireId = (value: number) => `20000000-0000-4000-8000-${String(value).padStart(12, '0')}`;
export const wireShop: Shop = {
  id: wireId(1),
  name: 'Shop HTTP kiểm thử',
  canRead: true,
  canManage: true,
  sources: [1, 2].map((value) => ({
    id: wireId(10 + value),
    channelId: wireId(10 + value),
    name: `Lazada ${value}`,
    seller: `Seller kiểm thử ${value}`,
    platform: 'lazada',
    environment: 'sandbox',
    canRead: true,
    reason: null,
  })),
};
export const wireSession: OnboardingSession = {
  id: wireId(2),
  shop_id: wireShop.id,
  created_by: wireId(3),
  run_actor_id: wireId(3),
  status: 'REVIEW_READY',
  phase: 'SCANNING',
  scan_mode: 'CATALOG_AND_ORDERS',
  revision: '1',
  orders_from: '2026-12-01T00:00:00Z',
  orders_to: '2026-12-02T00:00:00Z',
  created_at: '2026-12-12T00:00:00Z',
  updated_at: '2026-12-12T00:00:00Z',
  expires_at: '2099-01-01T00:00:00Z',
  safe_error_code: null,
  events: [],
  repeated: false,
  scopes: [1, 2].map((value) => ({
    id: wireId(20 + value),
    channel_id: wireId(10 + value),
    platform: 'lazada',
    environment: 'sandbox',
    connection_generation: '1',
    identity_hash: String(value).repeat(64),
    status: 'DONE',
    processed_count: '1',
    page_count: '1',
    attempt_count: 1,
    retry_count: 0,
    heartbeat_at: '2026-12-12T00:00:00Z',
    lease_until: null,
    safe_error_code: null,
  })),
};
export const wireSnapshots: components['schemas']['OnboardingSnapshot'][] = [1, 2].map((value) => ({
  snapshot_id: wireId(30 + value),
  run_id: wireId(40 + value),
  external_product_id: `90071992547409931${value}`,
  external_variant_id: `90071992547409932${value}`,
  original_sku: `SOURCE-${value}-M`,
  title: `Áo kiểm thử navy ${value}`,
  listing_status: 'active',
  attributes: { Color: 'navy', Size: 'M', Pack: '1' },
  observed_stock: value === 1 ? 0 : null,
  observed_price: value === 1 ? '120000' : null,
  currency: 'VND',
  source_at: '2026-12-12T00:00:00Z',
  last_seen_at: '2026-12-12T00:00:00Z',
  fingerprint: String(value).repeat(64),
  images: [],
  image_urls: ['https://untrusted.invalid/never-load.png'],
  raw_allowed: {},
  reason_codes: [],
}));
export const wireChoice: ReviewChoice = {
  kind: 'match',
  members: [wireId(31), wireId(32)],
  target: { kind: 'snapshot', id: wireId(32) },
  metadata_source_id: wireId(31),
  candidate_id: wireId(51),
  batch_id: wireId(50),
  unit_listing_confirmed: true,
  verifications: [],
  new_family_key: '',
};

export function wireServer() {
  const state = {
    reviewRevision: '1',
    session: structuredClone(wireSession),
    built: false,
    decisions: [] as ReviewDecision[],
    calls: [] as { method: string; path: string; body: unknown; key: string | null; csrf: string | null }[],
    fail: '',
    staleScope: false,
    foreignPreview: false,
    canManage: true,
    noMembership: false,
    omitChannel: false,
  };
  const candidate: components['schemas']['OnboardingReviewCandidate'] = {
    id: wireId(51),
    batch_id: wireId(50),
    source_id: wireId(31),
    source_fingerprint: '1'.repeat(64),
    target: { kind: 'snapshot', id: wireId(32) },
    target_fingerprint: '2'.repeat(64),
    method: 'exact_manual',
    score: 0.91,
    score_kind: 'similarity_not_probability',
    model_version: null,
    registry_digest: null,
    outcome: 'CANDIDATES',
    reason_codes: ['HUMAN_REVIEW_REQUIRED'],
    requires_review: true,
  };
  const group: components['schemas']['OnboardingReviewGroup'] = {
    members: [wireId(31), wireId(32)],
    target: { kind: 'snapshot', id: wireId(32) },
    metadata_source_id: wireId(31),
    reason_codes: [],
    requires_review: true,
  };
  const bump = () => {
    state.reviewRevision = String(BigInt(state.reviewRevision) + 1n);
  };
  const epoch = () => ({ session_revision: state.session.revision, review_revision: state.reviewRevision });
  async function handle(request: Request) {
    const url = new URL(request.url);
    const path = url.pathname;
    const body = request.method === 'GET' ? undefined : ((await request.json()) as Record<string, unknown>);
    state.calls.push({
      method: request.method,
      path,
      body,
      key: request.headers.get('Idempotency-Key'),
      csrf: request.headers.get('X-CSRF-Token'),
    });
    const respond = (data: unknown, status = 200) =>
      new Response(JSON.stringify(data), { status, headers: { 'Content-Type': 'application/json' } });
    if (state.fail)
      return respond(
        { error: { code: state.fail, message: 'Synthetic failure', request_id: 'test-only' } },
        state.fail === 'FEATURE_OFF'
          ? 404
          : state.fail === 'FORBIDDEN'
            ? 403
            : state.fail === 'SERVICE_UNAVAILABLE'
              ? 503
              : 409,
      );
    if (request.method === 'POST' && path.includes('/review/')) {
      if (!request.headers.get('Idempotency-Key') || request.headers.get('X-CSRF-Token') !== 'fixture-csrf')
        return respond({ error: { code: 'FORBIDDEN', message: 'Synthetic auth guard', request_id: '' } }, 403);
      if (body?.session_revision !== state.session.revision || body.review_revision !== state.reviewRevision)
        return respond(
          { error: { code: 'ONBOARDING_STALE_REVISION', message: 'Synthetic concurrency guard', request_id: '' } },
          409,
        );
    }
    if (path === '/api/v1/onboarding/shops')
      return respond({
        shops: state.noMembership
          ? []
          : [
              {
                shop_id: wireShop.id,
                name: wireShop.name,
                can_manage: state.canManage,
                channel_ids: state.omitChannel ? [wireId(11)] : [wireId(11), wireId(12)],
              },
            ],
      });
    if (/\/api\/v1\/channels\/[^/]+\/settings$/.test(path)) {
      const channelId = path.split('/')[4]!;
      return respond({
        channel: {
          id: channelId,
          code: 'lazada',
          name: `Kênh kiểm thử ${channelId}`,
          type: 'marketplace',
          environment: 'sandbox',
          status: 'connected',
          mapping_count: 0,
        },
        shop_currency: 'VND',
        connection_state: 'connected',
        granted_scopes: [],
        connector_identity: { seller_id: `authored-${channelId}`, country: 'vn' },
        capabilities: {},
        mapping_count: 0,
      });
    }
    if (path === '/api/v1/onboarding/sessions' && request.method === 'GET')
      return respond({ sessions: [state.session] });
    if (path === '/api/v1/onboarding/sessions' && request.method === 'POST') return respond(state.session, 201);
    const root = `/api/v1/onboarding/sessions/${wireSession.id}`;
    if (path === root) return respond(state.session);
    if (path.endsWith('/snapshots')) {
      const index = path.includes(wireId(21)) ? 0 : 1;
      const scope = wireSession.scopes[index]!;
      return respond({
        run_id: wireId(41 + index),
        scope_id: scope.id,
        connection_generation: state.staleScope ? '2' : '1',
        session_revision: state.session.revision,
        identity_hash: scope.identity_hash,
        complete: true,
        orders_complete: false,
        orders_ready: false,
        status: 'COMPLETE',
        items: [wireSnapshots[index]],
      });
    }
    if (path === `${root}/review/candidates` && request.method === 'GET')
      return respond({ ...epoch(), items: state.built ? [candidate] : [], groups: state.built ? [group] : [] });
    if (path === `${root}/review/decisions` && request.method === 'GET')
      return respond({ ...epoch(), items: state.decisions });
    if (path.endsWith('/review/candidates/build')) {
      state.built = true;
      bump();
      return respond({
        ...epoch(),
        id: wireId(50),
        status: 'READY',
        candidate_count: 1,
        groups: [group],
        repeated: false,
      });
    }
    if (path.endsWith('/review/decisions') && request.method === 'POST') {
      bump();
      const decision: ReviewDecision = {
        id: wireId(60 + state.decisions.length),
        action: body!.action as ReviewDecision['action'],
        choices: body!.choices as ReviewChoice[],
        supersedes_ids: body!.supersedes_ids as string[],
        status: 'DRAFT',
        actor_id: wireId(3),
        approved_by: null,
        ...epoch(),
        created_at: '2026-12-12T00:00:00Z',
        repeated: false,
      };
      state.decisions.push(decision);
      return respond(decision);
    }
    if (path.endsWith('/review/preview'))
      return respond({
        ...epoch(),
        id: wireId(70),
        decision_ids: state.foreignPreview ? [wireId(999)] : body!.decision_ids,
        digest: 'a'.repeat(64),
        expires_at: '2099-01-01T00:00:00Z',
        changes: state.decisions.flatMap((row) => row.choices),
        requires_confirmation: true,
        repeated: false,
      });
    if (path.endsWith('/review/approve')) {
      state.decisions = state.decisions.map((row) => ({ ...row, status: 'APPROVED' }));
      bump();
      return respond({ ...epoch(), decision_ids: body!.decision_ids, catalog_only: true, repeated: false });
    }
    if (/\/(resume|retry|cancel)$/.test(path)) {
      state.session.revision = String(BigInt(state.session.revision) + 1n);
      state.session.status = path.endsWith('/cancel') ? 'CANCELLED' : 'SCANNING';
      if (path.includes('/sources/')) return respond({ scope_id: wireId(21), status: 'QUEUED' });
      return respond(state.session);
    }
    if (path === '/api/v1/products') return respond({ products: [], total_count: 0 });
    return respond({ error: { code: 'UNEXPECTED_TEST_ROUTE', message: 'Unexpected route', request_id: '' } }, 404);
  }
  return { state, handle };
}
