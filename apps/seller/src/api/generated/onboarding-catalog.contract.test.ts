import { describe, expect, it } from 'vitest';
import type { components, paths } from './openapi';

type Commit = paths['/api/v1/onboarding/sessions/{sessionID}/catalog/commit']['post']['requestBody']['content']['application/json'];
type Change = components['schemas']['OnboardingCatalogChange'];
describe('generated onboarding catalog contract', () => {
  it('requires the explicit digest-bound catalog confirmation', () => {
    const input = { shop_id: 'shop', session_revision: '1', review_revision: '3', decision_ids: ['decision'], preview_id: 'preview', digest: 'sha256', confirm_catalog_only: true } satisfies Commit;
    expect(input.confirm_catalog_only).toBe(true);
    expect(input.review_revision).toBe('3');
  });
  it('keeps blocked rows, original external codes and string IDs visible', () => {
    const row = { decision_id: 'decision', choice_index: 0, action: 'create', family_key: 'family', metadata_source_id: 'snapshot', source_image_urls: [], product_id: '', variant_id: '', core_fingerprint: '', create: null, existing_core: null, blocked: true, reason_codes: ['EXTERNAL_IDENTITY_NOT_REPRESENTABLE'], links: [{ snapshot_id: 'snapshot', channel_id: 'channel', platform: 'tiki', account_identity: 'seller', generation: '1', external_product_id: '2045489602936406126', external_variant_id: 'variant', external_sku: 'Original-Code', fingerprint: 'digest', listing_id: '', active: false, source_metadata: { tiki_sku: '4058426187175' }, reason_codes: ['ACTIVATION_REQUIRES_SEPARATE_APPROVAL'] }] } satisfies Change;
    expect(row.links[0]?.external_product_id).toBe('2045489602936406126');
    expect(row.blocked).toBe(true);
    expect(row.create).toBeNull();
  });
});
