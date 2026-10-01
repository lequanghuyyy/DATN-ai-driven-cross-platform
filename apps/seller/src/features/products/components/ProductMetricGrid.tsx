import { MetricCard } from '../../../components/common/MetricCard';
import { productMetrics } from '../products.constants';

export function ProductMetricGrid() {
  return (
    <section className="grid grid-cols-2 gap-3.5 md:grid-cols-4" aria-label="Chỉ số catalog mẫu">
      {productMetrics.map((metric) => <MetricCard key={metric.id} metric={metric} />)}
    </section>
  );
}
