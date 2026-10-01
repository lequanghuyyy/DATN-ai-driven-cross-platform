import { getChannels, type DemoMode } from '../../mocks/mock-api';
import { href, navigate } from '../../app/routes';
import { MockDataNotice } from '../../components/common/MockDataNotice';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { PageHeader } from '../../components/common/PageHeader';
import { useMockData } from '../shared/useMockData';

export function ChannelsPage({ mode }: { mode: DemoMode }) {
  const { value, error, loading, refresh } = useMockData(getChannels, mode);
  return <section className="page"><PageHeader eyebrow="INTEGRATIONS / CHANNELS" title="Kênh bán" description="Trạng thái kênh mô phỏng; không kết nối hoặc gọi marketplace thật." /><MockDataNotice />
    {loading ? <LoadingState /> : error ? <ErrorState error={error} retry={refresh} /> : !value?.length ? <EmptyState title="Chưa cấu hình kênh" detail="Kết nối sandbox và quyền marketplace chưa có trong runtime hiện tại." /> : <div className="record-grid">{value.map(channel => <article className="record-card" key={channel.id}><div className="record-card-top"><span className={`status-tag status-${channel.status}`}>{channel.status}</span><span>{channel.type}</span></div><h2>{channel.name}</h2><p>{channel.summary}</p><small>{channel.mapping_count} mapping · Đồng bộ: {channel.last_sync}</small><button className="text-action" type="button" onClick={() => navigate(href({ name: 'channel-detail', id: channel.id }))}>Xem trạng thái →</button></article>)}</div>}</section>;
}
