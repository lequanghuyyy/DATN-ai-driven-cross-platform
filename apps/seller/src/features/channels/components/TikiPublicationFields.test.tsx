import { useState } from 'react';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import type { TikiPublicationSpec } from '../../../api/tiki';
import { ApiRequestError } from '../../../core/api-error';
import { TikiPublicationFields } from './TikiPublicationFields';
import { withTikiDefaults } from './tiki-publication-defaults';

const api = vi.hoisted(() => ({ product: vi.fn(), options: vi.fn() }));
vi.mock('../../../api/products', () => ({ getProduct: api.product }));
vi.mock('../../../api/tiki', () => ({ getTikiPublicationOptions: api.options }));
const empty: TikiPublicationSpec = { category_id: '', brand_id: '', attributes: {}, certificates: [], image_urls: [], operation_model: '', warehouse_ids: [], option_attributes: [], initial_state: 'inactive' };
function Form({ onDocumentsReadyChange, initialSpec = empty }: { onDocumentsReadyChange?: (ready: boolean) => void; initialSpec?: TikiPublicationSpec } = {}) {
  const [spec, setSpec] = useState(() => withTikiDefaults(initialSpec));
  return <><TikiPublicationFields productId="product" channelId="channel" spec={spec} onChange={(next) => setSpec(withTikiDefaults(next))} disabled={false} onDocumentsReadyChange={onDocumentsReadyChange} /><output data-testid="spec">{JSON.stringify(spec)}</output></>;
}
beforeEach(() => {
  api.product.mockResolvedValue({ name: 'Áo Octo', category: 'Áo thun', brand: 'Octo', attributes: { origin: 'Việt Nam' } });
  api.options.mockImplementation(async (_id, query) => {
    switch (query.resource) {
      case 'setup': return { models: ['dropship'], warehouses: [{ id: '42', name: 'Kho Hà Nội' }] };
      case 'categories': return { choices: [{ id: '9007199254740993', name: 'Áo thun' }], has_more: false };
      case 'attributes': return { category_name: 'Áo thun', attributes: [
        { id: '603', code: 'brand', display_name: 'Thương hiệu', is_required: true, input_type: 'select', data_type: 'varchar' },
        { id: '11', code: 'origin', display_name: 'Xuất xứ', is_required: true, input_type: 'text', data_type: 'varchar' },
      ] };
      case 'values': return { choices: [{ id: '9007199254740994', name: 'Octo', code: 'brand' }], has_more: false };
      case 'brand': return { brand: { name: 'OEM', is_active: true, is_document_required: false } };
      case 'documents': return { documents_status: 'verified', brand_required: true, documents: [{ id: '8', type: 'category', name: 'Giấy chứng nhận' }] };
    }
  });
});
afterEach(() => { cleanup(); vi.resetAllMocks(); });

it('removes a saved category blocked for individual sellers and allows selecting an eligible replacement', async () => {
  api.product.mockResolvedValue({ name: 'Khăn Pill', category: 'Khăn', attributes: {} });
  api.options.mockImplementation(async (_id, query) => {
    if (query.resource === 'setup') return { models: ['dropship'] };
    if (query.resource === 'categories') return { choices: [{ id: '23250', name: 'Khăn mặt' }], has_more: false };
    if (query.resource === 'attributes') {
      if (query.category_id === '54488') throw new ApiRequestError({ code: 'TIKI_CATEGORY_INDIVIDUAL_NOT_ALLOWED', message: 'Danh mục chưa mở cho cá nhân', request_id: 'request' }, 409);
      return { category_name: 'Khăn mặt', attributes: [] };
    }
    if (query.resource === 'brand') return { brand: { name: 'OEM', is_active: true, is_document_required: false } };
    return { documents_status: 'verified', brand_required: false, documents: [] };
  });
  const ready = vi.fn();
  render(<Form initialSpec={{ ...empty, category_id: '54488', brand_id: '111461', attributes: { brand: 'OEM', color: 'Trắng' }, certificates: [{ type: 'category', document_id: '8', url: 'https://media.example.org/old.png' }] }} onDocumentsReadyChange={ready} />);
  await screen.findByText(/Danh mục đã lưu chưa mở cho tài khoản cá nhân/);
  expect(screen.queryByRole('option', { name: 'Danh mục đã lưu' })).not.toBeInTheDocument();
  expect(screen.getByLabelText('Danh mục Tiki').querySelector('option[value="54488"]')).toBeNull();
  expect(JSON.parse(screen.getByTestId('spec').textContent!)).toMatchObject({ category_id: '', brand_id: '111461', certificates: [] });
  expect(JSON.parse(screen.getByTestId('spec').textContent!).attributes.color).toBeUndefined();
  expect(ready).toHaveBeenLastCalledWith(false);
  await screen.findByRole('option', { name: 'Khăn mặt' });
  fireEvent.change(screen.getByLabelText('Danh mục Tiki'), { target: { value: '23250' } });
  await waitFor(() => expect(ready).toHaveBeenLastCalledWith(true));
  expect(screen.queryByText(/Danh mục đã lưu chưa mở cho tài khoản cá nhân/)).not.toBeInTheDocument();
  expect(JSON.parse(screen.getByTestId('spec').textContent!).category_id).toBe('23250');
});

it('retains an eligible saved category after verifying it even outside the current search results', async () => {
  api.product.mockResolvedValue({ name: 'Áo Octo', category: 'Khăn', attributes: {} });
  const original = api.options.getMockImplementation()!;
  api.options.mockImplementation(async (id, query) => query.resource === 'categories' ? { choices: [{ id: '23250', name: 'Khăn mặt' }] } : original(id, query));
  render(<Form initialSpec={{ ...empty, category_id: '9007199254740993' }} />);
  await screen.findByRole('option', { name: 'Áo thun' });
  await screen.findByRole('option', { name: 'Khăn mặt' });
  expect(screen.getByLabelText('Danh mục Tiki')).toHaveValue('9007199254740993');
  expect(screen.queryByText(/Danh mục đã lưu chưa mở cho tài khoản cá nhân/)).not.toBeInTheDocument();
});

it('fills exact references and Core attributes while keeping documents a seller input', async () => {
  render(<Form />);
  await waitFor(() => expect(screen.getByLabelText('Danh mục Tiki')).toHaveValue('9007199254740993'));
  expect(await screen.findByText('OEM')).toBeInTheDocument();
  await waitFor(() => expect(JSON.parse(screen.getByTestId('spec').textContent!).brand_id).toBe('111461'));
  expect(screen.queryByLabelText('Mô hình giao hàng')).not.toBeInTheDocument();
  expect(screen.queryByLabelText('Kho lấy hàng')).not.toBeInTheDocument();
  expect(screen.queryByLabelText('Xuất xứ *')).not.toBeInTheDocument();
  expect(JSON.parse(screen.getByTestId('spec').textContent!)).toMatchObject({ operation_model: 'dropship', warehouse_ids: ['425372'], attributes: { origin: 'Việt Nam', Organization_name: 'octoflow', Organization_address: 'Octoflow' } });
  expect(screen.getByLabelText('Giấy chứng nhận')).toHaveValue('');
  fireEvent.change(screen.getByLabelText('Giấy chứng nhận'), { target: { value: 'https://media.example.org/certificate.png' } });
  const spec = JSON.parse(screen.getByTestId('spec').textContent!);
  expect(spec.brand_id).toBe('111461');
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
  await waitFor(() => expect(JSON.parse(screen.getByTestId('spec').textContent!).attributes.product_height).toBe('11.9'));
  for (const code of ['product_height', 'product_length', 'product_width', 'product_weight_kg']) expect(screen.queryByLabelText(code + ' *')).not.toBeInTheDocument();
  expect(JSON.parse(screen.getByTestId('spec').textContent!).attributes).toMatchObject({ product_height: '11.9', product_length: '12', product_width: '13', product_weight_kg: '0.125' });
  expect(screen.queryByLabelText('Tìm Thương hiệu')).not.toBeInTheDocument();
  expect(screen.queryByLabelText('Tìm Xuất xứ (Made in)')).not.toBeInTheDocument();
  expect(screen.queryByText(/Giá bán: loại dữ liệu/)).not.toBeInTheDocument();
  await waitFor(() => expect(JSON.parse(screen.getByTestId('spec').textContent!).attributes.product_height).toBe('11.9'));
});

it('leaves ambiguous categories to the seller and fixes warehouse and model', async () => {
  const original = api.options.getMockImplementation()!;
  api.options.mockImplementation(async (id, query) => {
    if (query.resource === 'setup') return { models: ['backorder', 'instock'], warehouses: [{ id: '42', name: 'Kho A' }, { id: '43', name: 'Kho B' }] };
    if (query.resource === 'categories') return { choices: [{ id: '7', name: 'Áo thun' }, { id: '8', name: 'Áo thun' }] };
    return original(id, query);
  });
  render(<Form />);
  await waitFor(() => expect(screen.getAllByRole('option', { name: 'Áo thun' })).toHaveLength(2));
  expect(screen.getByLabelText('Danh mục Tiki')).toHaveValue('');
  expect(screen.queryByLabelText('Mô hình giao hàng')).not.toBeInTheDocument();
  expect(screen.queryByLabelText('Kho lấy hàng')).not.toBeInTheDocument();
  expect(JSON.parse(screen.getByTestId('spec').textContent!).warehouse_ids).toEqual(['425372']);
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
  expect(JSON.parse(screen.getByTestId('spec').textContent!).attributes.origin).toBe('Việt Nam');
  expect(screen.queryByLabelText('Kho lấy hàng')).not.toBeInTheDocument();
});

it('shows unavailable document requirements without implying no documents are required or reloading attributes', async () => {
  const original = api.options.getMockImplementation()!;
  api.options.mockImplementation(async (id, query) => query.resource === 'documents'
    ? { documents_status: 'permission_denied' } : original(id, query));
  const ready = vi.fn();
  render(<Form onDocumentsReadyChange={ready} />);
  await screen.findByText(/Tiki chưa cho phép tra cứu danh sách chứng từ chi tiết/);
  expect(screen.queryByText(/Tiki không yêu cầu chứng từ/)).not.toBeInTheDocument();
  await waitFor(() => expect(ready).toHaveBeenLastCalledWith(true));
  expect(JSON.parse(screen.getByTestId('spec').textContent!).attributes.origin).toBe('Việt Nam');
  const attributeCalls = api.options.mock.calls.filter(([, query]) => query.resource === 'attributes').length;
  fireEvent.click(screen.getByRole('button', { name: 'Tải lại yêu cầu chứng từ' }));
  await screen.findByText(/Tiki chưa cho phép tra cứu danh sách chứng từ chi tiết/);
  expect(api.options.mock.calls.filter(([, query]) => query.resource === 'attributes')).toHaveLength(attributeCalls);
});

it('hides seller defaults, expiry and optional attributes while submitting no expiry', async () => {
  const original = api.options.getMockImplementation()!;
  api.options.mockImplementation(async (id, query) => query.resource === 'attributes' ? { attributes: [
    { id: '1', code: 'Organization_name', display_name: 'Tên đơn vị', is_required: true, input_type: 'text' },
    { id: '2', code: 'Organization_address', display_name: 'Địa chỉ tổ chức', is_required: true, input_type: 'text' },
    { id: '3', code: 'expiry_flag', display_name: 'Sản phẩm của bạn có Hạn sử dụng không?', is_required: true, input_type: 'boolean' },
    { id: '4', code: 'color', display_name: 'Màu bổ sung', is_required: false, input_type: 'text' },
  ] } : original(id, query));
  render(<Form />);
  await waitFor(() => expect(JSON.parse(screen.getByTestId('spec').textContent!).attributes.expiry_flag).toBe('0'));
  for (const label of ['Tên đơn vị *', 'Địa chỉ tổ chức *', 'Sản phẩm của bạn có Hạn sử dụng không? *', 'Màu bổ sung']) expect(screen.queryByLabelText(label)).not.toBeInTheDocument();
  expect(screen.queryByText('Thuộc tính bổ sung')).not.toBeInTheDocument();
});

it('requires a brand certificate even when requiredDocs is unavailable', async () => {
  const original = api.options.getMockImplementation()!;
  api.options.mockImplementation(async (id, query) => query.resource === 'brand'
    ? { brand: { name: 'OEM', is_active: true, is_document_required: true } }
    : query.resource === 'documents' ? { documents_status: 'permission_denied' } : original(id, query));
  const ready = vi.fn();
  render(<Form onDocumentsReadyChange={ready} />);
  const certificate = await screen.findByLabelText('Chứng từ thương hiệu OEM *');
  expect(ready).toHaveBeenLastCalledWith(false);
  fireEvent.change(certificate, { target: { value: 'https://media.example.org/brand.png' } });
  await waitFor(() => expect(ready).toHaveBeenLastCalledWith(true));
  expect(JSON.parse(screen.getByTestId('spec').textContent!).certificates).toEqual([{ type: 'brand', url: 'https://media.example.org/brand.png' }]);
});

it('blocks an inactive OEM without changing the brand', async () => {
  const original = api.options.getMockImplementation()!;
  api.options.mockImplementation(async (id, query) => query.resource === 'brand'
    ? { brand: { name: 'OEM', is_active: false, is_document_required: false } } : original(id, query));
  const ready = vi.fn();
  render(<Form onDocumentsReadyChange={ready} />);
  await screen.findByText(/đang ngừng hoạt động trên Tiki/);
  expect(ready).toHaveBeenLastCalledWith(false);
  expect(screen.queryByLabelText('Thương hiệu Tiki *')).toBeNull();
});

it('keeps canonical OEM and discards unrelated brand certificates but not category documents', () => {
  const category = { type: 'category' as const, document_id: '8', url: 'https://media.example.org/doc.jpg' };
  const result = withTikiDefaults({ ...empty, brand_id: '561415', attributes: { brand: ' OEM' },
    certificates: [category, { type: 'brand', url: 'https://media.example.org/old.jpg' }] });
  expect(result).toMatchObject({ brand_id: '111461', attributes: { brand: 'OEM' }, certificates: [category] });
});

it('searches in Vietnamese for a generic H&M category and keeps optional public images', async () => {
  api.product.mockResolvedValueOnce({ name: 'Samantha', category: 'APPAREL', description: 'Blouse in woven fabric.' });
  render(<Form />);
  await screen.findByDisplayValue('Áo kiểu');
  await waitFor(() => expect(api.options).toHaveBeenCalledWith('channel', expect.objectContaining({ q: 'Áo kiểu' }), expect.anything()));
  expect(JSON.parse(screen.getByTestId('spec').textContent!).category_id).toBe('');
  fireEvent.change(screen.getByLabelText('Liên kết ảnh HTTPS thay thế'), { target: { value: 'https://example.org/image.jpg' } });
  expect(JSON.parse(screen.getByTestId('spec').textContent!).image_urls).toEqual(['https://example.org/image.jpg']);
});

it('requires missing Tiki measurements and fills only blank fields with sample values', async () => {
  const ready = vi.fn();
  api.options.mockImplementation(async (_, query) => {
    if (query.resource === 'attributes') return { attributes: ['product_height', 'product_length', 'product_width', 'product_weight_kg'].map((code) =>
      ({ id: code, code, is_required: true, input_type: 'text' })) };
    if (query.resource === 'brand') return { brand: { name: 'OEM', is_active: true, is_document_required: false } };
    if (query.resource === 'documents') return { documents_status: 'verified', documents: [] };
    if (query.resource === 'setup') return { models: ['dropship'] };
    return {};
  });
  render(<Form initialSpec={{ ...empty, category_id: '67159' }} onDocumentsReadyChange={ready} />);
  const weight = await screen.findByLabelText('Trọng lượng (kg) *');
  expect(ready).toHaveBeenLastCalledWith(false);
  fireEvent.change(weight, { target: { value: '0,5' } });
  fireEvent.click(screen.getByRole('button', { name: 'Điền số đo mẫu cho ô trống' }));
  expect(JSON.parse(screen.getByTestId('spec').textContent!).attributes).toMatchObject({
    product_height: '5', product_length: '30', product_width: '20', product_weight_kg: '0.5',
  });
  await waitFor(() => expect(ready).toHaveBeenLastCalledWith(true));
  fireEvent.change(weight, { target: { value: '0' } });
  expect(ready).toHaveBeenLastCalledWith(false);
  for (const label of ['Cao (cm) *', 'Rộng (cm) *', 'Dài (cm) *']) {
    fireEvent.change(screen.getByLabelText(label), { target: { value: '120' } });
  }
  fireEvent.change(weight, { target: { value: '5' } });
  expect(screen.getAllByText('288 kg')).toHaveLength(2);
  expect(screen.getByRole('alert')).toHaveTextContent('Vượt giới hạn 10 kg');
  expect(ready).toHaveBeenLastCalledWith(false);
  const replace = screen.getByRole('button', { name: 'Thay số đo nhập tay bằng mẫu thử' });
  const confirm = vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValueOnce(true);
  try {
    fireEvent.click(replace);
    expect(weight).toHaveValue('5');
    fireEvent.click(replace);
    expect(weight).toHaveValue('0.3');
    expect(screen.queryByText(/Vượt giới hạn/)).toBeNull();
    expect(screen.getAllByText('0,5 kg')).toHaveLength(2);
    await waitFor(() => expect(ready).toHaveBeenLastCalledWith(true));
  } finally { confirm.mockRestore(); }
});

it('validates category-specific numbers and allows optional text without enabling invalid drafts', async () => {
  const ready = vi.fn();
  api.options.mockImplementation(async (_, query) => {
    if (query.resource === 'attributes') return { attributes: [
      { id: '1', code: 'pieces', display_name: 'Số chiếc', input_type: 'text', data_type: 'int', is_required: true },
      { id: '2', code: 'notes', display_name: 'Lưu ý', input_type: 'textarea', is_required: false },
    ] };
    if (query.resource === 'setup') return { models: ['dropship'] };
    if (query.resource === 'brand') return { brand: { name: 'OEM', is_active: true, is_document_required: false } };
    if (query.resource === 'documents') return { documents_status: 'verified', documents: [] };
    return {};
  });
  render(<Form initialSpec={{ ...empty, category_id: '9' }} onDocumentsReadyChange={ready} />);
  const input = await screen.findByLabelText('Số chiếc *');
  fireEvent.change(input, { target: { value: '2.5' } });
  expect(ready).toHaveBeenLastCalledWith(false);
  fireEvent.change(input, { target: { value: '2' } });
  await waitFor(() => expect(ready).toHaveBeenLastCalledWith(true));
  fireEvent.click(screen.getByRole('button', { name: /Hiện thông tin không bắt buộc/ }));
  fireEvent.change(screen.getByLabelText('Lưu ý'), { target: { value: 'Giặt tay' } });
  expect(JSON.parse(screen.getByTestId('spec').textContent!).attributes).toMatchObject({ pieces: '2', notes: 'Giặt tay' });
});
