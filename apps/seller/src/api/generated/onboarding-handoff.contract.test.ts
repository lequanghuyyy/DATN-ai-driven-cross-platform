import { describe, expect, it } from 'vitest';
import type { components, paths } from './openapi';
type Confirm = components['schemas']['HandoffConfirmInput'];
type Execution = components['schemas']['HandoffExecution'];
type Resume = components['schemas']['HandoffResumeInput'];
type Request = paths['/api/v1/onboarding/sessions/{sessionID}/cutover/confirm']['post']['requestBody']['content']['application/json'];
const input = { shop_id:'shop', expected_revision:'9007199254740993', preview_id:'preview', digest:'digest', variant_ids:['v'], window_from:'2026-12-15T00:00:00Z', window_to:'2026-12-15T00:05:00Z', control_all_budget_listings:true, confirm_core_effects:true, confirm_open_orders:true, tiki_zero_listing_ids:['tiki'] } satisfies Confirm;
describe('generated handoff contract',()=>{
 it('keeps explicit scope, revisions and Tiki consent',()=>{ const request:Request=input; expect(request.expected_revision).toBe('9007199254740993'); expect(request.tiki_zero_listing_ids).toEqual(['tiki']); });
 it('preserves partial, unknown readback and optional fresh approval',()=>{const job={id:'id',session_id:'session',shop_id:'shop',preview_id:'preview',revision:'9007199254740994',phase:'INCREASE',status:'PARTIAL',reason:'REMOTE_OUTCOME_UNKNOWN',core_applied:true,window_from:input.window_from,window_to:input.window_to,steps:[{listing_id:'listing',phase:'INCREASE',target_quantity:47,observed_quantity:null,status:'UNKNOWN',attempts:1}],repeated:false} satisfies Execution;const resume={shop_id:'shop',expected_execution_revision:job.revision,reconfirm:input} satisfies Resume;expect(job.status).toBe('PARTIAL');expect(job.steps[0]?.observed_quantity).toBeNull();expect(resume.reconfirm.preview_id).toBe('preview');});
});
