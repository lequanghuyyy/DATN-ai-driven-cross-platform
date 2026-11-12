import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { getLazadaCategories, getLazadaCategoryAttributes, getLazadaCategorySuggestions, type LazadaCategory, type LazadaCategoryAttribute } from '../../../api/lazada';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import { Input } from '../../../components/ui/Input';

type Leaf = { id: number; path: string };
type Suggestion = { id: number; path: string };

function leaves(nodes: LazadaCategory[], parent = '', output: Leaf[] = []): Leaf[] {
  for (const node of nodes) {
    const path = parent ? `${parent} › ${node.name}` : node.name;
    if (node.leaf && Number.isSafeInteger(node.category_id) && node.category_id > 0) output.push({ id: node.category_id, path });
    else if (Array.isArray(node.children)) leaves(node.children, path, output);
  }
  return output;
}

const mandatory = (value: LazadaCategoryAttribute['is_mandatory']) => value === 1 || value === '1' || value === true;
function suggestionScore(path: string, categoryTerms: string[], nameTerms: string[]): number {
  const lower = path.toLocaleLowerCase('vi');
  const leaf = lower.split(' › ').at(-1) ?? lower;
  return categoryTerms.reduce((score, term) => score + (leaf.includes(term) ? 5 : lower.includes(term) ? 3 : 0), 0)
    + nameTerms.reduce((score, term) => score + (leaf.includes(term) ? 2 : lower.includes(term) ? 1 : 0), 0);
}

const searchTerms = (value: string) => [...new Set(value.toLocaleLowerCase('vi').split(/[^\p{L}\p{N}]+/u).filter((term) => term.length >= 3))];

export function LazadaCategoryPanel({ channelId, productId, productName, coreCategory, selectedCategoryId, onSelect, onAttributes }: {
  channelId: string; productId?: string; productName?: string; coreCategory?: string; selectedCategoryId?: string;
  onSelect?: (id: string, path: string, attributes: LazadaCategoryAttribute[]) => void;
  onAttributes?: (attributes: LazadaCategoryAttribute[]) => void;
}) {
  const [tree, setTree] = useState<LazadaCategory[]>([]);
  const [treeLoading, setTreeLoading] = useState(true);
  const [treeError, setTreeError] = useState('');
  const [treeAttempt, setTreeAttempt] = useState(0);
  const [query, setQuery] = useState('');
  const [debouncedQuery, setDebouncedQuery] = useState('');
  const [attributes, setAttributes] = useState<LazadaCategoryAttribute[]>([]);
  const [attributesLoading, setAttributesLoading] = useState(false);
  const [attributesError, setAttributesError] = useState('');
  const [suggested, setSuggested] = useState<Suggestion[]>([]);
  const [suggesting, setSuggesting] = useState(false);
  const [suggestionError, setSuggestionError] = useState('');
  const attributeCache = useRef(new Map<string, LazadaCategoryAttribute[]>());
  const requestSeq = useRef(0);
  const selectionSeq = useRef(0);
  const cacheKey = useCallback((categoryId: string) => `${channelId}:${categoryId}`, [channelId]);

  const options = useMemo(() => {
    const seen = new Set<number>();
    return leaves(tree).filter((leaf) => {
      if (seen.has(leaf.id)) return false;
      seen.add(leaf.id);
      return true;
    });
  }, [tree]);
  const byId = useMemo(() => new Map(options.map((leaf) => [leaf.id, leaf])), [options]);
  const selected = selectedCategoryId ? byId.get(Number(selectedCategoryId)) : undefined;
  const filtered = useMemo(() => {
    const term = debouncedQuery.trim().toLocaleLowerCase('vi');
    if (!term) return [];
    return options.filter((item) => item.path.toLocaleLowerCase('vi').includes(term)).slice(0, 20);
  }, [debouncedQuery, options]);
  const required = attributes.filter((item) => mandatory(item.is_mandatory));
  const categoryTerms = useMemo(() => searchTerms(coreCategory ?? ''), [coreCategory]);
  const nameTerms = useMemo(() => searchTerms(productName ?? ''), [productName]);
  const suggestedLeaves = useMemo(() => {
    const seen = new Set<number>();
    return suggested
      .filter((item) => byId.has(item.id) && !seen.has(item.id) && seen.add(item.id))
      .map((item) => byId.get(item.id)!)
      .sort((a, b) => suggestionScore(b.path, categoryTerms, nameTerms) - suggestionScore(a.path, categoryTerms, nameTerms))
      .slice(0, 8);
  }, [byId, suggested, categoryTerms, nameTerms]);
  const coreMatches = useMemo(() => {
    if (!categoryTerms.length && !nameTerms.length) return [];
    const suggestedIds = new Set(suggestedLeaves.map((item) => item.id));
    return options.map((leaf) => ({ leaf, score: suggestionScore(leaf.path, categoryTerms, nameTerms) }))
      .filter(({ leaf, score }) => score > 0 && !suggestedIds.has(leaf.id))
      .sort((a, b) => b.score - a.score || a.leaf.path.length - b.leaf.path.length)
      .slice(0, 8).map(({ leaf }) => leaf);
  }, [categoryTerms, nameTerms, options, suggestedLeaves]);

  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedQuery(query), 300);
    return () => window.clearTimeout(timer);
  }, [query]);

  useEffect(() => {
    const controller = new AbortController();
    setTreeLoading(true);
    setTreeError('');
    void getLazadaCategories(channelId, controller.signal).then((result) => {
      if (!controller.signal.aborted) setTree(Array.isArray(result.data) ? result.data : []);
    }).catch(() => {
      if (!controller.signal.aborted) setTreeError('Không đọc được cây ngành hàng Lazada VN. Kiểm tra kết nối và quyền Product API.');
    }).finally(() => {
      if (!controller.signal.aborted) setTreeLoading(false);
    });
    return () => controller.abort();
  }, [channelId, treeAttempt]);

  const readAttributes = useCallback(async (categoryId: string): Promise<LazadaCategoryAttribute[]> => {
    const cached = attributeCache.current.get(cacheKey(categoryId));
    if (cached) return cached;
    const seq = ++requestSeq.current;
    setAttributesLoading(true);
    setAttributesError('');
    try {
      const result = await getLazadaCategoryAttributes(channelId, Number(categoryId));
      const values = Array.isArray(result.data) ? result.data : [];
      attributeCache.current.set(cacheKey(categoryId), values);
      if (seq === requestSeq.current) {
        setAttributes(values);
        setAttributesLoading(false);
        onAttributes?.(values);
      }
      return values;
    } catch {
      if (seq === requestSeq.current) {
        setAttributes([]);
        setAttributesLoading(false);
        setAttributesError('Không đọc được thuộc tính của ngành hàng này. Thử lại hoặc chọn ngành hàng khác.');
      }
      throw new Error('CATEGORY_ATTRIBUTES_UNAVAILABLE');
    }
  }, [cacheKey, channelId, onAttributes]);

  // Runs before the selection effect below so a channel switch never reuses another
  // channel's cached attributes.
  useEffect(() => {
    attributeCache.current.clear();
    requestSeq.current += 1;
    setAttributes([]);
    setAttributesLoading(false);
    setSuggested([]);
    setSuggestionError('');
  }, [channelId]);

  useEffect(() => {
    // Clear the previous category immediately: its attributes and errors must not
    // look like they belong to the newly selected Lazada category.
    setAttributes([]);
    setAttributesError('');
    if (!selectedCategoryId) {
      setAttributesLoading(false);
      onAttributes?.([]);
      return;
    }
    const cached = attributeCache.current.get(cacheKey(selectedCategoryId));
    if (cached) {
      setAttributes(cached);
      setAttributesLoading(false);
      onAttributes?.(cached);
      return;
    }
    onAttributes?.([]);
    void readAttributes(selectedCategoryId).catch(() => {});
  }, [cacheKey, onAttributes, readAttributes, selectedCategoryId]);

  const choose = async (leaf: Leaf) => {
    const selection = ++selectionSeq.current;
    setAttributes([]);
    setAttributesError('');
    setSuggestionError('');
    onAttributes?.([]);
    try {
      const values = await readAttributes(String(leaf.id));
      if (selection === selectionSeq.current) onSelect?.(String(leaf.id), leaf.path, values);
    } catch {
      // The inline attribute error explains the failure; do not select an unverified category.
    }
  };

  const suggest = useCallback(async () => {
    if (!productId) return;
    setSuggesting(true);
    setSuggestionError('');
    try {
      const result = await getLazadaCategorySuggestions(channelId, productId);
      const values = (result.data?.categorySuggestions ?? [])
        .filter((item) => Number.isSafeInteger(item.categoryId) && item.categoryId > 0)
        .map((item) => ({ id: item.categoryId, path: item.categoryPath || item.categoryName || '' }))
        .filter((item) => item.path);
      setSuggested(values);
      if (!values.length) setSuggestionError('Lazada chưa trả về ngành hàng cuối phù hợp cho sản phẩm này.');
    } catch {
      setSuggestionError('Lazada chưa cấp hoặc đã ngừng API gợi ý ngành hàng. Bạn vẫn có thể tìm trong cây ngành hàng.');
    } finally {
      setSuggesting(false);
    }
  }, [channelId, productId]);

  useEffect(() => {
    if (!treeLoading && !treeError && options.length && productId) void suggest();
  }, [options.length, productId, suggest, treeError, treeLoading]);

  return <Card className="grid gap-4 p-5">
    <div className="flex flex-wrap items-end justify-between gap-3">
      <div><h3 className="font-display text-base font-bold text-on-surface">Ngành hàng Lazada</h3><p className="mt-1 text-sm text-graphite">Danh mục Core: {coreCategory || 'chưa có'}. Chỉ chọn ngành hàng cuối cùng trong cây Lazada VN.</p></div>
      {productId ? <Button variant="secondary" size="sm" loading={suggesting} disabled={treeLoading || suggesting} onClick={() => void suggest()}>Lấy gợi ý Lazada</Button> : null}
    </div>

    {suggestionError ? <p role="status" className="text-sm text-graphite">{suggestionError}</p> : null}
    {suggestedLeaves.length ? <div className="grid gap-2 rounded-lg border border-badge-info-text/20 bg-badge-info-bg/40 p-3">
      <strong className="text-xs font-semibold text-badge-info-text">Gợi ý từ Lazada</strong>
      {suggestedLeaves.map((leaf) => <button key={leaf.id} type="button" className="rounded-control border border-outline-variant bg-pure-white px-3 py-2 text-left text-sm hover:bg-surface-container-low focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-octo-ember" onClick={() => void choose(leaf)}>{leaf.path}</button>)}
    </div> : null}

    {treeLoading ? <div className="grid gap-2" aria-busy="true"><div className="h-11 animate-pulse rounded-control bg-surface-container-low" /><div className="h-24 animate-pulse rounded-control bg-surface-container-low" /><p className="text-xs text-graphite">Đang tải ngành hàng từ Lazada…</p></div> : null}
    {!treeLoading && treeError ? <div role="alert" className="grid gap-2 rounded-lg border border-error/20 bg-error-container/30 p-3 text-sm text-error"><span>{treeError}</span><Button size="sm" variant="secondary" className="justify-self-start" onClick={() => setTreeAttempt((value) => value + 1)}>Thử lại</Button></div> : null}
    {!treeLoading && !treeError && options.length === 0 ? <p className="rounded-lg border border-outline-variant bg-warm-alabaster p-3 text-sm text-graphite">Lazada chưa trả về ngành hàng cuối nào cho gian hàng này.</p> : null}

    {!treeLoading && !treeError && options.length > 0 ? <div className="grid gap-3">
      <Input aria-label="Tìm ngành hàng Lazada" label="Tìm ngành hàng Lazada" placeholder="Tên hoặc đường dẫn ngành hàng" value={query} onChange={(event) => setQuery(event.target.value)} />
      {coreMatches.length && !query.trim() ? <div className="grid gap-2 rounded-lg border border-outline-variant bg-warm-alabaster p-3"><strong className="text-xs font-semibold text-on-surface">Ngành hàng gần với sản phẩm Core · chọn để xác nhận</strong>{coreMatches.map((leaf) => <button key={leaf.id} type="button" className="rounded-control border border-outline-variant bg-pure-white px-3 py-2 text-left text-sm hover:bg-surface-container-low focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-octo-ember" onClick={() => void choose(leaf)}>{leaf.path}</button>)}</div> : null}
      <p className="text-xs text-graphite">Chỉ hiển thị ngành hàng cuối từ cây Lazada VN. {query.trim() ? `Đang hiển thị tối đa 20 kết quả cho “${query.trim()}”.` : 'Nhập tên hoặc đường dẫn để tìm trong toàn bộ cây ngành hàng.'}</p>
      {filtered.length ? <div className="max-h-56 overflow-y-auto rounded-control border border-outline-variant/60">{filtered.map((leaf) => <button key={leaf.id} type="button" aria-pressed={selected?.id === leaf.id} className={`block w-full border-b border-outline-variant/40 px-3 py-2.5 text-left text-sm last:border-b-0 hover:bg-surface-container-low focus-visible:outline focus-visible:outline-2 focus-visible:outline-inset focus-visible:outline-octo-ember ${selected?.id === leaf.id ? 'bg-surface-container-low font-semibold' : ''}`} onClick={() => void choose(leaf)}>{leaf.path}</button>)}</div> : query.trim() && debouncedQuery === query ? <p className="rounded-lg border border-outline-variant bg-warm-alabaster p-3 text-sm text-graphite">Không có ngành hàng cuối phù hợp. Thử từ khóa khác.</p> : null}
    </div> : null}

    {selectedCategoryId ? <div className="grid gap-2 border-t border-outline-variant/50 pt-4">
      {attributesLoading ? <p className="text-xs text-graphite">Đang tải thuộc tính bắt buộc của ngành hàng…</p> : null}
      {attributesError ? <div role="alert" className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-error/20 bg-error-container/30 p-3 text-sm text-error"><span>{attributesError}</span><Button size="sm" variant="secondary" onClick={() => { attributeCache.current.delete(cacheKey(selectedCategoryId)); void readAttributes(selectedCategoryId).catch(() => {}); }}>Thử lại</Button></div> : null}
      {selected ? <h4 className="text-sm font-semibold text-on-surface">Đã chọn: {selected.path}</h4> : null}
      {!selected && !treeLoading && !treeError ? <p role="status" className="text-sm text-badge-blocked-text">Ngành hàng đã lưu không còn trong cây Lazada hiện tại. Chọn lại ngành hàng cuối.</p> : null}
      {required.length ? <div className="grid gap-3 sm:grid-cols-2">{(['normal', 'sku'] as const).map((level) => <div key={level}><strong className="text-xs text-graphite">{level === 'normal' ? 'Cấp sản phẩm' : 'Từng SKU'}</strong><ul className="mt-1 list-inside list-disc text-sm text-on-surface">{required.filter((item) => item.attribute_type === level).map((item) => <li key={`${level}:${item.name}`}>{item.label || item.name}</li>)}</ul></div>)}</div> : null}
      {!attributesLoading && !attributesError && selected && !required.length ? <p className="text-xs text-graphite">Ngành hàng này không có thuộc tính bắt buộc bổ sung.</p> : null}
    </div> : null}
  </Card>;
}
