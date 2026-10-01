import { getRecommendations, type DemoMode } from '../../mocks/mock-api';
import { href, navigate } from '../../app/routes';
import { MockDataNotice } from '../../components/common/MockDataNotice';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { PageHeader } from '../../components/common/PageHeader';
import { useMockData } from '../shared/useMockData';

export function AIPage({ mode }: { mode: DemoMode }) {
  const { value, error, loading, refresh } = useMockData(getRecommendations, mode);
  return <section className="page"><PageHeader eyebrow="AI / REVIEW SURFACE" title="AI" description="Placeholder cho recommendation và model metadata; không chạy AI thật." /><MockDataNotice />
    {loading ? <LoadingState /> : error ? <ErrorState error={error} retry={refresh} /> : !value?.length ? <EmptyState title="Chưa có khuyến nghị" detail="Không có AI recommendation mẫu trong chế độ hiện tại." /> : <div className="record-grid">{value.map(recommendation => <article className="record-card accent-card" key={recommendation.id}><div className="record-card-top"><span className="status-tag">{recommendation.status}</span><span>{recommendation.model_version}</span></div><h2>{recommendation.title}</h2><p>{recommendation.summary}</p><small>{recommendation.module} · {recommendation.last_run}</small><button className="text-action" type="button" onClick={() => navigate(href({ name: 'ai-detail', id: recommendation.id }))}>Xem chi tiết →</button></article>)}</div>}</section>;
}
