import type { Metric } from '../../types/metric';
import type { InventoryState, ProductChannelId, ProductStatus } from './product.types';

export const productMetrics: readonly Metric[] = [
  { id: 'master-sku', label: 'Master SKU', value: '1.482', detail: '+14 trong tuần', icon: 'qr_code_2', tone: 'success' },
  { id: 'listings', label: 'Listing hoạt động', value: '4.120', detail: '96,8% ổn định', icon: 'storefront' },
  { id: 'low-stock', label: 'Cảnh báo sắp hết', value: '24', detail: 'Cần nhập thêm', icon: 'warning', tone: 'warning' },
  { id: 'out-of-stock', label: 'Buffer hết hàng', value: '9', detail: 'Kênh đã tạm dừng', icon: 'block', tone: 'danger' },
];

export const categoryOptions = ['all', 'Giày thể thao', 'Áo / Tops', 'Áo khoác', 'Đồ da', 'Phụ kiện'] as const;

export const statusOptions: readonly { value: ProductStatus | 'all'; label: string }[] = [
  { value: 'all', label: 'Tất cả trạng thái' },
  { value: 'active', label: 'Đang bán' },
  { value: 'draft', label: 'Bản nháp' },
  { value: 'under_review', label: 'Đang duyệt' },
  { value: 'archived', label: 'Đã lưu trữ' },
];

export const channelOptions: readonly { value: ProductChannelId | 'all'; label: string }[] = [
  { value: 'all', label: 'Tất cả kênh' },
  { value: 'shopee', label: 'Shopee' },
  { value: 'tiktok', label: 'TikTok Shop' },
  { value: 'lazada', label: 'Lazada' },
  { value: 'web', label: 'Web Store' },
  { value: 'pos', label: 'Retail POS' },
];

export const inventoryOptions: readonly { value: InventoryState | 'all'; label: string }[] = [
  { value: 'all', label: 'Tất cả mức tồn' },
  { value: 'healthy', label: 'Tồn kho tốt' },
  { value: 'low', label: 'Sắp hết hàng' },
  { value: 'critical', label: 'Tồn kho nguy cấp' },
  { value: 'out_of_stock', label: 'Hết hàng' },
];
