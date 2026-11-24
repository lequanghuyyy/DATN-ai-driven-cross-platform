import { useEffect, useState } from 'react';
import { getLlmSettings, llmErrorMessage, saveLlmSettings, testLlm, type LlmSaveRequest, type LlmSettings, type LlmTestResult } from '../../../api/llm';
import { Button } from '../../../components/ui/Button';
import { Input } from '../../../components/ui/Input';
import { Select } from '../../../components/ui/Select';
import { Switch } from '../../../components/ui/Switch';

type Draft = { enabled: boolean; provider: LlmSettings['provider']; baseUrl: string; model: string; apiKey: string };

const toDraft = (settings: LlmSettings): Draft => ({ enabled: settings.enabled, provider: settings.provider, baseUrl: settings.base_url, model: settings.model, apiKey: '' });

/**
 * Settings → Trợ lý AI. An administrator chooses which language model drafts product suggestions and pastes the API key
 * once. The key is sent to the server and never read back; this screen only shows that one is saved and its last four
 * characters. Staff can see whether the assistant is ready.
 */
export function LlmSettingsPanel({ canEdit }: { canEdit: boolean }) {
  const [settings, setSettings] = useState<LlmSettings | null>(null);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [busy, setBusy] = useState<'save' | 'test' | 'clear' | null>(null);
  const [message, setMessage] = useState<{ tone: 'ok' | 'error'; text: string } | null>(null);
  const [test, setTest] = useState<LlmTestResult | null>(null);
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    getLlmSettings(controller.signal)
      .then((loaded) => { setSettings(loaded); setDraft(toDraft(loaded)); setLoadError(null); })
      .catch((cause) => { if (!controller.signal.aborted) setLoadError(llmErrorMessage(cause)); });
    return () => controller.abort();
  }, [revision]);

  if (loadError) return <div role="alert" className="grid gap-3 rounded-card border border-line bg-white p-5"><p className="font-body text-body-sm text-error">{loadError}</p><Button variant="secondary" size="sm" className="justify-self-start" onClick={() => setRevision((value) => value + 1)}>Thử lại</Button></div>;
  if (!settings || !draft) return <p role="status" className="font-body text-body-sm text-graphite">Đang tải cài đặt Trợ lý AI…</p>;

  const provider = settings.providers.find((item) => item.key === draft.provider) ?? settings.providers[0]!;
  const dirty = draft.enabled !== settings.enabled || draft.provider !== settings.provider || draft.baseUrl !== settings.base_url || draft.model !== settings.model || draft.apiKey !== '';
  const set = (patch: Partial<Draft>) => { setDraft((current) => ({ ...current!, ...patch })); setMessage(null); };

  const changeProvider = (key: LlmSettings['provider']) => {
    const next = settings.providers.find((item) => item.key === key);
    const wasDefault = draft.baseUrl === '' || draft.baseUrl === provider.default_base_url;
    set({ provider: key, ...(wasDefault && next ? { baseUrl: next.default_base_url } : {}) });
  };

  const apply = (updated: LlmSettings, text: string) => { setSettings(updated); setDraft(toDraft(updated)); setMessage({ tone: 'ok', text }); };

  const save = async () => {
    setBusy('save'); setMessage(null); setTest(null);
    const request: LlmSaveRequest = { enabled: draft.enabled, provider: draft.provider, base_url: draft.baseUrl.trim(), model: draft.model.trim(), ...(draft.apiKey.trim() ? { api_key: draft.apiKey.trim() } : {}) };
    try { apply(await saveLlmSettings(request), 'Đã lưu cài đặt Trợ lý AI.'); } catch (cause) { setMessage({ tone: 'error', text: llmErrorMessage(cause) }); } finally { setBusy(null); }
  };

  const clearKey = async () => {
    setBusy('clear'); setMessage(null); setTest(null);
    try { apply(await saveLlmSettings({ enabled: false, provider: draft.provider, base_url: draft.baseUrl.trim(), model: draft.model.trim(), clear_api_key: true }), 'Đã xóa API key và tắt Trợ lý AI.'); } catch (cause) { setMessage({ tone: 'error', text: llmErrorMessage(cause) }); } finally { setBusy(null); }
  };

  const runTest = async () => {
    setBusy('test'); setMessage(null); setTest(null);
    try { setTest(await testLlm()); } catch (cause) { setMessage({ tone: 'error', text: llmErrorMessage(cause) }); } finally { setBusy(null); }
  };

  const disabled = !canEdit || busy !== null;
  const badge = !canEdit ? 'CHỈ ĐỂ XEM' : settings.ready ? 'SẴN SÀNG' : 'CHƯA CÀI ĐẶT';
  return (
    <section className="grid gap-5" aria-labelledby="llm-panel-title">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
        <div className="min-w-0">
          <p className="font-body text-caption font-bold uppercase tracking-[0.14em] text-graphite">Thiết lập 05</p>
          <h2 className="mt-1 font-display text-2xl font-bold text-on-surface" id="llm-panel-title">Trợ lý AI (mô hình ngôn ngữ)</h2>
          <p className="mt-0.5 font-body text-body-sm text-graphite">Soạn nháp sản phẩm và biến thể khi bạn bấm “Gợi ý bằng AI”.</p>
        </div>
        <span className={`w-fit shrink-0 rounded-full px-3 py-1 font-body text-caption font-bold ${settings.ready ? 'bg-badge-progress-bg text-badge-progress-text' : 'bg-secondary-fixed text-on-surface'}`}>{badge}</span>
      </div>

      <div className="rounded-card border border-outline-variant/60 bg-pure-white p-5 shadow-card sm:p-7">
        <div className="grid gap-6">
          <Switch label="Bật Trợ lý AI" description="Khi bật, nút “Gợi ý bằng AI” hiện ở biểu mẫu thêm sản phẩm và thêm biến thể." checked={draft.enabled} disabled={disabled} onCheckedChange={(checked) => set({ enabled: checked })} />
          <div className="grid gap-6 md:grid-cols-2">
            <Select label="Nhà cung cấp" value={draft.provider} disabled={disabled} onChange={(event) => changeProvider(event.target.value as LlmSettings['provider'])} hint={provider.hint}>
              {settings.providers.map((item) => <option key={item.key} value={item.key}>{item.label}</option>)}
            </Select>
            <Input label="Địa chỉ API" value={draft.baseUrl} disabled={disabled} placeholder={provider.default_base_url} autoComplete="off" spellCheck={false} onChange={(event) => set({ baseUrl: event.target.value })}
              hint="Bắt buộc https. Để trống để dùng địa chỉ mặc định của nhà cung cấp." />
            <Input label="Model" value={draft.model} disabled={disabled} placeholder={provider.example_model} autoComplete="off" spellCheck={false} onChange={(event) => set({ model: event.target.value })}
              hint={`Tên model của nhà cung cấp, ví dụ ${provider.example_model}.`} />
            <div className="grid gap-2">
              <Input label="API key" type="password" value={draft.apiKey} disabled={disabled || !settings.encryption_available} autoComplete="new-password" spellCheck={false}
                placeholder={settings.key_set ? `Đã lưu${settings.key_hint ? ` (••••${settings.key_hint})` : ''} — để trống để giữ nguyên` : settings.needs_key ? 'Dán API key vào đây' : 'Không cần với mô hình trên máy này'}
                onChange={(event) => set({ apiKey: event.target.value })}
                hint="Key được mã hóa trên máy chủ và không bao giờ hiển thị lại." />
              {!settings.encryption_available ? <p role="alert" className="font-body text-caption text-error">Máy chủ chưa có khóa mã hóa (LLM_ENCRYPTION_KEY) nên chưa thể lưu API key. Hãy đặt biến này trong file .env rồi khởi động lại API.</p> : null}
            </div>
          </div>
        </div>

        <div className="mt-6 grid gap-2 rounded-control border border-line bg-surface-container-low p-4 font-body text-caption text-graphite">
          <p><strong className="text-on-surface">Dữ liệu nào được gửi đi?</strong> Chỉ đoạn mô tả bạn gõ, danh mục, mã sản phẩm và các màu/cỡ đã có. Không gửi thông tin khách hàng, đơn hàng, giá vốn hay tồn kho.</p>
          <p><strong className="text-on-surface">AI làm gì?</strong> Chỉ soạn nháp để bạn xem và chỉnh. Hệ thống kiểm tra lại câu trả lời; không có sản phẩm nào được tạo hay tồn kho nào bị đổi nếu bạn chưa bấm lưu.</p>
        </div>

        {message ? <p role={message.tone === 'error' ? 'alert' : 'status'} className={`mt-5 font-body text-body-sm ${message.tone === 'error' ? 'text-error' : 'font-semibold text-badge-progress-text'}`}>{message.text}</p> : null}
        {test ? <p role="status" className="mt-5 font-body text-body-sm font-semibold text-badge-progress-text">Kết nối ổn: model {test.model} trả lời sau {(test.latency_ms / 1000).toFixed(1).replace('.', ',')} giây.</p> : null}

        <div className="mt-6 flex flex-wrap items-center gap-2">
          <Button onClick={() => void save()} disabled={disabled || !dirty} loading={busy === 'save'} loadingLabel="Đang lưu…">Lưu cài đặt</Button>
          <Button variant="secondary" onClick={() => void runTest()} disabled={disabled || dirty || !settings.ready} loading={busy === 'test'} loadingLabel="Đang thử…" title={dirty ? 'Lưu cài đặt trước khi thử' : undefined}>Thử kết nối</Button>
          {settings.key_set ? <Button variant="ghost" onClick={() => void clearKey()} disabled={disabled} loading={busy === 'clear'} loadingLabel="Đang xóa…">Xóa API key</Button> : null}
          {!canEdit ? <p className="font-body text-caption text-graphite">Chỉ quản trị viên được thay đổi cài đặt này.</p> : null}
        </div>
      </div>
    </section>
  );
}
