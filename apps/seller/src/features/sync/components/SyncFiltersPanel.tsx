import { Input } from '../../../components/ui/Input';
import { Select } from '../../../components/ui/Select';
import type { SyncFilters } from '../sync.types';

export function SyncFiltersPanel({ filters, onChange }: { filters: SyncFilters; onChange: (filters: SyncFilters) => void }) {
  return (
    <section className="grid gap-4 rounded-card border border-outline-variant/60 bg-pure-white p-4 shadow-card" aria-label="Bộ lọc sync fixture">
      <Input aria-label="Tìm sync event" value={filters.query} onChange={(event) => onChange({ ...filters, query: event.target.value })} placeholder="Event ID, correlation ID, SKU, product hoặc node…" leading={<span className="material-symbols-outlined text-xl" aria-hidden="true">search</span>} />
      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        <Select label="Channel scope" value={filters.channel} onChange={(event) => onChange({ ...filters, channel: event.target.value as SyncFilters['channel'] })}><option value="all">All fixture channels</option><option value="shopee">Shopee</option><option value="tiktok">TikTok</option><option value="lazada">Lazada</option><option value="pos">POS</option><option value="shopify">Shopify</option></Select>
        <Select label="Event status" value={filters.status} onChange={(event) => onChange({ ...filters, status: event.target.value as SyncFilters['status'] })}><option value="all">All statuses</option><option value="confirmed">Confirmed</option><option value="processing">Processing</option><option value="conflict">Conflict</option><option value="retrying">Retrying</option><option value="failed">Failed</option></Select>
        <Select label="Event kind" value={filters.kind} onChange={(event) => onChange({ ...filters, kind: event.target.value as SyncFilters['kind'] })}><option value="all">All event kinds</option><option value="inventory_changed">Inventory changed</option><option value="order_reserved">Order reserved</option><option value="buffer_adjusted">Buffer adjusted</option><option value="mass_push">Mass push</option><option value="sku_ingestion">SKU ingestion</option><option value="stock_depleted">Stock depleted</option></Select>
        <Select label="Evidence health" value={filters.health} onChange={(event) => onChange({ ...filters, health: event.target.value as SyncFilters['health'] })}><option value="all">All health labels</option><option value="optimal">Optimal</option><option value="degraded">Degraded</option><option value="discrepancy">Discrepancy</option></Select>
      </div>
    </section>
  );
}
