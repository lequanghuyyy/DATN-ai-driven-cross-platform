import type { Scenario, Variant } from './scenarioApi';

export const names: Record<string, string> = { shopify: 'Shopify', woocommerce: 'WooCommerce', lazada: 'Lazada', tiki: 'Tiki' };
export const presets = {
  even: { name: 'Bán đều' },
  one: { name: 'Một kênh mạnh' },
  two: { name: 'Hai kênh mạnh' },
  switch: { name: 'Đổi kênh mạnh từ ngày 15' },
  custom: { name: 'Tùy chỉnh' },
};
export type Preset = keyof typeof presets;
export const sum = (values: number[]) => values.reduce((a, b) => a + b, 0);
export const dateLabel = (date: string) => date.split('-').reverse().join('/');
export function datedDays(target: string, values: number[]) {
  return values.map((quantity, i) => {
    const day = new Date(target);
    day.setUTCDate(day.getUTCDate() - values.length + i);
    return { date: Number.isNaN(day.valueOf()) ? '' : day.toISOString().slice(0, 10), quantity };
  });
}

function distribute(total: number, count: number) {
  return Array.from({ length: count }, (_, i) => Math.floor(total / count) + Number(i < total % count));
}

export const historyLengths = [7, 14, 21, 28];

export function sample(v: Variant, daily: number, target = new Date().toLocaleDateString('sv-SE', { timeZone: 'Asia/Ho_Chi_Minh' }), length = 28): Scenario {
  const weights = distribute(100, v.channels.length);
  return {
    variant_id: v.variant_id, sku: v.sku, snapshot_version: v.snapshot_version,
    target_date: target, source: 'synthetic', seed: 42,
    days: datedDays(target, Array<number>(length).fill(daily)),
    channels: v.channels.map((c, i) => ({ channel_id: c.channel_id, percent: weights[i] })),
  };
}

export function resizeHistory(input: Scenario, length: number): Scenario {
  const resize = (values: number[], fill: number) =>
    Array.from({ length }, (_, i) => values[values.length - length + i] ?? fill);
  const quantities = input.days.map(d => d.quantity);
  const fill = input.source === 'synthetic' && quantities.every(q => q === quantities[0]) ? quantities[0] ?? 0 : 0;
  return {
    ...input,
    days: datedDays(input.target_date, resize(quantities, fill)),
    channels: input.channels.map(c => c.daily
      ? { channel_id: c.channel_id, daily: resize(c.daily, 0) }
      : length <= 14 ? { channel_id: c.channel_id, percent: c.percent } : c),
  };
}

export function changePreset(input: Scenario, preset: Preset): Scenario {
  const n = input.channels.length;
  const weights = n > 1 && (preset === 'one' || preset === 'switch') ? [70, ...distribute(30, n - 1)]
    : n > 2 && preset === 'two' ? [40, 40, ...distribute(20, n - 2)] : distribute(100, n);
  const swap = Math.min(n - 1, 2);
  return { ...input, channels: input.channels.map(({ channel_id }, i) => ({
    channel_id, percent: weights[i],
    ...(preset === 'switch' ? { after_day_14: weights[i === 0 ? swap : i === swap ? 0 : i] } : {}),
  })) };
}

export function manual(input: Scenario): Scenario {
  const rows = input.days.map(d => distribute(d.quantity, input.channels.length));
  return {
    ...input, source: 'manual', dataset_version: undefined,
    channels: input.channels.map(({ channel_id }, i) => ({
      channel_id, daily: rows.map(row => row[i]!),
    })),
  };
}

export function parseFile(text: string, input: Scenario): Scenario {
  const data = JSON.parse(text);
  if (data?.source !== 'hm_user' || data.sku !== input.sku || !/^\d{4}-\d{2}-\d{2}$/.test(data.target_date)
    || !/^[0-9a-f]{64}$/.test(data.dataset_version) || !Array.isArray(data.days) || !data.days.length || data.days.length > 28) {
    throw Error('Tệp H&M phải đúng SKU đang chọn và có tối đa 28 ngày.');
  }
  const days = datedDays(data.target_date, data.days.map((d: { quantity: number }) => d.quantity));
  if (days.some((d, i) => !Number.isInteger(d.quantity) || d.quantity < 0 || d.quantity > 10000 || !d.date || d.date !== data.days[i].date)) {
    throw Error('Cần các ngày liên tiếp trước ngày đích và số bán nguyên từ 0 đến 10.000.');
  }
  return changePreset({ ...input, target_date: data.target_date, days, source: 'hm_user', dataset_version: data.dataset_version }, 'even');
}
