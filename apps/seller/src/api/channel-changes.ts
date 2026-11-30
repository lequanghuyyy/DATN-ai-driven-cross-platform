export type ChannelChange = { channelId: string; kind: 'connection' | 'mapping' | 'catalog' | 'price' | 'orders'; productId?: string };
export const CHANNEL_CHANGED = 'octoflow:channel-data-changed';

// An invalidation signal only; consumers must refetch authoritative API data.
export function notifyChannelChanged(change: ChannelChange) {
  if (typeof window !== 'undefined') window.dispatchEvent(new CustomEvent(CHANNEL_CHANGED, { detail: change }));
}
