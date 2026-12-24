import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { getAllocationExecution, type AllocationExecution, type AllocationPlanPreview } from '../../../api/allocations';
import { ScenarioApproval } from './ScenarioApproval';
import { approvePlan, preparePlan, type Preview, type Variant } from './scenarioApi';

vi.mock('./scenarioApi', () => ({ approvePlan: vi.fn(), preparePlan: vi.fn() }));
vi.mock('../../../api/allocations', () => ({ getAllocationExecution: vi.fn() }));

const variant: Variant = {
  variant_id: 'variant', sku: 'TT-2', product_name: 'Áo thể thao', size: '', color: '', virtual: false, execution_enabled: true,
  mode: 'shared', budget: 20, held: 0, pos: 0, snapshot_version: 'v1',
  channels: ['shopify', 'woocommerce', 'lazada', 'tiki'].map((code, i) => ({
    code, channel_id: code, listing_id: 'id-' + code, environment: ['sandbox', 'development'][i] ?? 'production', quota: 20,
  })),
};
const report = { review_key: 'review', recommendation: 'split',
  detail: { channels: variant.channels.map(c => ({ listing_id: c.listing_id, quota_if_split: 5 })) } } as Preview;
const plan: AllocationPlanPreview = {
  available_to_sell: 20, unallocated: 0, core_version: 1, base_allocation_revision: 1, allocation_revision: 2,
  policy: { type: 'weighted', weights: {} }, status: 'projected',
  id: 'plan', sku: variant.sku, variant_id: variant.variant_id, stock_mode: 'split', can_execute: true,
  items: variant.channels.map(c => ({ listing_id: c.listing_id, channel_code: c.code, channel_id: c.channel_id,
    current_allocation_state: 'participating', planned_state: 'continuing', currently_participating: true, will_participate: true,
    platform_product_exists: true, published: true, publication_state: 'published', inventory_tracking_ready: true,
    inventory_write_enabled: true, mapping_verified: true, ready_to_sell: true, current_target_quantity: 20,
    target_allocation_revision: 1, delta_basis: 'reported', change: 'decrease', can_execute: true, external_sku: 'TT-2',
    reported_quantity: 20, proposed_quantity: 5, issues: [], delta: -15 })), issues: [], created_at: new Date().toISOString(),
};
const execution = { status: 'completed', steps: plan.items.map(i => ({
  listing_id: i.listing_id, final_observed_quantity: 5, final_verified_at: '2026-01-01T00:00:00Z',
})) } as AllocationExecution;

afterEach(() => { cleanup(); vi.resetAllMocks(); });

it('offers no plan for simulations, unapproved SKUs, or unchanged recommendations', () => {
  const { rerender } = render(<ScenarioApproval variant={{ ...variant, virtual: true }} report={report} refresh={vi.fn()} />);
  expect(screen.queryByRole('button')).toBeNull();
  rerender(<ScenarioApproval variant={{ ...variant, execution_enabled: false }} report={report} refresh={vi.fn()} />);
  expect(screen.queryByRole('button')).toBeNull();
  rerender(<ScenarioApproval variant={variant} report={{ ...report, review_key: undefined }} refresh={vi.fn()} />);
  expect(screen.queryByRole('button')).toBeNull();
});

it('requires confirmation and checks every verified listing before displaying success', async () => {
  vi.mocked(preparePlan).mockResolvedValue(plan);
  vi.mocked(approvePlan).mockResolvedValue(execution);
  const refresh = vi.fn();
  render(<ScenarioApproval variant={variant} report={report} refresh={refresh} />);
  fireEvent.click(screen.getByText('Tạo kế hoạch phân bổ thực tế'));
  const approve = await screen.findByRole('button', { name: /Duyệt và đẩy/ });
  expect(approve).toBeDisabled();
  expect(approvePlan).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole('checkbox', { name: /Lazada và Tiki production/ }));
  fireEvent.click(approve);
  fireEvent.click(approve);
  await screen.findByText('Đã xác minh đủ 4 kênh');
  expect(approvePlan).toHaveBeenCalledExactlyOnceWith('plan', 'TT-2', 'split');
  fireEvent.click(screen.getByText('Tải lại kho và liên kết'));
  expect(refresh).toHaveBeenCalledOnce();
});

it('rejects changed targets and never submits an inconsistent plan', async () => {
  vi.mocked(preparePlan).mockResolvedValue({ ...plan, items: plan.items.map(item => ({ ...item, proposed_quantity: 6 })) });
  render(<ScenarioApproval variant={variant} report={report} refresh={vi.fn()} />);
  fireEvent.click(screen.getByText('Tạo kế hoạch phân bổ thực tế'));
  expect(await screen.findByRole('alert')).toHaveTextContent(/Kế hoạch khác/);
  expect(screen.queryByRole('checkbox')).toBeNull();
});

it('recovers by reading the plan on a lost response and flags partial verification', async () => {
  vi.mocked(preparePlan).mockResolvedValue(plan);
  vi.mocked(approvePlan).mockRejectedValue(new Error('timeout'));
  vi.mocked(getAllocationExecution).mockResolvedValue({ ...execution, steps: execution.steps.slice(0, 3) });
  render(<ScenarioApproval variant={variant} report={report} refresh={vi.fn()} />);
  fireEvent.click(screen.getByText('Tạo kế hoạch phân bổ thực tế'));
  fireEvent.click(await screen.findByRole('checkbox'));
  fireEvent.click(screen.getByText(/Duyệt và đẩy/));
  await waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('Chưa xác minh đủ'));
  expect(approvePlan).toHaveBeenCalledOnce();
  expect(getAllocationExecution).toHaveBeenCalledWith('plan');
});

it('checks only the three participating channels and names the production channel', async () => {
  const channels = variant.channels.slice(0, 3);
  const three = { ...variant, channels, budget: 15, pos: 5 };
  vi.mocked(preparePlan).mockResolvedValue({ ...plan, items: plan.items.slice(0, 3), planned_pos_remaining: 5 });
  render(<ScenarioApproval variant={three} report={report} refresh={vi.fn()} />);
  fireEvent.click(screen.getByText('Tạo kế hoạch phân bổ thực tế'));
  expect(await screen.findByRole('button', { name: /đẩy tồn lên 3 kênh/ })).toBeDisabled();
  expect(screen.getByRole('checkbox', { name: /Lazada production/ })).toBeVisible();
  expect(screen.queryByText(/Tiki/)).toBeNull();
});
