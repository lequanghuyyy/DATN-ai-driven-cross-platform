import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, expect, it } from 'vitest';
import { ProductApiDetailView } from './ProductApiDetailView';
import type { ProductApiDetail } from '../product.detail.api';

afterEach(cleanup);

it('distinguishes a draft from a disabled variant in the table and cards', () => {
  const stock = { onHand: 0, reserved: 0, safetyBuffer: 0, availableToSell: 0 };
  const variant = {
    ...stock, color: 'BLACK', colorDescription: '', size: 'EU-42', priceMinor: 590000, barcode: '',
    isActive: false, variantIsActive: true, id: 'v1', sku: 'SHOE-42',
  };
  const product: ProductApiDetail = {
    ...stock, id: 'p', name: 'Giày', currency: 'VND', productVersion: 1, status: 'draft',
    category: '', brand: '', description: '', shortDescription: '', attributes: {}, condition: '',
    masterSku: 'SHOE', weightGrams: null, lengthMM: null, widthMM: null, heightMM: null, variantCount: 2,
    variants: [variant, { ...variant, id: 'v2', sku: 'SHOE-43', size: 'EU-43', variantIsActive: false }],
  };
  render(<ProductApiDetailView product={product} onEditVariant={() => {}} />);
  expect(screen.getAllByText('Chưa mở bán')).toHaveLength(2);
  expect(screen.getAllByText('Biến thể ngừng bán')).toHaveLength(2);
  expect(screen.queryByText('Sản phẩm ngừng bán')).toBeNull();
});
