import { Tabs, type TabItem } from '../../../components/ui/Tabs';

export type AISectionTab = 'recommendations' | 'listing-review' | 'stock-mode' | 'allocation' | 'sync-health' | 'models';

const tabs: TabItem<AISectionTab>[] = [
  { value: 'recommendations', label: <span className="flex items-center gap-1.5"><span className="material-symbols-outlined text-base" aria-hidden="true">insights</span>Dự báo</span> },
  { value: 'listing-review', label: <span className="flex items-center gap-1.5"><span className="material-symbols-outlined text-base" aria-hidden="true">compare_arrows</span>Đối chiếu sản phẩm</span> },
  { value: 'stock-mode', label: <span className="flex items-center gap-1.5"><span className="material-symbols-outlined text-base" aria-hidden="true">layers</span>Tồn chung / chia riêng</span> },
  { value: 'allocation', label: <span className="flex items-center gap-1.5"><span className="material-symbols-outlined text-base" aria-hidden="true">swap_horiz</span>Chia hàng giữa kênh</span> },
  { value: 'sync-health', label: <span className="flex items-center gap-1.5"><span className="material-symbols-outlined text-base" aria-hidden="true">monitor_heart</span>Theo dõi đồng bộ</span> },
  { value: 'models', label: <span className="flex items-center gap-1.5"><span className="material-symbols-outlined text-base" aria-hidden="true">tune</span>Cài đặt AI</span> },
];

export function aiSectionFromSearch(search: string): AISectionTab {
  const section = new URLSearchParams(search).get('section');
  if (section === 'failures') return 'models';
  return tabs.find(tab => tab.value === section)?.value ?? 'recommendations';
}

export function AISectionTabs({ value, onChange }: { value: AISectionTab; onChange: (value: AISectionTab) => void }) {
  return <Tabs items={tabs} value={value} onValueChange={onChange} ariaLabel="Các phần của Trợ lý AI" className="w-fit max-w-full" />;
}
