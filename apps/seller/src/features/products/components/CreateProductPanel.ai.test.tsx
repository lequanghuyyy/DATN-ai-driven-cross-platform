import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { LlmProductSuggestion, LlmSettings } from '../../../api/llm';
import { CreateProductPanel } from './CreateProductPanel';

const { getLlmSettings, suggestProduct } = vi.hoisted(() => ({ getLlmSettings: vi.fn(), suggestProduct: vi.fn() }));
vi.mock('../../../api/llm', async (importOriginal) => ({ ...(await importOriginal<typeof import('../../../api/llm')>()), getLlmSettings, suggestProduct }));
const { createProduct } = vi.hoisted(() => ({ createProduct: vi.fn() }));
vi.mock('../../../api/products', () => ({ createProduct }));

const ready: LlmSettings = { enabled: true, provider: 'anthropic', base_url: 'https://api.anthropic.com', model: 'm', key_set: true, needs_key: true, ready: true, encryption_available: true, providers: [] };
const draft: LlmProductSuggestion = {
  name: 'Áo thun cotton basic', master_sku: 'TEE-CORE', category: 'Thời trang nam', brand: 'OctoFlow', short_description: 'Mát và mềm.', description: 'Chất cotton 100%.',
  attributes: { 'Chất liệu': 'Cotton' }, warnings: [],
  variants: [{ sku: 'TEE-CORE-DEN-M', color: 'DEN', size: 'M', price_minor: 199000 }, { sku: 'TEE-CORE-TRANG-L', color: 'TRANG', size: 'L' }],
  length_mm: 1500, width_mm: 1200, height_mm: 300, weight_grams: 250, condition: 'used',
};

beforeEach(() => { getLlmSettings.mockResolvedValue(ready); suggestProduct.mockResolvedValue(draft); });
afterEach(() => { cleanup(); vi.clearAllMocks(); });

describe('CreateProductPanel with the AI suggestion box', () => {
  it('fills the form from an AI draft only after "Áp dụng", and saves nothing by itself', async () => {
    render(<CreateProductPanel onClose={vi.fn()} onCreated={vi.fn()} />);
    expect(screen.getByLabelText('Tên sản phẩm')).toHaveValue('');

    fireEvent.click(screen.getByRole('button', { name: 'Gợi ý bằng AI' }));
    fireEvent.change(await screen.findByLabelText(/Mô tả ngắn về sản phẩm/), { target: { value: 'áo thun cotton nam màu đen trắng' } });
    fireEvent.click(screen.getByRole('button', { name: 'Tạo gợi ý' }));
    await screen.findByLabelText('Gợi ý của AI');
    expect(screen.getByLabelText('Tên sản phẩm')).toHaveValue(''); // a draft on screen is not yet in the form

    fireEvent.click(screen.getByRole('button', { name: 'Áp dụng vào biểu mẫu' }));
    expect(screen.getByLabelText('Tên sản phẩm')).toHaveValue('Áo thun cotton basic');
    expect(screen.getByLabelText('Master SKU')).toHaveValue('TEE-CORE');
    expect(screen.getByLabelText('Danh mục')).toHaveValue('Thời trang nam');
    expect(screen.getByLabelText('Thương hiệu (không bắt buộc)')).toHaveValue('OctoFlow');
    expect(screen.getByLabelText('Thuộc tính marketplace')).toHaveValue(JSON.stringify({ 'Chất liệu': 'Cotton' }, null, 2));
    const second = screen.getByRole('group', { name: 'Biến thể 2' });
    expect(within(second).getByLabelText('SKU')).toHaveValue('TEE-CORE-TRANG-L');
    expect(within(second).getByLabelText('Giá bán (VND)')).toHaveValue(null); // no price suggested: left for the seller
    expect(within(screen.getByRole('group', { name: 'Biến thể 1' })).getByLabelText('Giá bán (VND)')).toHaveValue(199000);
    expect(screen.getByLabelText('Chiều dài (mm, tùy chọn)')).toHaveValue(1500);
    expect(screen.getByLabelText('Chiều rộng (mm, tùy chọn)')).toHaveValue(1200);
    expect(screen.getByLabelText('Chiều cao (mm, tùy chọn)')).toHaveValue(300);
    expect(screen.getByLabelText('Trọng lượng (g, tùy chọn)')).toHaveValue(250);
    expect(screen.getByLabelText('Tình trạng (tùy chọn)')).toHaveValue('used'); // "second hand" in the note reaches the box
    expect(createProduct).not.toHaveBeenCalled();
  });

  it('passes the category and master SKU already typed to the model', async () => {
    render(<CreateProductPanel onClose={vi.fn()} onCreated={vi.fn()} />);
    fireEvent.change(screen.getByLabelText('Danh mục'), { target: { value: 'Áo' } });
    fireEvent.change(screen.getByLabelText('Master SKU'), { target: { value: 'MY-TEE' } });
    fireEvent.click(screen.getByRole('button', { name: 'Gợi ý bằng AI' }));
    fireEvent.change(await screen.findByLabelText(/Mô tả ngắn về sản phẩm/), { target: { value: 'áo thun' } });
    fireEvent.click(screen.getByRole('button', { name: 'Tạo gợi ý' }));
    await screen.findByLabelText('Gợi ý của AI');
    expect(suggestProduct).toHaveBeenCalledWith({ hint: 'áo thun', category: 'Áo', master_sku: 'MY-TEE' }, expect.any(AbortSignal));
  });
});
