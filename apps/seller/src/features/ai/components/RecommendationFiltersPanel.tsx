import { Card } from '../../../components/ui/Card';
import { Input } from '../../../components/ui/Input';
import { Select } from '../../../components/ui/Select';
import type { RecommendationFilters } from '../ai.types';

export function RecommendationFiltersPanel({ filters, onChange }: { filters: RecommendationFilters; onChange: (filters: RecommendationFilters) => void }) {
  return <Card className="grid grid-cols-1 gap-3 p-4 md:grid-cols-[2fr_1fr_1fr]"><Input label="Tìm recommendation" value={filters.query} onChange={(event) => onChange({ ...filters, query: event.target.value })} placeholder="SKU, gateway, module hoặc model…" leading={<span className="material-symbols-outlined text-xl">search</span>} /><Select label="Trạng thái review" value={filters.status} onChange={(event) => onChange({ ...filters, status: event.target.value as RecommendationFilters['status'] })}><option value="all">Tất cả trạng thái</option><option value="review_required">Cần review</option><option value="stable">Ổn định</option><option value="ready">Policy preview</option><option value="unavailable">Không khả dụng</option></Select><Select label="Loại insight" value={filters.kind} onChange={(event) => onChange({ ...filters, kind: event.target.value as RecommendationFilters['kind'] })}><option value="all">Tất cả loại</option><option value="safety_buffer">Safety buffer</option><option value="sync_anomaly">Sync anomaly</option><option value="demand_forecast">Demand forecast</option><option value="burst_protection">Burst protection</option></Select></Card>;
}
