import { act, renderHook } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { useFirstPublication } from './useFirstPublication';

const api = vi.hoisted(() => ({ preview: vi.fn(), create: vi.fn(), poll: vi.fn() }));
vi.mock('../../api/publication-workflows', () => ({
  previewPublicationWorkflow: api.preview, createPublicationWorkflow: api.create, getPublicationWorkflow: api.poll,
}));
vi.mock('../../api/products', () => ({ getProduct: async () => ({ variants: [
  { id: 'selected', is_active: true, variant_is_active: true },
  { id: 'excluded', is_active: true, variant_is_active: true, excluded_channels: ['woo', 'shop'] },
  { id: 'archived', is_active: false, variant_is_active: false },
] }) }));
afterEach(() => { vi.useRealTimers(); vi.resetAllMocks(); });

it.each([['shop', 'gid://shopify/Publication/2'], ['woo', undefined]])(
  'confirms the stock snapshot once and tracks activation for %s', async (channel, destination) => {
    vi.useFakeTimers();
    const refresh = vi.fn(async () => {});
    api.preview.mockResolvedValue({ can_start: true, allocation_snapshot: 'snapshot' });
    api.create.mockResolvedValue({ id: 'workflow', product_id: 'p', state: 'queued' });
    api.poll.mockResolvedValue({ id: 'workflow', product_id: 'p', state: 'completed' });
    const { result, unmount } = renderHook(() => useFirstPublication('p', refresh));
    await act(async () => result.current.start(2, channel, destination));
    expect(api.create).toHaveBeenCalledWith('p', {
      expected_product_version: 2, variant_ids: ['selected'], allocation_snapshot: 'snapshot', confirm: true,
      channels: [{ channel_id: channel, ...(destination ? { publication_id: destination } : {}) }],
    }, expect.any(String));
    expect(result.current.pending).toBe(true);
    await act(async () => result.current.start(2, channel, destination));
    expect(api.create).toHaveBeenCalledTimes(1);
    await act(async () => { await vi.advanceTimersByTimeAsync(2200); });
    expect(refresh).toHaveBeenCalledTimes(1);
    expect(result.current.pending).toBe(false);
    unmount();
  },
);

it('keeps an allocation blocker visible without submitting a draft', async () => {
  api.preview.mockResolvedValue({ can_start: false, blockers: [{ message: 'Kiểm tra phân bổ' }] });
  const { result, unmount } = renderHook(() => useFirstPublication('p', async () => {}));
  await act(async () => result.current.start(2, 'woo'));
  expect(api.create).not.toHaveBeenCalled();
  expect(result.current.error).toBe('Kiểm tra phân bổ');
  unmount();
});
