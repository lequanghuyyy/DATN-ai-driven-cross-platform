import type { SalesChannel } from '../features/shared/types';

export const channels: SalesChannel[] = [
  { id: '30000000-0000-4000-8000-000000000001', name: 'POS demo', type: 'Nội bộ', status: 'connected', last_sync: '2026-09-25T10:30:00Z', mapping_count: 3, summary: 'Kênh mô phỏng cho luồng skeleton.' },
  { id: '30000000-0000-4000-8000-000000000002', name: 'TikTok Shop', type: 'Marketplace', status: 'disconnected', last_sync: '2026-09-25T00:00:00Z', mapping_count: 0, summary: 'Chưa có sandbox authorization.' },
  { id: '30000000-0000-4000-8000-000000000003', name: 'Shopee', type: 'Marketplace', status: 'error', last_sync: '2026-09-24T15:20:00Z', mapping_count: 0, summary: 'Mock lỗi kết nối; không gọi marketplace thật.' },
];
