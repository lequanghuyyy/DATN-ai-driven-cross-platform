import { useCallback } from 'react';
import { navigate } from '../../app/routes';
import { MockDataNotice } from '../../components/common/MockDataNotice';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { Button } from '../../components/ui/Button';
import { Card } from '../../components/ui/Card';
import { getChannel, type DemoMode } from '../../mocks/mock-api';
import { useMockData } from '../shared/useMockData';
import { ChannelDetailHeader } from './components/ChannelDetailHeader';
import { ChannelEvidencePanel } from './components/ChannelEvidencePanel';
import { ChannelMappingLedger } from './components/ChannelMappingLedger';

export function ChannelDetailPage({ id, mode }: { id: string; mode: DemoMode }) {
  const loadChannel = useCallback((currentMode: DemoMode) => getChannel(id, currentMode), [id]);
  const { value: channel, error, loading, refresh } = useMockData(loadChannel, mode);
  if (loading) return <section className="mx-auto py-8"><LoadingState label="Đang tải endpoint fixture…" /></section>;
  if (error) return <section className="mx-auto grid max-w-[1200px] gap-4 py-8"><ErrorState error={error} retry={refresh} /></section>;
  if (!channel) return <section className="mx-auto grid max-w-[1200px] gap-4 py-8"><Button variant="ghost" onClick={() => navigate('/channels')} className="justify-self-start">← Kênh bán</Button><EmptyState title="Không tìm thấy kênh" detail="Dữ liệu mẫu không có channel được yêu cầu." /></section>;
  return <section className="mx-auto flex w-full max-w-[1200px] flex-col gap-6 py-8"><ChannelDetailHeader channel={channel} /><MockDataNotice detail="Endpoint facts, permissions, mappings và sync timestamps là fixture. Backend marketplace_connected hiện false và chưa triển khai channel API." className="mb-0" /><ChannelEvidencePanel channel={channel} /><ChannelMappingLedger channel={channel} /><Card variant="muted" className="flex flex-col justify-between gap-4 sm:flex-row sm:items-center"><div><h2 className="font-display text-lg font-bold text-on-surface">Sync jobs</h2><p className="mt-1 font-body text-body-sm text-graphite">Không có deployed sync-job read hoặc command endpoint.</p></div><Button disabled title="Chưa có sync-job API">Yêu cầu sync</Button></Card></section>;
}
