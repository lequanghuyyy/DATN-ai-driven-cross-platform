import { describe, expect, it } from 'vitest';
import type { components, paths } from './openapi';

type Choice = components['schemas']['OnboardingReviewChoice'];
type Candidate = components['schemas']['OnboardingReviewCandidate'];
type Approval = paths['/api/v1/onboarding/sessions/{sessionID}/review/approve']['post']['requestBody']['content']['application/json'];
type Shops = paths['/api/v1/onboarding/shops']['get']['responses'][200]['content']['application/json'];

describe('generated onboarding review contract', () => {
  it('keeps a manual create target nullable and revisions as strings', () => {
    const choice = {
      kind: 'create', members: ['snapshot-uuid'], target: null,
      metadata_source_id: 'snapshot-uuid', candidate_id: null, batch_id: null,
      unit_listing_confirmed: true, verifications: [], new_family_key: 'seller-family',
    } satisfies Choice;
    const approval = {
      shop_id: 'shop-uuid', session_revision: '1', review_revision: '3',
      decision_ids: ['decision-uuid'], preview_id: 'preview-uuid', digest: 'digest',
      confirm_catalog_only: true,
    } satisfies Approval;
    expect(choice.target).toBeNull();
    expect(approval.review_revision).toBe('3');
  });
  it('represents no-match without a score, target or automatic creation', () => {
    const candidate = {
      id: 'candidate-uuid', batch_id: 'batch-uuid', source_id: 'snapshot-uuid',
      source_fingerprint: 'digest', target: null, target_fingerprint: '',
      method: 'NONE', score: null, score_kind: 'none', model_version: null,
      registry_digest: null, outcome: 'NO_CANDIDATES',
      reason_codes: ['NO_AUTOMATIC_CREATE'], requires_review: true,
    } satisfies Candidate;
    expect(candidate.requires_review).toBe(true);
    expect(candidate.score).toBeNull();
  });
  it('keeps shop discovery and internal create metadata in the generated contract', () => {
    const shops = { shops: [{ shop_id: 'shop-uuid', name: 'Shop', can_manage: false, channel_ids: ['channel-uuid'] }] } satisfies Shops;
    const choice = {
      kind: 'create', members: ['snapshot-uuid'], target: null,
      metadata_source_id: 'snapshot-uuid', candidate_id: null, batch_id: null,
      unit_listing_confirmed: true, verifications: [], new_family_key: 'family-1',
      metadata_override: { name: 'Internal product', sku: 'INTERNAL-01' },
    } satisfies Choice;
    expect(shops.shops[0]?.can_manage).toBe(false);
    expect(choice.metadata_override.sku).toBe('INTERNAL-01');
    expect(choice.metadata_source_id).toBe('snapshot-uuid');
  });
});
