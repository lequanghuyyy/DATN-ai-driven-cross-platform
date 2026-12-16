// Synthetic fixtures: imported exclusively by Vitest and Playwright fixture entry.
import type { WizardApi, Schema } from '../../../api/onboarding-wizard';
import { wireSession, wireId } from '../listing-review/listing-review.wire-fixtures';
export function wizardFixture() {
  const current = structuredClone(wireSession);
  const state = {
    canManage: true,
    stale: false,
    fail: false,
    status: 'BLOCKED' as Schema['HandoffExecution']['status'],
    calls: [] as string[],
  };
  const change: Schema['OnboardingCatalogChange'] = {
    decision_id: wireId(50),
    choice_index: 0,
    action: 'match',
    family_key: 'fixture',
    product_id: wireId(60),
    variant_id: wireId(61),
    create: null,
    existing_core: {
      name: 'SKU kiểm thử',
      sku: 'CORE-M',
      master_sku: '',
      color: '',
      size: 'M',
      brand: '',
      description: '',
      currency: 'VND',
      price_minor: 100,
      barcode: null,
    },
    links: [],
    blocked: false,
    reason_codes: [],
    core_fingerprint: 'fp',
    metadata_source_id: '',
    source_image_urls: [],
  };
  const summary: Schema['UnifiedSummary'] = {
    dataset_revision: '1',
    total_count: 2,
    history_count: 2,
    core_count: 0,
    open_count: 1,
    blocked_count: 1,
    money: [],
    coverage: [],
  };
  const row: Schema['CutoverRow'] = {
    variant_id: change.variant_id,
    sku: 'CORE-M',
    physical_count: 50,
    count_basis: 'core_physical_including_unshipped',
    unavailable_non_order: 0,
    unavailable_confirmed: false,
    managed_core: false,
    current_on_hand: 0,
    reserved: 0,
    safety_buffer: 0,
    inventory_version: '1',
    pos_revision: '1',
    pos_remaining: 0,
    accounted_open_sold: 0,
    accounted_open_held: 0,
    unreflected_open: 3,
    projected_on_hand: 47,
    current_ats: 0,
    projected_ats: 47,
    count_discrepancy: null,
    unallocated: 47,
    obligations: [],
    targets: [],
    issues: [],
    reviewable: true,
  };
  const plan = (): Schema['CutoverPreview'] => ({
    id: wireId(70),
    version: '1',
    shop_id: current.shop_id,
    session_id: current.id,
    actor_id: current.created_by,
    session_revision: current.revision,
    digest: 'approved-digest',
    proof_digest: 'proof',
    created_at: new Date().toISOString(),
    expires_at: new Date(Date.now() + 300000).toISOString(),
    rows: [structuredClone(row)],
    coverage: [],
    issues: [],
    preview_only: true,
    can_activate: false,
    reviewable: !state.stale,
    stale: state.stale,
    repeated: false,
  });
  let saved: Schema['CutoverPreview'] | null = null;
  const execution = (): Schema['HandoffExecution'] => ({
    id: wireId(71),
    session_id: current.id,
    shop_id: current.shop_id,
    preview_id: wireId(70),
    revision: '2',
    phase: state.status === 'VERIFIED' ? 'DONE' : 'QUIESCE',
    status: state.status,
    reason: state.status === 'BLOCKED' ? 'CHECKOUT_CONTROL_UNAVAILABLE' : '',
    core_applied: false,
    window_from: new Date().toISOString(),
    window_to: new Date(Date.now() + 60000).toISOString(),
    steps: [],
    repeated: false,
  });
  const report = (): Schema['HistoricalReport'] => ({
    total_orders: 2,
    job: {
      id: wireId(80),
      session_id: current.id,
      scope_id: current.scopes[0]!.id,
      revision: '1',
      status: 'PARTIAL',
      reason: 'SOURCE_LIMIT',
      page_count: 1,
      orders_from: current.orders_from ?? '',
      orders_to: current.orders_to ?? '',
      source_capabilities: {},
    },
    coverage: [],
    orders: [],
  });
  const port: WizardApi = {
    load: async () => {
      state.calls.push('load');
      if (state.fail) throw new Error('Mất mạng test');
      return {
        current: structuredClone(current),
        canManage: state.canManage,
        inventory: [
          {
            variant_id: change.variant_id,
            product_id: change.product_id,
            sku: 'CORE-M',
            name: 'SKU kiểm thử',
            active: true,
            inventory_version: '1',
            issues: [],
            listings: [],
          },
        ],
        checkpoints: [],
        summary,
      };
    },
    preview: async (_s, body) => {
      state.calls.push('preview');
      saved = plan();
      saved.rows[0]!.physical_count = body.counts[0]!.physical_count ?? null;
      return structuredClone(saved);
    },
    readPreview: async () => {
      state.calls.push('readPreview');
      return { ...structuredClone(saved ?? plan()), stale: state.stale, reviewable: !state.stale };
    },
    confirm: async () => {
      state.calls.push('confirm');
      return execution();
    },
    execution: async () => {
      state.calls.push('execution');
      return execution();
    },
    resume: async () => {
      state.calls.push('resume');
      return execution();
    },
    backfill: async () => {
      state.calls.push('backfill');
      return report().job;
    },
    history: async () => {
      state.calls.push('history');
      return report();
    },
    resumeHistory: async () => {
      state.calls.push('resumeHistory');
      return report().job;
    },
  };
  return { port, state, current, plan, row };
}
