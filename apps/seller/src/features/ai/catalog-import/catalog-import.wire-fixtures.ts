import type { components } from '../../../api/generated/openapi';
import { wireChoice, wireId, wireServer, wireSession } from '../listing-review/listing-review.wire-fixtures';

// Test-only HTTP server authored against approved generated schemas.
export function catalogWireServer() {
  const base = wireServer();
  base.state.reviewRevision = '3';
  const decisionId = wireId(801);
  base.state.decisions.push({
    id: decisionId,
    action: 'create',
    choices: [{ ...wireChoice, kind: 'create', target: null }],
    supersedes_ids: [],
    status: 'APPROVED',
    actor_id: wireId(3),
    approved_by: wireId(3),
    session_revision: '1',
    review_revision: '3',
    created_at: '2026-12-12T00:00:00Z',
    repeated: false,
  });
  const state = {
    batches: [] as components['schemas']['OnboardingCatalogBatch'][],
    catalogCalls: [] as {
      path: string;
      body: Record<string, unknown>;
      key: string | null;
      csrf: string | null;
    }[],
    fail: '',
    status: 409,
    wrongReceipt: false,
    wrongSet: false,
    latest: null as components['schemas']['OnboardingCatalogPreview'] | null,
  };
  const change: components['schemas']['OnboardingCatalogChange'] = {
    metadata_source_id: wireId(31),
    core_fingerprint: '',
    source_image_urls: ['https://authored.invalid/staging-only.jpg'],
    existing_core: null,
    decision_id: decisionId,
    choice_index: 0,
    action: 'create',
    family_key: 'authored-wire-family',
    product_id: '',
    variant_id: '',
    create: {
      name: 'Áo nhập từ kế hoạch HTTP',
      master_sku: 'HTTP-CORE',
      category: 'APPAREL',
      brand: 'Test brand',
      description: 'Chosen internal metadata',
      attributes: { material: 'cotton' },
      weight_grams: 300,
      currency: 'VND',
      variants: [
        {
          sku: 'HTTP-CORE-M',
          color: 'NAVY',
          size: 'M',
          price_minor: 120000,
          barcode: '1234567890123',
          package: { weight_kg: '0.300' },
        },
      ],
    },
    links: [1, 2].map((index) => ({
      snapshot_id: wireId(30 + index),
      channel_id: wireId(10 + index),
      platform: 'lazada',
      account_identity: `authored-${index}`,
      generation: '1',
      external_product_id: `90071992547409931${index}`,
      external_variant_id: `90071992547409932${index}`,
      external_sku: `SOURCE-${index}-M`,
      fingerprint: String(index).repeat(64),
      listing_id: '',
      active: false,
      source_metadata: {
        identity_kind: 'listing',
        request_id: `authored-request-${index}`,
        sid: 'never-display-source-secret',
      },
      reason_codes: ['ACTIVATION_REQUIRES_SEPARATE_APPROVAL'],
    })),
    blocked: false,
    reason_codes: [],
  };
  async function handle(request: Request) {
    const path = new URL(request.url).pathname;
    if (!path.includes('/catalog/')) return base.handle(request);
    if (path.endsWith('/batches'))
      return new Response(
        JSON.stringify({
          session_revision: base.state.session.revision,
          review_revision: base.state.reviewRevision,
          items: state.batches,
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      );
    const body = (await request.json()) as Record<string, unknown>;
    state.catalogCalls.push({
      path,
      body,
      key: request.headers.get('Idempotency-Key'),
      csrf: request.headers.get('X-CSRF-Token'),
    });
    const respond = (data: unknown, status = 200) =>
      new Response(JSON.stringify(data), {
        status,
        headers: { 'Content-Type': 'application/json' },
      });
    if (state.fail)
      return respond(
        {
          error: {
            code: state.fail,
            message: 'Authored catalog conflict',
            decision_ids: [decisionId],
          },
        },
        state.status,
      );
    if (!request.headers.get('Idempotency-Key') || request.headers.get('X-CSRF-Token') !== 'fixture-csrf')
      return respond({}, 403);
    if (path.endsWith('/preview')) {
      const out: components['schemas']['OnboardingCatalogPreview'] = {
        id: wireId(802),
        digest: 'c'.repeat(64),
        session_revision: String(body.session_revision),
        review_revision: String(body.review_revision),
        decision_ids: state.wrongSet ? [wireId(999)] : (body.decision_ids as string[]),
        changes: [structuredClone(change)],
        expires_at: new Date(Date.now() + 120000).toISOString(),
        repeated: false,
      };
      state.latest = out;
      return respond(out);
    }
    const out: components['schemas']['OnboardingCatalogReceipt'] = {
      preview_id: state.latest!.id,
      digest: state.wrongReceipt ? 'd'.repeat(64) : state.latest!.digest,
      review_revision: '4',
      catalog_only: true,
      repeated: false,
      changes: [
        {
          ...structuredClone(change),
          product_id: wireId(803),
          variant_id: wireId(804),
          links: change.links.map((link, index) => ({
            ...link,
            listing_id: wireId(810 + index),
          })),
        },
      ],
    };
    state.batches.push({ receipt: structuredClone(out), committed_at: new Date().toISOString() });
    base.state.reviewRevision = out.review_revision;
    return respond(out);
  }
  return {
    ...base,
    catalogState: state,
    handle,
    wireChange: change,
    decisionId,
    scope: {
      shopId: wireSession.shop_id,
      sessionId: wireSession.id,
      sessionRevision: wireSession.revision,
      reviewRevision: '3',
    },
  };
}
