import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ShopifyProductExportPanel } from './ShopifyProductExportPanel';
import type { ProductApiDetail } from '../product.detail.api';

const api = vi.hoisted(() => ({ getShopifyStatus: vi.fn(), pushShopifyProduct: vi.fn() }));
vi.mock('../../../api/shopify', () => api);

const connected = {
  enabled: true, connected: true, currency_compatible: true, product_write_enabled: true,
};

const product = (overrides: Partial<ProductApiDetail> = {}): ProductApiDetail => ({
  id: '10000000-0000-4000-8000-000000000001', name: 'Test shoe', category: 'FOOTWEAR', brand: '',
  description: '', masterSku: 'TEST-SHOE', currency: 'VND', status: 'active', variantCount: 1,
  onHand: 0, reserved: 0, safetyBuffer: 0, availableToSell: 0,
  variants: [{ id: '20000000-0000-4000-8000-000000000001', sku: 'TEST-SHOE-BLK-41', color: 'BLACK',
    colorDescription: '', size: '41', priceMinor: 500000, barcode: '', isActive: true, variantIsActive: true,
    onHand: 0, reserved: 0, safetyBuffer: 0, availableToSell: 0 }],
  ...overrides,
});

beforeEach(() => {
  api.getShopifyStatus.mockResolvedValue(connected);
  api.pushShopifyProduct.mockResolvedValue({ product_id: 'gid://shopify/Product/9001', title: 'Test shoe', status: 'DRAFT', variant_count: 1 });
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe('ShopifyProductExportPanel', () => {
  it('pushes one Core product as a Shopify draft after the gates pass', async () => {
    render(<ShopifyProductExportPanel product={product()} />);
    const button = await screen.findByRole('button', { name: 'Đồng bộ sản phẩm này' });
    await waitFor(() => expect(button).toBeEnabled());
    fireEvent.click(button);
    await waitFor(() => expect(api.pushShopifyProduct).toHaveBeenCalledWith(product().id));
    expect(await screen.findByRole('status')).toHaveTextContent('lên Shopify ở trạng thái bản nháp');
  });

  it('blocks export until Shopify currency matches VND', async () => {
    api.getShopifyStatus.mockResolvedValue({ ...connected, currency_compatible: false });
    render(<ShopifyProductExportPanel product={product()} />);
    const button = await screen.findByRole('button', { name: 'Đồng bộ sản phẩm này' });
    await waitFor(() => expect(button).toBeDisabled());
    expect(screen.getByText('Đổi tiền tệ Shopify sang VND rồi kiểm tra kết nối lại.')).toBeInTheDocument();
    expect(api.pushShopifyProduct).not.toHaveBeenCalled();
  });

  it('blocks export when a variant has no price', async () => {
    render(<ShopifyProductExportPanel product={product({ variants: [{ ...product().variants[0]!, priceMinor: null }] })} />);
    expect(await screen.findByText(/giá cho từng biến thể/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Đồng bộ sản phẩm này' })).toBeDisabled();
  });
});
