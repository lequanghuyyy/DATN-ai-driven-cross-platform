import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { ChannelDetailPage } from './ChannelDetailPage';

vi.mock('../../api/channels', () => ({ getChannel: vi.fn().mockResolvedValue({ id: 'tiki', code: 'tiki', name: 'Tiki store', status: 'connected', mapping_count: 0 }) }));
vi.mock('../realtime/RealtimeProvider', () => ({ useRealtimeRefresh: () => {} }));
vi.mock('./components/TikiPanel', () => ({ TikiPanel: () => <input aria-label="Product filter" defaultValue="" /> }));
vi.mock('./components/ChannelOperations', () => ({ ChannelActivityHistory: () => <h2>History content</h2> }));

afterEach(() => { cleanup(); window.history.replaceState({}, '', '/'); });

it('keeps the channel product workspace mounted when switching to history and back', async () => {
  window.history.replaceState({}, '', '/channels/tiki?tab=products');
  render(<ChannelDetailPage id="tiki" mode="default" />);
  const filter = await screen.findByLabelText('Product filter');
  fireEvent.change(filter, { target: { value: 'CORE-A' } });
  fireEvent.click(screen.getAllByRole('tab', { name: 'Lịch sử' })[0]!);
  await screen.findByRole('heading', { name: 'History content' });
  expect(filter).not.toBeVisible();
  fireEvent.click(screen.getAllByRole('tab', { name: 'Sản phẩm' })[0]!);
  expect(screen.getByLabelText('Product filter')).toBe(filter);
  expect(filter).toHaveValue('CORE-A');
  expect(filter).toBeVisible();
});
