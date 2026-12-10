import { useState } from 'react';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import type { TikiPublicationSpec } from '../../../api/tiki';
import { TikiPublicationFields } from './TikiPublicationFields';
import { withTikiDefaults } from './tiki-publication-defaults';

const api = vi.hoisted(() => ({ product: vi.fn(), options: vi.fn() }));
vi.mock('../../../api/products', () => ({ getProduct: api.product }));
vi.mock('../../../api/tiki', () => ({ getTikiPublicationOptions: api.options }));

const ready = vi.fn();
function Form({ model = '', channelId = 'channel' }: { model?: TikiPublicationSpec['operation_model']; channelId?: string }) {
  const [spec, setSpec] = useState<TikiPublicationSpec>(() => ({ ...withTikiDefaults(), category_id: '9', operation_model: model || 'dropship' }));
  return <>
    <TikiPublicationFields productId="product" channelId={channelId} spec={spec} onChange={(next) => setSpec(withTikiDefaults(next))} disabled={false} onDocumentsReadyChange={ready} />
    <output data-testid="spec">{JSON.stringify(spec)}</output>
  </>;
}

beforeEach(() => {
  ready.mockReset();
  api.product.mockResolvedValue({ name: 'Test product', attributes: {} });
  api.options.mockImplementation(async (_id, query) => {
    switch (query.resource) {
      case 'setup': return { models: ['dropship', 'seller_backorder', 'backorder', 'cross_border'] };
      case 'attributes': return { category_name: 'Test category', attributes: [{ id: '1', code: 'note', display_name: 'Ghi chú', input_type: 'text', is_required: true }] };
      case 'brand': return { brand: { name: 'OEM', is_active: true, is_document_required: false } };
      case 'documents': return { documents_status: 'verified', documents: [] };
      default: return {};
    }
  });
});
afterEach(() => { cleanup(); vi.resetAllMocks(); });

it('defaults only missing delivery models and preserves an explicit saved choice', () => {
  expect(withTikiDefaults().operation_model).toBe('dropship');
  for (const model of ['dropship', 'seller_backorder', 'backorder', 'cross_border', 'instock'] as const) {
    const spec = { ...withTikiDefaults(), operation_model: model };
    expect(withTikiDefaults(spec).operation_model).toBe(model);
    expect(spec.operation_model).toBe(model);
  }
});

it('selects seller delivery and retains it when other product fields change', async () => {
  render(<Form />);
  const select = screen.getByLabelText('Hình thức giao hàng Tiki');
  await waitFor(() => expect(select).toBeEnabled());
  expect(select).toHaveValue('dropship');
  fireEvent.change(select, { target: { value: 'seller_backorder' } });
  fireEvent.change(await screen.findByLabelText('Ghi chú *'), { target: { value: 'Test note' } });
  await waitFor(() => expect(ready).toHaveBeenLastCalledWith(true));
  expect(select).toHaveValue('seller_backorder');
  expect(JSON.parse(screen.getByTestId('spec').textContent!)).toMatchObject({ operation_model: 'seller_backorder', attributes: { note: 'Test note' } });
});

it('shows unavailable registration and FBT limits without replacing a saved seller-delivery model', async () => {
  const original = api.options.getMockImplementation()!;
  api.options.mockImplementation(async (id, query) => query.resource === 'setup' ? { models: ['dropship', 'instock'] } : original(id, query));
  render(<Form model="seller_backorder" />);
  await screen.findByRole('option', { name: /Người bán tự giao.*Gian hàng chưa đăng ký/ });
  expect(screen.getByRole('option', { name: /Người bán tự giao/ })).toBeDisabled();
  expect(screen.getByRole('option', { name: /FBT.*OctoFlow chưa hỗ trợ đăng FBT/ })).toBeDisabled();
  expect(screen.getByLabelText('Hình thức giao hàng Tiki')).toHaveValue('seller_backorder');
  fireEvent.change(await screen.findByLabelText('Ghi chú *'), { target: { value: 'Ready content' } });
  expect(ready).toHaveBeenLastCalledWith(false);
  fireEvent.change(screen.getByLabelText('Hình thức giao hàng Tiki'), { target: { value: 'dropship' } });
  await waitFor(() => expect(ready).toHaveBeenLastCalledWith(true));
});

it('blocks sending while setup is pending or failed and supports retry', async () => {
  const original = api.options.getMockImplementation()!;
  let rejectSetup!: (error: Error) => void;
  api.options.mockImplementation(async (id, query) => query.resource === 'setup' ? new Promise((_resolve, reject) => { rejectSetup = reject; }) : original(id, query));
  render(<Form />);
  fireEvent.change(await screen.findByLabelText('Ghi chú *'), { target: { value: 'Ready content' } });
  expect(screen.getByLabelText('Hình thức giao hàng Tiki')).toBeDisabled();
  expect(ready).toHaveBeenLastCalledWith(false);
  rejectSetup(new Error('Setup unavailable'));
  await screen.findByText(/Chưa xác minh được hình thức giao hàng/);
  expect(ready).toHaveBeenLastCalledWith(false);
  api.options.mockImplementation(original);
  fireEvent.click(screen.getByRole('button', { name: 'Thử lại' }));
  await waitFor(() => expect(ready).toHaveBeenLastCalledWith(true));
  expect(screen.getByLabelText('Hình thức giao hàng Tiki')).toBeEnabled();
});

it('does not use another channel’s delivery permissions or a late aborted response', async () => {
  const original = api.options.getMockImplementation()!;
  let resolveOld!: (value: { models: string[] }) => void;
  api.options.mockImplementation(async (id, query) => query.resource !== 'setup' ? original(id, query) : id === 'channel'
    ? new Promise((resolve) => { resolveOld = resolve; }) : { models: ['dropship'] });
  const view = render(<Form model="seller_backorder" />);
  await screen.findByLabelText('Ghi chú *');
  view.rerender(<Form model="seller_backorder" channelId="other" />);
  await screen.findByRole('option', { name: /Người bán tự giao.*Gian hàng chưa đăng ký/ });
  resolveOld({ models: ['seller_backorder'] });
  await waitFor(() => expect(screen.getByRole('option', { name: /Người bán tự giao/ })).toBeDisabled());
  expect(ready).toHaveBeenLastCalledWith(false);
});
