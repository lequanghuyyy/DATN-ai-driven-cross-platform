import type { components } from './generated/openapi';
import { aiJson } from './ai';

export const isHMDemo = import.meta.env.VITE_HM_DEMO === 'true';

export type DemoSKU = components['schemas']['HMDemoSKU'];
export type DemoCatalog = components['schemas']['HMDemoCatalog'];
export type DemoScenario = components['schemas']['HMDemoInput'];
export type DemoResult = components['schemas']['HMDemoResult'];

const path = '/api/v1/ai/hm-demo';
export function demoCatalog(signal: AbortSignal) {
  return aiJson<DemoCatalog>(path, { method: 'GET', signal }, 'Không thể đọc danh mục mô phỏng.');
}

export function runScenario(input: DemoScenario) {
  return aiJson<DemoResult>(path, {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(input),
  }, 'Hãy tải lại để kiểm tra kết quả trước khi thử lại.');
}
