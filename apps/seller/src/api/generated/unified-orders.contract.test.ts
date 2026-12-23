import { describe, expect, it } from 'vitest';
import type { components, paths } from './openapi';

type Verification = components['schemas']['UnifiedVerification'];
type LineInput = components['schemas']['HistoricalLineLinkInput'];
type ExportQuery = NonNullable<paths['/api/v1/orders/unified/export']['get']['parameters']['query']>;

describe('generated unified Orders contract', () => {
  it('keeps line verification independent from Core command rights', () => {
    const verification = { can_verify: true, reason: '', session_id: 'session', registry_id: 'registry', observation_id: 'observation', evidence_fingerprint: 'fingerprint', lines: [{ line_key: 'native:1', can_verify: true, reason: '', verified_variant_id: '' }] } satisfies Verification;
    const selectedLine = verification.lines[0];
    if (!selectedLine) throw new Error('No source line selected');
    const input = { shop_id: 'shop', observation_id: verification.observation_id, line_key: selectedLine.line_key, variant_id: 'variant', evidence_fingerprint: verification.evidence_fingerprint, reason: 'Human reviewed source', confirmed: true } satisfies LineInput;
    expect(input.observation_id).toBe('observation');
    expect(selectedLine.can_verify).toBe(true);
  });
  it('carries the displayed revision to export and keeps ordinal IDs as strings', () => {
    const query = { shop_id: 'shop', dataset_revision: '42', q: '2045489602936406126', from: '2026-01-01T00:00:00Z', to: '2026-01-02T00:00:00Z' } satisfies ExportQuery;
    expect(query.dataset_revision).toBe('42');
    expect(query.q).toBe('2045489602936406126');
  });
});
