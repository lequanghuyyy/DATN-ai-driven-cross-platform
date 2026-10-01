import { useCallback } from 'react';
import { getRecommendation, type DemoMode } from '../../mocks/mock-api';
import { navigate } from '../../app/routes';
import { MockDataNotice } from '../../components/common/MockDataNotice';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { PageHeader } from '../../components/common/PageHeader';
import { useMockData } from '../shared/useMockData';

export function RecommendationDetailPage({ id, mode }: { id: string; mode: DemoMode }) {
  const loadRecommendation = useCallback((currentMode: DemoMode) => getRecommendation(id, currentMode), [id]);
  const { value: recommendation, error, loading, refresh } = useMockData(loadRecommendation, mode);
  return <section className="page"><button className="text-action back-link" type="button" onClick={() => navigate('/ai')}>← AI</button><PageHeader eyebrow="AI / RECOMMENDATION" title={recommendation?.title ?? 'Chi tiết đề xuất'} description="Bề mặt review, không có thao tác trực tiếp lên inventory." /><MockDataNotice />
    {loading ? <LoadingState /> : error ? <ErrorState error={error} retry={refresh} /> : !recommendation ? <EmptyState title="Không tìm thấy đề xuất" detail="Dữ liệu mẫu không có recommendation được yêu cầu." /> : <article className="detail-card accent-card"><div className="record-card-top"><span className="status-tag">{recommendation.status}</span><span>{recommendation.model_version}</span></div><h2>{recommendation.module}</h2><p>{recommendation.summary}</p><dl className="definition-list"><div><dt>Last run</dt><dd>{recommendation.last_run}</dd></div><div><dt>Policy action</dt><dd>Chưa có API runtime</dd></div></dl></article>}</section>;
}
