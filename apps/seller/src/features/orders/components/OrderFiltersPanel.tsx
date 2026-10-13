import { Card } from '../../../components/ui/Card';
import { Input } from '../../../components/ui/Input';
import { Select } from '../../../components/ui/Select';
import type { OrderFilters } from '../order.types';

export function OrderFiltersPanel({ filters, onChange, isApi, channels }:
  {
    filters: OrderFilters;
    onChange: (filters: OrderFilters) => void;
    /**
     * The live API carries no customer location, no prototype fulfillment vocabulary and no
     * fixture calendar, so those three controls are REMOVED rather than disabled or left
     * offering values the server has never heard of. A filter that silently matches nothing
     * is the most misleading control a screen can have.
     */
    isApi?: boolean;
    /** Channel codes actually present in the loaded page, so the list cannot promise a filter that returns nothing. */
    channels?: readonly string[];
  }) {
  if (isApi) {
    return (
      <Card className="grid grid-cols-1 gap-3 p-4 md:grid-cols-2 xl:grid-cols-[3fr_1fr]">
        <Input label="Tìm kiếm order ledger" value={filters.query} onChange={(event) => onChange({ ...filters, query: event.target.value })} placeholder="Reference, external ID, khách hàng…" leading={<span className="material-symbols-outlined text-xl">search</span>} />
        <Select label="Kênh" value={filters.channel} onChange={(event) => onChange({ ...filters, channel: event.target.value as OrderFilters['channel'] })}>
          <option value="all">Tất cả kênh</option>
          {(channels ?? []).map((code) => <option key={code} value={code}>{code}</option>)}
        </Select>
      </Card>
    );
  }
  return <Card className="grid grid-cols-1 gap-3 p-4 md:grid-cols-2 xl:grid-cols-[2fr_repeat(3,1fr)]"><Input label="Tìm kiếm order ledger" value={filters.query} onChange={(event) => onChange({ ...filters, query: event.target.value })} placeholder="Order ID, khách hàng hoặc SKU…" leading={<span className="material-symbols-outlined text-xl">search</span>} /><Select label="Kênh" value={filters.channel} onChange={(event) => onChange({ ...filters, channel: event.target.value as OrderFilters['channel'] })}><option value="all">Tất cả kênh</option><option value="shopee">Shopee</option><option value="tiktok">TikTok Shop</option><option value="pos">Retail POS</option><option value="lazada">Lazada</option><option value="web">Online Cart</option></Select><Select label="Ngày fixture" value={filters.date} onChange={(event) => onChange({ ...filters, date: event.target.value as OrderFilters['date'] })}><option value="all">Tất cả ngày</option><option value="today">02/10/2026</option><option value="previous">Trước 02/10/2026</option></Select><Select label="Fulfillment" value={filters.fulfillment} onChange={(event) => onChange({ ...filters, fulfillment: event.target.value as OrderFilters['fulfillment'] })}><option value="all">Tất cả trạng thái</option><option value="processing">Processing / Pick list</option><option value="awaiting_dispatch">Awaiting dispatch</option><option value="in_transit">In transit</option><option value="delivered">Delivered</option><option value="pending_clearance">Pending clearance</option><option value="cancelled">Cancelled</option></Select></Card>;
}
