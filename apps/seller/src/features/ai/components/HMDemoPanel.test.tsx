import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { HMDemoPanel } from './HMDemoPanel';

const { demoCatalog, runScenario } = vi.hoisted(() => ({ demoCatalog: vi.fn(), runScenario: vi.fn() }));
vi.mock('../../../api/hm-demo', () => ({ demoCatalog, runScenario }));
afterEach(() => { cleanup(); vi.resetAllMocks(); });

const first = { variant_id: 'v1', sku: 'HM-1', stock: 5, channels: 0, version: 1, batch: '', has_image: false, article_id: '0000000011' };
const second = { ...first, variant_id: 'v2', sku: 'HM-2', stock: 8, channels: 2, version: 7, batch: 'old', has_image: true };
const catalog = { items: [first, second], period: '2026-11-20', earliest: '2026-10-23', latest: '2026-11-19' };

it('keeps the SKU and version and requires a separate stock approval', async () => {
  const onResult = vi.fn();
  demoCatalog.mockResolvedValue(catalog);
  const result = { variant_id: 'v2', date: catalog.period, batch: 'new', pending: true };
  runScenario.mockResolvedValue(result);
  render(<HMDemoPanel selected="v2" onResult={onResult} />);
  expect(demoCatalog).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole('button', { name: 'Thử ngay' }));
  const channels = await screen.findByLabelText('Số kênh đang bán') as HTMLSelectElement;
  expect(channels.disabled).toBe(true);
  fireEvent.change(screen.getByLabelText('Còn lại trong kho'), { target: { value: '21' } });
  fireEvent.click(screen.getByRole('button', { name: 'Xem AI gợi ý' }));
  await waitFor(() => expect(onResult).toHaveBeenCalledWith(result, 'HM-2'));
  expect(runScenario).toHaveBeenCalledWith({
    variant_id: 'v2', previous_batch: 'old', version: 7, from: catalog.earliest, period: catalog.period,
    channels: 2, share_a: 60, stock: 21, daily: 3, flash: 1, delay: 300,
  });
  expect(screen.getByText(/khi hai kênh nhận xong/)).toBeTruthy();
  expect(screen.queryByRole('dialog')).toBeNull();
});

it('resets edited values when switching SKU and reloads after a rejected run', async () => {
  demoCatalog.mockResolvedValue(catalog);
  runScenario.mockRejectedValue(new Error('conflict'));
  render(<HMDemoPanel onResult={vi.fn()} />);
  fireEvent.click(screen.getByRole('button', { name: 'Thử ngay' }));
  expect(await screen.findByLabelText('Còn lại trong kho')).toBeTruthy();
  fireEvent.change(screen.getByLabelText('Còn lại trong kho'), { target: { value: '99' } });
  fireEvent.change(screen.getByLabelText('Sản phẩm'), { target: { value: 'v2' } });
  expect((screen.getByLabelText('Còn lại trong kho') as HTMLInputElement).value).toBe('8');
  fireEvent.click(screen.getByRole('button', { name: 'Xem AI gợi ý' }));
  fireEvent.click(await screen.findByText('Tải lại danh mục'));
  await waitFor(() => expect(demoCatalog).toHaveBeenCalledTimes(2));
  expect(runScenario).toHaveBeenCalledTimes(1);
});
