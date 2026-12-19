import { describe, expect, it } from 'vitest';
import type { AllocationPlanItem, AllocationPlanPreview } from '../../api/allocations';
import { isSharedPlan, onlineCommitted, summarizeAllocationPreview } from './allocation.presentation';

function planItem(listing: string, current: number, proposed: number, participates = true): AllocationPlanItem {
  return {
    listing_id: listing, channel_code: listing, will_participate: participates, proposed_quantity: proposed, delta: proposed - current,
    can_execute: true, issues: [],
  } as unknown as AllocationPlanItem;
}

function plan(items: AllocationPlanItem[], extra: Partial<AllocationPlanPreview>): AllocationPlanPreview {
  return { available_to_sell: 10, online_budget: 10, policy: { type: 'equal', weights: {} }, items, ...extra } as unknown as AllocationPlanPreview;
}

describe('allocation totals in shared stock mode', () => {
  it('adds up listings that each hold their own part', () => {
    expect(onlineCommitted([7, 3], false)).toBe(10);
    const summary = summarizeAllocationPreview(plan([planItem('shopify', 5, 7), planItem('lazada', 5, 3)], {}));
    expect(summary.projectedTotal).toBe(10);
    expect(summary.exceedsAts).toBe(false);
  });

  it('takes the largest figure when every listing shows the same units, so 10 + 10 is not read as 20 promised', () => {
    expect(onlineCommitted([10, 10], true)).toBe(10);
    expect(onlineCommitted([], true)).toBe(0);
    const shared = plan([planItem('shopify', 5, 10), planItem('lazada', 5, 10)], { stock_mode: 'shared', policy: { type: 'shared', weights: {} } });
    expect(isSharedPlan(shared)).toBe(true);
    const summary = summarizeAllocationPreview(shared);
    expect(summary.projectedTotal).toBe(10);
    expect(summary.exceedsAts).toBe(false);
    expect(summary.increases.map((change) => change.amount)).toEqual([5, 5]);
  });

  it('still reports a split plan that promises more than the online budget, and ignores listings that take no part', () => {
    const over = summarizeAllocationPreview(plan([planItem('shopify', 5, 8), planItem('lazada', 5, 6), planItem('tiki', 4, 4, false)], {}));
    expect(over.projectedTotal).toBe(14);
    expect(over.exceedsAts).toBe(true);
    // A plan from before shared stock existed has no stock_mode; its policy type still tells.
    expect(isSharedPlan(plan([], { policy: { type: 'shared', weights: {} } }))).toBe(true);
    expect(isSharedPlan(plan([], {}))).toBe(false);
  });
});
