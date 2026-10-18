import { useMemo, useState } from 'react';
import { Button } from '../../../components/ui/Button';
import { Select } from '../../../components/ui/Select';
import { cn } from '../../../lib/cn';
import type { PosCategory, PosProductFixture } from '../pos.types';
import { ProductCard } from './ProductCard';

/**
 * Counted from the products on screen, never quoted.
 *
 * These were the prototype's own figures — "Tất cả (142)" over a six-product shelf — which
 * is a claim about a catalogue that is not the one on screen. Counting also means a
 * category with no products behind it disappears rather than inviting a click that filters
 * everything away.
 */
const categoryLabels: ReadonlyArray<{ value: 'all' | PosCategory; label: string }> = [
  { value: 'all', label: 'Tất cả' },
  { value: 'shoes', label: 'Giày' },
  { value: 'bags', label: 'Túi & Da' },
  { value: 'accessories', label: 'Phụ kiện' },
];

export function ProductCatalogPanel({
  products,
  onAdd,
  interactionDisabled = false,
  /** Null in API mode, where the shift totals would have to come from a read endpoint. */
  metrics,
}: {
  products: PosProductFixture[];
  onAdd: (product: PosProductFixture) => void;
  interactionDisabled?: boolean;
  metrics: { totalSalesDisplay: string; unitsMoved: string; inventoryHealth: string } | null;
}) {
  const [search, setSearch] = useState('');
  const [category, setCategory] = useState<'all' | PosCategory>('all');
  const [color, setColor] = useState('all');
  const [size, setSize] = useState('all');

  const colors = useMemo(() => Array.from(new Set(products.map((product) => product.color))), [products]);
  const sizes = useMemo(() => Array.from(new Set(products.map((product) => product.size))), [products]);
  const categoryCounts = useMemo(() => {
    const counts = new Map<string, number>();
    for (const product of products) counts.set(product.category, (counts.get(product.category) ?? 0) + 1);
    return counts;
  }, [products]);

  const filtered = products.filter((product) => {
    const query = search.trim().toLocaleLowerCase('vi');
    const matchesSearch = !query || [product.name, product.sku, product.variant].some((value) => value.toLocaleLowerCase('vi').includes(query));
    const matchesCategory = category === 'all' || product.category === category;
    const matchesColor = color === 'all' || product.color === color;
    const matchesSize = size === 'all' || product.size === size;
    return matchesSearch && matchesCategory && matchesColor && matchesSize;
  });

  return (
    <section className="grid gap-5" aria-label="Danh mục sản phẩm POS">
      <div className="grid gap-4 rounded-card border border-outline-variant/60 bg-pure-white p-4 shadow-card sm:p-5">
        <div className="grid gap-3 sm:grid-cols-[1fr_auto]">
          <label className="relative block">
            <span className="sr-only">Tìm sản phẩm POS</span>
            <span className="material-symbols-outlined pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-lg text-graphite" aria-hidden="true">search</span>
            <input
              aria-label="Tìm sản phẩm POS"
              className="min-h-11 w-full rounded-control border border-outline-variant bg-pure-white pl-10 pr-3 font-body text-body-sm text-on-surface outline-none focus:border-carbon focus:ring-2 focus:ring-carbon/20"
              placeholder="Tìm tên sản phẩm, SKU..."
              type="search"
              value={search}
              onChange={(event) => setSearch(event.target.value)}
            />
          </label>
          <Button disabled variant="secondary" aria-label="Quét mã vạch" leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">barcode_scanner</span>}>Quét mã vạch</Button>
        </div>
        <div className="flex max-w-full gap-2 overflow-x-auto pb-1" aria-label="Lọc danh mục POS">
          {categoryLabels
            .filter((option) => option.value === 'all' || (categoryCounts.get(option.value) ?? 0) > 0)
            .map((option) => (
              <button
                aria-pressed={category === option.value}
                className={cn('min-h-9 shrink-0 rounded-full px-3 font-body text-caption font-bold transition-colors', category === option.value ? 'bg-carbon text-pure-white' : 'bg-surface-container-low text-graphite hover:text-on-surface')}
                key={option.value}
                type="button"
                onClick={() => setCategory(option.value)}
              >
                {option.label} ({option.value === 'all' ? products.length : categoryCounts.get(option.value) ?? 0})
              </button>
            ))}
        </div>
        <div className="grid gap-3 sm:grid-cols-2">
          <Select label="Màu sắc" value={color} onChange={(event) => setColor(event.target.value)}>
            <option value="all">Tất cả màu</option>
            {colors.map((value) => <option key={value} value={value}>{value}</option>)}
          </Select>
          <Select label="Kích thước" value={size} onChange={(event) => setSize(event.target.value)}>
            <option value="all">Tất cả kích thước</option>
            {sizes.map((value) => <option key={value} value={value}>{value}</option>)}
          </Select>
        </div>
      </div>

      {filtered.length > 0 ? (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          {filtered.map((product) => <ProductCard key={product.id} product={product} onAdd={onAdd} interactionDisabled={interactionDisabled} />)}
        </div>
      ) : (
        <div className="rounded-card bg-surface-container-low p-6 font-body text-body-sm text-graphite">Không có sản phẩm phù hợp với bộ lọc hiện tại.</div>
      )}

      {/*
        Three cards reading "—" are worse than no cards: they occupy the bottom of the till and
        assert a shift that has not been read from anywhere. In API mode they are gone until an
        orders read endpoint can fill them.
      */}
      {metrics ? (
        <dl className="grid gap-px overflow-hidden rounded-card bg-outline-variant/50 sm:grid-cols-3" aria-label="Chỉ số ca bán POS">
          {[
            ['Tổng doanh thu ca', metrics.totalSalesDisplay],
            ['Số lượng đã bán', metrics.unitsMoved],
            ['Sức khỏe tồn kho', metrics.inventoryHealth],
          ].map(([label, value]) => (
            <div className="bg-carbon p-4 text-pure-white" key={label}>
              <dt className="font-body text-caption font-bold uppercase tracking-[0.1em] text-pure-white/50">{label}</dt>
              <dd className="mt-2 font-display text-lg font-bold">{value}</dd>
            </div>
          ))}
        </dl>
      ) : null}
    </section>
  );
}
