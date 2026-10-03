import type { SyncEventFixture, SyncEventHealth, SyncEventKind, SyncEventStatus, SyncFilters, SyncSection } from './sync.types';

export const initialSyncFilters: SyncFilters = { query: '', channel: 'all', status: 'all', kind: 'all', health: 'all' };

export const syncStatusLabels: Record<SyncEventStatus, string> = {
  confirmed: 'Confirmed fixture', processing: 'Processing fixture', conflict: 'Conflict lock fixture', retrying: 'Retrying fixture', failed: 'Mapping missing fixture',
};

export const syncKindLabels: Record<SyncEventKind, string> = {
  inventory_changed: 'Inventory changed', order_reserved: 'Order reserved', buffer_adjusted: 'Buffer adjusted', mass_push: 'Mass push', sku_ingestion: 'SKU ingestion webhook', stock_depleted: 'Zero stock depleted',
};

export const syncHealthLabels: Record<SyncEventHealth, string> = {
  optimal: 'Optimal fixture', degraded: 'Degraded fixture', discrepancy: 'Discrepancy fixture',
};

export function filterSyncEvents(events: SyncEventFixture[], filters: SyncFilters, section: SyncSection): SyncEventFixture[] {
  const query = filters.query.trim().toLowerCase();
  return events.filter((event) => {
    const sectionMatch = section === 'errors'
      ? ['conflict', 'retrying', 'failed'].includes(event.status)
      : section === 'reconciliation'
        ? event.health === 'discrepancy'
        : true;
    const queryMatch = !query || [event.id, event.correlationId, event.sku, event.product, event.source, event.destination].some((value) => value.toLowerCase().includes(query));
    return sectionMatch && queryMatch && (filters.channel === 'all' || event.channel === filters.channel) && (filters.status === 'all' || event.status === filters.status) && (filters.kind === 'all' || event.kind === filters.kind) && (filters.health === 'all' || event.health === filters.health);
  });
}
