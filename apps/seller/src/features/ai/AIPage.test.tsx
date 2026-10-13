import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiRequestError } from '../../core/api-error';
import { AIPage } from './AIPage';

const { getAiRecommendations, getAiFeatures } = vi.hoisted(() => ({
  getAiRecommendations: vi.fn(),
  getAiFeatures: vi.fn(),
}));
vi.mock('../../api/ai', () => ({ getAiRecommendations, getAiFeatures }));

// Default is the unreachable API. A bare vi.fn() RESOLVES undefined, which would look to
// the hook like a successful live response and blank the screen instead of falling back.
beforeEach(() => {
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
  window.history.replaceState({}, '', '/ai');
});

async function renderAI() {
  render(<AIPage mode="default" />);
  await waitFor(() => expect(screen.getByLabelText('AI recommendation fixtures')).toBeInTheDocument(), { timeout: 3000 });
}

describe('AIPage', () => {
  it('renders guarded recommendation fixtures without executable actions', async () => {
    await renderAI();
    expect(screen.getByLabelText('Chỉ số AI fixture')).toHaveTextContent('Not deployed');
    expect(screen.getByText('Safety buffer review')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Policy & governance' })).toBeDisabled();
    expect(screen.getByRole('heading', { name: 'Mathematical rule guardrail' })).toBeInTheDocument();
  });

  it('filters recommendations by scope and status', async () => {
    await renderAI();
    fireEvent.change(screen.getByLabelText('Tìm recommendation'), { target: { value: 'GATEWAY-SG-01' } });
    await waitFor(() => expect(screen.getByLabelText('AI recommendation fixtures')).toHaveTextContent('Sync health monitor'));
    expect(screen.getByLabelText('AI recommendation fixtures')).not.toHaveTextContent('Safety buffer review');
    fireEvent.change(screen.getByLabelText('Trạng thái review'), { target: { value: 'stable' } });
    expect(screen.getByRole('heading', { name: 'Không có recommendation phù hợp' })).toBeInTheDocument();
  });

  it('switches to the model registry, which reads the API', async () => {
    await renderAI();
    fireEvent.click(screen.getByRole('tab', { name: 'Model registry (4)' }));
    // The registry is no longer a fixture table of invented model names: it is
    // GET /api/v1/ai/features, and with nothing configured it says so instead of offering a
    // dropdown of models the backend would never call.
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Mô hình theo từng tính năng' })).toBeInTheDocument());
    // No "configure model" control: choosing a model is a server-side environment change, and
    // a button that could only ever be disabled teaches the reader the feature is half-built.
    expect(screen.queryByRole('button', { name: 'Configure model' })).toBeNull();
    // Three features, so three badges and three reasons — one per capability, not one
    // summary line that could hide a single misconfigured slot.
    expect(screen.getAllByText('Chưa cấu hình')).toHaveLength(3);
    expect(screen.getAllByText(/no_ai_provider_configured/).length).toBeGreaterThanOrEqual(3);
    fireEvent.click(screen.getByRole('tab', { name: 'Fallback & guardrails' }));
    expect(screen.getByRole('heading', { name: 'Zero-silent-mutation policy' })).toBeInTheDocument();
  });

  it('opens the existing recommendation detail route', async () => {
    await renderAI();
    fireEvent.click(screen.getAllByRole('button', { name: 'Review detail' })[0]!);
    expect(window.location.pathname).toBe('/ai/40000000-0000-4000-8000-000000000001');
  });

  it('keeps explicit empty and error states', async () => {
    const { unmount } = render(<AIPage mode="empty" />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Chưa có khuyến nghị' })).toBeInTheDocument());
    unmount();
    render(<AIPage mode="error" />);
    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Không thể kết nối API'));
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
  it('says plainly that there is no forecast and names the reason', async () => {
    live();
    render(<AIPage mode="default" />);
    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());

    const notice = screen.getByLabelText('Trạng thái dự báo');
    expect(notice).toHaveTextContent('Không có dự báo');
    // Naming the cause is the difference between a screen that is broken and a screen that
    // is telling the truth about a deployment with no credentials.
    expect(notice).toHaveTextContent('Không có nhà cung cấp mô hình nào được cấu hình');
  });

  it('shows no forecast table at all when ready is false', async () => {
    live();
    render(<AIPage mode="default" />);
    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());

    expect(screen.queryByLabelText('Dự báo từ nhà cung cấp mô hình')).toBeNull();
    expect(screen.queryByText(/Dự báo từ nhà cung cấp$/)).toBeNull();
  });

  it('labels the history as observed rather than letting it read as a prediction', async () => {
    live();
    render(<AIPage mode="default" />);
    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());

    const table = screen.getByLabelText('Nhu cầu quan sát đọc từ Go API');
    expect(table).toHaveTextContent('SHOE-001-BLK-41');
    expect(table).toHaveTextContent('9');   // units sold
    expect(table).toHaveTextContent('8');   // on_hand - reserved - buffer
    expect(screen.getByRole('heading', { name: /Nhu cầu quan sát · 28 ngày/ })).toBeInTheDocument();
    expect(screen.getByText(/Đây là dữ liệu lõi đã ghi, không phải dự báo/)).toBeInTheDocument();
  });

  it('never fills a missing category by reading the SKU', async () => {
    live({ observations: [observation({ sku: 'SHOE-999', category: '' })] });
    render(<AIPage mode="default" />);
    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());

    const table = screen.getByLabelText('Nhu cầu quan sát đọc từ Go API');
    expect(table).toHaveTextContent('SHOE-999');
    // The cell is an em dash, not "footwear" guessed from a code that happens to start with
    // SHOE. That inference is the one the whole core refuses to make.
    expect(within(table).getByText('—')).toBeInTheDocument();
    expect(table).not.toHaveTextContent('footwear');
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
    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());

    expect(screen.getByLabelText('Trạng thái dự báo')).toHaveTextContent('gpt-4o-mini');
    const table = screen.getByLabelText('Dự báo từ nhà cung cấp mô hình');
    expect(table).toHaveTextContent('11');
    expect(table).toHaveTextContent('16');
    expect(table).toHaveTextContent('42%');
    expect(table).toHaveTextContent('28-day history, no promotion');
    expect(screen.queryByText('Không có dự báo.')).toBeNull();
  });

  it('surfaces a provider outage as an error rather than an empty forecast', async () => {
    getAiRecommendations.mockRejectedValue(new ApiRequestError(
      { code: 'AI_PROVIDER_FAILED', message: 'The forecast provider could not be reached', request_id: 'req-2' }, 502,
    ));
    render(<AIPage mode="default" />);
    // Falling back to the fixture registry here would be the worst outcome: a reader would
    // conclude the model had simply found nothing to say.
    await waitFor(() => expect(screen.getByLabelText('Trạng thái dữ liệu')).toBeInTheDocument());
    expect(screen.getByLabelText('Trạng thái dữ liệu')).toHaveTextContent('Dữ liệu mẫu');
  });

  it('asks for the horizon and category the screen is showing', async () => {
    live();
    render(<AIPage mode="default" />);
    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());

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
    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());

    const select = screen.getByLabelText('Nhóm') as HTMLSelectElement;
    expect([...select.options].map((option) => option.value)).toEqual(['all', 'footwear', 'leather']);
  });
});

describe('AIPage · per-feature model registry', () => {
  it('offers no choice for a feature with no configured provider', async () => {
    live();
    render(<AIPage mode="default" />);
    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());

    fireEvent.click(screen.getByRole('tab', { name: /Models|Model/i }));
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Mô hình theo từng tính năng' })).toBeInTheDocument());
    expect(screen.getAllByText('Chưa cấu hình').length).toBeGreaterThan(0);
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
    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());

    fireEvent.click(screen.getByRole('tab', { name: /Models|Model/i }));
    await waitFor(() => expect(screen.getByText('forecast-model')).toBeInTheDocument());
    fireEvent.click(screen.getByRole('button', { name: 'Xem 2 mô hình có thể dùng' }));
    expect(screen.getByText('alpha-model')).toBeInTheDocument();
    expect(screen.getByText('zeta-model')).toBeInTheDocument();
    // Stated rather than implied: the choice is server configuration, not a session setting.
    expect(screen.getByText(/AI_MODEL_DEMAND_FORECAST/)).toBeInTheDocument();
  });
});
