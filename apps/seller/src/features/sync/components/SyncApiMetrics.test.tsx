import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, expect, it } from 'vitest';
import type { SyncMetrics } from '../../../api/sync';
import { SyncApiMetrics, syncErrorCount } from './SyncApiLedger';

afterEach(cleanup);

const metrics: SyncMetrics = {
  delivered: 78,
  sync_latency_p50_ms: 956,
  sync_latency_p95_ms: 10888,
  sync_latency_max_ms: 15589,
  events_by_state: { delivered: 234, pending: 14, failed: 12, dead: 17 },
  jobs_by_status: { succeeded: 2190, failed: 2, dead: 17 },
};

it('uses measured deliveries and matches the jobs in the Errors tab', () => {
  render(<SyncApiMetrics metrics={metrics} />);
  for (const text of ['78', '956 ms', '10,89 giây', '19', '17 cần xử lý · 2 chờ thử lại']) {
    expect(screen.getByText(text)).toBeInTheDocument();
  }
  expect(syncErrorCount(metrics)).toBe(19);
  expect(syncErrorCount(null)).toBeUndefined();
});

it('distinguishes an empty sample and missing job counts from measured zeros', () => {
  const zero = { ...metrics, sync_latency_p50_ms: 0, sync_latency_p95_ms: 0 };
  const { rerender } = render(<SyncApiMetrics metrics={{ ...zero, delivered: 0, jobs_by_status: undefined }} />);
  expect(screen.getAllByText('—')).toHaveLength(3);
  expect(screen.queryByText('0 ms')).not.toBeInTheDocument();
  rerender(<SyncApiMetrics metrics={{ ...zero, jobs_by_status: {} }} />);
  expect(screen.getAllByText('0 ms')).toHaveLength(2);
  expect(screen.getByText('0')).toBeInTheDocument();
});
