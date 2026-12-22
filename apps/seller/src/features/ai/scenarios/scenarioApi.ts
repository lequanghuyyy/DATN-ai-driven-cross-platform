import { aiJson } from '../../../api/ai';
import type { components } from '../../../api/generated/openapi';

export type Catalog = components['schemas']['AIScenarioCatalog'];
export type Variant = components['schemas']['AIScenarioVariant'];
export type Scenario = components['schemas']['AIScenarioInput'];
export type Preview = components['schemas']['AIScenarioPreview'];

export function loadCatalog(signal: AbortSignal) {
  return aiJson<Catalog>('/api/v1/ai/scenarios/variants', { signal }, 'Kiểm thử AI chưa được bật hoặc bạn chưa có quyền truy cập.');
}

export function preview(input: Scenario, signal: AbortSignal) {
  return aiJson<Preview>('/api/v1/ai/scenarios/preview', {
    signal, method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(input),
  }, 'Không thể tính thử. Hãy kiểm tra kết nối và tải lại.');
}
