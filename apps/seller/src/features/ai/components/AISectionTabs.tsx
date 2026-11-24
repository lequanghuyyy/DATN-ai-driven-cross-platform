import { Tabs, type TabItem } from '../../../components/ui/Tabs';

export type AISectionTab = 'recommendations' | 'allocation' | 'models' | 'sync-health' | 'failures';

const tabs: TabItem<AISectionTab>[] = [
  { value: 'recommendations', label: 'Dự báo' },
  { value: 'allocation', label: 'Chia hàng' },
  { value: 'models', label: 'Chọn mô hình' },
  { value: 'sync-health', label: 'Giám sát đồng bộ' },
  { value: 'failures', label: 'Khi AI gặp sự cố' },
];

export function AISectionTabs({ value, onChange }: { value: AISectionTab; onChange: (value: AISectionTab) => void }) {
  return <Tabs items={tabs} value={value} onValueChange={onChange} ariaLabel="Các phần của Trợ lý AI" className="w-fit max-w-full" />;
}
