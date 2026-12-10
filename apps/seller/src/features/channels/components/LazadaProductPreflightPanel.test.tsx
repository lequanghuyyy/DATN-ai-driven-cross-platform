import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import type { LazadaProductSpec } from '../../../api/lazada';
import type { ProductApiDetail } from '../../products/product.detail.api';
import { LazadaProductPreflightPanel } from './LazadaProductPreflightPanel';

const api = vi.hoisted(() => ({ specification: vi.fn(), images: vi.fn(), brands: vi.fn(), save: vi.fn() }));
vi.mock('../../../api/lazada', () => ({
  getLazadaSpecification: api.specification, getLazadaProductImages: api.images, getLazadaBrands: api.brands,
  saveLazadaSpecification: api.save, prepareLazadaProductImages: vi.fn(), preflightLazadaProduct: vi.fn(), publishLazadaProduct: vi.fn(),
}));
vi.mock('./LazadaCategoryPanel', () => ({ LazadaCategoryPanel: ({ onSelect }: { onSelect: (id: string, path: string, attrs: []) => void }) => <button onClick={() => onSelect('20', 'New category', [])}>Change category</button> }));

const product: ProductApiDetail = {
  id: 'product', productVersion: 1, name: 'Test', category: '', brand: '', description: '', shortDescription: '', attributes: {},
  weightGrams: null, lengthMM: null, widthMM: null, heightMM: null, condition: '', masterSku: '', currency: 'VND', status: 'active',
  variantCount: 0, onHand: 0, reserved: 0, safetyBuffer: 0, availableToSell: 0, variants: [],
};
const spec: LazadaProductSpec = { category_id: '10', brand_id: '1', brand_name: 'Test', attributes: {}, expected_core_version: 1, metadata_version: 1, skus: [] };
beforeEach(() => {
  api.specification.mockResolvedValue({ spec, core_version: 1, stale: false });
  api.images.mockResolvedValue({ items: [], issues: [], accepted: 0, product_images: 0, variant_images: 0 });
  api.brands.mockResolvedValue({ data: [] });
  api.save.mockImplementation(async (_channel: string, _product: string, saved: LazadaProductSpec) => ({ spec: saved, core_version: 1, stale: false }));
});
afterEach(() => { cleanup(); vi.resetAllMocks(); });

it.each([['Yes', 'Người bán tự giao (DBS/SOF)'], ['No', 'Vận chuyển qua Lazada']])('saves %s and preserves it when changing category', async (value, label) => {
  const summary = vi.fn();
  render(<LazadaProductPreflightPanel channelId="channel" product={product} canWrite onSummaryChange={summary} />);
  const select = await screen.findByRole('combobox', { name: 'Hình thức vận chuyển Lazada' });
  await waitFor(() => expect(select).toBeEnabled());
  fireEvent.change(select, { target: { value } });
  fireEvent.click(screen.getByRole('button', { name: 'Change category' }));
  expect(select).toHaveValue(value);
  fireEvent.click(screen.getByRole('button', { name: 'Lưu cấu hình' }));
  await waitFor(() => expect(api.save).toHaveBeenCalledWith('channel', 'product', expect.objectContaining({ attributes: { delivery_option_sof: value }, category_id: '20' })));
  expect(summary).toHaveBeenLastCalledWith(expect.objectContaining({ deliveryMode: label }));
});

it('preserves old shipping configuration until the seller explicitly chooses', async () => {
  render(<LazadaProductPreflightPanel channelId="channel" product={product} canWrite />);
  const select = await screen.findByRole('combobox', { name: 'Hình thức vận chuyển Lazada' });
  await waitFor(() => expect(select).toBeEnabled());
  expect(select).toHaveValue('');
  fireEvent.click(screen.getByRole('button', { name: 'Lưu cấu hình' }));
  await waitFor(() => expect(api.save).toHaveBeenCalledWith('channel', 'product', expect.objectContaining({ attributes: {} })));
});
