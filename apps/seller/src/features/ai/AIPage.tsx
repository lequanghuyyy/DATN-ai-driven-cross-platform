import { useDeferredValue, useState } from 'react';
import { href, navigate } from '../../app/routes';
import { MockDataNotice } from '../../components/common/MockDataNotice';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { Button } from '../../components/ui/Button';
import { getRecommendations, type DemoMode } from '../../mocks/mock-api';
import { useMockData } from '../shared/useMockData';
import { AIFailureStates } from './components/AIFailureStates';
import { AIGuardrail } from './components/AIGuardrail';
import { AIHeader } from './components/AIHeader';
import { AIMetricGrid } from './components/AIMetricGrid';
import { AISectionTabs, type AISectionTab } from './components/AISectionTabs';
import { ModelRegistry } from './components/ModelRegistry';
import { RecommendationFiltersPanel } from './components/RecommendationFiltersPanel';
import { RecommendationGrid } from './components/RecommendationGrid';
import type { RecommendationFilters } from './ai.types';
import { filterRecommendations, initialRecommendationFilters } from './ai.utils';

export function AIPage({ mode }: { mode: DemoMode }) {
  const { value, error, loading, refresh } = useMockData(getRecommendations, mode);
  const [tab, setTab] = useState<AISectionTab>('recommendations');
  const [filters, setFilters] = useState<RecommendationFilters>(initialRecommendationFilters);
  const deferredQuery = useDeferredValue(filters.query);
  const recommendations = value ?? [];
  const filtered = filterRecommendations(recommendations, { ...filters, query: deferredQuery });
  const filtersActive = filters.query.trim() !== '' || filters.status !== 'all' || filters.kind !== 'all';
  return <section className="mx-auto flex w-full max-w-[1240px] flex-col gap-7 py-8"><AIHeader /><AIGuardrail /><MockDataNotice detail="Chưa kết nối API runtime. Recommendation, model registry, scores, fallback và evidence bên dưới đều là typed fixture." className="mb-0" /><AIMetricGrid /><AISectionTabs value={tab} onChange={setTab} />
    {tab === 'recommendations' ? <><RecommendationFiltersPanel filters={filters} onChange={setFilters} /><div className="flex flex-wrap items-center justify-between gap-3"><p className="font-body text-body-sm text-graphite"><strong className="text-on-surface">{filtered.length}</strong> recommendations phù hợp</p>{filtersActive ? <Button variant="ghost" size="sm" onClick={() => setFilters(initialRecommendationFilters)}>Đặt lại bộ lọc</Button> : null}</div>{loading ? <LoadingState label="Đang tải recommendation fixtures…" /> : null}{!loading && error ? <ErrorState error={error} retry={refresh} /> : null}{!loading && !error && recommendations.length === 0 ? <EmptyState title="Chưa có khuyến nghị" detail="Không có AI recommendation fixture trong chế độ hiện tại." /> : null}{!loading && !error && recommendations.length > 0 && filtered.length === 0 ? <EmptyState title="Không có recommendation phù hợp" detail="Thử đổi SKU, trạng thái hoặc loại insight." /> : null}{!loading && !error && filtered.length > 0 ? <RecommendationGrid items={filtered} onOpen={(id) => navigate(href({ name: 'ai-detail', id }))} /> : null}</> : null}
    {tab === 'models' ? <ModelRegistry /> : null}
    {tab === 'failures' ? <AIFailureStates /> : null}
  </section>;
}
