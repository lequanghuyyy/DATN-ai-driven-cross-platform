/**
 * The one rule that frames every AI screen: the AI only advises. Said once, plainly, and with the formula the rest of the
 * app uses for "how many can be sold", so a reader can check a number against it.
 */
export function AIGuardrail() {
  return (
    <section className="flex flex-col justify-between gap-3 rounded-card bg-surface-container-low px-5 py-4 md:flex-row md:items-center" aria-labelledby="ai-guardrail-title">
      <div className="flex items-start gap-3">
        <span className="material-symbols-outlined mt-0.5 text-graphite" aria-hidden="true">calculate</span>
        <div>
          <h2 id="ai-guardrail-title" className="font-display text-base font-bold text-on-surface">Công thức tính số lượng có thể bán</h2>
          <p className="mt-1 font-mono text-body-sm text-graphite">Có thể bán = Tồn kho − Đang giữ − Tồn đệm an toàn</p>
        </div>
      </div>
      <span className="shrink-0 rounded-full bg-carbon px-3 py-1 font-body text-caption font-semibold text-pure-white">AI chỉ gợi ý, không tự đổi tồn kho</span>
    </section>
  );
}
