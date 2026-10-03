import { MetricCard } from '../../../components/common/MetricCard';
import type { Metric } from '../../../types/metric';

const metrics: Metric[] = [
  { id: 'runtime', label: 'AI runtime', value: 'Not deployed', detail: 'Backend ai_ready = false', icon: 'power_settings_new', tone: 'warning' },
  { id: 'insights', label: 'Fixture insights', value: '4 records', detail: 'Read-only recommendation set', icon: 'neurology', tone: 'neutral' },
  { id: 'reviews', label: 'Pending decisions', value: '2 items', detail: 'Human review fixture', icon: 'fact_check', tone: 'warning' },
  { id: 'actions', label: 'Executable actions', value: '0 enabled', detail: 'No authenticated policy endpoint', icon: 'shield', tone: 'success' },
];

export function AIMetricGrid() {
  return <section className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4" aria-label="Chỉ số AI fixture">{metrics.map((metric) => <MetricCard key={metric.id} metric={metric} />)}</section>;
}
