import { act, cleanup, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { notifyChannelChanged } from '../../../api/channel-changes';
import { LazadaPanel } from './LazadaPanel';

const api = vi.hoisted(() => ({ status: vi.fn() }));
vi.mock('../../../api/lazada', () => ({ getLazadaStatus: api.status }));
vi.mock('./ChannelProductsWorkspace', () => ({ ChannelProductsWorkspace: ({ canPublish }: { canPublish: boolean }) => <p>Publish {String(canPublish)}</p> }));
vi.mock('./LazadaInventoryPanel', () => ({ LazadaInventoryPanel: () => null }));
vi.mock('./LazadaCategoryPanel', () => ({ LazadaCategoryPanel: () => null }));

afterEach(() => { cleanup(); vi.resetAllMocks(); });

it('updates retained product permissions after the connection changes in settings', async () => {
  const status = { enabled: true, product_write_enabled: false, connection: { status: 'connected' } };
  api.status.mockResolvedValue(status);
  render(<LazadaPanel channel={{ id: 'lazada', code: 'lazada', name: 'Lazada', type: 'marketplace', environment: 'production', status: 'connected', mapping_count: 0 }} tab="products" canManage onUpdated={() => {}} />);
  await waitFor(() => expect(api.status).toHaveBeenCalledOnce());
  expect(screen.getByText('Publish false')).toBeInTheDocument();
  api.status.mockResolvedValue({ ...status, product_write_enabled: true });
  act(() => notifyChannelChanged({ channelId: 'lazada', kind: 'connection' }));
  await screen.findByText('Publish true');
});
