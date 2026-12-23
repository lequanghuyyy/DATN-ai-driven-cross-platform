import { useId, useMemo, useState, type ReactNode } from 'react';
import { Button } from '../../../components/ui/Button';
import { variantReference } from './variant-reference';
import type { Listing, ProductPool, ReviewPage, Source } from './listing-review.types';

type Pair = { anchors: Listing[]; targets: Listing[]; grouped: boolean; related?: Listing[] };

// Keep missing-SKU listings outside the selectable pool and AI rankings.
function titleKey(title: string) {
  const words = title.normalize('NFC').toLocaleLowerCase('vi').match(/[\p{L}\p{N}]+/gu) ?? [];
  return words.length >= 3 ? words.slice(0, 3).join(' ') : '';
}

function comparisons(pairs: Pair[], missing: Listing[]) {
  const edges = new Map<string, Set<string>>();
  const members = new Map<string, Listing[]>();
  for (const {anchors, targets, grouped} of pairs) {
    if (grouped) continue;
    for (const [left, right] of [[anchors, targets], [targets, anchors]] as const) {
      const key = left[0]!.snapshotId;
      members.set(key, left);
      if (!edges.has(key)) edges.set(key, new Set());
      edges.get(key)!.add(right[0]!.snapshotId);
    }
  }
  const result: Pair[] = [];
  for (const pair of pairs) {
    if (pair.grouped) { result.push(pair); continue; }
    const a = pair.anchors[0]!.snapshotId, b = pair.targets[0]!.snapshotId;
    if (!edges.get(a)?.has(b)) continue;
    const group = [a,b];
    // Require reciprocal evidence for every pair. A shared neighbour alone
    // could join unrelated products from two different accounts.
    for (const key of edges.get(a)!) {
      if (group.every(id => edges.get(id)?.has(key) &&
        members.get(id)![0]!.sourceId !== members.get(key)![0]!.sourceId)) group.push(key);
    }
    for (const id of group) for (const key of group) edges.get(id)?.delete(key);
    const others = group.slice(1).flatMap(key => members.get(key)!);
    result.push({ ...variantReference(pair.anchors.map(item => [item]), others), grouped: false });
  }
  for (const pair of result) {
    const items = [...pair.anchors,...pair.targets];
    const prefix = titleKey(items[0]!.title);
    if (!prefix || !items.every(item => titleKey(item.title) === prefix)) continue;
    const accounts = new Set(items.map(item => item.sourceId));
    pair.related = missing.filter(item => !accounts.has(item.sourceId) && titleKey(item.title) === prefix);
  }
  return result.sort((a,b) => Number(Boolean(b.related?.length)) - Number(Boolean(a.related?.length)));
}

// Only a complete run guarantees M2b results. Partial runs can include SKU fallback.
export function productPairs(pool: ProductPool, grouping: ReviewPage['grouping']): Pair[] {
  if (grouping?.state !== 'ready') return [];
  const byId = new Map(pool.listings.map(row => [row.snapshotId, row]));
  const families = (grouping.families ?? []).map(lines =>
    lines.map(line => line.flatMap(id => byId.get(id) ?? [])).filter(line => line.length),
  );
  const pairs: Pair[] = [];
  const singles = new Map<string, number>();
  families.forEach((lines, index) => {
    if (!lines.length) return;
    if (lines.some(line => line.length > 1)) {
      pairs.push({ ...variantReference(lines), grouped: true });
    } else {
      for (const [item] of lines) singles.set(item!.snapshotId, index);
    }
  });

  // Collapse reciprocal first choices to one comparison per product pair.
  // A ranking is not permission to pick a size, even if both sides rank first.
  const first = new Map<string, Map<string, Listing>>();
  for (const id of singles.keys()) {
    const accounts = new Map<string, Listing>();
    for (const target of pool.options?.[id] ?? []) {
      const row = byId.get(target);
      if (row && !accounts.has(row.sourceId)) accounts.set(row.sourceId, row);
    }
    first.set(id, accounts);
  }
  for (const [id, index] of singles) {
    const row = byId.get(id)!;
    for (const target of first.get(id)!.values()) {
      const other = singles.get(target.snapshotId);
      if (other === undefined || other <= index || target.sourceId === row.sourceId) continue;
      if (first.get(target.snapshotId)?.get(row.sourceId)?.snapshotId !== id) continue;
      const left = families[index]!.flat(), right = families[other]!.flat();
      const [anchors, targets] = left.length >= right.length ? [left, right] : [right, left];
      if (!pairs.some(pair => pair.anchors[0] === anchors[0] && pair.targets[0] === targets[0]))
        pairs.push({ anchors, targets, grouped: false });
    }
  }
  return comparisons(pairs, pool.missingSku ?? []);
}

function Products({ items, sources, reference }: { items: Listing[]; sources: Source[]; reference: boolean }) {
  const names = new Set(items.map(item => sources.find(s => s.id === item.sourceId)?.name));
  return (
    <div className="min-w-0 space-y-1 break-words">
      <p className="text-caption font-semibold text-graphite">{[...names].join(' · ')}{reference && ' · Kênh mẫu'}</p>
      <p className="font-display text-lg font-bold">{[...new Set(items.map(i => i.title))].join(' · ')}</p>
      <p className="text-caption text-graphite">
        {items.slice(0, 3).map(i => [i.color, i.size, i.sku].filter(Boolean).join(' · ')).join(' / ')}
        {items.length > 3 && ' và ' + (items.length - 3) + ' bản đăng khác'}
      </p>
      {items.some(i => !i.sku) ? <p className="text-caption font-semibold text-badge-blocked-text">
        Tên tương tự · Thiếu SKU, chưa được AI so sánh
      </p> : items.some(i => !i.color || !i.size) && <p className="text-caption font-semibold text-badge-blocked-text">
        Cần kiểm tra thêm {[items.some(i => !i.color) && 'màu', items.some(i => !i.size) && 'cỡ'].filter(Boolean).join(' và ')}
      </p>}
    </div>
  );
}

export function AiProductPairs({ pool, grouping, sources, disabled, open, children, tab, changeTab }: {
  pool: ProductPool; grouping: ReviewPage['grouping']; sources: Source[]; disabled: boolean;
  open: (ids: string[], targets: string[]) => void;
  children?: ReactNode;
  tab?: 'ai' | 'catalog';
  changeTab?: (tab: 'ai' | 'catalog') => void;
}) {
  const id = useId();
  const [hidden, setHidden] = useState<string[]>([]);
  const [position, setPosition] = useState(0);
  const pairs = useMemo(() => productPairs(pool, grouping), [pool, grouping]);
  const keyOf = (pair: Pair) => pair.anchors[0]!.snapshotId + ':' + pair.targets[0]!.snapshotId;
  const visible = pairs.filter(pair => !hidden.includes(keyOf(pair)));
  const index = Math.max(0, Math.min(position, visible.length - 1));
  const pair = visible[index];
  const channels = new Map<string, Listing[]>();
  if (pair) for (const item of [...pair.anchors, ...pair.targets, ...(pair.related ?? [])]) {
    if (!channels.has(item.sourceId)) channels.set(item.sourceId, []);
    channels.get(item.sourceId)!.push(item);
  }
  const active = tab ?? (pairs.length ? 'ai' : 'catalog');
  return (
    <div className="min-w-0 space-y-4">
      <div role="tablist" aria-label="Kết quả đối chiếu" className="flex gap-4 border-b border-line sm:gap-6">
        {(['ai', 'catalog'] as const).map(value => (
          <button key={value} type="button" role="tab" id={id + value}
            aria-selected={active === value} aria-controls={id + value + '-panel'}
            tabIndex={active === value ? 0 : -1}
            className={'flex min-h-11 items-center gap-2 border-b-2 px-1 font-semibold ' +
              (active === value ? 'border-carbon text-carbon' : 'border-transparent text-graphite')}
            onClick={() => changeTab?.(value)}
            onKeyDown={event => {
              if (!['Home','End','ArrowLeft','ArrowRight'].includes(event.key)) return;
              event.preventDefault();
              const next = event.key === 'Home' ? 'ai' : event.key === 'End' ? 'catalog' : value === 'ai' ? 'catalog' : 'ai';
              changeTab?.(next);
              document.getElementById(id + next)?.focus();
            }}>
            {value === 'ai' ? <>Gợi ý AI <span className="rounded-control bg-surface-container-low px-2 py-1 text-caption">{visible.length}</span></> : 'Tất cả sản phẩm'}
          </button>
        ))}
      </div>
      <section role="tabpanel" hidden={active !== 'ai'} id={id + 'ai-panel'} aria-labelledby={id + 'ai'}
        className="rounded-card border border-line bg-surface-container-low px-4 sm:px-5">
        <div className="flex flex-wrap items-center justify-between gap-2 py-3">
          <h3 aria-live="polite" className="flex items-center gap-2 font-display text-lg font-bold">
            <span aria-hidden="true" className="material-symbols-outlined text-secondary">compare_arrows</span>
            {pair ? 'So sánh sản phẩm' : hidden.length ? 'Bạn đã ẩn hết gợi ý' : 'Chưa có gợi ý ghép'}
          </h3>
          {visible.length > 1 && <div className="flex items-center gap-2">
            <Button variant="secondary" disabled={!index} onClick={() => setPosition(index - 1)}>Trước</Button>
            <span aria-live="polite" className="font-semibold tabular-nums">{index + 1} / {visible.length}</span>
            <Button variant="secondary" disabled={index + 1 === visible.length} onClick={() => setPosition(index + 1)}>Tiếp</Button>
          </div>}
        </div>
        {pair && (
          <article key={keyOf(pair)} className="space-y-4 border-t border-line py-4">
            <div className="grid items-start gap-4 sm:grid-cols-[repeat(auto-fit,minmax(min(100%,12rem),1fr))]">
              {[...channels].map(([source, items]) => <Products key={source} items={items} sources={sources} reference={source === pair.anchors[0]?.sourceId} />)}
            </div>
            {!!pair.related?.length && <p className="rounded-control bg-surface p-3 text-body-sm">
              Để ghép thêm bản đăng có tên tương tự, hãy bổ sung SKU trên kênh bán rồi quét lại. Bạn vẫn có thể kiểm tra các kênh đã có SKU.
            </p>}
            <div className="flex flex-wrap items-center gap-2 border-t border-line pt-3">
              <p className="mr-auto text-body-sm">{pair.grouped ? 'Đã ghép thử theo biến thể. Bạn kiểm tra trước khi lưu.' : 'Có thể cùng mẫu. Bạn chọn biến thể tương ứng.'}</p>
              <Button variant="ghost" onClick={() => { setHidden([...hidden, keyOf(pair)]); setPosition(index); }}>Ẩn gợi ý</Button>
              <Button disabled={disabled} onClick={() => open(pair.anchors.map(i => i.snapshotId), pair.targets.map(i => i.snapshotId))}>Kiểm tra và ghép</Button>
            </div>
          </article>
        )}
        {hidden.length > 0 && <Button variant="ghost" onClick={() => { setHidden([]); setPosition(0); }}>Hiện lại {hidden.length} gợi ý đã ẩn</Button>}
      </section>
      <div role="tabpanel" hidden={active !== 'catalog'} id={id + 'catalog-panel'} aria-labelledby={id + 'catalog'} className="space-y-5">
        {children}
      </div>
    </div>
  );
}
