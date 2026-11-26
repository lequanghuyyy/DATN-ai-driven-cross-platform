import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiRequestError } from '../../../core/api-error';
import type { LlmSettings } from '../../../api/llm';
import { LlmSettingsPanel } from './LlmSettingsPanel';

const { getLlmSettings, saveLlmSettings, testLlm } = vi.hoisted(() => ({ getLlmSettings: vi.fn(), saveLlmSettings: vi.fn(), testLlm: vi.fn() }));
vi.mock('../../../api/llm', async (importOriginal) => ({ ...(await importOriginal<typeof import('../../../api/llm')>()), getLlmSettings, saveLlmSettings, testLlm }));

const providers: LlmSettings['providers'] = [
  { key: 'openai_compatible', label: 'OpenAI và các dịch vụ tương thích', default_base_url: 'https://api.openai.com/v1', example_model: 'gpt-4o-mini', hint: 'Dùng cho OpenAI, Gemini, OpenRouter, Ollama…' },
  { key: 'anthropic', label: 'Anthropic (Claude)', default_base_url: 'https://api.anthropic.com', example_model: 'claude-sonnet-5-5', hint: 'Dùng API khóa của Anthropic.' },
];

const settings = (overrides: Partial<LlmSettings> = {}): LlmSettings => ({
  enabled: false, provider: 'openai_compatible', base_url: '', model: '', key_set: false, needs_key: true, ready: false, encryption_available: true, providers, ...overrides,
});

beforeEach(() => { getLlmSettings.mockResolvedValue(settings()); });
afterEach(() => { cleanup(); vi.clearAllMocks(); });

async function open(canEdit = true) {
  render(<LlmSettingsPanel canEdit={canEdit} />);
  await screen.findByRole('heading', { name: 'Trợ lý AI (mô hình ngôn ngữ)' });
}

describe('LlmSettingsPanel', () => {
  it('starts as not set up and says what to enter', async () => {
    await open();
    expect(screen.getByText('CHƯA CÀI ĐẶT')).toBeInTheDocument();
    expect(screen.getByLabelText('API key')).toHaveAttribute('placeholder', 'Dán API key vào đây');
    expect(screen.getByLabelText('Địa chỉ API')).toHaveAttribute('placeholder', 'https://api.openai.com/v1');
    expect(screen.getByRole('button', { name: 'Lưu cài đặt' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Thử kết nối' })).toBeDisabled();
  });

  it('saves the typed key once and then shows only that one is saved, never the key', async () => {
    saveLlmSettings.mockResolvedValue(settings({ enabled: true, provider: 'anthropic', base_url: 'https://api.anthropic.com', model: 'claude-x', key_set: true, key_hint: '9876', ready: true }));
    await open();
    fireEvent.change(screen.getByLabelText('Nhà cung cấp'), { target: { value: 'anthropic' } });
    expect(screen.getByLabelText('Địa chỉ API')).toHaveValue('https://api.anthropic.com'); // the new provider's default is filled in
    fireEvent.change(screen.getByLabelText('Model'), { target: { value: 'claude-x' } });
    fireEvent.change(screen.getByLabelText('API key'), { target: { value: 'sk-ant-secret-9876' } });
    fireEvent.click(screen.getByRole('switch', { name: 'Bật Trợ lý AI' }));
    fireEvent.click(screen.getByRole('button', { name: 'Lưu cài đặt' }));

    await screen.findByText('Đã lưu cài đặt Trợ lý AI.');
    expect(saveLlmSettings).toHaveBeenCalledWith({ enabled: true, provider: 'anthropic', base_url: 'https://api.anthropic.com', model: 'claude-x', api_key: 'sk-ant-secret-9876' });
    expect(screen.getByLabelText('API key')).toHaveValue('');
    expect(screen.getByLabelText('API key')).toHaveAttribute('placeholder', expect.stringContaining('••••9876'));
    expect(document.body.textContent).not.toContain('secret');
    expect(screen.getByText('SẴN SÀNG')).toBeInTheDocument();
  });

  it('keeps the saved key when only the model changes (no api_key in the request)', async () => {
    getLlmSettings.mockResolvedValue(settings({ enabled: true, base_url: 'https://api.openai.com/v1', model: 'gpt-a', key_set: true, key_hint: '1111', ready: true }));
    saveLlmSettings.mockResolvedValue(settings({ enabled: true, base_url: 'https://api.openai.com/v1', model: 'gpt-b', key_set: true, key_hint: '1111', ready: true }));
    await open();
    fireEvent.change(screen.getByLabelText('Model'), { target: { value: 'gpt-b' } });
    fireEvent.click(screen.getByRole('button', { name: 'Lưu cài đặt' }));
    await waitFor(() => expect(saveLlmSettings).toHaveBeenCalled());
    expect(saveLlmSettings.mock.calls[0]![0]).not.toHaveProperty('api_key');
  });

  it('tests the saved connection and reports the model and time', async () => {
    getLlmSettings.mockResolvedValue(settings({ enabled: true, base_url: 'https://api.openai.com/v1', model: 'gpt-a', key_set: true, ready: true }));
    testLlm.mockResolvedValue({ ok: true, latency_ms: 1234, model: 'gpt-a', reply: 'OK' });
    await open();
    fireEvent.click(screen.getByRole('button', { name: 'Thử kết nối' }));
    expect(await screen.findByText(/Kết nối ổn: model gpt-a trả lời sau 1,2 giây/)).toBeInTheDocument();
  });

  it('turns a server error code into a sentence a seller can act on', async () => {
    getLlmSettings.mockResolvedValue(settings({ enabled: true, base_url: 'https://api.openai.com/v1', model: 'gpt-a', key_set: true, ready: true }));
    testLlm.mockRejectedValue(new ApiRequestError({ code: 'LLM_AUTH_FAILED', message: 'x', request_id: 'r' }, 502));
    await open();
    fireEvent.click(screen.getByRole('button', { name: 'Thử kết nối' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Nhà cung cấp mô hình từ chối API key');
  });

  it('is read-only for staff, and warns when the server cannot store a key', async () => {
    getLlmSettings.mockResolvedValue(settings({ encryption_available: false }));
    await open(false);
    expect(screen.getByText('CHỈ ĐỂ XEM')).toBeInTheDocument();
    expect(screen.getByLabelText('Model')).toBeDisabled();
    expect(screen.getByLabelText('Nhà cung cấp')).toBeDisabled();
    expect(screen.getByText('Chỉ quản trị viên được thay đổi cài đặt này.')).toBeInTheDocument();
    expect(screen.getByRole('alert')).toHaveTextContent('LLM_ENCRYPTION_KEY');
  });

  it('clears the key and switches the assistant off', async () => {
    getLlmSettings.mockResolvedValue(settings({ enabled: true, base_url: 'https://api.openai.com/v1', model: 'gpt-a', key_set: true, ready: true }));
    saveLlmSettings.mockResolvedValue(settings({ base_url: 'https://api.openai.com/v1', model: 'gpt-a' }));
    await open();
    fireEvent.click(screen.getByRole('button', { name: 'Xóa API key' }));
    await screen.findByText('Đã xóa API key và tắt Trợ lý AI.');
    expect(saveLlmSettings).toHaveBeenCalledWith(expect.objectContaining({ enabled: false, clear_api_key: true }));
    expect(screen.queryByRole('button', { name: 'Xóa API key' })).not.toBeInTheDocument();
  });
});
