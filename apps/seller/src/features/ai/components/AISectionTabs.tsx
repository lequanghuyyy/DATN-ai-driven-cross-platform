import { Tabs, type TabItem } from '../../../components/ui/Tabs';

export type AISectionTab = 'recommendations' | 'models' | 'failures';

const tabs: TabItem<AISectionTab>[] = [
  { value: 'recommendations', label: 'Recommendations (4)' },
  { value: 'models', label: 'Model registry (4)' },
  { value: 'failures', label: 'Fallback & guardrails' },
];

export function AISectionTabs({ value, onChange }: { value: AISectionTab; onChange: (value: AISectionTab) => void }) {
  return <Tabs items={tabs} value={value} onValueChange={onChange} ariaLabel="Khu vực AI workbench" className="w-fit max-w-full" />;
}
