import type { Product } from '../features/shared/types';

export const products: Product[] = [
  { id: '00000000-0000-4000-8000-000000000001', name: 'Áo khoác Urban', status: 'active', category: 'Áo khoác', variants: [{ id: '10000000-0000-4000-8000-000000000001', sku: 'JACKET-URBAN-BLK-M', color: 'Đen', size: 'M' }, { id: '10000000-0000-4000-8000-000000000002', sku: 'JACKET-URBAN-BGE-L', color: 'Be', size: 'L' }] },
  { id: '00000000-0000-4000-8000-000000000002', name: 'Áo thun Essential', status: 'active', category: 'Áo thun', variants: [{ id: '10000000-0000-4000-8000-000000000003', sku: 'TEE-ESS-WHT-S', color: 'Trắng', size: 'S' }] },
  { id: '00000000-0000-4000-8000-000000000003', name: 'Túi Weekend', status: 'draft', category: 'Phụ kiện', variants: [] },
];
