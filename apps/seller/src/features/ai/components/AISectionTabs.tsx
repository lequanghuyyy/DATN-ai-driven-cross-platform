import { Button } from '../../../components/ui/Button';
import { Tabs, type TabItem } from '../../../components/ui/Tabs';

export type AISectionTab = 'today' | 'recommendations' | 'listing-review' | 'stock-mode' | 'allocation' | 'sync-health' | 'models';
type MainTab = 'today' | 'recommendations' | 'models';

const tabs: TabItem<MainTab>[] = [
  { value: 'today', label: 'Hôm nay' },
  { value: 'recommendations', label: 'Dự báo' },
  { value: 'models', label: 'Cài đặt' },
];

/** Screens a seller opens now and then. They keep their own links, but not a tab each. */
export const aiTools: { section: Exclude<AISectionTab, MainTab>; icon: string; title: string; text: string }[] = [
  { section: 'stock-mode', icon: 'list_alt', title: 'Cách bán của từng sản phẩm', text: 'Xem, lọc và duyệt nhiều sản phẩm một lúc.' },
  { section: 'allocation', icon: 'swap_horiz', title: 'Chia hàng giữa các kênh', text: 'Chọn một sản phẩm, xem mỗi kênh nên giữ bao nhiêu.' },
  { section: 'listing-review', icon: 'compare_arrows', title: 'Đối chiếu sản phẩm', text: 'Ghép sản phẩm trùng nhau giữa các kênh.' },
  { section: 'sync-health', icon: 'monitor_heart', title: 'Theo dõi đồng bộ', text: 'Kênh nào đang cập nhật tồn chậm hoặc lỗi.' },
];

export function aiSectionFromSearch(search: string): AISectionTab {
  const section = new URLSearchParams(search).get('section');
  if (section === 'failures') return 'models';
  return tabs.find((tab) => tab.value === section)?.value ?? aiTools.find((tool) => tool.section === section)?.section ?? 'today';
}

export function AISectionTabs({ value, onChange }: { value: AISectionTab; onChange: (value: AISectionTab) => void }) {
  if (!tabs.some((tab) => tab.value === value)) {
    return (
      <Button variant="ghost" size="sm" className="-ml-3 self-start" onClick={() => onChange('today')}>
        <span className="material-symbols-outlined text-lg" aria-hidden="true">arrow_back</span>Hôm nay
      </Button>
    );
  }
  return <Tabs items={tabs} value={value as MainTab} onValueChange={onChange} ariaLabel="Các phần của Trợ lý AI" className="w-fit max-w-full" />;
}
