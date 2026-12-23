import { cleanup, fireEvent, render, screen } from '@testing-library/react';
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
    expect(screen.getByLabelText('Tên sản phẩm *')).toHaveValue('');

    fireEvent.click(screen.getByRole('button', { name: 'Gợi ý bằng AI' }));
    fireEvent.change(await screen.findByLabelText(/Mô tả ngắn về sản phẩm/), { target: { value: 'áo thun cotton nam màu đen trắng' } });
    fireEvent.click(screen.getByRole('button', { name: 'Tạo gợi ý' }));
    await screen.findByLabelText('Gợi ý của AI');
    expect(screen.getByLabelText('Tên sản phẩm *')).toHaveValue(''); // a draft on screen is not yet in the form

    fireEvent.click(screen.getByRole('button', { name: 'Áp dụng vào biểu mẫu' }));
    expect(screen.getByLabelText('Tên sản phẩm *')).toHaveValue('Áo thun cotton basic');
    expect(screen.getByLabelText('Danh mục *')).toHaveValue('Thời trang nam');
    expect(screen.getByLabelText('Thương hiệu')).toHaveValue('OctoFlow');
    expect(screen.getByLabelText('Thuộc tính bổ sung (JSON)')).toHaveValue(JSON.stringify({ 'Chất liệu': 'Cotton' }, null, 2));
    // One group per colour, with the SKU, size and price of each variant.
    expect(screen.getByLabelText('Màu sắc 1 *')).toHaveValue('DEN');
    expect(screen.getByLabelText('Màu sắc 2 *')).toHaveValue('TRANG');
    expect(screen.getByLabelText('Size 1.1 *')).toHaveValue('M');
    expect(screen.getByLabelText('Size 2.1 *')).toHaveValue('L');
    expect(screen.getAllByLabelText('Mã SKU').map((box) => (box as HTMLInputElement).value)).toEqual(['TEE-CORE-DEN-M', 'TEE-CORE-TRANG-L']);
    expect(screen.getAllByLabelText('Giá riêng (VND)').map((box) => (box as HTMLInputElement).value)).toEqual(['199000', '']); // no price suggested: left for the seller
    expect(screen.getByLabelText('Tình trạng')).toHaveValue('used'); // "second hand" in the note reaches the box
    expect(createProduct).not.toHaveBeenCalled();
  });

  it('passes the category already typed and a master SKU made from the name to the model', async () => {
    render(<CreateProductPanel onClose={vi.fn()} onCreated={vi.fn()} />);
    fireEvent.change(screen.getByLabelText('Danh mục *'), { target: { value: 'Áo' } });
    fireEvent.change(screen.getByLabelText('Tên sản phẩm *'), { target: { value: 'Áo thun Đen' } });
    fireEvent.click(screen.getByRole('button', { name: 'Gợi ý bằng AI' }));
    fireEvent.change(await screen.findByLabelText(/Mô tả ngắn về sản phẩm/), { target: { value: 'áo thun' } });
    fireEvent.click(screen.getByRole('button', { name: 'Tạo gợi ý' }));
    await screen.findByLabelText('Gợi ý của AI');
    expect(suggestProduct).toHaveBeenCalledWith({ hint: 'áo thun', category: 'Áo', master_sku: 'AO-THUN-DEN' }, expect.any(AbortSignal));
  });
});
