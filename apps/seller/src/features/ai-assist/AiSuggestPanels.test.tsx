import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiRequestError } from '../../core/api-error';
import type { LlmProductSuggestion, LlmSettings } from '../../api/llm';
import { AiProductSuggestion, AiVariantSuggestion } from './AiSuggestPanels';

const { getLlmSettings, suggestProduct, suggestVariants, navigate } = vi.hoisted(() => ({ getLlmSettings: vi.fn(), suggestProduct: vi.fn(), suggestVariants: vi.fn(), navigate: vi.fn() }));
vi.mock('../../api/llm', async (importOriginal) => ({ ...(await importOriginal<typeof import('../../api/llm')>()), getLlmSettings, suggestProduct, suggestVariants }));
vi.mock('../../app/routes', () => ({ navigate }));

const llm = (ready: boolean): LlmSettings => ({
  enabled: ready, provider: 'anthropic', base_url: 'https://api.anthropic.com', model: 'm', key_set: ready, needs_key: true, ready, encryption_available: true, providers: [],
});

const draft: LlmProductSuggestion = {
  name: 'Áo thun cotton', master_sku: 'TEE', category: 'Áo', brand: '', short_description: 'Mát và mềm.', description: 'Chất cotton.',
  attributes: { 'Chất liệu': 'Cotton' }, warnings: ['Đã bỏ 1 biến thể trùng với biến thể đã có.'],
  variants: [{ sku: 'TEE-DEN-M', color: 'DEN', size: 'M', price_minor: 99000 }, { sku: 'TEE-TRANG-L', color: 'TRANG', size: 'L' }],
};

beforeEach(() => { getLlmSettings.mockResolvedValue(llm(true)); });
afterEach(() => { cleanup(); vi.clearAllMocks(); });

describe('AiProductSuggestion', () => {
  it('stays closed until asked, then turns a short note into a draft that is applied only on a click', async () => {
    suggestProduct.mockResolvedValue(draft);
    const onApply = vi.fn();
    render(<AiProductSuggestion category="Áo" masterSku="" onApply={onApply} />);
    expect(screen.queryByLabelText('Mô tả ngắn về sản phẩm')).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Gợi ý bằng AI' }));
    const note = await screen.findByLabelText(/Mô tả ngắn về sản phẩm/);
    expect(screen.getByRole('button', { name: 'Tạo gợi ý' })).toBeDisabled(); // a note shorter than 3 characters is not sent
    fireEvent.change(note, { target: { value: 'áo thun cotton nam' } });
    fireEvent.click(screen.getByRole('button', { name: 'Tạo gợi ý' }));

    expect(await screen.findByLabelText('Gợi ý của AI')).toHaveTextContent('Áo thun cotton');
    expect(suggestProduct).toHaveBeenCalledWith({ hint: 'áo thun cotton nam', category: 'Áo' }, expect.any(AbortSignal));
    expect(screen.getByText('TEE-DEN-M')).toBeInTheDocument();
    expect(screen.getByText('99.000 ₫')).toBeInTheDocument();
    expect(screen.getByLabelText('Lưu ý về gợi ý')).toHaveTextContent('Đã bỏ 1 biến thể trùng');
    expect(screen.getByText('AI chỉ soạn nháp. Chưa có gì được lưu.')).toBeInTheDocument();
    expect(onApply).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('button', { name: 'Áp dụng vào biểu mẫu' }));
    expect(onApply).toHaveBeenCalledWith(draft);
    expect(screen.getByRole('status')).toHaveTextContent('Đã điền vào biểu mẫu');
  });

  it('explains a failure in plain words and keeps the note', async () => {
    suggestProduct.mockRejectedValue(new ApiRequestError({ code: 'LLM_RATE_LIMITED', message: 'x', request_id: 'r' }, 429));
    render(<AiProductSuggestion category="" masterSku="" onApply={vi.fn()} />);
    fireEvent.click(screen.getByRole('button', { name: 'Gợi ý bằng AI' }));
    fireEvent.change(await screen.findByLabelText(/Mô tả ngắn về sản phẩm/), { target: { value: 'áo thun' } });
    fireEvent.click(screen.getByRole('button', { name: 'Tạo gợi ý' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('quá tải hoặc đã hết hạn mức');
    expect(screen.getByLabelText(/Mô tả ngắn về sản phẩm/)).toHaveValue('áo thun');
  });

  it('when the assistant is not set up, says so and links to Settings instead of a dead button', async () => {
    getLlmSettings.mockResolvedValue(llm(false));
    render(<AiProductSuggestion category="" masterSku="" onApply={vi.fn()} />);
    fireEvent.click(screen.getByRole('button', { name: 'Gợi ý bằng AI' }));
    expect(await screen.findByText('Trợ lý AI chưa được cài đặt.')).toBeInTheDocument();
    expect(screen.queryByLabelText(/Mô tả ngắn về sản phẩm/)).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Mở Cài đặt Trợ lý AI' }));
    expect(navigate).toHaveBeenCalledWith('/settings?section=llm');
    expect(suggestProduct).not.toHaveBeenCalled();
  });
});

describe('AiVariantSuggestion', () => {
  it('sends the existing colours and sizes, and lets the seller use one suggestion at a time', async () => {
    suggestVariants.mockResolvedValue({ variants: draft.variants, warnings: [] });
    const onPick = vi.fn();
    render(<AiVariantSuggestion productName="Áo thun" masterSku="TEE" category="Áo" existing={[{ sku: 'TEE-DEN-S', color: 'DEN', size: 'S' }]} onPick={onPick} />);
    fireEvent.click(screen.getByRole('button', { name: 'Gợi ý bằng AI' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Gợi ý biến thể' }));
    expect(await screen.findByLabelText('Biến thể AI đề xuất')).toBeInTheDocument();
    expect(suggestVariants).toHaveBeenCalledWith({ product_name: 'Áo thun', master_sku: 'TEE', category: 'Áo', existing: [{ sku: 'TEE-DEN-S', color: 'DEN', size: 'S' }] }, expect.any(AbortSignal));

    fireEvent.click(screen.getByRole('button', { name: 'Dùng TEE-TRANG-L' }));
    expect(onPick).toHaveBeenCalledWith(draft.variants[1]);
    await waitFor(() => expect(screen.getByRole('button', { name: 'Dùng TEE-TRANG-L' })).toHaveTextContent('Đã dùng'));
    expect(screen.getByRole('button', { name: 'Dùng TEE-DEN-M' })).toHaveTextContent('Dùng');
  });
});
