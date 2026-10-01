import { useCallback } from 'react';
import { getChannel, type DemoMode } from '../../mocks/mock-api';
import { navigate } from '../../app/routes';
import { MockDataNotice } from '../../components/common/MockDataNotice';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { PageHeader } from '../../components/common/PageHeader';
import { useMockData } from '../shared/useMockData';

export function ChannelDetailPage({ id, mode }: { id: string; mode: DemoMode }) {
  const loadChannel = useCallback((currentMode: DemoMode) => getChannel(id, currentMode), [id]);
  const { value: channel, error, loading, refresh } = useMockData(loadChannel, mode);
  return <section className="page"><button className="text-action back-link" type="button" onClick={() => navigate('/channels')}>← Kênh bán</button><PageHeader eyebrow="INTEGRATIONS / CHANNEL DETAIL" title={channel?.name ?? 'Chi tiết kênh'} description="Capability và trạng thái đồng bộ chỉ đọc." /><MockDataNotice />
    {loading ? <LoadingState /> : error ? <ErrorState error={error} retry={refresh} /> : !channel ? <EmptyState title="Không tìm thấy kênh" detail="Dữ liệu mẫu không có channel được yêu cầu." /> : <article className="detail-card"><div className="record-card-top"><span className={`status-tag status-${channel.status}`}>{channel.status}</span><span>{channel.type}</span></div><h2>{channel.summary}</h2><dl className="definition-list"><div><dt>SKU mappings</dt><dd>{channel.mapping_count}</dd></div><div><dt>Last sync</dt><dd>{channel.last_sync}</dd></div></dl><p className="field-note">Retry sync và reauthorize chỉ được bật sau khi backend có endpoint đã xác thực.</p></article>}</section>;
}
