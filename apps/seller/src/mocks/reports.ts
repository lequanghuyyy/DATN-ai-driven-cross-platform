import type { ReportFixture, ReportMetricFixture } from '../features/reports/report.types';

const metrics = (orders: string, units: string, cancelled: string, velocity: string, lowStock: string): ReportMetricFixture[] => [
  { id: 'orders', label: 'Total orders', value: orders, detail: 'Supplied snapshot total', tone: 'success', icon: 'receipt_long' },
  { id: 'units', label: 'Units sold', value: units, detail: 'Supplied gross units', tone: 'neutral', icon: 'package_2' },
  { id: 'cancelled', label: 'Cancelled', value: cancelled, detail: 'Fixture cancellation label', tone: 'neutral', icon: 'cancel' },
  { id: 'velocity', label: 'Sales velocity', value: velocity, detail: 'Display-ready rate', tone: 'success', icon: 'speed' },
  { id: 'inventory', label: 'Current inventory', value: '14,820', detail: 'Template aggregate fixture', tone: 'neutral', icon: 'warehouse' },
  { id: 'low-stock', label: 'Low stock SKUs', value: lowStock, detail: 'Fixture warning set', tone: 'warning', icon: 'warning' },
];

const sevenDayChannels = [
  { id: 'shopee' as const, name: 'Shopee Sandbox / Live', code: 'SP', ordersDisplay: '1,192 orders', shareDisplay: '42%', barClass: 'w-[42%]', colorClass: 'bg-on-tertiary-container' },
  { id: 'tiktok' as const, name: 'TikTok Shop APAC', code: 'TT', ordersDisplay: '880 orders', shareDisplay: '31%', barClass: 'w-[31%]', colorClass: 'bg-carbon' },
  { id: 'pos' as const, name: 'Physical POS · D1', code: 'POS', ordersDisplay: '512 orders', shareDisplay: '18%', barClass: 'w-[18%]', colorClass: 'bg-badge-neutral-text' },
  { id: 'lazada' as const, name: 'Lazada SG Direct', code: 'LZ', ordersDisplay: '256 orders', shareDisplay: '9%', barClass: 'w-[9%]', colorClass: 'bg-secondary' },
];

export const reportFixture: ReportFixture = {
  snapshots: {
    today: {
      period: 'today', periodLabel: 'Today · fixture snapshot', capturedAt: '2026-10-03 14:02 UTC', metrics: metrics('443', '486', '4', '443 units/d', '7 SKUs'),
      salesPoints: [
        { label: '08:00', ordersDisplay: '42 orders', unitsDisplay: '46 units', barClass: 'w-[32%]' },
        { label: '10:00', ordersDisplay: '68 orders', unitsDisplay: '72 units', barClass: 'w-[52%]' },
        { label: '12:00', ordersDisplay: '91 orders', unitsDisplay: '98 units', barClass: 'w-[70%]' },
        { label: '14:00', ordersDisplay: '128 orders', unitsDisplay: '141 units', barClass: 'w-full', highlight: true },
        { label: '16:00', ordersDisplay: '74 orders', unitsDisplay: '82 units', barClass: 'w-[58%]' },
        { label: '18:00', ordersDisplay: '40 orders', unitsDisplay: '47 units', barClass: 'w-[31%]' },
      ],
      channelShares: sevenDayChannels.map((channel) => ({ ...channel, ordersDisplay: channel.id === 'shopee' ? '186 orders' : channel.id === 'tiktok' ? '137 orders' : channel.id === 'pos' ? '80 orders' : '40 orders' })),
      observations: [
        { id: 'today-1', label: 'Velocity note', source: 'TikTok fixture', title: '14:00 is the supplied peak window', detail: 'The source template attributes apparel velocity to campaign traffic; no campaign API validates the cause.', tone: 'growth' },
        { id: 'today-2', label: 'Inventory note', source: 'SKU fixture', title: 'SHOE-001-BLK-42 remains below the supplied buffer', detail: 'ATS and threshold values are display-ready fields, not recalculated by this report.', tone: 'risk' },
        { id: 'today-3', label: 'Transport note', source: 'Gateway fixture', title: 'No runtime synchronization evidence', detail: 'The current API has no event ledger, aggregate telemetry or marketplace adapter.', tone: 'neutral' },
      ],
      footer: 'Today snapshot · 443 supplied orders · no runtime aggregation',
    },
    '7d': {
      period: '7d', periodLabel: 'Last 7 days · fixture snapshot', capturedAt: '2026-10-03 14:02 UTC', metrics: metrics('2,840', '3,118', '34', '405 units/d', '7 SKUs'),
      salesPoints: [
        { label: 'Mon', ordersDisplay: '380 orders', unitsDisplay: '418 units', barClass: 'w-[70%]' },
        { label: 'Tue', ordersDisplay: '410 orders', unitsDisplay: '449 units', barClass: 'w-[76%]' },
        { label: 'Wed', ordersDisplay: '395 orders', unitsDisplay: '432 units', barClass: 'w-[73%]' },
        { label: 'Thu', ordersDisplay: '440 orders', unitsDisplay: '482 units', barClass: 'w-[81%]' },
        { label: 'Fri', ordersDisplay: '540 orders', unitsDisplay: '592 units', barClass: 'w-full', highlight: true },
        { label: 'Sat', ordersDisplay: '510 orders', unitsDisplay: '559 units', barClass: 'w-[94%]' },
        { label: 'Sun', ordersDisplay: '443 orders', unitsDisplay: '486 units', barClass: 'w-[82%]' },
      ],
      channelShares: sevenDayChannels,
      observations: [
        { id: 'week-1', label: 'Growth notice', source: 'TikTok fixture', title: 'Apparel velocity is labelled +34%', detail: 'Campaign attribution comes from the source template and is not backed by an advertising or order aggregate endpoint.', tone: 'growth' },
        { id: 'week-2', label: 'Critical stock', source: 'Inventory fixture', title: 'Silk Crepe Shirt carries ATS -3', detail: 'Negative ATS is a supplied fixture value. The frontend does not derive it from the displayed columns.', tone: 'risk' },
        { id: 'week-3', label: 'Latency note', source: 'Shopee fixture', title: 'P95 latency is labelled 1.4s', detail: 'No gateway metrics endpoint or SSE stream exists to verify this template value.', tone: 'neutral' },
      ],
      footer: '7-day snapshot · 2,840 supplied orders · 3,118 supplied units',
    },
    '30d': {
      period: '30d', periodLabel: 'Last 30 days · fixture snapshot', capturedAt: '2026-10-03 14:02 UTC', metrics: metrics('11,420', '12,684', '128', '423 units/d', '19 SKUs'),
      salesPoints: [
        { label: 'W1', ordersDisplay: '2,510 orders', unitsDisplay: '2,772 units', barClass: 'w-[78%]' },
        { label: 'W2', ordersDisplay: '2,680 orders', unitsDisplay: '2,955 units', barClass: 'w-[83%]' },
        { label: 'W3', ordersDisplay: '2,940 orders', unitsDisplay: '3,258 units', barClass: 'w-[91%]' },
        { label: 'W4', ordersDisplay: '3,210 orders', unitsDisplay: '3,566 units', barClass: 'w-full', highlight: true },
        { label: 'D29–30', ordersDisplay: '80 orders', unitsDisplay: '133 units', barClass: 'w-[18%]' },
      ],
      channelShares: [
        { ...sevenDayChannels[0]!, ordersDisplay: '4,682 orders', shareDisplay: '41%', barClass: 'w-[41%]' },
        { ...sevenDayChannels[1]!, ordersDisplay: '3,655 orders', shareDisplay: '32%', barClass: 'w-[32%]' },
        { ...sevenDayChannels[2]!, ordersDisplay: '2,056 orders', shareDisplay: '18%', barClass: 'w-[18%]' },
        { ...sevenDayChannels[3]!, ordersDisplay: '1,027 orders', shareDisplay: '9%', barClass: 'w-[9%]' },
      ],
      observations: [
        { id: 'month-1', label: 'Mix shift', source: 'Channel fixture', title: 'Shopee remains the supplied lead channel', detail: 'The 41% share is a fixture snapshot, not an aggregate from deployed order data.', tone: 'growth' },
        { id: 'month-2', label: 'Stock watch', source: 'Inventory fixture', title: '19 SKUs carry low-stock labels', detail: 'This count is supplied for presentation and cannot be reconciled against the single-SKU inventory endpoint.', tone: 'risk' },
        { id: 'month-3', label: 'Coverage note', source: 'Report fixture', title: 'No month-end close evidence', detail: 'Settlements, returns, refunds and immutable report snapshots are not implemented.', tone: 'neutral' },
      ],
      footer: '30-day snapshot · 11,420 supplied orders · no month-end close',
    },
  },
  skus: [
    { id: 'sku-1', product: 'AeroGlide Runner', variant: 'Size 42 · Black Obsidian', sku: 'SHOE-001-BLK-42', category: 'footwear', channel: 'shopee', unitsSoldDisplay: '612', onHandDisplay: '140', reservedDisplay: '85', bufferDisplay: '40', atsDisplay: '15', status: 'low', topChannelDisplay: 'Shopee · 58%' },
    { id: 'sku-2', product: 'Minimalist Leather Tote', variant: 'Tan Caramel · One size', sku: 'BAG-204-TAN-OS', category: 'leather', channel: 'tiktok', unitsSoldDisplay: '488', onHandDisplay: '520', reservedDisplay: '42', bufferDisplay: '50', atsDisplay: '428', status: 'stable', topChannelDisplay: 'TikTok · 44%' },
    { id: 'sku-3', product: 'Nordic Oxford Derbies', variant: 'Size 41 · Espresso Grain', sku: 'SHOE-112-ESP-41', category: 'footwear', channel: 'pos', unitsSoldDisplay: '394', onHandDisplay: '310', reservedDisplay: '28', bufferDisplay: '30', atsDisplay: '252', status: 'stable', topChannelDisplay: 'POS D1 · 62%' },
    { id: 'sku-4', product: 'Silk Crepe Tailored Shirt', variant: 'Size M · Charcoal Deep', sku: 'APP-045-CHR-MD', category: 'apparel', channel: 'shopee', unitsSoldDisplay: '315', onHandDisplay: '48', reservedDisplay: '36', bufferDisplay: '15', atsDisplay: '-3', status: 'critical', topChannelDisplay: 'Shopee · 71%' },
    { id: 'sku-5', product: 'Chronograph Automatic 38mm', variant: 'Matte Silver · Steel Mesh', sku: 'ACC-908-SLV-38', category: 'accessories', channel: 'lazada', unitsSoldDisplay: '284', onHandDisplay: '195', reservedDisplay: '14', bufferDisplay: '25', atsDisplay: '156', status: 'stable', topChannelDisplay: 'Lazada · 52%' },
  ],
  gateways: [
    { id: 'performance', title: 'Gateway performance', label: 'Template telemetry', facts: [{ label: 'Total sync events', value: '142,890 fixture' }, { label: 'Success rate', value: '99.2% fixture' }, { label: 'P95 latency', value: '1.4s fixture' }, { label: 'Conflicts', value: '1 fixture event' }], note: 'No metrics endpoint or event bus is deployed.' },
    { id: 'failures', title: 'Failure breakdown', label: 'Supplied distribution', facts: [{ label: 'Rate limit', value: '48%' }, { label: 'Timeout', value: '28%' }, { label: 'Missing mapping', value: '16%' }, { label: 'Auth handshake', value: '8%' }], note: 'No retry queue exists; percentages are not runtime observations.' },
    { id: 'diagnostics', title: 'Gateway diagnostics', label: 'Runtime boundary', facts: [{ label: 'Marketplace adapter', value: 'Not deployed' }, { label: 'SSE stream', value: 'Not deployed' }, { label: 'Audit export', value: 'Not deployed' }, { label: 'Reconciliation job', value: 'Not deployed' }], note: 'Use Sync Center for static forensic fixtures only.' },
  ],
};
