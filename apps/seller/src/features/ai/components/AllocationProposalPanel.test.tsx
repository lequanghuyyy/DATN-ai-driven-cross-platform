import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiRequestError } from '../../../core/api-error';
import type { AiAllocationProposal, AiObservation } from '../../../api/ai';
import { AllocationProposalPanel } from './AllocationProposalPanel';

const { getAiSettings, proposeAiAllocation, proposeAiSkuTransfer, previewAllocation, navigate } = vi.hoisted(() => ({
  getAiSettings: vi.fn(),
  proposeAiAllocation: vi.fn(),
  proposeAiSkuTransfer: vi.fn(),
  previewAllocation: vi.fn(),
  navigate: vi.fn(),
}));
vi.mock('../../../api/ai', () => ({ getAiSettings, proposeAiAllocation, proposeAiSkuTransfer }));
vi.mock('../../../api/allocations', () => ({ previewAllocation }));
vi.mock('../../../app/routes', async (importOriginal) => ({ ...(await importOriginal<typeof import('../../../app/routes')>()), navigate }));

const variants: AiObservation[] = [
  { variant_id: 'v-1', sku: 'SHOE-001-BLK-41', category: 'footwear', on_hand: 100, reserved: 10, safety_buffer: 5, units_sold: 30, priced_lines: 5 },
  { variant_id: 'v-2', sku: 'TEE-OVS-BLK-M', category: 'apparel', on_hand: 20, reserved: 0, safety_buffer: 0, units_sold: 4, priced_lines: 2 },
];

function proposal(overrides: Partial<AiAllocationProposal> = {}): AiAllocationProposal {
  return {
    id: 'p-1', variant_id: 'v-1', sku: 'SHOE-001-BLK-41', strategy: 'recency_weighted', requested_strategy: 'recency_weighted',
    available_to_sell: 85, pos_dedicated_quota: 0, online_budget: 85, demand_source: 'forecast', forecast_units: 42, horizon_days: 7, cover_days: 14.2,
    items: [
      { code: 'lazada', listing_id: 'l1', weight: 700, share: 0.7, implied_quota: 60, units_28d: 70, state: 'ok', excluded: false, reason: 'share_of_weighted_sales' },
      { code: 'shopify', listing_id: 'l2', weight: 300, share: 0.3, implied_quota: 25, units_28d: 30, state: 'watch', excluded: false, reason: 'channel_watch_discounted' },
      { code: 'ebay', listing_id: 'l3', weight: 0, share: 0, implied_quota: 0, units_28d: 50, state: 'alarm', excluded: true, reason: 'channel_alarm_excluded' },
    ],
    weights: { lazada: 700, shopify: 300 },
    preview_request: { variant_id: 'v-1', listing_ids: ['l1', 'l2', 'l3'], weights: { lazada: 700, shopify: 300 } },
    warnings: ['channel_unavailable:ebay'],
    advisory: 'Chỉ là đề xuất. Chưa thay đổi tồn kho.',
    ...overrides,
  };
}

beforeEach(() => {
  getAiSettings.mockResolvedValue({ features: [{ key: 'allocation', selected: 'recent_share' }] });
  // The same button also asks for today's transfer advice; that half is covered by SkuTransferAdvice.test.tsx.
  proposeAiSkuTransfer.mockReturnValue(new Promise(() => undefined));
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

async function pick(sku: string) {
  fireEvent.change(screen.getByLabelText('Sản phẩm'), { target: { value: variants.find((v) => v.sku === sku)!.variant_id } });
}

/** The proposal card, switched to its table twin. */
async function proposalTable() {
  const card = await screen.findByRole('region', { name: 'Chia lại tỉ lệ hàng giữa các kênh' });
  fireEvent.click(within(card).getByRole('button', { name: 'Bảng' }));
  return within(card).getByRole('table', { name: 'Đề xuất chia hàng theo kênh' });
}

describe('AllocationProposalPanel', () => {
  it('lists the variants with what is sellable, starts on the AI recommendation and still offers the saved choice', async () => {
    render(<AllocationProposalPanel variants={variants} />);
    expect(screen.getByRole('option', { name: /SHOE-001-BLK-41 · còn bán được 85/ })).toBeInTheDocument();
    // The screen starts on what the AI recommends, not on "keep things as they are".
    expect((screen.getByLabelText('Cách chia') as HTMLSelectElement).value).toBe('recency_weighted');
    expect(screen.getByRole('option', { name: /Theo số bán, ưu tiên ngày gần đây \(khuyên dùng\)/ })).toBeInTheDocument();
    await waitFor(() => expect(screen.getByRole('option', { name: /Theo lựa chọn đã lưu ở tab Cài đặt AI \(Theo phần trăm số bán 28 ngày\)/ })).toBeInTheDocument());
    expect(screen.getByRole('button', { name: 'Xem gợi ý' })).toBeDisabled();
    expect(screen.getByText(/Bước này chưa thay đổi gì/)).toBeInTheDocument();
    // The formula that used to sit at the top of the page lives here, next to the numbers it explains.
    expect(screen.getByText(/Tồn kho − Đang giữ cho đơn − Hàng dự phòng/)).toBeInTheDocument();
  });

  it('one button asks for both answers about the chosen product', async () => {
    proposeAiAllocation.mockResolvedValue(proposal());
    render(<AllocationProposalPanel variants={variants} />);
    await pick('SHOE-001-BLK-41');
    fireEvent.click(screen.getByRole('button', { name: 'Xem gợi ý' }));
    await screen.findByRole('region', { name: 'Chia lại tỉ lệ hàng giữa các kênh' });
    expect(proposeAiAllocation).toHaveBeenCalledWith('v-1', 'recency_weighted');
    expect(proposeAiSkuTransfer).toHaveBeenCalledWith('v-1');
  });

  it('draws each channel: its part of the sales in blue against the part the AI proposes in orange', async () => {
    proposeAiAllocation.mockResolvedValue(proposal());
    render(<AllocationProposalPanel variants={variants} />);
    await pick('SHOE-001-BLK-41');
    fireEvent.click(screen.getByRole('button', { name: 'Xem gợi ý' }));
    const chart = await screen.findByRole('list', { name: 'Phần trăm số bán và phần AI đề xuất của từng kênh' });
    const rows = within(chart).getAllByRole('listitem');
    // 70 + 30 + 50 = 150 units sold in 28 days.
    expect(rows.map((row) => row.getAttribute('aria-label'))).toEqual([
      'lazada: Phần trăm số bán 28 ngày 47% (70 cái), AI đề xuất giữ 70%',
      'shopify: Phần trăm số bán 28 ngày 20% (30 cái), AI đề xuất giữ 30%',
      'ebay: Phần trăm số bán 28 ngày 33% (50 cái), AI đề xuất giữ không chia',
    ]);
    expect(rows[0]).toHaveTextContent('60 cái');
    expect(rows[2]).toHaveTextContent('Không chia');
    const summary = screen.getByRole('group', { name: 'Tóm tắt đề xuất chia hàng' });
    expect(within(summary).getByText('85 cái')).toBeInTheDocument();
    expect(within(summary).getByText('2/3')).toBeInTheDocument();
  });

  it('asks for the recommended split by default, then shows the split, the channel health and why', async () => {
    proposeAiAllocation.mockResolvedValue(proposal());
    render(<AllocationProposalPanel variants={variants} />);
    await pick('SHOE-001-BLK-41');
    fireEvent.click(screen.getByRole('button', { name: 'Xem gợi ý' }));
    const table = await proposalTable();
    expect(proposeAiAllocation).toHaveBeenCalledWith('v-1', 'recency_weighted');
    expect(within(table).getByText('70%')).toBeInTheDocument();
    expect(within(table).getByText('60')).toBeInTheDocument();
    expect(within(table).getByText('Kênh đang chập chờn: chỉ giữ một nửa phần')).toBeInTheDocument();
    // A channel that is failing gets nothing, and the row says so rather than showing a zero share as if it were computed.
    const ebay = within(table).getByText('ebay').closest('tr')!;
    expect(within(ebay).getByText('Lỗi')).toBeInTheDocument();
    expect(within(ebay).getByText('Kênh đang lỗi: không chia hàng')).toBeInTheDocument();
    expect(ebay).toHaveTextContent('—');
    expect(screen.getByLabelText('Lưu ý của đề xuất')).toHaveTextContent('Kênh ebay đang lỗi hoặc mất kết nối');
    expect(within(screen.getByRole('group', { name: 'Tóm tắt đề xuất chia hàng' })).getByText('14 ngày')).toBeInTheDocument();
    expect(screen.getByText('Chỉ là đề xuất. Chưa thay đổi tồn kho.')).toBeInTheDocument();
  });

  it('passes an explicitly chosen strategy', async () => {
    proposeAiAllocation.mockResolvedValue(proposal({ strategy: 'recent_share', requested_strategy: 'recent_share' }));
    render(<AllocationProposalPanel variants={variants} />);
    await pick('TEE-OVS-BLK-M');
    fireEvent.change(screen.getByLabelText('Cách chia'), { target: { value: 'recent_share' } });
    expect((screen.getByLabelText('Cách chia') as HTMLSelectElement).value).toBe('recent_share');
    fireEvent.click(screen.getByRole('button', { name: 'Xem gợi ý' }));
    await waitFor(() => expect(proposeAiAllocation).toHaveBeenCalledWith('v-2', 'recent_share'));
  });

  it('says there is nothing new to apply when the choice is the configured policy', async () => {
    proposeAiAllocation.mockResolvedValue(proposal({
      strategy: 'fixed', requested_strategy: 'fixed', weights: {}, cover_days: null, demand_source: 'none', warnings: [],
      items: [{ code: 'lazada', listing_id: 'l1', weight: 0, share: 0, implied_quota: 0, units_28d: 70, excluded: false, reason: 'configured_policy' }],
      preview_request: { variant_id: 'v-1', listing_ids: ['l1'] },
    }));
    render(<AllocationProposalPanel variants={variants} />);
    await pick('SHOE-001-BLK-41');
    fireEvent.click(screen.getByRole('button', { name: 'Xem gợi ý' }));
    expect(await screen.findByText(/AI không đề xuất số mới/)).toBeInTheDocument();
    expect(screen.queryByText('AI đề xuất giữ')).toBeNull();
    // it still tells what each channel sold, so the table is not a row of dashes
    const table = await proposalTable();
    expect(within(table).queryByText('AI đề xuất giữ (%)')).toBeNull();
    expect(table).toHaveTextContent('70');
  });

  it('previews through the existing allocation preview and says nothing has been applied', async () => {
    proposeAiAllocation.mockResolvedValue(proposal());
    previewAllocation.mockResolvedValue({
      id: 'plan-1', variant_id: 'v-1', sku: 'SHOE-001-BLK-41', available_to_sell: 85, online_budget: 85, pos_mode: 'shared', core_version: 1,
      base_allocation_revision: 0, allocation_revision: 1, policy: { type: 'weighted', weights: {} }, status: 'projected', can_execute: true, issues: [], created_at: 'x',
      items: [{ listing_id: 'l1', channel_code: 'lazada', current_target_quantity: 40, proposed_quantity: 60, delta: 20, issues: [] }],
    });
    render(<AllocationProposalPanel variants={variants} />);
    await pick('SHOE-001-BLK-41');
    fireEvent.click(screen.getByRole('button', { name: 'Xem gợi ý' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Xem trước phân bổ' }));
    const table = await screen.findByRole('table', { name: 'Bản xem trước phân bổ' });
    expect(previewAllocation).toHaveBeenCalledWith({ variant_id: 'v-1', listing_ids: ['l1', 'l2', 'l3'], weights: { lazada: 700, shopify: 300 } });
    expect(within(table).getByText('+20')).toBeInTheDocument();
    expect(screen.getByText(/chưa có số lượng nào được đẩy lên kênh/)).toBeInTheDocument();
  });

  it('explains in words why a preview cannot be applied, not with error codes', async () => {
    proposeAiAllocation.mockResolvedValue(proposal());
    previewAllocation.mockResolvedValue({
      id: 'plan-1', variant_id: 'v-1', sku: 'SHOE-001-BLK-41', available_to_sell: 85, online_budget: 85, pos_mode: 'shared', core_version: 1,
      base_allocation_revision: 0, allocation_revision: 1, policy: { type: 'weighted', weights: {} }, status: 'projected', can_execute: false, issues: [], created_at: 'x',
      items: [{ listing_id: 'l1', channel_code: 'lazada', current_target_quantity: null, proposed_quantity: 60, delta: null, issues: ['MAPPING_INVALID', 'TRACKING_NOT_READY'] }],
    });
    render(<AllocationProposalPanel variants={variants} />);
    await pick('SHOE-001-BLK-41');
    fireEvent.click(screen.getByRole('button', { name: 'Xem gợi ý' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Xem trước phân bổ' }));
    const notice = await screen.findByRole('status');
    expect(notice).toHaveTextContent('Chưa thể áp dụng bản này');
    expect(notice).toHaveTextContent('chưa ghép đúng sản phẩm với kênh');
    expect(notice).toHaveTextContent('không phải ở đề xuất của AI');
    expect(screen.queryByText(/MAPPING_INVALID/)).toBeNull();
  });

  it('sends the seller to the inventory screen to approve, where the existing execution lives', async () => {
    proposeAiAllocation.mockResolvedValue(proposal());
    render(<AllocationProposalPanel variants={variants} />);
    await pick('SHOE-001-BLK-41');
    fireEvent.click(screen.getByRole('button', { name: 'Xem gợi ý' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Mở trang tồn kho để duyệt và thực thi' }));
    expect(navigate).toHaveBeenCalledWith('/inventory/SHOE-001-BLK-41');
    // There is no apply button on this screen: the proposal cannot reach stock from here.
    expect(screen.queryByRole('button', { name: /^(Áp dụng|Thực thi)$/ })).toBeNull();
  });

  it('shows the server error when a proposal cannot be produced', async () => {
    proposeAiAllocation.mockRejectedValue(new ApiRequestError({ code: 'AI_PROPOSAL_REJECTED', message: 'failed its safety checks', request_id: 'r' }, 422));
    render(<AllocationProposalPanel variants={variants} />);
    await pick('SHOE-001-BLK-41');
    fireEvent.click(screen.getByRole('button', { name: 'Xem gợi ý' }));
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(screen.queryByRole('region', { name: 'Chia lại tỉ lệ hàng giữa các kênh' })).toBeNull();
  });

  it('shows why when there is no channel to split between', async () => {
    proposeAiAllocation.mockResolvedValue(proposal({ items: [], weights: {}, preview_request: undefined, warnings: ['no_participating_listings'], cover_days: null }));
    render(<AllocationProposalPanel variants={variants} />);
    await pick('SHOE-001-BLK-41');
    fireEvent.click(screen.getByRole('button', { name: 'Xem gợi ý' }));
    expect(await screen.findByText(/chưa được chia cho kênh nào/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Xem trước phân bổ' })).toBeNull();
  });

  it('says so when there is no variant to choose from', async () => {
    render(<AllocationProposalPanel variants={[]} />);
    expect(screen.getByText(/Chưa có sản phẩm nào để chọn/)).toBeInTheDocument();
  });
});
