import { describe, expect, it } from 'vitest';
import type { components, paths } from './openapi';

type Count = components['schemas']['CutoverCount'];
type Input = components['schemas']['CutoverInput'];
type ReadQuery = NonNullable<paths['/api/v1/onboarding/sessions/{sessionID}/cutover/previews/{previewID}']['get']['parameters']['query']>;

describe('generated cutover preview contract', () => {
  it('keeps unentered counts distinct from counted zero', () => {
    const pending = { variant_id: 'variant', count_basis: 'core_physical_including_unshipped', physical_count: null } satisfies Count;
    const zero = { ...pending, variant_id: 'variant-zero', physical_count: 0 } satisfies Count;
    const input = { shop_id: 'shop', expected_revision: '9007199254740993', counts: [pending, zero], targets: [{ listing_id: 'listing', quantity: 0, tiki_zero_consent: true }] } satisfies Input;
    expect(input.counts.map((count) => count.physical_count)).toEqual([null, 0]);
    expect(input.expected_revision).toBe('9007199254740993');
    expect(input.targets[0]?.tiki_zero_consent).toBe(true);
  });
  it('requires a shop scope for reading an actor-bound plan', () => {
    const query = { shop_id: 'shop' } satisfies ReadQuery;
    expect(query.shop_id).toBe('shop');
  });
});
