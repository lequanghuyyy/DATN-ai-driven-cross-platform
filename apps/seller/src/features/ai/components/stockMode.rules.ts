import type { AiStockModeItem } from '../../../api/ai';

export const isResplit = (item: AiStockModeItem) =>
  item.resplit && item.current_mode === 'split' && item.recommended_mode === 'split';

export const needsChange = (item: AiStockModeItem) =>
  item.reason === 'cost_rule' && (item.current_mode !== item.recommended_mode || isResplit(item)) &&
  (item.status === 'suggested' || item.status === 'failed');

export function hasPreview(item: AiStockModeItem) {
  return item.channels.length >= 2 && item.channels.length <= 4 && item.stock > 0 &&
    item.channels.every((channel) => Number.isSafeInteger(channel.quota_now) && channel.quota_now >= 0) &&
    (item.recommended_mode === 'shared' || (
      item.channels.every((channel) => channel.quota_if_split != null && Number.isSafeInteger(channel.quota_if_split) && channel.quota_if_split >= 0) &&
      item.channels.reduce((sum, channel) => sum + (channel.quota_if_split ?? 0), 0) === item.stock
    ));
}

export const modeSetting = {
  suggest: 'Chỉ gợi ý · Quản trị viên duyệt',
  auto: 'AI tự áp dụng mỗi sáng',
  off: 'Đang tắt',
};
