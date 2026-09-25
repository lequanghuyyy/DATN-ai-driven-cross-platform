import type { Recommendation } from '../features/shared/types';

export const recommendations: Recommendation[] = [
  { id: '40000000-0000-4000-8000-000000000001', module: 'Safety buffer review', title: 'Kiểm tra buffer cho JACKET-URBAN-BLK-M', status: 'review_required', model_version: 'mock-model v0.1', last_run: '2026-09-25T09:45:00Z', summary: 'Đề xuất mẫu để minh họa màn review; không tác động tồn kho.' },
  { id: '40000000-0000-4000-8000-000000000002', module: 'Sync health monitor', title: 'Theo dõi trạng thái đồng bộ', status: 'ready', model_version: 'mock-model v0.1', last_run: '2026-09-24T18:10:00Z', summary: 'Tóm tắt mẫu cho luồng AI skeleton.' },
];
