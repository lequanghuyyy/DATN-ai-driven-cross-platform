import { useEffect, useMemo, useState } from 'react';
import { getLazadaCategories, getLazadaCategoryAttributes, getLazadaCategorySuggestions, type LazadaCategory, type LazadaCategoryAttribute } from '../../../api/lazada';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import { Input } from '../../../components/ui/Input';

type Leaf = { id: number; path: string };
function leaves(nodes: LazadaCategory[], parent = '', output: Leaf[] = []): Leaf[] {
  for (const node of nodes) {
    const path = parent ? `${parent} › ${node.name}` : node.name;
    if (node.leaf && Number.isSafeInteger(node.category_id) && node.category_id > 0) output.push({ id: node.category_id, path });
    else if (Array.isArray(node.children)) leaves(node.children, path, output);
  }
  return output;
}
const mandatory = (value: LazadaCategoryAttribute['is_mandatory']) => value === 1 || value === '1' || value === true;

export function LazadaCategoryPanel({ channelId, productId, productName, coreCategory, selectedCategoryId, onSelect, onAttributes }: {
  channelId: string; productId?: string; productName?: string; coreCategory?: string; selectedCategoryId?: string;
  onSelect?: (id: string, path: string, attributes: LazadaCategoryAttribute[]) => void;
  onAttributes?: (attributes: LazadaCategoryAttribute[]) => void;
}) {
  const [tree, setTree] = useState<LazadaCategory[]>([]);
  const [query, setQuery] = useState(coreCategory ?? '');
  const [attributes, setAttributes] = useState<LazadaCategoryAttribute[]>([]);
  const [suggestedIds, setSuggestedIds] = useState<number[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const options = useMemo(() => leaves(tree), [tree]);
  const selected = options.find((leaf) => String(leaf.id) === selectedCategoryId);
  const filtered = useMemo(() => options.filter((item) => item.path.toLocaleLowerCase('vi').includes(query.trim().toLocaleLowerCase('vi'))).slice(0, 50), [options, query]);
  const suggested = useMemo(() => {
    const terms = `${coreCategory ?? ''} ${productName ?? ''}`.toLocaleLowerCase('vi').split(/[^\p{L}\p{N}]+/u).filter((term) => term.length >= 3);
    const score = (path: string) => terms.filter((term) => path.toLocaleLowerCase('vi').includes(term)).length;
    return suggestedIds.map((id) => options.find((leaf) => leaf.id === id)).filter((item): item is Leaf => Boolean(item)).sort((a, b) => score(b.path) - score(a.path));
  }, [suggestedIds, options, coreCategory, productName]);
  const required = attributes.filter((item) => mandatory(item.is_mandatory));

  useEffect(() => {
    const controller = new AbortController();
    void getLazadaCategories(channelId, controller.signal).then((result) => setTree(result.data)).catch(() => {
      if (!controller.signal.aborted) setError('Không đọc được cây ngành hàng Lazada VN.');
    });
    return () => controller.abort();
  }, [channelId]);
  useEffect(() => {
    if (!selectedCategoryId || !selected) return;
    const controller = new AbortController();
    setAttributes([]);
    void getLazadaCategoryAttributes(channelId, selected.id, controller.signal).then((result) => {
      setAttributes(result.data); onAttributes?.(result.data);
    }).catch(() => { if (!controller.signal.aborted) setError('Không đọc được thuộc tính ngành hàng.'); });
    return () => controller.abort();
  }, [channelId, selectedCategoryId, selected?.id]);

  const choose = async (leaf: Leaf) => {
    setLoading(true); setError(''); setAttributes([]);
    try { const result = await getLazadaCategoryAttributes(channelId, leaf.id); setAttributes(result.data); onSelect?.(String(leaf.id), leaf.path, result.data); }
    catch { setError('Không đọc được thuộc tính của ngành hàng này.'); }
    finally { setLoading(false); }
  };
  const suggest = async () => {
    if (!productId) return;
    setLoading(true); setError('');
    try {
      const result = await getLazadaCategorySuggestions(channelId, productId);
      setSuggestedIds((result.data?.categorySuggestions ?? []).map((item) => item.categoryId));
    } catch { setError('Lazada chưa cấp hoặc đã ngừng API gợi ý ngành hàng. Bạn vẫn có thể tìm trong cây ngành hàng.'); }
    finally { setLoading(false); }
  };

  return <Card className="grid gap-4 p-5">
    <div className="flex flex-wrap items-end justify-between gap-3"><div><h3 className="font-display text-base font-bold text-on-surface">Ngành hàng Lazada</h3><p className="mt-1 text-sm text-graphite">Danh mục Core: {coreCategory || 'chưa có'} · chọn ngành hàng cuối cùng từ cây Lazada VN.</p></div>{productId ? <Button variant="secondary" size="sm" loading={loading} onClick={() => void suggest()}>Lấy gợi ý Lazada</Button> : null}</div>
    {error ? <p role="alert" className="text-sm text-error">{error}</p> : null}
    {suggested.length ? <div className="grid gap-2"><strong className="text-xs text-graphite">Gợi ý từ Lazada</strong>{suggested.map((leaf) => <button key={leaf.id} type="button" className="rounded-control border border-outline-variant px-3 py-2 text-left text-sm hover:bg-surface-container-low" onClick={() => void choose(leaf)}>{leaf.path}</button>)}</div> : null}
    {tree.length ? <div className="grid gap-3"><Input aria-label="Tìm ngành hàng Lazada" placeholder="Tìm theo tên hoặc đường dẫn" value={query} onChange={(event) => setQuery(event.target.value)} /><p className="text-xs text-graphite">{options.length} ngành hàng cuối cùng · hiện tối đa 50 kết quả</p><div className="max-h-52 overflow-y-auto rounded-control border border-outline-variant/60">{filtered.map((leaf) => <button key={leaf.id} type="button" className={`block w-full border-b border-outline-variant/40 px-3 py-2 text-left text-sm last:border-b-0 hover:bg-surface-container-low ${selected?.id === leaf.id ? 'bg-surface-container-low font-semibold' : ''}`} onClick={() => void choose(leaf)}>{leaf.path}</button>)}</div></div> : null}
    {selected ? <div className="grid gap-2 border-t border-outline-variant/50 pt-4"><h4 className="text-sm font-semibold text-on-surface">Đã chọn: {selected.path}</h4><p className="text-xs text-graphite">Mã ngành hàng {selected.id}. Khi đổi ngành hàng, thuộc tính cũ được xóa và lấy lại từ Lazada.</p>{required.length ? <div className="grid gap-3 sm:grid-cols-2">{(['normal', 'sku'] as const).map((level) => <div key={level}><strong className="text-xs text-graphite">{level === 'normal' ? 'Cấp sản phẩm' : 'Từng SKU'}</strong><ul className="mt-1 list-inside list-disc text-sm text-on-surface">{required.filter((item) => item.attribute_type === level).map((item) => <li key={`${level}:${item.name}`}>{item.label || item.name}</li>)}</ul></div>)}</div> : null}</div> : null}
  </Card>;
}
