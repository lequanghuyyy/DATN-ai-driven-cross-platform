import { useState } from 'react';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import type { TikiPublicationSpec } from '../../../api/tiki';
import { TikiPublicationFields } from './TikiPublicationFields';

const api = vi.hoisted(() => ({ product: vi.fn(), options: vi.fn() }));
vi.mock('../../../api/products', () => ({ getProduct: api.product }));
vi.mock('../../../api/tiki', () => ({ getTikiPublicationOptions: api.options }));
const empty: TikiPublicationSpec = { category_id: '', brand_id: '', attributes: {}, certificates: [], image_urls: [], operation_model: '', warehouse_ids: [], option_attributes: [], initial_state: 'inactive' };
function Form() {
  const [spec, setSpec] = useState(empty);
  return <><TikiPublicationFields productId="product" channelId="channel" spec={spec} onChange={setSpec} disabled={false} /><output data-testid="spec">{JSON.stringify(spec)}</output></>;
}
beforeEach(() => {
  api.product.mockResolvedValue({ name: 'Áo Octo', category: 'Áo thun', brand: 'Octo', attributes: { origin: 'Việt Nam' } });
  api.options.mockImplementation(async (_id, query) => {
    switch (query.resource) {
      case 'setup': return { models: ['backorder'], warehouses: [{ id: '42', name: 'Kho Hà Nội' }] };
      case 'categories': return { choices: [{ id: '9007199254740993', name: 'Áo thun' }], has_more: false };
      case 'attributes': return { category_name: 'Áo thun', attributes: [
        { id: '603', code: 'brand', display_name: 'Thương hiệu', is_required: true, input_type: 'select', data_type: 'varchar' },
        { id: '11', code: 'origin', display_name: 'Xuất xứ', is_required: true, input_type: 'text', data_type: 'varchar' },
      ] };
      case 'values': return { choices: [{ id: '9007199254740994', name: 'Octo', code: 'brand' }], has_more: false };
      case 'documents': return { documents_status: 'verified', brand_required: true, documents: [{ id: '8', type: 'category', name: 'Giấy chứng nhận' }] };
    }
  });
});
afterEach(() => { cleanup(); vi.resetAllMocks(); });

it('fills exact references and Core attributes while keeping documents a seller input', async () => {
  render(<Form />);
  await waitFor(() => expect(screen.getByLabelText('Danh mục Tiki')).toHaveValue('9007199254740993'));
  await waitFor(() => expect(screen.getByLabelText('Thương hiệu Tiki *')).toHaveValue('Octo'));
  await waitFor(() => expect(JSON.parse(screen.getByTestId('spec').textContent!).brand_id).toBe('9007199254740994'));
  expect(screen.getByLabelText('Mô hình giao hàng')).toHaveValue('backorder');
  expect(screen.getByLabelText('Kho lấy hàng')).toHaveValue('42');
  expect(screen.getByLabelText('Xuất xứ *')).toHaveValue('Việt Nam');
  expect(screen.getByLabelText('Giấy chứng nhận')).toHaveValue('');
  fireEvent.change(screen.getByLabelText('Giấy chứng nhận'), { target: { value: 'https://media.example.org/certificate.png' } });
  const spec = JSON.parse(screen.getByTestId('spec').textContent!);
  expect(spec.brand_id).toBe('9007199254740994');
  expect(spec.certificates).toEqual([{ document_id: '8', type: 'category', url: 'https://media.example.org/certificate.png' }]);
  expect(spec.initial_state).toBe('inactive');
});

it('uses Core measurements with Tiki units and omits the duplicate price and search fields', async () => {
  api.product.mockResolvedValue({ name: 'Áo Octo', category: 'Áo thun', brand: 'Octo', height_mm: 119, length_mm: 120, width_mm: 130, weight_grams: 125, attributes: {} });
  const original = api.options.getMockImplementation()!;
  api.options.mockImplementation(async (id, query) => {
    if (query.resource === 'attributes') return { attributes: [
      ...['product_height', 'product_length', 'product_width', 'product_weight_kg'].map((code) => ({ id: code, code, display_name: code, is_required: true, input_type: 'text' })),
      { id: 'price', code: 'price', display_name: 'Giá bán', is_required: true, input_type: 'price' },
      { id: '603', code: 'brand', display_name: 'Thương hiệu', is_required: true, input_type: 'select' },
      { id: '560', code: 'origin', display_name: 'Xuất xứ (Made in)', is_required: true, input_type: 'select' },
    ] };
    return original(id, query);
  });
  render(<Form />);
  await waitFor(() => expect(screen.getByLabelText('product_height *')).toHaveValue('11.9'));
  expect(screen.getByLabelText('product_length *')).toHaveValue('12');
  expect(screen.getByLabelText('product_width *')).toHaveValue('13');
  expect(screen.getByLabelText('product_weight_kg *')).toHaveValue('0.125');
  expect(screen.getByLabelText('product_height *')).toHaveAttribute('readonly');
  expect(screen.queryByLabelText('Tìm Thương hiệu')).not.toBeInTheDocument();
  expect(screen.queryByLabelText('Tìm Xuất xứ (Made in)')).not.toBeInTheDocument();
  expect(screen.queryByText(/Giá bán: loại dữ liệu/)).not.toBeInTheDocument();
  await waitFor(() => expect(JSON.parse(screen.getByTestId('spec').textContent!).attributes.product_height).toBe('11.9'));
});

it('leaves ambiguous categories, models and warehouses for the seller to select', async () => {
  const original = api.options.getMockImplementation()!;
  api.options.mockImplementation(async (id, query) => {
    if (query.resource === 'setup') return { models: ['backorder', 'instock'], warehouses: [{ id: '42', name: 'Kho A' }, { id: '43', name: 'Kho B' }] };
    if (query.resource === 'categories') return { choices: [{ id: '7', name: 'Áo thun' }, { id: '8', name: 'Áo thun' }] };
    return original(id, query);
  });
  render(<Form />);
  await screen.findByRole('option', { name: 'Kho B' });
  await waitFor(() => expect(screen.getAllByRole('option', { name: 'Áo thun' })).toHaveLength(2));
  expect(screen.getByLabelText('Danh mục Tiki')).toHaveValue('');
  expect(screen.getByLabelText('Mô hình giao hàng')).toHaveValue('');
  expect(screen.getByLabelText('Kho lấy hàng')).toHaveValue('');
});

it('keeps category and attributes available when the document API refuses access', async () => {
  const original = api.options.getMockImplementation()!;
  api.options.mockImplementation(async (id, query) => {
    if (query.resource === 'documents') throw new Error('Tiki refused requiredDocs');
    return original(id, query);
  });
  render(<Form />);
  await screen.findByText(/Chưa xác minh được yêu cầu chứng từ của Tiki/);
  expect(screen.getByLabelText('Danh mục Tiki')).toHaveValue('9007199254740993');
  await waitFor(() => expect(screen.getByLabelText('Xuất xứ *')).toHaveValue('Việt Nam'));
  expect(screen.getByLabelText('Kho lấy hàng')).toHaveValue('42');
});

it('allows both registered seller models and explains the FBT restriction', async () => {
  const original = api.options.getMockImplementation()!;
  api.options.mockImplementation(async (id, query) => query.resource === 'setup'
    ? { models: ['dropship', 'instock'], warehouses: [{ id: '42', name: 'Kho Hà Nội' }] }
    : original(id, query));
  render(<Form />);
  const dropship = await screen.findByRole('option', { name: 'Người bán đóng gói, Tiki lấy và giao hàng' });
  expect(dropship).not.toBeDisabled();
  fireEvent.change(screen.getByLabelText('Mô hình giao hàng'), { target: { value: 'dropship' } });
  expect(screen.getByLabelText('Mô hình giao hàng')).toHaveValue('dropship');
  fireEvent.change(screen.getByLabelText('Mô hình giao hàng'), { target: { value: 'instock' } });
  expect(screen.getByLabelText('Mô hình giao hàng')).toHaveValue('instock');
  expect(screen.getByText(/Kho FBT do Tiki quản lý/)).toBeInTheDocument();
});

it('shows unavailable document requirements without implying no documents are required or reloading attributes', async () => {
  const original = api.options.getMockImplementation()!;
  api.options.mockImplementation(async (id, query) => query.resource === 'documents'
    ? { documents_status: 'permission_denied' } : original(id, query));
  render(<Form />);
  await screen.findByText(/Tiki từ chối quyền tra cứu chứng từ/);
  expect(screen.queryByText(/Tiki không yêu cầu chứng từ/)).not.toBeInTheDocument();
  await waitFor(() => expect(screen.getByLabelText('Xuất xứ *')).toHaveValue('Việt Nam'));
  const attributeCalls = api.options.mock.calls.filter(([, query]) => query.resource === 'attributes').length;
  fireEvent.click(screen.getByRole('button', { name: 'Tải lại yêu cầu chứng từ' }));
  await screen.findByText(/Tiki từ chối quyền tra cứu chứng từ/);
  expect(api.options.mock.calls.filter(([, query]) => query.resource === 'attributes')).toHaveLength(attributeCalls);
});
