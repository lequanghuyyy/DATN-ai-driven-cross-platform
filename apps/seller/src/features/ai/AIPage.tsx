import type { SkuContext } from './usePeriodReport';
import { lazy, Suspense, useState } from 'react';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { Button } from '../../components/ui/Button';
import { getAiFeatures, getAiRecommendations, type AiBufferSuggestion, type AiFeatureRegistry, type AiForecast, type AiObservation, type AiRecommendation } from '../../api/ai';
import { getRecommendations, type DemoMode } from '../../mocks/mock-api';
import { href, navigate } from '../../app/routes';
import { categoryLabel } from '../../lib/category';
import { useApiResource } from '../shared/useApiResource';
import { AIFailureStates } from './components/AIFailureStates';
import { ScenarioLink } from './scenarios';
import { TodayPanel } from './components/TodayPanel';
import { AIHeader } from './components/AIHeader';
import { HMDemoPanel } from './components/HMDemoPanel';
import { isHMDemo } from '../../api/hm-demo';
import { AISectionTabs, aiSectionFromSearch, aiTools, type AISectionTab } from './components/AISectionTabs';
import { AiSettingsPanel } from './components/AiSettingsPanel';
import { AllocationProposalPanel } from './components/AllocationProposalPanel';
import { SkuForecast24h } from './components/SkuForecast24h';
import { StockModePanel } from './components/StockModePanel';
import { ModelRegistry } from './components/ModelRegistry';
import { SyncHealthPanel } from './components/SyncHealthPanel';
import { RecommendationFiltersPanel } from './components/RecommendationFiltersPanel';
import { RecommendationGrid } from './components/RecommendationGrid';
import { AIMetricGrid } from './components/AIMetricGrid';
import type { RecommendationFilters } from './ai.types';
import { filterRecommendations, initialRecommendationFilters } from './ai.utils';
import { BarRows } from './charts/BarRows';
import { ChartCard, Legend, StatRow, StatTile, fmt1, viz } from './charts/ChartKit';

const horizons = [7, 14, 30] as const;
const ListingReviewPanel = lazy(async () => {
  const module = await import('./listing-review/ListingReviewPanel');
  return { default: module.ListingReviewPanel };
});

// How many rows a long table shows before the reader asks for the rest. A 183-row table is not a summary.
const observedPreview = 10;
const forecastPreview = 15;
// A forecast below this many units over the horizon is "hardly sells": hidden by default, never deleted.
const negligibleUnits = 0.5;

const viDate = (day: string) => day.split('-').reverse().join('/');
const viDateTime = (iso: string) => new Intl.DateTimeFormat('vi-VN', { timeZone: 'Asia/Ho_Chi_Minh', hour: '2-digit', minute: '2-digit', day: '2-digit', month: '2-digit', year: 'numeric' }).format(new Date(iso));
const count = (value: number) => new Intl.NumberFormat('vi-VN').format(value);
const units = (value: number) => new Intl.NumberFormat('vi-VN', { maximumFractionDigits: 1 }).format(value);

/**
 * The observed demand table.
 *
 * This is the half of the screen that CAN be shown without a provider, because every column
 * is a stored fact. It is deliberately labelled as observation and never as a prediction: a
 * reader who scrolls past the missing-forecast notice must still not be able to mistake
 * "sold 12 units in 28 days" for "will sell 12 units next week".
 */
function ObservedDemand({ observations, windowDays }: { observations: AiObservation[]; windowDays: number }) {
  const [all, setAll] = useState(false);
  if (observations.length === 0) {
    return <EmptyState title="Không có dữ liệu nhu cầu" detail="Chưa có biến thể đang bán nào trong nhóm đã chọn." />;
  }
  const sold = observations.reduce((total, row) => total + row.units_sold, 0);
  const sellable = observations.reduce((total, row) => total + row.on_hand - row.reserved - row.safety_buffer, 0);
  const shown = all ? observations : observations.slice(0, observedPreview);
  return (
    <section aria-label="Nhu cầu bán hàng gần đây" className="flex flex-col gap-4">
      <header className="flex flex-col gap-2">
        <h3 className="font-display text-lg font-bold text-on-surface">Nhu cầu bán hàng · {windowDays} ngày gần nhất</h3>
        <p className="font-body text-body-sm text-graphite">
          Đã bán <strong className="text-on-surface">{count(sold)}</strong> sản phẩm trên {count(observations.length)} biến thể · còn bán được {count(sellable)}. Đây là số liệu đã ghi nhận, không phải dự báo.
        </p>
      </header>
      <table className="w-full text-left font-body text-body-sm">
        <caption className="sr-only">Nhu cầu bán hàng gần đây</caption>
        <thead>
          <tr className="text-caption uppercase tracking-[0.1em] text-graphite">
            <th className="py-2">SKU</th><th className="py-2">Nhóm</th><th className="py-2">Đã bán</th>
            <th className="py-2">Tồn</th><th className="py-2">Giữ</th><th className="py-2">Bán được</th>
          </tr>
        </thead>
        <tbody>
          {shown.map((row) => (
            <tr key={row.variant_id} className="border-t border-outline-variant">
              <td className="py-2 font-mono text-caption">{row.sku}</td>
              {/* Straight from products.category. A SKU that reads like footwear is still not
                  footwear until someone filed it under a category. */}
              <td className="py-2">{categoryLabel(row.category)}</td>
              <td className="py-2 tabular-nums">{count(row.units_sold)}</td>
              <td className="py-2 tabular-nums">{count(row.on_hand)}</td>
              <td className="py-2 tabular-nums">{count(row.reserved)}</td>
              <td className="py-2 tabular-nums">{count(row.on_hand - row.reserved - row.safety_buffer)}</td>
            </tr>
          ))}
        </tbody>
      </table>
      {observations.length > observedPreview ? (
        <Button variant="ghost" size="sm" onClick={() => setAll((current) => !current)}>
          {all ? `Chỉ hiện ${observedPreview} sản phẩm bán nhiều nhất` : `Xem tất cả ${count(observations.length)} sản phẩm`}
        </Button>
      ) : null}
      <p className="font-body text-caption text-graphite">Đơn vị: sản phẩm. Sắp xếp theo số đã bán, nhiều nhất trước.</p>
    </section>
  );
}

const methodLabels: Record<string, string> = {
  ses: 'SES (làm mịn mũ)', naive: 'Lặp lại tuần trước', tsb: 'TSB', ma91: 'Trung bình 91 ngày', glm: 'GLM', lgb: 'LightGBM', prior: 'Tiền huấn luyện',
  v2: 'Chronos + SES', lstm: 'LSTM nhỏ', ens: 'Tổ hợp', ensemble: 'Tổ hợp', ses_fallback: 'SES dự phòng (ít lịch sử)',
};

const rejectionLabels: Record<string, string> = {
  unknown_sku: 'SKU không có trong dữ liệu', duplicate_sku: 'trùng SKU', not_finite: 'số không hợp lệ', negative: 'số âm',
  band_inverted: 'khoảng dự báo bị đảo', q95_below_upper: 'mức 95% thấp hơn cận trên', bad_confidence: 'độ tin cậy ngoài 0–1',
  horizon_mismatch: 'sai tầm nhìn', unknown_method: 'phương pháp lạ', implausibly_high: 'cao bất thường so với lịch sử bán',
};

/** The buffer is ADVICE: nothing on this screen writes safety_buffer. A "0" is the policy's default, not a missing value. */
function BufferCell({ suggestion }: { suggestion?: AiBufferSuggestion }) {
  if (!suggestion) return <span>—</span>;
  if (suggestion.source === 'dynamic') return <span title={suggestion.reason}>+{count(suggestion.units)}</span>;
  if (suggestion.source === 'disabled') return <span title={suggestion.reason}>0 (tắt)</span>;
  return <span title={suggestion.reason}>—</span>;
}

/** Local-service forecasts report the nominal coverage of the band; hosted ones report a stated confidence. */
function ConfidenceCell({ row }: { row: AiForecast }) {
  const percent = Math.round(row.confidence * 100);
  if (row.method) return <span title="Xác suất lý thuyết để nhu cầu thật nằm trong khoảng Thấp–Cao">Khoảng {percent}%</span>;
  return <span>{percent}%</span>;
}

function daysOfCover(expectedUnits: number, horizonDays: number, sellable: number | undefined): string {
  if (sellable === undefined || expectedUnits <= 0) return '—';
  const days = sellable / (expectedUnits / horizonDays);
  if (!Number.isFinite(days)) return '—';
  return days > 365 ? 'trên 1 năm' : `${new Intl.NumberFormat('vi-VN', { maximumFractionDigits: 0 }).format(days)} ngày`;
}

/**
 * The forecast, in the order a seller reads it: which product, what it sold, what the AI expects, the range that is
 * usual, and how long the stock lasts. The technical columns (method, 95% level, confidence, buffer, basis) are one
 * click away, because they are for checking the AI, not for deciding what to do.
 */
function ForecastLedger({ forecasts, observations, horizonDays, windowDays }: { forecasts: AiForecast[]; observations: AiObservation[]; horizonDays: number; windowDays: number }) {
  const [details, setDetails] = useState(false);
  const [all, setAll] = useState(false);
  const showQ95 = forecasts.some((row) => row.q95_units !== undefined);
  const byVariant = new Map(observations.map((row) => [row.variant_id, row]));
  const ranked = [...forecasts].sort((a, b) => b.expected_units - a.expected_units);
  const relevant = ranked.filter((row) => row.expected_units >= negligibleUnits || (byVariant.get(row.variant_id)?.units_sold ?? 0) > 0);
  const hidden = forecasts.length - relevant.length;
  const shown = all ? relevant : relevant.slice(0, forecastPreview);
  return (
    <section aria-label="Dự báo của mô hình" className="flex flex-col gap-4">
      <header className="flex flex-col gap-2">
        <h3 className="font-display text-lg font-bold text-on-surface">Chi tiết từng sản phẩm · {horizonDays} ngày tới</h3>
        <p className="font-body text-caption text-graphite">
          {count(forecasts.length)} sản phẩm có dự báo. "Thường nằm trong khoảng": khoảng 8 trên 10 lần, số bán thật rơi vào đây; không phải cam kết.
        </p>
      </header>
      <div className="overflow-x-auto">
        <table className="w-full text-left font-body text-body-sm">
          <caption className="sr-only">Dự báo của mô hình</caption>
          <thead>
            <tr className="text-caption uppercase tracking-[0.1em] text-graphite">
              <th className="py-2">Sản phẩm</th>
              <th className="py-2">Đã bán {windowDays} ngày qua</th>
              <th className="py-2">AI đoán {horizonDays} ngày tới</th>
              <th className="py-2">Thường nằm trong khoảng</th>
              <th className="py-2">Kho đủ bán</th>
              {details ? (
                <>
                  <th className="py-2">Phương pháp</th>{showQ95 ? <th className="py-2">Mức 95%</th> : null}<th className="py-2">Tin cậy</th>
                  <th className="py-2">Buffer gợi ý</th><th className="py-2">Cơ sở</th>
                </>
              ) : null}
            </tr>
          </thead>
          <tbody>
            {shown.map((row) => {
              const observed = byVariant.get(row.variant_id);
              return (
                <tr key={row.variant_id} className="border-t border-outline-variant">
                  <td className="py-2 font-mono text-caption">{row.sku}</td>
                  <td className="py-2 tabular-nums">{observed ? count(observed.units_sold) : '—'}</td>
                  <td className="py-2 font-semibold tabular-nums text-on-surface">{units(row.expected_units)}</td>
                  <td className="py-2 tabular-nums">{units(row.lower_units)} – {units(row.upper_units)}</td>
                  <td className="py-2 tabular-nums">{daysOfCover(row.expected_units, horizonDays, observed ? observed.on_hand - observed.reserved - observed.safety_buffer : undefined)}</td>
                  {details ? (
                    <>
                      <td className="py-2">{row.method ? (methodLabels[row.method] ?? row.method) : '—'}</td>
                      {showQ95 ? <td className="py-2 tabular-nums">{row.q95_units !== undefined ? units(row.q95_units) : '—'}</td> : null}
                      <td className="py-2 tabular-nums"><ConfidenceCell row={row} /></td>
                      <td className="py-2 tabular-nums"><BufferCell suggestion={row.buffer_suggestion} /></td>
                      <td className="py-2 text-graphite">{row.rationale}</td>
                    </>
                  ) : null}
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      <div className="flex flex-wrap items-center gap-3">
        {relevant.length > forecastPreview ? (
          <Button variant="ghost" size="sm" onClick={() => setAll((current) => !current)}>
            {all ? `Chỉ hiện ${forecastPreview} sản phẩm có nhu cầu cao nhất` : `Xem tất cả ${count(relevant.length)} sản phẩm có bán`}
          </Button>
        ) : null}
        <Button variant="ghost" size="sm" onClick={() => setDetails((current) => !current)} aria-pressed={details}>
          {details ? 'Ẩn chi tiết kỹ thuật' : 'Hiện chi tiết kỹ thuật'}
        </Button>
      </div>
      {hidden > 0 ? (
        <p className="font-body text-caption text-graphite">
          {count(hidden)} sản phẩm hầu như không bán (AI đoán dưới {units(negligibleUnits)} cái trong {horizonDays} ngày tới, và không thuộc nhóm bán nhiều nhất) nên được ẩn.
        </p>
      ) : null}
    </section>
  );
}

const sellableOf = (row: AiObservation) => Math.max(0, row.on_hand - row.reserved - row.safety_buffer);

/**
 * The question a seller asks of a multi-day forecast: will the stock I have cover it? Ten best sellers, stock left as a
 * grey bar, the AI's number as an orange tick on the same axis.
 */
function StockCoverChart({ forecasts, observations, horizonDays }: { forecasts: AiForecast[]; observations: AiObservation[]; horizonDays: number }) {
  const byVariant = new Map(observations.map((row) => [row.variant_id, row]));
  const top = [...forecasts].sort((a, b) => b.expected_units - a.expected_units).slice(0, 10);
  if (top.length === 0) return null;
  return (
    <ChartCard label="Hàng còn lại so với dự báo" title={`Hàng còn lại có đủ bán ${horizonDays} ngày tới không?`}
      subtitle="10 sản phẩm AI đoán bán nhiều nhất. Vạch cam nằm ngoài thanh xám là hàng có thể không đủ.">
      <Legend items={[{ label: 'Còn bán được', shape: 'bar', color: viz.neutral }, { label: `AI dự báo ${horizonDays} ngày`, shape: 'line', color: viz.forecast }]} />
      <BarRows ariaLabel={`Còn bán được và AI dự báo ${horizonDays} ngày tới`} axisUnit="cái"
        rows={top.map((row) => {
          const observed = byVariant.get(row.variant_id);
          const sellable = observed ? sellableOf(observed) : 0;
          const short = row.expected_units > sellable;
          return {
            key: row.variant_id,
            label: row.sku,
            bars: [{ value: sellable, color: viz.neutral, name: 'còn bán được', text: `${count(sellable)} cái` }],
            marker: { value: row.expected_units, color: viz.forecast, name: `AI dự báo ${horizonDays} ngày`, text: `${units(row.expected_units)} cái (${units(row.lower_units)}–${units(row.upper_units)})` },
            end: short ? <span className="flex items-center justify-end gap-1 text-badge-blocked-text"><span className="material-symbols-outlined text-sm" aria-hidden="true">warning</span>thiếu {units(row.expected_units - sellable)}</span> : <span className="text-graphite">đủ</span>,
            note: `Đủ bán khoảng ${daysOfCover(row.expected_units, horizonDays, observed ? sellable : undefined)}.`,
          };
        })} />
    </ChartCard>
  );
}

function ForecastSummary({ live }: { live: AiRecommendation }) {
  const byVariant = new Map(live.observations.map((row) => [row.variant_id, row]));
  const expected = live.forecasts.reduce((sum, row) => sum + row.expected_units, 0);
  const short = live.forecasts.filter((row) => {
    const observed = byVariant.get(row.variant_id);
    return observed !== undefined && row.expected_units > sellableOf(observed);
  }).length;
  const sold = live.observations.reduce((sum, row) => sum + row.units_sold, 0);
  const sellable = live.observations.reduce((sum, row) => sum + sellableOf(row), 0);
  return (
    <StatRow label="Tóm tắt dự báo">
      <StatTile icon="insights" label={`AI dự báo ${live.horizon_days} ngày tới`} value={`${fmt1(expected)} cái`} detail={`${count(live.forecasts.length)} sản phẩm`} />
      <StatTile icon="warning" label="Có thể thiếu hàng" value={`${count(short)} sản phẩm`} tone={short > 0 ? 'warn' : 'good'}
        detail={short > 0 ? 'AI đoán bán nhiều hơn số còn bán được' : 'hàng còn lại đủ cho dự báo'} />
      <StatTile icon="shopping_bag" label={`Đã bán ${live.window_days} ngày qua`} value={`${count(sold)} cái`} detail="số thật, không phải dự báo" />
      <StatTile icon="inventory_2" label="Còn bán được" value={`${count(sellable)} cái`} detail="tồn kho − đang giữ − hàng dự phòng" />
    </StatRow>
  );
}

const horizonOptions = [{ key: '24h', label: '24 giờ' }, ...horizons.map((h) => ({ key: String(h), label: `${h} ngày` }))];

/** What the AI did NOT let through. A reader must be able to see that rows are missing and why. */
function ForecastGaps({ live }: { live: AiRecommendation }) {
  const rejected = live.rejected ?? [];
  const omitted = live.omitted ?? [];
  if (rejected.length === 0 && omitted.length === 0) return null;
  const reasons = Array.from(new Set(rejected.map((item) => rejectionLabels[item.reason] ?? item.reason)));
  return (
    <p aria-label="Dự báo bị bỏ qua" className="rounded-card bg-badge-blocked-bg px-5 py-4 font-body text-body-sm text-badge-blocked-text">
      {rejected.length > 0 ? <span><strong>{rejected.length} dự báo bị loại vì con số không hợp lý</strong> ({reasons.join('; ')}). </span> : null}
      {omitted.length > 0 ? <span><strong>{omitted.length} sản phẩm chưa được dự báo</strong> vì chưa đủ lịch sử bán. </span> : null}
      <span>Các sản phẩm này để trống, thay vì hiện một con số đoán bừa.</span>
    </p>
  );
}

export function AIPage({ mode, canChange = false }: { mode: DemoMode; canChange?: boolean }) {
  const [tab, setTab] = useState<AISectionTab>(() => aiSectionFromSearch(window.location.search));
  function selectTab(value: AISectionTab) {
    setTab(value);
    const url = new URL(window.location.href);
    url.searchParams.set('section', value);
    window.history.replaceState(window.history.state, '', url);
  }
  const [filters, setFilters] = useState<RecommendationFilters>(initialRecommendationFilters);
  const [horizon, setHorizon] = useState<number>(7);
  // AI-01: the tab opens on the 24-hour period. The 7/14/30-day forecast stays one click away and keeps loading
  // underneath, because the Allocation tab lists its SKUs from that response.
  const [show24h, setShow24h] = useState(true);
  const [demoBatch, setDemoBatch] = useState('');
  const [skuContext, setSkuContext] = useState<SkuContext>({});
  function openSku(section: 'recommendations' | 'stock-mode', context: SkuContext) {
    setSkuContext(context);
    setShow24h(true);
    selectTab(section);
  }
  const [category, setCategory] = useState<string>('all');

  // Wrapped for the same reason as Reports: two shapes, one slot, discriminated by a key
  // rather than by a cast that could be wrong.
  // The registry is a separate request because it has to be answerable when the forecast is
  // not: with no provider configured there is no forecast, and that is exactly the state the
  // Models tab exists to explain.
  const features = useApiResource(
    (signal) => getAiFeatures(signal),
    () => Promise.resolve(undefined),
    mode,
  );

  const forecast = useApiResource<AiRecommendation, { items: ReturnType<typeof getRecommendations> extends Promise<infer T> ? T : never }>(
    (signal) => getAiRecommendations({
      horizon_days: horizon,
      ...(category === 'all' ? {} : { category }),
    }, signal),
    (currentMode) => getRecommendations(currentMode).then((items) => ({ items })),
    mode,
    [horizon, category],
  );

  const isApi = forecast.source === 'api';
  const live = isApi ? (forecast.value as AiRecommendation | null) : null;
  const fallbackValue = !isApi ? forecast.value as { items: Awaited<ReturnType<typeof getRecommendations>> } | null : null;
  const fixtureItems = fallbackValue?.items ?? null;
  const filtered = fixtureItems ? filterRecommendations(fixtureItems, { ...filters, query: filters.query }) : [];

  const categoryOptions = live?.category_options ?? [];
  const ready = live?.ready === true;

  return (
    <section className="mx-auto flex w-full max-w-[1240px] flex-col gap-6 py-8">
      <AIHeader section={tab} />
      <AISectionTabs value={tab} onChange={selectTab} />
      {!isHMDemo && canChange && (tab === 'today' || tab === 'stock-mode') && (
        <ScenarioLink variantId={skuContext.variantId} />
      )}
      {tab === 'today' ? (
        <TodayPanel runId={demoBatch} canApply={canChange} focusId={demoBatch ? skuContext.variantId : undefined} onOpenAll={() => selectTab('stock-mode')}
          onOpenForecast={(context) => openSku('recommendations', context)} onOpenSettings={() => selectTab('models')}
          tools={<ToolLinks onOpen={selectTab} />}>
          {isHMDemo && canChange ? <HMDemoPanel selected={skuContext.variantId} onResult={(result, sku) => {
            setSkuContext({ variantId: result.variant_id, sku, date: result.date });
            setDemoBatch(result.batch);
            forecast.refresh();
          }} /> : null}
        </TodayPanel>
      ) : null}

      {tab === 'listing-review' ? <Suspense fallback={<LoadingState label="Đang tải đối chiếu sản phẩm…" />}><ListingReviewPanel /></Suspense> : null}

      {tab === 'recommendations' ? (
        <div className="flex flex-col gap-5">
          <div className="flex flex-wrap items-center gap-3">
            <div className="flex max-w-full flex-wrap rounded-control border border-outline-variant bg-surface-container-low p-0.5 font-body text-body-sm font-semibold" role="group" aria-label="Tầm nhìn dự báo">
              {horizonOptions.map((option) => {
                const active = option.key === '24h' ? show24h : !show24h && String(horizon) === option.key;
                return (
                  <button key={option.key} type="button" aria-pressed={active} disabled={option.key !== '24h' && !isApi && option.key !== '7'}
                    onClick={() => { if (option.key === '24h') setShow24h(true); else { setShow24h(false); setHorizon(Number(option.key)); } }}
                    className={`min-h-10 rounded-md px-2 font-body text-body-sm font-semibold sm:px-4 disabled:cursor-not-allowed disabled:opacity-40 ${active ? 'bg-carbon text-pure-white shadow-sm' : 'text-graphite hover:text-on-surface'}`}>
                    {option.label}
                  </button>
                );
              })}
            </div>
            {!show24h ? (
              <>
                <label className="font-body text-body-sm text-graphite" htmlFor="ai-category">Nhóm</label>
                <select
                  id="ai-category"
                  className="rounded-control border border-outline-variant px-3 py-2 font-body text-body-sm"
                  value={category}
                  onChange={(event) => setCategory(event.target.value)}
                >
                  <option value="all">Tất cả nhóm</option>
                  {(isApi ? categoryOptions : ['footwear', 'leather', 'apparel']).map((option) => (
                    <option key={option} value={option}>{categoryLabel(option)}</option>
                  ))}
                </select>
              </>
            ) : null}
          </div>

          {show24h ? <SkuForecast24h initial={skuContext} onContextChange={setSkuContext}
            onOpenStock={(context) => openSku('stock-mode', context)} /> : null}

          {!show24h ? (<>
          {/* The notice sits above the history on purpose. A reader who sees only the table
              would have no way to know the forecast half of this screen is missing. */}
          {isApi ? (ready ? (
            <p aria-label="Trạng thái dự báo" className="rounded-card border border-outline-variant bg-pure-white px-5 py-3 font-body text-body-sm text-on-surface-variant">
              <span className="material-symbols-outlined mr-1.5 align-[-3px] text-base text-badge-progress-text" aria-hidden="true">check_circle</span>
              <strong className="text-on-surface">Dự báo sẵn sàng.</strong>
              <span>{live?.as_of ? ` Dựa trên số bán đến hết ngày ${viDate(live.as_of)}.` : ''} Mô hình {live?.model}{live?.model_version ? ` (${live.model_version})` : ''}, cập nhật {live ? viDateTime(live.generated_at) : ''}.</span>
              {live?.fallback_from ? <span> Mô hình chính ({live.fallback_from}) không phản hồi nên đang dùng mô hình dự phòng.</span> : null}
              {live?.simulated_training_data ? <span> Mô hình này được huấn luyện trên dữ liệu mô phỏng.</span> : null}
            </p>
          ) : (
            <p aria-label="Trạng thái dự báo" className="rounded-card bg-badge-blocked-bg px-5 py-4 font-body text-body-sm text-badge-blocked-text">
              <strong>Không có dự báo.</strong>
              {live?.reason === 'unverified_sales' ? <span> Chưa có SKU với lịch sử bán đã xác minh đủ trên các kênh vận hành.</span> : <span> Chưa có mô hình dự báo nào được kết nối, nên các con số bên dưới không phải dự đoán. Bảng bên dưới là nhu cầu đã ghi nhận trong {live?.window_days} ngày qua.</span>}
            </p>
          )) : null}

          {forecast.loading ? <LoadingState label={isApi ? 'Đang tải nhu cầu bán hàng…' : 'Đang tải đề xuất…'} /> : null}
          {!forecast.loading && forecast.fixtureError ? <ErrorState error={forecast.fixtureError} retry={forecast.refresh} /> : null}
          {!forecast.loading && !forecast.fixtureError && !isApi ? (
            <>
              <AIMetricGrid />
              <RecommendationFiltersPanel filters={filters} onChange={setFilters} />
              <div className="flex flex-wrap items-center justify-between gap-3">
                <p className="font-body text-body-sm text-graphite"><strong className="text-on-surface">{filtered.length}</strong> đề xuất phù hợp</p>
                {filtersActive(filters) ? <Button variant="ghost" size="sm" onClick={() => setFilters(initialRecommendationFilters)}>Đặt lại bộ lọc</Button> : null}
              </div>
              {fixtureItems && fixtureItems.length === 0 ? <EmptyState title="Chưa có khuyến nghị" detail="Hiện chưa có đề xuất nào." /> : null}
              {fixtureItems && fixtureItems.length > 0 && filtered.length === 0 ? <EmptyState title="Không có đề xuất phù hợp" detail="Thử đổi SKU, trạng thái hoặc loại gợi ý." /> : null}
              {filtered.length > 0 ? <RecommendationGrid items={filtered} onOpen={(id) => navigate(href({ name: 'ai-detail', id }))} /> : null}
            </>
          ) : null}
          {isApi && live ? (
            <div className="flex flex-col gap-5">
              {ready && live.forecasts.length > 0 ? <ForecastSummary live={live} /> : null}
              {ready ? <ForecastGaps live={live} /> : null}
              {ready && live.forecasts.length > 0 ? <StockCoverChart forecasts={live.forecasts} observations={live.observations} horizonDays={live.horizon_days} /> : null}
              {ready && live.forecasts.length > 0 ? (
                <div className="rounded-card border border-outline-variant bg-pure-white p-5">
                  <ForecastLedger forecasts={live.forecasts} observations={live.observations} horizonDays={live.horizon_days} windowDays={live.window_days} />
                </div>
              ) : null}
              {ready && live.forecasts.length > 0 ? (
                <details className="rounded-card border border-outline-variant bg-pure-white px-5 py-4">
                  <summary className="cursor-pointer font-body text-body-sm font-semibold text-on-surface">Số bán thực tế {live.window_days} ngày qua (không phải dự báo)</summary>
                  <div className="mt-4"><ObservedDemand observations={live.observations} windowDays={live.window_days} /></div>
                </details>
              ) : (
                <div className="rounded-card border border-outline-variant bg-pure-white p-5"><ObservedDemand observations={live.observations} windowDays={live.window_days} /></div>
              )}
            </div>
          ) : null}
          </>) : null}
        </div>
      ) : null}
      {tab === 'stock-mode' ? <StockModePanel key={demoBatch} canApply={canChange} onOpenSettings={() => selectTab('models')}
        initial={skuContext} onContextChange={setSkuContext} onOpenForecast={(context) => openSku('recommendations', context)} /> : null}
      {tab === 'allocation' ? <AllocationProposalPanel variants={live?.allocation_variants ?? live?.observations ?? []} /> : null}
      {tab === 'models' ? (
        <div className="flex flex-col gap-4">
          <AiSettingsPanel mode={mode} canChange={canChange} onChanged={forecast.refresh} />
          {/* The hosted-provider registry is an optional extra and is empty in most deployments. Collapsed, so three
              "not connected" rows do not read as a broken screen above the choices people actually use. */}
          <details className="rounded-card border border-metric-ink bg-pure-white p-4 sm:px-5">
            <summary className="cursor-pointer font-body text-body-sm font-semibold text-on-surface">Nhà cung cấp mô hình bên ngoài (tuỳ chọn)</summary>
            <div className="mt-4">
              <ModelRegistry
                registry={features.source === 'api' ? features.value as AiFeatureRegistry | null : null}
                loading={features.loading}
                error={features.fixtureError}
                retry={features.refresh}
              />
            </div>
          </details>
          <details className="rounded-card border border-metric-ink bg-pure-white p-4 sm:px-5">
            <summary className="cursor-pointer font-body text-body-sm font-semibold text-on-surface">Khi AI gặp sự cố, hệ thống làm gì?</summary>
            <div className="mt-4"><AIFailureStates /></div>
          </details>
        </div>
      ) : null}
      {tab === 'sync-health' ? <SyncHealthPanel mode={mode} /> : null}
    </section>
  );
}

function ToolLinks({ onOpen }: { onOpen: (section: AISectionTab) => void }) {
  return (
    <nav aria-label="Công cụ khác" className="grid gap-1 rounded-card border border-metric-ink bg-pure-white p-2 shadow-metric">
      <h3 className="px-2 pt-2 font-display text-base font-bold text-on-surface">Công cụ khác</h3>
      {aiTools.map((tool) => (
        <button key={tool.section} type="button" onClick={() => onOpen(tool.section)} className="flex items-start gap-3 rounded-control p-2 text-left font-body hover:bg-surface-container-low">
          <span className="material-symbols-outlined mt-0.5 text-xl text-graphite" aria-hidden="true">{tool.icon}</span>
          <span className="min-w-0"><span className="block text-body-sm font-semibold text-on-surface">{tool.title}</span><span className="block text-caption text-graphite">{tool.text}</span></span>
        </button>
      ))}
    </nav>
  );
}

function filtersActive(filters: RecommendationFilters): boolean {
  return filters.query.trim() !== '' || filters.status !== 'all' || filters.kind !== 'all';
}
