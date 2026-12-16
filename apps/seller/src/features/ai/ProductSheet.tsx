export interface ProductLine {
  family: string;
  title: string;
  action: string;
  info: string[];
  variants: { sku: string; color: string; size: string; price?: string; details?: string[] }[];
  channels: { name: string; sku: string; title?: string; note?: string }[];
  notes: string[];
  blocked?: boolean;
  existing?: boolean;
  productId?: string;
  galleryLink?: string;
}

const colors: Record<string, string> = {
  BLACK: 'Đen', WHITE: 'Trắng', RED: 'Đỏ', BLUE: 'Xanh dương', NAVY: 'Xanh navy',
  GREEN: 'Xanh lá', YELLOW: 'Vàng', PINK: 'Hồng', GREY: 'Xám', GRAY: 'Xám', BROWN: 'Nâu',
};

export function productGroups(lines: ProductLine[]) {
  const groups = new Map<string, ProductLine[]>();
  lines.forEach((line, index) => {
    // A title or a SKU alone never identifies a product family.
    const key = JSON.stringify([line.family || index, line.action, line.title, line.info]);
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key)!.push(line);
  });
  return [...groups.values()];
}

export function ProductSheet({ lines }: { lines: ProductLine[] }) {
  return (
    <div className="min-w-0 space-y-3 text-body-sm [overflow-wrap:anywhere]">
      {productGroups(lines).map((group, index) => {
        const product = group[0]!;
        const notes = [...new Set(group.flatMap(line => line.blocked ? [] : line.notes))];
        const links = group.reduce((sum, line) => sum + line.channels.length, 0);
        const count = group.reduce((sum, line) => sum + line.variants.length, 0);
        return (
          <article key={index} className="rounded-card border border-outline-variant bg-pure-white">
            <header className="flex flex-wrap items-center justify-between gap-2 rounded-t-card bg-surface-container-low px-4 py-3">
              <div className="min-w-0">
                <p className="text-caption font-semibold text-graphite">{product.action}</p>
                <h4 className="font-display text-lg font-bold">{product.title}</h4>
              </div>
              <div className="flex flex-wrap items-center gap-x-4 text-caption font-semibold tabular-nums">
                <p>{[count && count + ' biến thể', links && links + ' bản đăng'].filter(Boolean).join(' · ')}</p>
                {product.productId && <a className="inline-flex min-h-10 items-center underline underline-offset-4"
                  href={'/products/' + encodeURIComponent(product.productId)}>Xem sản phẩm</a>}
                {product.galleryLink && <a className="inline-flex min-h-10 items-center underline underline-offset-4"
                  href={product.galleryLink}>Thêm ảnh</a>}
              </div>
            </header>
            <section aria-label={product.existing ? 'Thông tin sản phẩm hiện có' : 'Chi tiết sản phẩm'}
              className="divide-y divide-outline-variant">
              {product.info.length > 0 && <p className="px-4 py-2 text-caption text-graphite">{product.info.join(' · ')}</p>}
              {group.map((line, row) => (
                <div key={row} className="grid items-start gap-2 px-4 py-3 md:grid-cols-[minmax(0,4fr)_minmax(0,5fr)] md:gap-x-6">
                  <div className="min-w-0 space-y-2">
                    {line.blocked && <p className="font-semibold text-badge-blocked-text">Cần kiểm tra trước khi nhập</p>}
                    {line.variants.map((variant, i) => (
                      <div key={i} className="min-w-0">
                        <div className="flex flex-wrap items-baseline justify-between gap-x-2 font-bold">
                          <p>{[colors[variant.color] ?? variant.color, variant.size.replace(/^(EU|UK|US)-(?=\d)/, '$1 ')].filter(Boolean).join(' / ') || 'Biến thể'}</p>
                          {variant.price && <p className="tabular-nums">{variant.price}</p>}
                        </div>
                        <p className="text-caption text-graphite">{variant.sku}</p>
                        {variant.details?.map(detail => <p className="text-caption" key={detail}>{detail}</p>)}
                      </div>
                    ))}
                  </div>
                  <ul className="min-w-0 space-y-2">
                    {line.channels.map((channel, i) => (
                      <li key={i} className="text-caption">
                        <div className="flex flex-wrap justify-between gap-x-2">
                          <span className="font-semibold">{channel.name}</span>
                          <span>{channel.sku || 'Chưa có mã'}</span>
                        </div>
                        {channel.title && channel.title !== product.title && <p className="text-graphite">{channel.title}</p>}
                        {channel.note && <p className="text-graphite">{channel.note}</p>}
                      </li>
                    ))}
                  </ul>
                  {line.blocked && line.notes.length > 0 &&
                    <p className="text-badge-blocked-text md:col-span-2">{line.notes.join(' ')}</p>}
                </div>
              ))}
            </section>
            {notes.length > 0 && (
              <details className="border-t border-outline-variant px-4 py-2 text-caption">
                <summary className="cursor-pointer font-semibold">Ghi chú từ kênh bán</summary>
                <ul className="mt-2 list-disc space-y-1 pl-4 text-graphite">
                  {notes.map(note => <li key={note}>{note}</li>)}
                </ul>
              </details>
            )}
          </article>
        );
      })}
    </div>
  );
}
