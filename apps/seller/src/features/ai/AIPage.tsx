import { useState } from 'react';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { MockDataNotice } from '../../components/common/MockDataNotice';
import { Button } from '../../components/ui/Button';
import { getAiFeatures, getAiRecommendations, type AiFeatureRegistry, type AiForecast, type AiObservation, type AiRecommendation } from '../../api/ai';
import { getRecommendations, type DemoMode } from '../../mocks/mock-api';
import { href, navigate } from '../../app/routes';
import { useApiResource } from '../shared/useApiResource';
import { AIFailureStates } from './components/AIFailureStates';
import { AIGuardrail } from './components/AIGuardrail';
import { AIHeader } from './components/AIHeader';
import { AISectionTabs, type AISectionTab } from './components/AISectionTabs';
import { ModelRegistry } from './components/ModelRegistry';
import { RecommendationFiltersPanel } from './components/RecommendationFiltersPanel';
import { RecommendationGrid } from './components/RecommendationGrid';
import { AIMetricGrid } from './components/AIMetricGrid';
import type { RecommendationFilters } from './ai.types';
import { filterRecommendations, initialRecommendationFilters } from './ai.utils';

const horizons = [7, 14, 30] as const;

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
function ObservedDemand({ observations, windowDays, currency }: { observations: AiObservation[]; windowDays: number; currency: string }) {
  if (observations.length === 0) {
    return <EmptyState title="Không có dữ liệu nhu cầu" detail="Chưa có biến thể đang bán nào trong nhóm đã chọn." />;
  }
  const sold = observations.reduce((total, row) => total + row.units_sold, 0);
  const sellable = observations.reduce((total, row) => total + row.on_hand - row.reserved - row.safety_buffer, 0);
  return (
    <section aria-label="Nhu cầu quan sát đọc từ Go API" className="flex flex-col gap-4">
      <header className="flex flex-col gap-2">
        <h2 className="font-display text-xl font-bold text-on-surface">Nhu cầu quan sát · {windowDays} ngày gần nhất</h2>
        <p className="font-body text-body-sm text-graphite">
          Đã bán <strong className="text-on-surface">{count(sold)}</strong> sản phẩm trên {count(observations.length)} biến thể · còn bán được {count(sellable)}. Đây là dữ liệu lõi đã ghi, không phải dự báo.
        </p>
      </header>
      <table className="w-full text-left font-body text-body-sm">
        <caption className="sr-only">Nhu cầu quan sát đọc từ Go API</caption>
        <thead>
          <tr className="text-caption uppercase tracking-[0.1em] text-graphite">
            <th className="py-2">SKU</th><th className="py-2">Nhóm</th><th className="py-2">Đã bán</th>
            <th className="py-2">Tồn</th><th className="py-2">Giữ</th><th className="py-2">Bán được</th>
          </tr>
        </thead>
        <tbody>
          {observations.map((row) => (
            <tr key={row.variant_id} className="border-t border-line">
              <td className="py-2 font-mono text-caption">{row.sku}</td>
              {/* Straight from products.category. A SKU that reads like footwear is still not
                  footwear until someone filed it under a category. */}
              <td className="py-2">{row.category === '' ? '—' : row.category}</td>
              <td className="py-2 tabular-nums">{count(row.units_sold)}</td>
              <td className="py-2 tabular-nums">{count(row.on_hand)}</td>
              <td className="py-2 tabular-nums">{count(row.reserved)}</td>
              <td className="py-2 tabular-nums">{count(row.on_hand - row.reserved - row.safety_buffer)}</td>
            </tr>
          ))}
        </tbody>
      </table>
      <p className="font-body text-caption text-graphite">Đơn vị: sản phẩm. Tiền tệ hệ thống: {currency}.</p>
    </section>
  );
}

function ForecastLedger({ forecasts }: { forecasts: AiForecast[] }) {
  return (
    <section aria-label="Dự báo từ nhà cung cấp mô hình" className="flex flex-col gap-4">
      <header>
        <h2 className="font-display text-xl font-bold text-on-surface">Dự báo từ nhà cung cấp</h2>
        <p className="font-body text-body-sm text-graphite">{forecasts.length} SKU được mô hình trả lời. Khoảng dự báo là khoảng tin cậy, không phải cam kết.</p>
      </header>
      <table className="w-full text-left font-body text-body-sm">
        <caption className="sr-only">Dự báo từ nhà cung cấp mô hình</caption>
        <thead>
          <tr className="text-caption uppercase tracking-[0.1em] text-graphite">
            <th className="py-2">SKU</th><th className="py-2">Kỳ vọng</th><th className="py-2">Thấp</th>
            <th className="py-2">Cao</th><th className="py-2">Tin cậy</th><th className="py-2">Cơ sở</th>
          </tr>
        </thead>
        <tbody>
          {forecasts.map((row) => (
            <tr key={row.variant_id} className="border-t border-line">
              <td className="py-2 font-mono text-caption">{row.sku}</td>
              <td className="py-2 tabular-nums">{units(row.expected_units)}</td>
              <td className="py-2 tabular-nums">{units(row.lower_units)}</td>
              <td className="py-2 tabular-nums">{units(row.upper_units)}</td>
              <td className="py-2 tabular-nums">{Math.round(row.confidence * 100)}%</td>
              <td className="py-2 text-graphite">{row.rationale}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </section>
  );
}

export function AIPage({ mode }: { mode: DemoMode }) {
  const [tab, setTab] = useState<AISectionTab>('recommendations');
  const [filters, setFilters] = useState<RecommendationFilters>(initialRecommendationFilters);
  const [horizon, setHorizon] = useState<number>(7);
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
    <section className="mx-auto flex w-full max-w-[1240px] flex-col gap-7 py-8">
      <AIHeader />
      <AIGuardrail />
      <MockDataNotice
        source={forecast.source}
        className="mb-0"
        detail={isApi
          ? 'Nhu cầu quan sát đọc từ Go API. Dự báo chỉ xuất hiện khi có nhà cung cấp mô hình và nó đã trả lời; không có dự báo thì màn hình nói thẳng là không có.'
          : 'Chưa kết nối API runtime. Recommendation, model registry, scores, fallback và evidence bên dưới đều là typed fixture.'}
      />
      <AISectionTabs value={tab} onChange={setTab} />

      {tab === 'recommendations' ? (
        <div className="flex flex-col gap-5">
          <div className="flex flex-wrap items-center gap-3">
            <div className="flex flex-wrap gap-2" role="group" aria-label="Tầm nhìn dự báo">
              {horizons.map((option) => (
                <Button key={option} size="sm" variant={horizon === option ? 'primary' : 'secondary'} onClick={() => setHorizon(option)} disabled={!isApi}>
                  {option} ngày
                </Button>
              ))}
            </div>
            <label className="font-body text-body-sm text-graphite" htmlFor="ai-category">Nhóm</label>
            <select
              id="ai-category"
              className="rounded-control border border-line px-3 py-2 font-body text-body-sm"
              value={category}
              onChange={(event) => setCategory(event.target.value)}
            >
              <option value="all">Tất cả nhóm</option>
              {(isApi ? categoryOptions : ['footwear', 'leather', 'apparel']).map((option) => (
                <option key={option} value={option}>{option}</option>
              ))}
            </select>
          </div>

          {/* The notice sits above the history on purpose. A reader who sees only the table
              would have no way to know the forecast half of this screen is missing. */}
          {isApi ? (ready ? (
            <p aria-label="Trạng thái dự báo" className="rounded-card bg-badge-progress-bg px-5 py-4 font-body text-body-sm text-badge-progress-text">
              <strong>Dự báo từ {live?.provider} · {live?.model}</strong>
              <span> — nhà cung cấp đã trả lời lúc {live?.generated_at.slice(0, 16).replace('T', ' ')}.</span>
            </p>
          ) : (
            <p aria-label="Trạng thái dự báo" className="rounded-card bg-badge-blocked-bg px-5 py-4 font-body text-body-sm text-badge-blocked-text">
              <strong>Không có dự báo.</strong>
              <span> Không có nhà cung cấp mô hình nào được cấu hình, nên không có con số nào dưới đây là dự đoán. Bảng bên dưới là nhu cầu đã ghi trong {live?.window_days} ngày qua.</span>
            </p>
          )) : null}

          {forecast.loading ? <LoadingState label={isApi ? 'Đang đọc nhu cầu quan sát từ Go API…' : 'Đang tải recommendation fixtures…'} /> : null}
          {!forecast.loading && forecast.fixtureError ? <ErrorState error={forecast.fixtureError} retry={forecast.refresh} /> : null}
          {!forecast.loading && !forecast.fixtureError && !isApi ? (
            <>
              <AIMetricGrid />
              <RecommendationFiltersPanel filters={filters} onChange={setFilters} />
              <div className="flex flex-wrap items-center justify-between gap-3">
                <p className="font-body text-body-sm text-graphite"><strong className="text-on-surface">{filtered.length}</strong> recommendations phù hợp</p>
                {filtersActive(filters) ? <Button variant="ghost" size="sm" onClick={() => setFilters(initialRecommendationFilters)}>Đặt lại bộ lọc</Button> : null}
              </div>
              {fixtureItems && fixtureItems.length === 0 ? <EmptyState title="Chưa có khuyến nghị" detail="Không có AI recommendation fixture trong chế độ hiện tại." /> : null}
              {fixtureItems && fixtureItems.length > 0 && filtered.length === 0 ? <EmptyState title="Không có recommendation phù hợp" detail="Thử đổi SKU, trạng thái hoặc loại insight." /> : null}
              {filtered.length > 0 ? <RecommendationGrid items={filtered} onOpen={(id) => navigate(href({ name: 'ai-detail', id }))} /> : null}
            </>
          ) : null}
          {isApi && live ? (
            <div className="flex flex-col gap-7">
              <ObservedDemand observations={live.observations} windowDays={live.window_days} currency="VND" />
              {ready && live.forecasts.length > 0 ? <ForecastLedger forecasts={live.forecasts} /> : null}
            </div>
          ) : null}
        </div>
      ) : null}
      {tab === 'models' ? (
        <ModelRegistry
          registry={features.source === 'api' ? features.value as AiFeatureRegistry | null : null}
          loading={features.loading}
          error={features.fixtureError}
          retry={features.refresh}
        />
      ) : null}
      {tab === 'failures' ? <AIFailureStates /> : null}
    </section>
  );
}

function filtersActive(filters: RecommendationFilters): boolean {
  return filters.query.trim() !== '' || filters.status !== 'all' || filters.kind !== 'all';
}