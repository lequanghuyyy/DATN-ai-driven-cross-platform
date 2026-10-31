import { useEffect, useState } from 'react';
import { listChannelMappings, listChannels, type ChannelMapping, type Channel } from '../../../../api/channels';
import { navigate } from '../../../../app/routes';
import { EmptyState, ErrorState, LoadingState } from '../../../../components/common/ScreenState';
import { StatusBadge } from '../../../../components/common/StatusBadge';
import { Button } from '../../../../components/ui/Button';
import { Card } from '../../../../components/ui/Card';

type Evidence = { channel: Channel; mapping: ChannelMapping };

export function InventoryChannelEvidence({ sku }: { sku: string }) {
  const [rows, setRows] = useState<Evidence[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<unknown>(null);
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    setLoading(true);
    setError(null);
    void (async () => {
      const channels = await listChannels({ limit: 100 }, controller.signal);
      const evidence: Evidence[] = [];
      for (const channel of channels.items) {
        let cursor: string | undefined;
        do {
          const page = await listChannelMappings(channel.id, { limit: 100, ...(cursor ? { cursor } : {}) }, controller.signal);
          for (const mapping of page.items) if (mapping.canonical_sku.toLocaleLowerCase('en') === sku.toLocaleLowerCase('en')) evidence.push({ channel, mapping });
          cursor = page.nextCursor ?? undefined;
        } while (cursor && !controller.signal.aborted);
      }
      if (!controller.signal.aborted) setRows(evidence);
    })().catch((cause: unknown) => { if (!controller.signal.aborted) setError(cause); })
      .finally(() => { if (!controller.signal.aborted) setLoading(false); });
    return () => controller.abort();
  }, [sku, attempt]);

  return <Card className="grid min-w-0 gap-4 p-5">
    <header className="flex flex-wrap items-start justify-between gap-3"><div><h2 className="font-display text-lg font-bold text-on-surface">SKU trên các kênh</h2><p className="mt-1 font-body text-body-sm text-graphite">Mapping và lần đồng bộ mới nhất từ dữ liệu backend.</p></div><Button variant="secondary" size="sm" onClick={() => setAttempt((value) => value + 1)} loading={loading}>Làm mới</Button></header>
    {loading ? <LoadingState label="Đang đối chiếu mapping theo SKU…" /> : null}
    {!loading && error ? <ErrorState error={error} retry={() => setAttempt((value) => value + 1)} /> : null}
    {!loading && !error && rows.length === 0 ? <EmptyState title="Chưa có mapping theo SKU này" detail="Không tìm thấy mapping trong các kênh đã cấu hình." /> : null}
    {!loading && !error && rows.length > 0 ? <div className="grid gap-3 sm:grid-cols-2">{rows.map(({ channel, mapping }) => {
      const tone = mapping.mapping_status === 'verified' && !mapping.drifted && !mapping.sync_pending ? 'success' : mapping.mapping_status === 'needs_attention' || mapping.drifted ? 'danger' : 'warning';
      const status = mapping.mapping_status === 'verified' ? 'Mapping đã xác minh' : mapping.mapping_status === 'needs_attention' ? 'Cần xử lý mapping' : mapping.mapping_status === 'stale' ? 'Mapping cũ' : 'Mapping chưa xác minh';
      const sync = mapping.latest_sync_status ? `${mapping.latest_sync_status}${mapping.latest_sync_error_code ? ` · ${mapping.latest_sync_error_code}` : ''}` : 'Chưa có lần đồng bộ được ghi nhận';
      return <article key={`${channel.id}-${mapping.variant_id}`} className="grid min-w-0 gap-3 rounded-control border border-line p-4">
        <div className="flex items-start justify-between gap-2"><div className="min-w-0"><strong className="block truncate text-sm text-on-surface">{channel.name}</strong><span className="font-mono text-xs text-graphite">{mapping.external_sku || mapping.canonical_sku}</span></div><StatusBadge tone={tone}>{mapping.listed ? 'Đang đăng' : 'Chưa đăng'}</StatusBadge></div>
        <p className="text-xs text-graphite">{status}{mapping.issue_reason ? ` · ${mapping.issue_reason}` : ''}</p>
        <dl className="grid grid-cols-2 gap-2 text-xs"><div><dt className="text-graphite">Tồn mục tiêu</dt><dd className="font-semibold text-on-surface">{mapping.target_quantity ?? 'Chưa có'}</dd></div><div><dt className="text-graphite">Đồng bộ gần nhất</dt><dd className="break-words font-semibold text-on-surface">{sync}</dd></div></dl>
        <Button variant="ghost" size="sm" onClick={() => navigate(`/channels/${channel.id}?tab=products`)} className="justify-self-start">Mở kênh và mapping</Button>
      </article>;
    })}</div> : null}
  </Card>;
}
