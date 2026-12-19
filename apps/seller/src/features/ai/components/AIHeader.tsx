/**
 * One compact header for every AI tab. The rule that frames the whole screen is said here once, so no tab needs to repeat
 * it in a box of its own: the AI advises, and the one thing it may do by itself (put a product in its recommended stock
 * mode each morning) happens only after an administrator switches that on.
 */
export function AIHeader() {
  return (
    <header className="flex flex-col gap-4 rounded-card border border-outline-variant bg-channel-paper px-5 py-5 sm:flex-row sm:items-end sm:justify-between sm:px-6">
      <div className="min-w-0">
        <p className="mb-1 font-body text-caption font-bold uppercase tracking-[0.14em] text-channel-accent">Hỗ trợ ra quyết định</p>
        <h1 className="font-display text-2xl font-bold tracking-tight text-on-surface sm:text-3xl">Trợ lý AI</h1>
        <p className="mt-2 max-w-2xl font-body text-body-sm leading-6 text-on-surface-variant">
          Đoán mỗi sản phẩm sẽ bán bao nhiêu, gợi ý để tồn chung hay chia riêng, chia hàng giữa các kênh và báo khi việc cập nhật tồn kho lên kênh gặp trục trặc.
        </p>
      </div>
      <p className="flex shrink-0 items-center gap-2 self-start rounded-full bg-carbon px-3 py-1.5 font-body text-caption font-semibold text-pure-white sm:self-auto">
        <span className="material-symbols-outlined text-base" aria-hidden="true">verified_user</span>
        AI chỉ gợi ý, chỉ tự áp dụng khi bạn bật
      </p>
    </header>
  );
}
