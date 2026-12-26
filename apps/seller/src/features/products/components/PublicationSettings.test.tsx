import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { savePublicationSettings } from '../../../api/publication-workflows';
import type { ProductApiDetail } from '../product.detail.api';
import { PublicationSettings, selectedForChannel } from './PublicationSettings';

vi.mock('../../../api/publication-workflows', () => ({ savePublicationSettings: vi.fn() }));
afterEach(() => { cleanup(); vi.resetAllMocks(); });

const product = {
  id: 'p', productVersion: 7, status: 'active', variantCount: 2,
  variants: ['A', 'B'].map(sku => ({
    id: sku, sku, color: 'Đen', size: 'S', isActive: true, variantIsActive: true,
    posRevision: 2, posRemaining: 0, availableToSell: 10, canReserveBeforePublish: true,
    excludedChannels: sku === 'B' ? ['tiki'] : [],
  })),
} as ProductApiDetail;

it('saves just the selected SKU and rejects a reserve above available stock', async () => {
  const onSaved = vi.fn();
  render(<PublicationSettings product={product} channelIds={['woo']} onSaved={onSaved} />);
  fireEvent.click(screen.getByRole('checkbox', { name: /^B/ }));
  expect(screen.queryByLabelText('Chừa cho POS B')).toBeNull();
  const input = screen.getByLabelText('Chừa cho POS A');
  fireEvent.change(input, { target: { value: '11' } });
  expect(screen.getByRole('button')).toBeDisabled();
  fireEvent.change(input, { target: { value: '3' } });
  expect(screen.getByText('Online 7')).toBeVisible();
  fireEvent.click(screen.getByRole('button'));
  await waitFor(() => expect(onSaved).toHaveBeenCalledOnce());
  expect(savePublicationSettings).toHaveBeenCalledExactlyOnceWith('p', {
    expected_product_version: 7, variant_ids: ['A'], channel_ids: ['woo'],
    reservations: [{ variant_id: 'A', pos_revision: 2, quantity: 3 }],
  });
});

it('restores each channel independently and refuses an empty set', () => {
  expect(selectedForChannel(product, 'woo').variantCount).toBe(2);
  expect(selectedForChannel(product, 'tiki').variants.map(v => v.sku)).toEqual(['A']);
  render(<PublicationSettings product={product} channelIds={['tiki']} onSaved={vi.fn()} />);
  expect(screen.getByRole('checkbox', { name: /^B/ })).not.toBeChecked();
  fireEvent.click(screen.getByRole('checkbox', { name: /^A/ }));
  expect(screen.getByRole('button')).toBeDisabled();
});
