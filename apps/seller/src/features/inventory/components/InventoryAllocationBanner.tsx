const terms = [
  { value: 'Physical', label: 'On hand', icon: 'inventory_2' },
  { value: 'Unfulfilled', label: 'Reserved', icon: 'orders' },
  { value: 'Oversell guard', label: 'Safety buffer', icon: 'shield' },
  { value: 'Channel published', label: 'Available to sell', icon: 'broadcast_on_personal' },
] as const;

export function InventoryAllocationBanner() {
  return (
    <section className="overflow-hidden rounded-card bg-carbon text-pure-white shadow-artifact" aria-labelledby="allocation-engine-title">
      <div className="grid gap-6 p-5 sm:p-6 lg:grid-cols-[0.75fr_1.25fr] lg:items-center">
        <div><span className="font-body text-caption font-semibold uppercase tracking-[0.16em] text-pure-white/55">Source-of-truth contract</span><h2 id="allocation-engine-title" className="mt-2 whitespace-nowrap font-display text-2xl font-bold">Inventory Allocation Engine</h2><p className="mt-3 max-w-lg font-body text-body-sm leading-5 text-pure-white/65">Backend chịu trách nhiệm reservation, safety buffer và available-to-sell. Giao diện không tái tính các đại lượng này.</p></div>
        <div className="grid grid-cols-[1fr_auto_1fr] items-center gap-2 sm:grid-cols-[1fr_auto_1fr_auto_1fr_auto_1.2fr]">
          {terms.map((term, index) => (
            <div key={term.label} className="contents">
              {index > 0 ? <span className="hidden font-display text-xl text-apricot sm:block" aria-hidden="true">{index === terms.length - 1 ? '=' : '−'}</span> : null}
              <div className={index === terms.length - 1 ? 'col-span-3 rounded-control bg-apricot p-3 text-carbon sm:col-span-1' : 'rounded-control bg-pure-white/10 p-3'}>
                <span className="material-symbols-outlined text-lg" aria-hidden="true">{term.icon}</span><strong className="mt-2 block font-body text-caption uppercase tracking-wide">{term.value}</strong><span className={index === terms.length - 1 ? 'font-body text-[10px] text-carbon/65' : 'font-body text-[10px] text-pure-white/55'}>{term.label}</span>
              </div>
            </div>
          ))}
        </div>
      </div>
      <div className="border-t border-pure-white/10 px-5 py-3 font-body text-caption text-pure-white/60 sm:px-6">Published inventory được hiển thị cho Shopee, TikTok Shop, Lazada, Web Store và POS từ fixture quản lý.</div>
    </section>
  );
}
