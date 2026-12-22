import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import type { LazadaCategoryAttribute, LazadaProductSpec } from '../../../api/lazada';
import type { ProductApiDetail } from '../../products/product.detail.api';
import { LazadaProductPreflightPanel } from './LazadaProductPreflightPanel';

const api = vi.hoisted(() => ({ specification: vi.fn(), images: vi.fn(), brands: vi.fn(), save: vi.fn() }));
vi.mock('../../../api/lazada', () => ({
  getLazadaSpecification: api.specification, getLazadaProductImages: api.images, getLazadaBrands: api.brands,
  saveLazadaSpecification: api.save, prepareLazadaProductImages: vi.fn(), preflightLazadaProduct: vi.fn(), publishLazadaProduct: vi.fn(),
}));
vi.mock('./LazadaCategoryPanel', () => ({ LazadaCategoryPanel: ({ onSelect }: { onSelect: (id: string, path: string, attrs: LazadaCategoryAttribute[]) => void }) => <>
  <button onClick={() => onSelect('10', 'Shirts', [{ name: 'size_chart', attribute_type: 'normal', input_type: 'text', is_mandatory: true,
    sizeCharts: [{ sizeChartId: '9999999999999999', sizeChartName: 'Shirts' }] }])}>Load shirts</button>
  <button onClick={() => onSelect('20', 'New category', [])}>Change category</button></> }));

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

it('fills missing package fields across SKUs without replacing seller values or saving', async () => {
  const variants = [
    { id: 'a', sku: 'WHITE', package: { width_cm: '17' } },
    { id: 'b', sku: 'GREEN', package: { weight_kg: '0.251' } },
  ] as ProductApiDetail['variants'];
  render(<LazadaProductPreflightPanel channelId="channel" product={{ ...product, variants, heightMM: 55 }} canWrite />);
  const fill = await screen.findByRole('button', { name: /Điền thông số mẫu · 2 SKU/ });
  await waitFor(() => expect(fill).toBeEnabled());
  fireEvent.change(screen.getAllByLabelText('Dài (cm)')[0]!, { target: { value: '42' } });
  fireEvent.click(fill);
  expect(screen.getAllByLabelText('Dài (cm)')[0]).toHaveValue('42');
  expect(screen.getAllByLabelText('Dài (cm)')[1]).toHaveValue('30');
  expect(screen.getAllByLabelText('Rộng (cm)')[0]).toHaveValue('17');
  expect(screen.getAllByLabelText('Cao (cm)')[1]).toHaveValue('5.5');
  expect(screen.getAllByLabelText('Trọng lượng (kg)')[0]).toHaveValue('0.3');
  expect(screen.getAllByLabelText('Trọng lượng (kg)')[1]).toHaveValue('0.26');
  expect(fill).toBeDisabled();
  expect(api.save).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole('button', { name: 'Lưu cấu hình' }));
  await waitFor(() => expect(api.save).toHaveBeenCalledWith('channel', 'product', expect.objectContaining({
    skus: [expect.objectContaining({ package_length: '42', package_source: 'manual' }),
      expect.objectContaining({ package_width: '20', package_source: 'manual' })],
  })));
});

it('warns for a stale chart and saves the chosen seller template ID without rounding', async () => {
  api.specification.mockResolvedValueOnce({ spec: { ...spec, attributes: { size_chart: '120' } }, stale: false });
  render(<LazadaProductPreflightPanel channelId="channel" product={product} canWrite />);
  await waitFor(() => expect(screen.getByRole('button', { name: 'Lưu cấu hình' })).toBeEnabled());
  fireEvent.click(screen.getByText('Load shirts'));
  expect(screen.getByText(/120.*không phải mẫu hợp lệ/)).toBeInTheDocument();
  const select = screen.getByRole('combobox', { name: /Bảng kích cỡ Lazada/ });
  expect(select).toHaveValue('');
  fireEvent.click(screen.getByRole('button', { name: 'Shirts · 9999999999999999' }));
  expect(select).toHaveValue('9999999999999999');
  expect(screen.queryByText(/không phải mẫu hợp lệ/)).toBeNull();
  expect(api.save).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole('button', { name: 'Lưu cấu hình' }));
  await waitFor(() => expect(api.save).toHaveBeenCalledWith('channel', 'product', expect.objectContaining({
    attributes: { size_chart: '9999999999999999' },
  })));
});

it('replaces manual measurements only after confirmation without saving', async () => {
  const confirm = vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValueOnce(true);
  try {
    const variants = [{ id: 'a', sku: 'WHITE' }] as ProductApiDetail['variants'];
    api.specification.mockResolvedValueOnce({ spec: { ...spec, skus: [{ variant_id: 'a', attributes: {}, package_source: 'manual',
      package_length: '120', package_width: '120', package_height: '120', package_weight: '120' }] }, stale: false });
    render(<LazadaProductPreflightPanel channelId="channel" product={{ ...product, variants }} canWrite />);
    const replace = await screen.findByRole('button', { name: /Thay số đo nhập tay/ });
    fireEvent.click(replace);
    expect(screen.getByLabelText('Trọng lượng (kg)')).toHaveValue('120');
    fireEvent.click(replace);
    expect(screen.getByLabelText('Trọng lượng (kg)')).toHaveValue('0.3');
    expect(screen.getByLabelText('Dài (cm)')).toHaveValue('30');
    expect(api.save).not.toHaveBeenCalled();
  } finally {
    confirm.mockRestore();
  }
});
