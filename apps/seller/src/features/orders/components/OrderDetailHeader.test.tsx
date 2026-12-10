import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import type { OrderApiRow } from '../order.api';
import { formatOrderTime } from '../order.utils';
import { OrderDetailHeader } from './OrderDetailHeader';

afterEach(cleanup);

const order: OrderApiRow = {
  id: 'order', shopId: 'shop', channelId: 'channel', channelCode: 'lazada', reference: 'IN-test', externalId: '531554400380318',
  manualPaymentConfirmationAllowed: false, status: 'placed', paymentStatus: 'pending', fulfillmentStatus: 'pending',
  currency: 'VND', itemCount: 1, totalMinor: 100000, totalFormatted: '100.000 đ', customerName: 'Test',
  placedAt: '2026-12-10T10:00:00Z', updatedAt: '2026-12-10T11:00:00Z', cancelledReason: '', items: [], externalLines: [], paymentObservations: [],
};

function show(value: OrderApiRow) {
  render(<OrderDetailHeader order={value} onNextAction={vi.fn()} onOpenCancelModal={vi.fn()} onPrintSale={vi.fn()} onPrintPacking={vi.fn()} canPrintPacking={false} />);
}

it('shows the Lazada creation time separately from local import and update times', () => {
  const created = '2026-12-10T08:19:59Z';
  const updated = '2026-12-10T08:20:00Z';
  show({ ...order, externalSnapshot: {
    external_created_at: created, external_updated_at: updated, last_observed_at: order.updatedAt, source: 'polling',
    fingerprint: 'fixture', external_status: 'pending', currency: 'VND', core_currency: 'VND', core_catalogue_total_minor: 100000, amount_observation: 'unknown',
  } });
  expect(screen.getByText('Ngày đặt trên Lazada:')).toBeInTheDocument();
  expect(screen.getByText(formatOrderTime(created))).toBeInTheDocument();
  expect(screen.queryByText(formatOrderTime(order.placedAt))).not.toBeInTheDocument();
  expect(screen.getByText('Cập nhật Lazada:')).toBeInTheDocument();
  expect(screen.getByText('Cập nhật OctoFlow:')).toBeInTheDocument();
});

it('does not present local import time as the Lazada creation time when evidence is missing', () => {
  show(order);
  expect(screen.getByText('Chờ đồng bộ từ Lazada')).toBeInTheDocument();
  expect(screen.queryByText(formatOrderTime(order.placedAt))).not.toBeInTheDocument();
});
