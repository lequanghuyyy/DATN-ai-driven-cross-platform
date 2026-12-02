import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { TikiProductPanel } from './TikiProductPanel';
import type { ProductApiDetail } from '../product.detail.api';

vi.mock('../../../api/products', () => ({ listProductPublications: vi.fn().mockResolvedValue({ channels: [{ channel_id: 'tiki', channel_code: 'tiki', channel_name: 'Tiki fixture', connection_state: 'connected' }] }) }));
vi.mock('../../channels/components/TikiPublicationPanel', () => ({ TikiPublicationPanel: () => <div>Shared publication configuration</div> }));
vi.mock('./ChannelPriceManager', () => ({ ChannelPriceManager: ({ canWrite }: { canWrite: boolean }) => <div>Shared price · {String(canWrite)}</div> }));
vi.mock('../../inventory/components/ProductAllocationPanel', () => ({ ProductAllocationPanel: ({ canExecute }: { canExecute: boolean }) => <div>Shared allocation · {String(canExecute)}</div> }));
vi.mock('./ProductPublicationPanel', () => ({ ProductPublicationPanel: () => <div>Shared publication history</div> }));
vi.mock('./TikiInventoryScopePanel', () => ({ TikiInventoryScopePanel: () => <div>Verified warehouse controls</div> }));
afterEach(cleanup);

it('uses common price, allocation and publication controls in the Tiki product workspace', async () => {
  render(<TikiProductPanel product={{ id: 'product', name: 'Fixture', productVersion: 1 } as ProductApiDetail} canWrite={false} />);
  await screen.findByText('Shared publication configuration');
  fireEvent.click(screen.getByRole('tab', { name: 'Giá riêng theo kênh' }));
  expect(screen.getByText('Shared price · false')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('tab', { name: 'Phân bổ tồn đa kênh' }));
  expect(screen.getByText('Shared allocation · false')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('tab', { name: 'Trạng thái & lịch sử' }));
  expect(screen.getByText('Shared publication history')).toBeInTheDocument();
});
