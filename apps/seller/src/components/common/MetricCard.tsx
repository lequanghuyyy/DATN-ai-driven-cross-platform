import type { Metric, MetricTone } from '../../types/metric';
import { cn } from '../../lib/cn';
import { Card } from '../ui/Card';

export interface MetricCardProps {
  metric: Metric;
  className?: string;
}

const toneClasses: Record<MetricTone, string> = {
  neutral: 'text-graphite',
  success: 'text-badge-progress-text',
  warning: 'text-badge-blocked-text',
  danger: 'text-error',
};

export function MetricCard({ className, metric }: MetricCardProps) {
  const tone = metric.tone ?? 'neutral';
  return (
    <Card className={cn('flex min-h-32 flex-col justify-between p-4', className)}>
      <div className="flex items-center justify-between gap-3 font-body text-caption font-semibold uppercase tracking-wider text-graphite">
        <span>{metric.label}</span>
        {metric.icon ? <span className="material-symbols-outlined text-lg" aria-hidden="true">{metric.icon}</span> : null}
      </div>
      <div className="mt-4">
        <strong className="font-display text-subheading font-bold text-on-surface">{metric.value}</strong>
        {metric.detail ? <p className={cn('mt-1 font-body text-caption font-semibold', toneClasses[tone])}>{metric.detail}</p> : null}
      </div>
    </Card>
  );
}
