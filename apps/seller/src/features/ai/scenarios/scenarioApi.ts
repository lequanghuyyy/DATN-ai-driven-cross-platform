import type { AllocationExecution, AllocationPlanPreview, AllocationStockMode } from '../../../api/allocations';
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

export function preparePlan(variant: Variant, report: Preview | undefined, signal: AbortSignal) {
  return aiJson<AllocationPlanPreview>('/api/v1/ai/scenarios/plan', {
    signal, method: 'POST', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(report ? { input: report.input, review_key: report.review_key } :
      { input: { variant_id: variant.variant_id, sku: variant.sku, snapshot_version: variant.snapshot_version }, restore_shared: true }),
  }, 'Chưa đọc được số tồn hiện tại trên kênh.');
}

export function approvePlan(planId: string, sku: string, mode: AllocationStockMode) {
  return aiJson<AllocationExecution>('/api/v1/ai/scenarios/approve', {
    method: 'POST', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ plan_id: planId, confirm_sku: sku, confirm_mode: mode, confirm_production: true }),
  }, 'Chưa xác nhận được trạng thái kế hoạch.');
}
