import { useMemo, useState } from 'react';
import { getLazadaCategories, getLazadaCategoryAttributes, type LazadaCategory, type LazadaCategoryAttribute } from '../../../api/lazada';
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

export function LazadaCategoryPanel({ channelId, onSelect }: { channelId: string; onSelect?: (id: string, attributes: LazadaCategoryAttribute[]) => void }) {
  const [tree, setTree] = useState<LazadaCategory[]>([]);
  const [query, setQuery] = useState('');
  const [selected, setSelected] = useState<Leaf | null>(null);
  const [attributes, setAttributes] = useState<LazadaCategoryAttribute[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const options = useMemo(() => leaves(tree), [tree]);
  const filtered = useMemo(() => options.filter((item) => item.path.toLocaleLowerCase('vi').includes(query.trim().toLocaleLowerCase('vi'))).slice(0, 50), [options, query]);
  const required = attributes.filter((item) => mandatory(item.is_mandatory));

  const readTree = async () => {
    setLoading(true); setError('');
    try { const result = await getLazadaCategories(channelId); setTree(result.data); }
    catch { setError('Không đọc được danh mục Lazada VN. Kiểm tra quyền Product API.'); }
    finally { setLoading(false); }
  };
  const choose = async (leaf: Leaf) => {
    setSelected(leaf); setAttributes([]); setLoading(true); setError('');
    try { const result = await getLazadaCategoryAttributes(channelId, leaf.id); setAttributes(result.data); onSelect?.(String(leaf.id), result.data); }
    catch { setError('Không đọc được thuộc tính của ngành hàng này.'); }
    finally { setLoading(false); }
  };

  return <Card className="grid gap-4 p-5">
    <div className="flex flex-wrap items-end justify-between gap-3"><div><h3 className="font-display text-base font-bold text-on-surface">Điều kiện đăng sản phẩm Lazada</h3><p className="mt-1 text-sm text-graphite">Danh mục và thuộc tính được đọc trực tiếp từ Lazada VN. Chỉ ngành hàng cuối cùng mới được dùng khi tạo sản phẩm.</p></div><Button variant="secondary" size="sm" loading={loading} onClick={() => void readTree()}>Đọc ngành hàng</Button></div>
    {error ? <p role="alert" className="text-sm text-error">{error}</p> : null}
    {tree.length ? <div className="grid gap-3"><Input aria-label="Tìm ngành hàng Lazada" placeholder="Tìm ngành hàng" value={query} onChange={(event) => setQuery(event.target.value)} /><p className="text-xs text-graphite">{options.length} ngành hàng cuối cùng · hiện tối đa 50 kết quả</p><div className="max-h-52 overflow-y-auto rounded-control border border-outline-variant/60">{filtered.map((leaf) => <button key={leaf.id} type="button" className={`block w-full border-b border-outline-variant/40 px-3 py-2 text-left text-sm last:border-b-0 hover:bg-surface-container-low ${selected?.id === leaf.id ? 'bg-surface-container-low font-semibold' : ''}`} onClick={() => void choose(leaf)}>{leaf.path}</button>)}</div></div> : null}
    {selected ? <div className="grid gap-2 border-t border-outline-variant/50 pt-4"><h4 className="text-sm font-semibold text-on-surface">{selected.path}</h4><p className="text-xs text-graphite">Mã ngành hàng {selected.id}. Thuộc tính bắt buộc phải được bổ sung cho sản phẩm và từng SKU trước khi có thể gửi `/product/create`.</p>{loading ? <p className="text-sm text-graphite">Đang đọc thuộc tính…</p> : null}{required.length ? <div className="grid gap-3 sm:grid-cols-2">{(['normal', 'sku'] as const).map((level) => <div key={level}><strong className="text-xs text-graphite">{level === 'normal' ? 'Cấp sản phẩm' : 'Từng SKU'}</strong><ul className="mt-1 list-inside list-disc text-sm text-on-surface">{required.filter((item) => item.attribute_type === level).map((item) => <li key={`${level}:${item.name}`}>{item.label || item.name} <span className="text-xs text-graphite">({item.name})</span></li>)}</ul></div>)}</div> : !loading && !error ? <p className="text-sm text-graphite">API không trả về thuộc tính bắt buộc cho ngành hàng này.</p> : null}</div> : null}
    <p className="text-xs text-graphite">Việc chọn ngành hàng chỉ để kiểm tra yêu cầu. Tính năng tạo sản phẩm đang chờ hoàn thiện; chưa gửi lệnh ghi nào.</p>
  </Card>;
}
