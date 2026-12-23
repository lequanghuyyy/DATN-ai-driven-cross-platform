import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiRequestError } from '../../core/api-error';
import { AIPage } from './AIPage';

const { getAiRecommendations, getAiFeatures, getAiSettings, setAiSetting, getAiSettingHistory, proposeAiAllocation, getAiSkuForecasts, getAiStockModes, refreshAiStockModes, getAiSkuForecastHistory, applySelectedAiStockModes } = vi.hoisted(() => ({
  getAiSkuForecasts: vi.fn(),
  getAiStockModes: vi.fn(),
  refreshAiStockModes: vi.fn(),
  getAiSkuForecastHistory: vi.fn(),
  applySelectedAiStockModes: vi.fn(),
  getAiRecommendations: vi.fn(),
  getAiFeatures: vi.fn(),
  getAiSettings: vi.fn(),
  setAiSetting: vi.fn(),
  getAiSettingHistory: vi.fn(),
  proposeAiAllocation: vi.fn(),
}));
vi.mock('../../api/ai', () => ({ aiJson: vi.fn().mockResolvedValue({ items: [] }), getAiRecommendations, getAiFeatures, getAiSettings, setAiSetting, getAiSettingHistory, proposeAiAllocation, getAiSkuForecasts, getAiStockModes, refreshAiStockModes, getAiSkuForecastHistory, applySelectedAiStockModes }));

// The Forecast tab opens on the 24-hour period (AI-01). Tests about the 7/14/30-day view switch to it first.
function showLongTerm() {
  fireEvent.click(screen.getByRole('button', { name: '7 ngày' }));
}

// Default is the unreachable API. A bare vi.fn() RESOLVES undefined, which would look to
// the hook like a successful live response and blank the screen instead of falling back.
beforeEach(() => {
  // The page opens on "Hôm nay"; these tests are about the forecast and settings screens unless they say otherwise.
  window.history.replaceState({}, '', '/ai?section=recommendations');
  getAiStockModes.mockRejectedValue(new Error('offline'));
  getAiSkuForecasts.mockResolvedValue({ date: '2026-12-14', period_start: '2026-12-14T08:00:00+07:00', period_end: '2026-12-15T08:00:00+07:00', current: true, previous_date: '2026-12-13', items: [] });
  getAiSettings.mockResolvedValue({ features: [] });
  getAiRecommendations.mockRejectedValue(new Error('Không kết nối được dịch vụ dự báo (HTTP 0).'));
  // The registry reads configuration, so it answers even when the database and the forecast
  // provider are both absent. Defaulting it to a rejection would test nothing.
  getAiFeatures.mockResolvedValue({
    source: 'process-environment',
    features: [
      { key: 'demand_forecast', label: 'Dự báo nhu cầu', provider: '', model: '', ready: false, reason: 'no_ai_provider_configured', candidates: [] },
      { key: 'replenishment', label: 'Gợi ý bổ sung tồn', provider: '', model: '', ready: false, reason: 'no_ai_provider_configured', candidates: [] },
      { key: 'price_review', label: 'Rà soát giá', provider: '', model: '', ready: false, reason: 'no_ai_provider_configured', candidates: [] },
    ],
  });
});

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  window.history.replaceState({}, '', '/ai');
});

async function renderAI() {
  render(<AIPage mode="default" />);
  showLongTerm();
  await waitFor(() => expect(screen.getByLabelText('Danh sách đề xuất AI')).toBeInTheDocument(), { timeout: 3000 });
}

describe('AIPage', () => {
  it('renders guarded recommendation fixtures without executable actions', async () => {
    await renderAI();
    expect(screen.getByLabelText('Chỉ số AI')).toHaveTextContent('Chưa triển khai');
    expect(screen.getByText('Rà soát tồn đệm an toàn')).toBeInTheDocument();
    // The guardrail is stated once in the header instead of a formula block on every tab.
    expect(screen.getByText(/AI chỉ tự áp dụng khi bạn bật/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Thực thi|Áp dụng/ })).toBeNull();
  });

  it('filters recommendations by scope and status', async () => {
    await renderAI();
    fireEvent.change(screen.getByLabelText('Tìm đề xuất'), { target: { value: 'SHOPEE-01' } });
    await waitFor(() => expect(screen.getByLabelText('Danh sách đề xuất AI')).toHaveTextContent('Giám sát đồng bộ'));
    expect(screen.getByLabelText('Danh sách đề xuất AI')).not.toHaveTextContent('Rà soát tồn đệm an toàn');
    fireEvent.change(screen.getByLabelText('Trạng thái xem xét'), { target: { value: 'stable' } });
    expect(screen.getByRole('heading', { name: 'Không có đề xuất phù hợp' })).toBeInTheDocument();
  });

  it('keeps the catalogue review link and its session when switching AI tabs', async () => {
    window.history.replaceState({}, '', '/ai?section=listing-review&reviewSession=session-test');
    render(<AIPage mode="default" />);
    expect(screen.getByRole('heading', { level: 1, name: 'Đối chiếu sản phẩm' })).toBeInTheDocument();
    expect(screen.getByText(/Bạn xác nhận trước khi nhập sản phẩm/)).toBeInTheDocument();
    // An occasional tool is a page of its own with one way back, not a tab.
    fireEvent.click(screen.getByRole('button', { name: 'Hôm nay' }));
    fireEvent.click(screen.getByRole('tab', { name: 'Dự báo' }));
    expect(await screen.findByRole('region', { name: 'Dự báo 24 giờ tới' })).toBeInTheDocument();
    const params = new URLSearchParams(window.location.search);
    expect(params.get('section')).toBe('recommendations');
    expect(params.get('reviewSession')).toBe('session-test');
  });

  it('switches to the model registry, which reads the API', async () => {
    await renderAI();
    expect(screen.queryByRole('tab', { name: 'Chọn mô hình' })).toBeNull();
    fireEvent.click(screen.getByRole('tab', { name: 'Cài đặt' }));
    // The registry is no longer a fixture table of invented model names: it is
    // GET /api/v1/ai/features, and with nothing configured it says so instead of offering a
    // dropdown of models the backend would never call.
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Mô hình bên ngoài (tuỳ chọn)' })).toBeInTheDocument());
    // No "cấu hình mô hình" control: choosing a model is a server-side environment change, and
    // a button that could only ever be disabled teaches the reader the feature is half-built.
    expect(screen.queryByRole('button', { name: 'Cấu hình mô hình' })).toBeNull();
    // Three features, so three badges — one per capability, not one summary line that could
    // hide a single misconfigured slot.
    expect(screen.getAllByText('Chưa kết nối')).toHaveLength(3);
    // What happens when the AI fails now sits at the end of the same tab rather than on a tab of its own.
    expect(screen.queryByRole('tab', { name: 'Khi AI gặp sự cố' })).toBeNull();
    expect(screen.getByRole('heading', { name: 'Khi AI gặp sự cố, hệ thống làm gì?' })).toBeInTheDocument();
    expect(screen.getByText('AI không tự sửa số tồn trong kho.')).toBeInTheDocument();
  });

  it('opens the existing recommendation detail route', async () => {
    await renderAI();
    fireEvent.click(screen.getAllByRole('button', { name: 'Xem chi tiết' })[0]!);
    expect(window.location.pathname).toBe('/ai/40000000-0000-4000-8000-000000000001');
  });

  it('keeps explicit empty and error states', async () => {
    const { unmount } = render(<AIPage mode="empty" />);
    showLongTerm();
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Chưa có khuyến nghị' })).toBeInTheDocument());
    unmount();
    render(<AIPage mode="error" />);
    showLongTerm();
    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Không thể tải dữ liệu'));
  });
});

// ---------------------------------------------------------------------------
// Live API mode.
//
// The single most important assertion in this file is that a missing provider produces an
// ABSENCE, not a number. A forecast that invents itself is worse than no forecast: it looks
// like evidence and gets stock reordered against it.
// ---------------------------------------------------------------------------

const observation = (overrides: Record<string, unknown> = {}) => ({
  variant_id: '20000000-0000-4000-8000-000000000001',
  sku: 'SHOE-001-BLK-41',
  category: 'footwear',
  on_hand: 12,
  reserved: 2,
  safety_buffer: 2,
  units_sold: 9,
  priced_lines: 7,
  ...overrides,
});

const live = (overrides: Record<string, unknown> = {}) =>
  getAiRecommendations.mockResolvedValue({
    horizon_days: 7,
    window_days: 28,
    provider: '',
    model: '',
    ready: false,
    reason: 'no_ai_provider_configured',
    generated_at: '2026-10-13T02:00:00Z',
    source: 'core-database',
    category_options: ['footwear', 'leather'],
    observations: [observation()],
    forecasts: [],
    ...overrides,
  });

describe('AIPage · live API', () => {
  it('opens on what to do today, with the occasional tools one click away and old links still working', async () => {
    window.history.replaceState({}, '', '/ai');
    const view = render(<AIPage mode="default" />);
    expect(screen.getAllByRole('tab').map((tab) => tab.textContent)).toEqual(['Hôm nay', 'Dự báo', 'Cài đặt']);
    expect(screen.getByRole('tab', { name: 'Hôm nay' })).toHaveAttribute('aria-selected', 'true');
    expect(await screen.findByRole('alert')).toHaveTextContent('Chưa tải được gợi ý hôm nay');
    view.unmount();
    for (const [section, title] of [['allocation', 'Chia hàng giữa các kênh'], ['sync-health', 'Theo dõi đồng bộ'], ['stock-mode', 'Cách bán của từng sản phẩm']]) {
      window.history.replaceState({}, '', `/ai?section=${section}`);
      const page = render(<AIPage mode="default" />);
      expect(screen.getByRole('heading', { level: 1, name: title })).toBeInTheDocument();
      page.unmount();
    }
  });

  it('opens the Forecast tab on the 24-hour period and keeps 7/14/30 days one click away', async () => {
    render(<AIPage mode="default" />);
    expect(await screen.findByRole('region', { name: 'Dự báo 24 giờ tới' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: '24 giờ' })).toHaveAttribute('aria-pressed', 'true');
    expect(getAiSkuForecasts).toHaveBeenCalledWith(undefined, expect.anything());
    // The long-term forecast still loads underneath: the Allocation tab lists its SKUs from it.
    expect(getAiRecommendations).toHaveBeenCalled();
    showLongTerm();
    expect(screen.queryByRole('region', { name: 'Dự báo 24 giờ tới' })).not.toBeInTheDocument();
  });

  it('says plainly that there is no forecast and names the reason', async () => {
    live();
    render(<AIPage mode="default" />);
    showLongTerm();
    await waitFor(() => expect(screen.getByLabelText('Trạng thái dự báo')).toBeInTheDocument());

    const notice = screen.getByLabelText('Trạng thái dự báo');
    expect(notice).toHaveTextContent('Không có dự báo');
    // Naming the cause is the difference between a screen that is broken and a screen that
    // is telling the truth about a deployment with no credentials.
    expect(notice).toHaveTextContent('Chưa có mô hình dự báo nào được kết nối');
  });

  it('shows no forecast table at all when ready is false', async () => {
    live();
    render(<AIPage mode="default" />);
    showLongTerm();
    await waitFor(() => expect(screen.getByLabelText('Trạng thái dự báo')).toBeInTheDocument());

    expect(screen.queryByLabelText('Dự báo của mô hình')).toBeNull();
    expect(screen.queryByText(/Dự báo của mô hình/)).toBeNull();
  });

  it('labels the history as observed rather than letting it read as a prediction', async () => {
    live();
    render(<AIPage mode="default" />);
    showLongTerm();
    await waitFor(() => expect(screen.getByLabelText('Trạng thái dự báo')).toBeInTheDocument());

    const table = screen.getByLabelText('Nhu cầu bán hàng gần đây');
    expect(table).toHaveTextContent('SHOE-001-BLK-41');
    expect(table).toHaveTextContent('9');   // units sold
    expect(table).toHaveTextContent('8');   // on_hand - reserved - buffer
    expect(screen.getByRole('heading', { name: /Nhu cầu bán hàng · 28 ngày gần nhất/ })).toBeInTheDocument();
    expect(screen.getByText(/Đây là số liệu đã ghi nhận, không phải dự báo/)).toBeInTheDocument();
  });

  it('never fills a missing category by reading the SKU', async () => {
    live({ observations: [observation({ sku: 'SHOE-999', category: '' })] });
    render(<AIPage mode="default" />);
    showLongTerm();
    await waitFor(() => expect(screen.getByLabelText('Trạng thái dự báo')).toBeInTheDocument());

    const table = screen.getByLabelText('Nhu cầu bán hàng gần đây');
    expect(table).toHaveTextContent('SHOE-999');
    // The cell is an em dash, not "Giày dép" guessed from a code that happens to start with
    // SHOE. That inference is the one the whole core refuses to make.
    expect(within(table).getByText('—')).toBeInTheDocument();
    expect(table).not.toHaveTextContent('Giày dép');
  });

  it('renders the provider forecast with its interval once one exists', async () => {
    live({
      ready: true,
      provider: 'openai-compatible',
      model: 'gpt-4o-mini',
      reason: undefined,
      forecasts: [{
        variant_id: '20000000-0000-4000-8000-000000000001',
        sku: 'SHOE-001-BLK-41',
        horizon_days: 7,
        expected_units: 11,
        lower_units: 7,
        upper_units: 16,
        confidence: 0.42,
        rationale: '28-day history, no promotion',
      }],
    });
    render(<AIPage mode="default" />);
    showLongTerm();
    await waitFor(() => expect(screen.getByLabelText('Trạng thái dự báo')).toBeInTheDocument());

    expect(screen.getByLabelText('Trạng thái dự báo')).toHaveTextContent('gpt-4o-mini');
    fireEvent.click(screen.getByRole('button', { name: 'Hiện chi tiết kỹ thuật' }));
    const table = screen.getByLabelText('Dự báo của mô hình');
    expect(table).toHaveTextContent('11');
    expect(table).toHaveTextContent('16');
    expect(table).toHaveTextContent('42%');
    expect(table).toHaveTextContent('28-day history, no promotion');
    expect(screen.queryByText('Không có dự báo.')).toBeNull();
  });

  it('shows the method, the 95% level and a disabled-by-default buffer for a local-service forecast', async () => {
    live({
      ready: true,
      provider: 'octoflow-local',
      model: 'octoflow-shop-forecast',
      model_version: 'shop-3399a44d',
      as_of: '2026-10-25',
      simulated_training_data: false,
      reason: undefined,
      forecasts: [{
        variant_id: '20000000-0000-4000-8000-000000000001',
        sku: 'SHOE-001-BLK-41',
        horizon_days: 7,
        expected_units: 14,
        lower_units: 8,
        upper_units: 20,
        confidence: 0.8,
        rationale: 'Bán 40 sp trong 28 ngày',
        method: 'lstm',
        q95_units: 26,
        buffer_suggestion: { units: 0, cap_units: 8, source: 'disabled', reason: 'EX03', valid_until: '2026-10-26T13:00:00Z' },
      }],
      rejected: [],
      omitted: [],
    });
    render(<AIPage mode="default" />);
    showLongTerm();
    await waitFor(() => expect(screen.getByLabelText('Trạng thái dự báo')).toBeInTheDocument());

    expect(screen.getByLabelText('Trạng thái dự báo')).toHaveTextContent('shop-3399a44d');
    expect(screen.getByLabelText('Trạng thái dự báo')).toHaveTextContent('đến hết ngày 25/10/2026');
    fireEvent.click(screen.getByRole('button', { name: 'Hiện chi tiết kỹ thuật' }));
    const table = screen.getByLabelText('Dự báo của mô hình');
    expect(table).toHaveTextContent('LSTM nhỏ');
    expect(table).toHaveTextContent('Mức 95%');
    expect(table).toHaveTextContent('26');
    expect(table).toHaveTextContent('Khoảng 80%');
    expect(table).toHaveTextContent('0 (tắt)');
    expect(screen.queryByLabelText('Dự báo bị bỏ qua')).toBeNull();
  });

  it('leads with plain columns and keeps the technical ones behind a button', async () => {
    live({
      ready: true, provider: 'octoflow-local', model: 'octoflow-shop-forecast', reason: undefined,
      observations: [{ variant_id: 'v1', sku: 'BUSY-1', category: 'apparel', on_hand: 100, reserved: 0, safety_buffer: 0, units_sold: 60, priced_lines: 5 }],
      forecasts: [
        { variant_id: 'v1', sku: 'BUSY-1', horizon_days: 7, expected_units: 14, lower_units: 8, upper_units: 20, confidence: 0.8, rationale: 'r', method: 'ses', q95_units: 26 },
        { variant_id: 'v2', sku: 'QUIET-1', horizon_days: 7, expected_units: 0, lower_units: 0, upper_units: 1.4, confidence: 0.8, rationale: 'r', method: 'ses', q95_units: 2.5 },
      ],
    });
    render(<AIPage mode="default" />);
    showLongTerm();
    await waitFor(() => expect(screen.getByLabelText('Trạng thái dự báo')).toBeInTheDocument());
    const section = screen.getByLabelText('Dự báo của mô hình');
    expect(section).toHaveTextContent('Chi tiết từng sản phẩm · 7 ngày tới');
    expect(section).toHaveTextContent('BUSY-1');
    expect(section).toHaveTextContent('8 – 20');
    expect(section).toHaveTextContent('50 ngày'); // 100 in stock at 2 a day
    // a product with no sales and a forecast of zero is not listed, and the screen says how many were left out
    expect(section).not.toHaveTextContent('QUIET-1');
    expect(section).toHaveTextContent('1 sản phẩm hầu như không bán');
    expect(section).not.toHaveTextContent('Phương pháp');
    fireEvent.click(screen.getByRole('button', { name: 'Hiện chi tiết kỹ thuật' }));
    expect(section).toHaveTextContent('Phương pháp');
    expect(section).toHaveTextContent('Mức 95%');
  });

  it('says when a fallback model answered and when rows were refused or left out', async () => {
    live({
      ready: true,
      provider: 'openai-compatible',
      model: 'gpt-4o-mini',
      fallback_from: 'octoflow-local',
      simulated_training_data: true,
      reason: undefined,
      forecasts: [],
      rejected: [{ sku: 'SHOE-001-BLK-41', reason: 'implausibly_high' }],
      omitted: [{ sku: 'NEW-1', reason: 'insufficient_history' }, { sku: 'NEW-2', reason: 'insufficient_history' }],
    });
    render(<AIPage mode="default" />);
    showLongTerm();
    await waitFor(() => expect(screen.getByLabelText('Trạng thái dự báo')).toBeInTheDocument());

    const notice = screen.getByLabelText('Trạng thái dự báo');
    expect(notice).toHaveTextContent('Mô hình chính (octoflow-local) không phản hồi');
    expect(notice).toHaveTextContent('dữ liệu mô phỏng');
    const gaps = screen.getByLabelText('Dự báo bị bỏ qua');
    expect(gaps).toHaveTextContent('1 dự báo bị loại vì con số không hợp lý');
    expect(gaps).toHaveTextContent('cao bất thường so với lịch sử bán');
    expect(gaps).toHaveTextContent('2 sản phẩm chưa được dự báo');
  });

  it('falls back to the fixture baseline when the provider fails', async () => {
    getAiRecommendations.mockRejectedValue(new ApiRequestError(
      { code: 'AI_PROVIDER_FAILED', message: 'The forecast provider could not be reached', request_id: 'req-2' }, 502,
    ));
    render(<AIPage mode="default" />);
    showLongTerm();
    // A 5xx is a transport failure, so the fixture baseline answers rather than the forecast.
    // What must not happen is the fixture being presented AS a forecast: the live notice
    // stays absent, because no forecast was read.
    await waitFor(() => expect(screen.getByLabelText('Danh sách đề xuất AI')).toBeInTheDocument());
    expect(screen.queryByLabelText('Trạng thái dự báo')).toBeNull();
  });

  it('asks for the horizon and category the screen is showing', async () => {
    live();
    render(<AIPage mode="default" />);
    showLongTerm();
    await waitFor(() => expect(screen.getByLabelText('Trạng thái dự báo')).toBeInTheDocument());

    fireEvent.click(screen.getByRole('button', { name: '30 ngày' }));
    await waitFor(() => expect(getAiRecommendations).toHaveBeenCalledWith(
      expect.objectContaining({ horizon_days: 30 }), expect.anything(),
    ));
    fireEvent.change(screen.getByLabelText('Nhóm'), { target: { value: 'leather' } });
    await waitFor(() => expect(getAiRecommendations).toHaveBeenCalledWith(
      expect.objectContaining({ category: 'leather' }), expect.anything(),
    ));
  });

  it('offers only the categories the catalogue actually holds', async () => {
    live();
    render(<AIPage mode="default" />);
    showLongTerm();
    await waitFor(() => expect(screen.getByLabelText('Trạng thái dự báo')).toBeInTheDocument());

    const select = screen.getByLabelText('Nhóm') as HTMLSelectElement;
    expect([...select.options].map((option) => option.value)).toEqual(['all', 'footwear', 'leather']);
  });
});

describe('AIPage · per-feature model registry', () => {
  it('offers no choice for a feature with no configured provider', async () => {
    live();
    render(<AIPage mode="default" />);
    showLongTerm();
    await waitFor(() => expect(screen.getByLabelText('Trạng thái dự báo')).toBeInTheDocument());

    fireEvent.click(screen.getByRole('tab', { name: 'Cài đặt' }));
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Mô hình bên ngoài (tuỳ chọn)' })).toBeInTheDocument());
    expect(screen.getAllByText('Chưa kết nối').length).toBeGreaterThan(0);
    // A dropdown of models the backend would never call is the failure this replaces: it looks
    // configured and tells the reader nothing about whether the model answers.
    expect(screen.queryByRole('combobox')).toBeNull();
    expect(screen.queryByText(/Xem \d+ mô hình có thể dùng/)).toBeNull();
  });

  it('lists only the models the deployment can actually call', async () => {
    live();
    getAiFeatures.mockResolvedValue({
      source: 'process-environment',
      features: [{
        key: 'demand_forecast', label: 'Dự báo nhu cầu',
        provider: 'openai-compatible', model: 'forecast-model',
        ready: true, candidates: ['alpha-model', 'zeta-model'],
      }],
    });
    render(<AIPage mode="default" />);
    showLongTerm();
    await waitFor(() => expect(screen.getByLabelText('Trạng thái dự báo')).toBeInTheDocument());

    fireEvent.click(screen.getByRole('tab', { name: 'Cài đặt' }));
    await waitFor(() => expect(screen.getByText('forecast-model')).toBeInTheDocument());
    fireEvent.click(screen.getByRole('button', { name: 'Xem 2 mô hình có thể dùng' }));
    expect(screen.getByText('alpha-model')).toBeInTheDocument();
    expect(screen.getByText('zeta-model')).toBeInTheDocument();
    // Stated rather than implied: the choice is server configuration, not a session setting.
    expect(screen.getByText(/muốn đổi mô hình, nhờ người quản trị máy chủ/)).toBeInTheDocument();
  });

  it('has a tab for shared or split stock, where only an administrator is offered the apply button', async () => {
    vi.useFakeTimers({ toFake: ['Date'], now: Date.parse('2026-12-19T10:00:00+07:00') });
    const report = {
      date: '2026-12-19', period_start: '2026-12-19T08:00:00+07:00', period_end: '2026-12-20T08:00:00+07:00', current: true, previous_date: '2026-12-18',
      setting: { selected: 'suggest', coefficient: 20, delay_seconds: 300, can_apply: true },
      summary: { total: 1, shared_now: 1, split_now: 0, to_shared: 0, to_split: 1, resplit: 0, in_effect: 0, applying: 0 },
      items: [{
        id: 'd-1', variant_id: 'v-1', sku: 'QJ-01-32', product_name: 'Quần jean', color: '', size: '32', current_mode: 'shared', recommended_mode: 'split', reason: 'cost_rule',
        status: 'suggested', updated_at: '2026-12-19T08:00:05+07:00', stock: 2, expected: 6, dispersion: 0.4, forecast_source: 'lgbm_nb', delay_seconds: 300, order_delay_seconds: 300,
        push_delay_seconds: 0, push_delay_measured: false, coefficient: 20, gap: 1.8, expected_oversold: 0.11, expected_lost: 0.4, sell_out_chance: 0.93, previous_split: false, catch_up: false, resplit: false,
        channels: [{ listing_id: 'l1', channel: 'shopify', share: 0.6, quota_now: 2, quota_if_split: 1 }, { listing_id: 'l2', channel: 'lazada', share: 0.4, quota_now: 2, quota_if_split: 1 }],
      }],
      advisory: 'Xem không làm đổi gì.',
    };
    getAiStockModes.mockResolvedValue(report);
    const staff = render(<AIPage mode="default" />);
    fireEvent.click(screen.getByRole('tab', { name: 'Hôm nay' }));
    fireEvent.click(await screen.findByRole('button', { name: /^Cách bán của từng sản phẩm/ }));
    expect(new URLSearchParams(window.location.search).get('section')).toBe('stock-mode');
    const table = await screen.findByRole('table', { name: 'Gợi ý chế độ tồn kho theo sản phẩm' });
    expect(within(table).getByText('Quần jean')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Duyệt riêng/ })).toBeNull();
    expect(screen.getByRole('button', { name: 'Xem cài đặt' })).toBeInTheDocument();
    staff.unmount();

    render(<AIPage mode="default" canChange />);
    expect(screen.getByRole('heading', { level: 1, name: 'Cách bán của từng sản phẩm' })).toBeInTheDocument();
    expect(await screen.findByRole('button', { name: 'Duyệt riêng QJ-01-32' })).toBeInTheDocument();
    // "Đổi cài đặt" leads to the tab where an administrator can choose the mode.
    fireEvent.click(screen.getByRole('button', { name: 'Đổi cài đặt' }));
    await waitFor(() => expect(screen.getByRole('tab', { name: 'Cài đặt' })).toHaveAttribute('aria-selected', 'true'));
    expect(new URLSearchParams(window.location.search).get('section')).toBe('models');
  });

  it('keeps the exact historical SKU and period between forecast, advice and history', async () => {
    const day = { current: false, date: '2026-12-13', previous_date: '2026-12-12', next_date: '2026-12-14',
      period_start: '2026-12-13T08:00:00+07:00', period_end: '2026-12-14T08:00:00+07:00' };
    const base = { status: 'ok', method: 'mean7', p10: 1, p90: 3, shadow: {} };
    getAiSkuForecasts.mockResolvedValueOnce({ ...day, current: true, date: '2026-12-14', previous_date: day.date, items: [] })
      .mockResolvedValue({ ...day, items: [
        { ...base, sku: 'OTHER', variant_id: 'v1', expected: 2 },
        { ...base, sku: 'TARGET', variant_id: 'v2', expected: 1 },
      ] });
    getAiSkuForecastHistory.mockImplementation(async (variant_id: string) => ({ ...day, variant_id, points: [] }));
    getAiStockModes.mockResolvedValue({ ...day, setting: { selected: 'suggest', can_apply: true, delay_seconds: 30 },
      summary: { total: 1, shared_now: 1, split_now: 0, applying: 0 },
      items: [{ id: 'item', sku: 'TARGET', variant_id: 'v2', reason: 'insufficient_history', current_mode: 'shared',
        recommended_mode: 'shared', status: 'in_effect', channels: [], stock: 2, delay_seconds: 30, order_delay_seconds: 30 }] });
    render(<AIPage mode="default" canChange />);
    await screen.findByText(/Chưa có dự báo nào/);
    fireEvent.click(screen.getByRole('button', { name: '← Hôm trước' }));
    await screen.findByRole('list', { name: 'Dự báo từng sản phẩm' });
    fireEvent.click(screen.getByRole('button', { name: 'Bảng' }));
    fireEvent.click(screen.getByRole('button', { name: 'Xem lịch sử OTHER' }));
    fireEvent.change(screen.getByRole('searchbox', { name: 'Tìm sản phẩm' }), { target: { value: 'TARGET' } });
    expect(screen.queryByRole('button', { name: 'Xem gợi ý tồn kho cho OTHER' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Xem gợi ý tồn kho cho TARGET' }));
    expect(await screen.findByRole('region', { name: 'Lý do cho TARGET' })).toBeVisible();
    fireEvent.click(screen.getByRole('button', { name: 'Hôm nay' }));
    fireEvent.click(screen.getByRole('tab', { name: 'Dự báo' }));
    expect(await screen.findByLabelText('Lịch sử bán của TARGET')).toBeVisible();
    fireEvent.click(screen.getByRole('button', { name: 'Xem gợi ý tồn kho cho TARGET' }));
    expect(await screen.findByRole('region', { name: 'Lý do cho TARGET' })).toHaveTextContent('Giữ nguyên');
    expect(getAiStockModes).toHaveBeenLastCalledWith(day.date, expect.anything());
    expect(screen.queryByRole('checkbox')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: /Xem dự báo và lịch sử bán/ }));
    await screen.findByRole('region', { name: 'Lịch sử bán của TARGET' });
    expect(getAiSkuForecasts).toHaveBeenLastCalledWith(day.date, expect.anything());
    expect(getAiSkuForecastHistory).toHaveBeenLastCalledWith('v2', day.date, expect.anything());
  });
});
