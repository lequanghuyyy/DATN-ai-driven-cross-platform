import type { Listing } from './listing-review.types';

// Channel amounts are decimal strings. Keep zero distinct from a missing price.
export function listingPrice(item: Listing) {
  if (item.price == null || !item.price.trim()) return 'Chưa có giá';
  const amount = /^(\d+)(?:\.0+)?$/.exec(item.price);
  return amount && item.currency === 'VND'
    ? BigInt(amount[1]!).toLocaleString('vi-VN') + ' ₫'
    : [item.price, item.currency].filter(Boolean).join(' ');
}

export function canUsePrice(item: Listing) {
  return item.currency === 'VND' && /^\d+(?:\.0+)?$/.test(item.price ?? '');
}
