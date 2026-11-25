import type { components } from './generated/openapi';
import { aiJson } from './ai';
import { ApiRequestError } from '../core/api-error';

/** The language-model connection behind the "Gợi ý bằng AI" buttons. The API key itself is never returned. */
export type LlmSettings = components['schemas']['AILlmSettings'];
export type LlmProviderInfo = components['schemas']['AILlmProviderInfo'];
export type LlmSaveRequest = components['schemas']['AILlmSaveRequest'];
export type LlmTestResult = components['schemas']['AILlmTestResult'];
export type LlmVariantSuggestion = components['schemas']['AILlmVariantSuggestion'];
export type LlmProductSuggestion = components['schemas']['AILlmProductSuggestion'];
export type LlmProductRequest = components['schemas']['AILlmProductRequest'];
export type LlmVariantRequest = components['schemas']['AILlmVariantRequest'];
export type LlmVariantSuggestions = components['schemas']['AILlmVariantSuggestions'];

const JSON_HEADERS = { 'Content-Type': 'application/json' };

export function getLlmSettings(signal?: AbortSignal): Promise<LlmSettings> {
  return aiJson<LlmSettings>('/api/v1/ai/llm/settings', { signal }, 'Không đọc được cài đặt Trợ lý AI. Hãy thử lại sau.');
}

export function saveLlmSettings(request: LlmSaveRequest): Promise<LlmSettings> {
  return aiJson<LlmSettings>('/api/v1/ai/llm/settings', { method: 'PUT', headers: JSON_HEADERS, body: JSON.stringify(request) }, 'Không lưu được cài đặt Trợ lý AI. Hãy thử lại sau.');
}

export function testLlm(): Promise<LlmTestResult> {
  return aiJson<LlmTestResult>('/api/v1/ai/llm/test', { method: 'POST' }, 'Không thử được kết nối tới mô hình AI.');
}

export function suggestProduct(request: LlmProductRequest, signal?: AbortSignal): Promise<LlmProductSuggestion> {
  return aiJson<LlmProductSuggestion>('/api/v1/ai/llm/suggest/product', { method: 'POST', headers: JSON_HEADERS, body: JSON.stringify(request), signal }, 'Không tạo được gợi ý. Hãy thử lại sau.');
}

export function suggestVariants(request: LlmVariantRequest, signal?: AbortSignal): Promise<LlmVariantSuggestions> {
  return aiJson<LlmVariantSuggestions>('/api/v1/ai/llm/suggest/variants', { method: 'POST', headers: JSON_HEADERS, body: JSON.stringify(request), signal }, 'Không tạo được gợi ý biến thể. Hãy thử lại sau.');
}

export type LlmContentRequest = components['schemas']['AILlmContentRequest'];
export type LlmContentSuggestion = components['schemas']['AILlmContentSuggestion'];

/** Completes a product the seller has started typing: category, descriptions and attributes from what is already there. */
export function suggestContent(request: LlmContentRequest, signal?: AbortSignal): Promise<LlmContentSuggestion> {
  return aiJson<LlmContentSuggestion>('/api/v1/ai/llm/suggest/content', { method: 'POST', headers: JSON_HEADERS, body: JSON.stringify(request), signal }, 'Không tạo được gợi ý. Hãy thử lại sau.');
}

const LLM_ERRORS: Record<string, string> = {
  LLM_NOT_CONFIGURED: 'Trợ lý AI chưa được cài đặt. Quản trị viên cần lưu mô hình, địa chỉ và API key trong Cài đặt → Trợ lý AI.',
  LLM_AUTH_FAILED: 'Nhà cung cấp mô hình từ chối API key. Quản trị viên cần kiểm tra lại key trong Cài đặt.',
  LLM_RATE_LIMITED: 'Mô hình đang quá tải hoặc đã hết hạn mức. Hãy thử lại sau ít phút.',
  LLM_UNREACHABLE: 'Không kết nối được tới mô hình. Hãy kiểm tra địa chỉ và mạng, rồi thử lại.',
  LLM_TIMEOUT: 'Mô hình trả lời quá lâu. Hãy thử lại.',
  LLM_BAD_RESPONSE: 'AI trả về nội dung không dùng được. Hãy thử lại hoặc mô tả rõ hơn.',
  LLM_BAD_URL: 'Địa chỉ mô hình không được phép: dùng https (chỉ mô hình chạy trên máy này mới được dùng http, và chỉ khi phát triển).',
  LLM_ENCRYPTION_UNAVAILABLE: 'Máy chủ chưa có khóa mã hóa (LLM_ENCRYPTION_KEY) nên chưa thể lưu API key.',
  VALIDATION_ERROR: 'Thông tin chưa hợp lệ. Hãy kiểm tra lại các ô đã nhập.',
};

/** A sentence a seller can act on, chosen by the server's error code. */
export function llmErrorMessage(error: unknown): string {
  if (error instanceof ApiRequestError) return LLM_ERRORS[error.code] ?? error.message;
  return error instanceof Error ? error.message : 'Có lỗi xảy ra. Hãy thử lại.';
}
