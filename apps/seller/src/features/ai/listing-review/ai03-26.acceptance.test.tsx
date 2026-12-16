import { afterEach, expect, it, vi } from 'vitest';
import { cleanup, render, screen, fireEvent, within, waitFor } from '@testing-library/react';
import { ListingReviewPanel } from './ListingReviewPanel';
import {
  fixturePort,
  fixtureGroup,
  fixturePage,
  fixtureSession,
} from './listing-review.test-fixtures';

afterEach(() => {
  cleanup();
  history.replaceState(null, '', '/ai');
});
function locationScope() {
  history.replaceState(
    null,
    '',
    '/ai?section=listing-review&reviewShop=test-shop&reviewSession=session-test',
  );
}
it('26 demo A re-read retains already linked source identities without decision or approval commands', async () => {
  const port = fixturePort(),
    group = {
      ...structuredClone(fixtureGroup),
      status: 'linked' as const,
      title: 'Nhóm A đã đăng từ Core',
      canDecide: false,
      batchEligible: false,
    };
  const before = structuredClone(group.listings);
  port.groups = vi.fn(async () => ({
    ...structuredClone(fixturePage),
    groups: [structuredClone(group)],
    totalGroups: '1',
  }));
  port.decide = vi.fn(port.decide);
  port.approve = vi.fn(port.approve);
  locationScope();
  const view = render(<ListingReviewPanel port={port} />);
  await screen.findByText(group.title);
  view.unmount();
  render(<ListingReviewPanel port={port} />);
  await screen.findByText(group.title);
  expect(group.listings).toEqual(before);
  expect(port.groups).toHaveBeenCalledTimes(2);
  expect(port.decide).not.toHaveBeenCalled();
  expect(port.approve).not.toHaveBeenCalled();
});
it('26 demo B AI timeout permits explicit manual match on four distinct source SKUs with high=false', async () => {
  const port = fixturePort();
  const group = structuredClone(fixtureGroup);
  group.aiAvailable = false;
  group.reasons = ['AI_TIMEOUT'];
  group.listings = ['SH-M', 'WC-M', 'LZ-M', 'TK-M'].map((sku, i) => ({
    ...structuredClone(fixtureGroup.listings[0]!),
    snapshotId: 'source-' + i,
    sourceId: ['source-a', 'source-b', 'source-a', 'source-b'][i]!,
    sku,
    variantId: 'native-' + i,
    productId: 'product-' + i,
  }));
  port.groups = async () => ({
    ...structuredClone(fixturePage),
    groups: [group],
    totalGroups: '1',
    totalListings: '4',
  });
  port.decide = vi.fn(port.decide);
  locationScope();
  render(<ListingReviewPanel port={port} />);
  await screen.findByText('Áo navy size M');
  fireEvent.click(screen.getByRole('button', { name: 'Xem và đối chiếu Áo navy size M' }));
  const dialog = screen.getByRole('dialog');
  for (const sku of ['SH-M', 'WC-M', 'LZ-M', 'TK-M'])
    expect(within(dialog).getByText(sku)).toBeVisible();
  expect(within(dialog).getByRole('button', { name: 'Lưu quyết định đã xác nhận' })).toBeDisabled();
  fireEvent.change(within(dialog).getByLabelText('Tìm SKU OctoFlow thủ công'), {
    target: { value: 'CORE-M' },
  });
  fireEvent.click(within(dialog).getByRole('button', { name: 'Tìm SKU' }));
  await waitFor(() =>
    expect(within(dialog).getByRole('button', { name: 'Tìm SKU' })).toBeEnabled(),
  );
  fireEvent.click(within(dialog).getByRole('radio', { name: /Core áo navy M/ }));
  fireEvent.click(within(dialog).getByRole('checkbox', { name: /Tôi đã kiểm tra/ }));
  fireEvent.click(within(dialog).getByRole('button', { name: 'Lưu quyết định đã xác nhận' }));
  await waitFor(() => expect(port.decide).toHaveBeenCalledTimes(1));
  expect(vi.mocked(port.decide).mock.calls[0]![0]).toMatchObject({
    high: false,
    target: { candidateId: null, setId: null },
  });
});
it.each(['new-empty', 'multichannel', 'adding-channel'])(
  '26 %s shop restores server scan state without automatic scan or completion',
  async (kind) => {
    const port = fixturePort();
    port.start = vi.fn(port.start);
    port.session = async () => ({
      ...structuredClone(fixtureSession),
      coreEmpty: kind === 'new-empty',
      catalogEmpty: kind === 'new-empty',
      progress:
        kind === 'adding-channel' ? fixtureSession.progress.slice(0, 1) : fixtureSession.progress,
    });
    locationScope();
    render(<ListingReviewPanel port={port} />);
    if (kind === 'adding-channel') {
      await screen.findByRole('heading',{name:'Sẵn sàng đối chiếu'});
      expect(screen.queryByRole('region',{name:'Nhóm biến thể'})).not.toBeInTheDocument();
    } else await screen.findByRole('region', { name: 'Nhóm biến thể' });
    expect(port.start).not.toHaveBeenCalled();
    expect(screen.queryByRole('heading', { name: 'ACTIVE' })).toBeNull();
  },
);
