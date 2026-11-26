import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiRequestError } from '../../../core/api-error';
import type { LlmContentSuggestion, LlmSettings } from '../../../api/llm';
import { CreateProductPanel } from './CreateProductPanel';

const { getLlmSettings, suggestContent, navigate } = vi.hoisted(() => ({ getLlmSettings: vi.fn(), suggestContent: vi.fn(), navigate: vi.fn() }));
vi.mock('../../../api/llm', async (importOriginal) => ({ ...(await importOriginal<typeof import('../../../api/llm')>()), getLlmSettings, suggestContent }));
vi.mock('../../../app/routes', () => ({ navigate }));
const { createProduct } = vi.hoisted(() => ({ createProduct: vi.fn() }));
vi.mock('../../../api/products', () => ({ createProduct }));

const llm = (ready: boolean): LlmSettings => ({ enabled: ready, provider: 'anthropic', base_url: 'https://api.anthropic.com', model: 'm', key_set: ready, needs_key: true, ready, encryption_available: true, providers: [] });
const suggestion: LlmContentSuggestion = {
  category: 'Áo khoác nam', brand: 'Hãng AI', short_description: 'Áo khoác nhẹ.', description: 'Đoạn 1.\n\nĐoạn 2.', attributes: { 'Chất liệu': 'Polyester' }, warnings: [],
};

beforeEach(() => { getLlmSettings.mockResolvedValue(llm(true)); suggestContent.mockResolvedValue(suggestion); });
afterEach(() => { cleanup(); vi.clearAllMocks(); });

const type = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });
const button = (name: string | RegExp) => screen.getByRole('button', { name });

describe('the description box with the AI button', () => {
  it('is a large box with the button in its corner, and asks for a name first', async () => {
    render(<CreateProductPanel onClose={vi.fn()} onCreated={vi.fn()} />);
    const box = screen.getByLabelText('Mô tả (không bắt buộc)');
    expect(box.tagName).toBe('TEXTAREA');
    await waitFor(() => expect(getLlmSettings).toHaveBeenCalled());
    fireEvent.click(button('Gợi ý mô tả'));
    expect(await screen.findByText('Nhập tên sản phẩm trước để AI biết cần viết gì.')).toBeInTheDocument();
    expect(suggestContent).not.toHaveBeenCalled();
  });

  it('sends what was typed, writes the description and fills only the fields that are still empty', async () => {
    render(<CreateProductPanel onClose={vi.fn()} onCreated={vi.fn()} />);
    type('Tên sản phẩm', 'Áo khoác gió nam');
    type('Thương hiệu (không bắt buộc)', 'Thương hiệu của tôi'); // typed by the seller: must not be replaced
    fireEvent.change(screen.getAllByLabelText('Màu')[0]!, { target: { value: 'DEN' } });
    fireEvent.change(screen.getAllByLabelText('Kích cỡ')[0]!, { target: { value: 'M' } });
    await waitFor(() => expect(getLlmSettings).toHaveBeenCalled());
    await screen.findByRole('button', { name: 'Gợi ý mô tả' });
    fireEvent.click(button('Gợi ý mô tả'));

    expect(await screen.findByText(/AI đã điền: mô tả, danh mục, mô tả ngắn, thuộc tính\./)).toBeInTheDocument();
    expect(suggestContent).toHaveBeenCalledWith(
      { name: 'Áo khoác gió nam', brand: 'Thương hiệu của tôi', variants: [{ color: 'DEN', size: 'M' }] }, expect.any(AbortSignal));
    expect(screen.getByLabelText('Mô tả (không bắt buộc)')).toHaveValue('Đoạn 1.\n\nĐoạn 2.');
    expect(screen.getByLabelText('Danh mục')).toHaveValue('Áo khoác nam');
    expect(screen.getByLabelText('Thương hiệu (không bắt buộc)')).toHaveValue('Thương hiệu của tôi');
    expect(screen.getByLabelText('Mô tả ngắn (tối đa 500 ký tự)')).toHaveValue('Áo khoác nhẹ.');
    expect(screen.getByLabelText('Thuộc tính marketplace')).toHaveValue(JSON.stringify({ 'Chất liệu': 'Polyester' }, null, 2));
    expect(createProduct).not.toHaveBeenCalled();
    expect(button('Viết lại bằng AI')).toBeInTheDocument(); // the label follows the content
  });

  it('puts everything back with "Hoàn tác"', async () => {
    render(<CreateProductPanel onClose={vi.fn()} onCreated={vi.fn()} />);
    type('Tên sản phẩm', 'Áo khoác gió nam');
    type('Danh mục', '');
    type('Mô tả (không bắt buộc)', 'Mô tả cũ của tôi');
    await screen.findByRole('button', { name: 'Viết lại bằng AI' });
    fireEvent.click(button('Viết lại bằng AI'));
    await screen.findByText(/AI đã điền/);
    expect(screen.getByLabelText('Mô tả (không bắt buộc)')).toHaveValue('Đoạn 1.\n\nĐoạn 2.');

    fireEvent.click(button('Hoàn tác'));
    expect(screen.getByLabelText('Mô tả (không bắt buộc)')).toHaveValue('Mô tả cũ của tôi');
    expect(screen.getByLabelText('Danh mục')).toHaveValue('');
    expect(screen.getByLabelText('Thuộc tính marketplace')).toHaveValue('{}');
    expect(screen.queryByText(/AI đã điền/)).not.toBeInTheDocument();
  });

  it('says what went wrong without touching the form', async () => {
    suggestContent.mockRejectedValue(new ApiRequestError({ code: 'LLM_TIMEOUT', message: 'x', request_id: 'r' }, 504));
    render(<CreateProductPanel onClose={vi.fn()} onCreated={vi.fn()} />);
    type('Tên sản phẩm', 'Áo khoác gió nam');
    await screen.findByRole('button', { name: 'Gợi ý mô tả' });
    fireEvent.click(button('Gợi ý mô tả'));
    expect(await screen.findByRole('alert')).toHaveTextContent('Mô hình trả lời quá lâu');
    expect(screen.getByLabelText('Danh mục')).toHaveValue('');
  });

  it('when the assistant is not set up, points to Settings instead of calling anything', async () => {
    getLlmSettings.mockResolvedValue(llm(false));
    render(<CreateProductPanel onClose={vi.fn()} onCreated={vi.fn()} />);
    type('Tên sản phẩm', 'Áo khoác gió nam');
    await waitFor(() => expect(getLlmSettings).toHaveBeenCalled());
    await new Promise((resolve) => setTimeout(resolve, 20));
    fireEvent.click(button('Gợi ý mô tả'));
    expect(await screen.findByText('Trợ lý AI chưa được cài đặt.')).toBeInTheDocument();
    fireEvent.click(button('Mở Cài đặt Trợ lý AI'));
    expect(navigate).toHaveBeenCalledWith('/settings?section=llm');
    expect(suggestContent).not.toHaveBeenCalled();
  });
});

describe('size, weight, Master SKU and variant SKUs', () => {
  const sized: LlmContentSuggestion = { ...suggestion, master_sku: 'TEELAB-AO', length_mm: 1500, width_mm: 1200, height_mm: 300, weight_grams: 250, condition: 'used', warnings: ['AI giả định: coi số đo là cm'] };

  it('fills the size and weight boxes and the Master SKU, and builds the SKU of a variant the seller described', async () => {
    suggestContent.mockResolvedValue(sized);
    render(<CreateProductPanel onClose={vi.fn()} onCreated={vi.fn()} />);
    type('Tên sản phẩm', 'Áo thun Teelab dài 150 rộng 120 cao 30');
    fireEvent.change(screen.getAllByLabelText('Màu')[0]!, { target: { value: 'Đen' } });
    fireEvent.change(screen.getAllByLabelText('Kích cỡ')[0]!, { target: { value: 'M' } });
    type('Chiều rộng (mm, tùy chọn)', '999'); // typed by the seller: kept
    await screen.findByRole('button', { name: 'Gợi ý mô tả' });
    fireEvent.click(button('Gợi ý mô tả'));

    expect(await screen.findByText(/AI đã điền:.*tình trạng.*kích thước.*trọng lượng.*Master SKU.*SKU biến thể/)).toBeInTheDocument();
    expect(screen.getByLabelText('Tình trạng (tùy chọn)')).toHaveValue('used');
    expect(screen.getByLabelText('Chiều dài (mm, tùy chọn)')).toHaveValue(1500);
    expect(screen.getByLabelText('Chiều rộng (mm, tùy chọn)')).toHaveValue(999);
    expect(screen.getByLabelText('Chiều cao (mm, tùy chọn)')).toHaveValue(300);
    expect(screen.getByLabelText('Trọng lượng (g, tùy chọn)')).toHaveValue(250);
    expect(screen.getByLabelText('Master SKU')).toHaveValue('TEELAB-AO');
    expect(screen.getAllByLabelText('SKU')[0]).toHaveValue('TEELAB-AO-DEN-M'); // accents removed, colour and size joined
    expect(suggestContent).toHaveBeenCalledWith(expect.objectContaining({ width_mm: 999 }), expect.any(AbortSignal));

    expect(screen.getByLabelText('Lưu ý về gợi ý')).toHaveTextContent('AI giả định: coi số đo là cm'); // a guess is never silent

    fireEvent.click(button('Hoàn tác'));
    expect(screen.getByLabelText('Tình trạng (tùy chọn)')).toHaveValue('');
    expect(screen.queryByLabelText('Lưu ý về gợi ý')).not.toBeInTheDocument();
    expect(screen.getByLabelText('Chiều dài (mm, tùy chọn)')).toHaveValue(null);
    expect(screen.getByLabelText('Master SKU')).toHaveValue('');
    expect(screen.getAllByLabelText('SKU')[0]).toHaveValue('');
  });

  it('keeps a condition the seller already chose', async () => {
    suggestContent.mockResolvedValue(sized);
    render(<CreateProductPanel onClose={vi.fn()} onCreated={vi.fn()} />);
    type('Tên sản phẩm', 'Áo thun Teelab');
    fireEvent.change(screen.getByLabelText('Tình trạng (tùy chọn)'), { target: { value: 'new' } });
    await screen.findByRole('button', { name: 'Gợi ý mô tả' });
    fireEvent.click(button('Gợi ý mô tả'));
    await screen.findByText(/AI đã điền/);
    expect(screen.getByLabelText('Tình trạng (tùy chọn)')).toHaveValue('new');
    expect(suggestContent).toHaveBeenCalledWith(expect.objectContaining({ condition: 'new' }), expect.any(AbortSignal));
  });

  it('gives a product with no colour or size one default variant', async () => {
    suggestContent.mockResolvedValue(sized);
    render(<CreateProductPanel onClose={vi.fn()} onCreated={vi.fn()} />);
    type('Tên sản phẩm', 'Áo thun Teelab');
    await screen.findByRole('button', { name: 'Gợi ý mô tả' });
    fireEvent.click(button('Gợi ý mô tả'));
    await screen.findByText(/biến thể mặc định/);
    expect(screen.getAllByLabelText('SKU')[0]).toHaveValue('TEELAB-AO-DEFAULT-ONESIZE');
    expect(screen.getAllByLabelText('Màu')[0]).toHaveValue('DEFAULT');
    expect(screen.getAllByLabelText('Kích cỡ')[0]).toHaveValue('ONESIZE');
  });
});
