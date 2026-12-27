// Run with node scripts/catalog-hm/build_forecast_dataset.mjs from the repository root.
// daily_units uses S001..S183 in sorted original SKU order (research/hm-demo/README.md).
import { readFileSync, writeFileSync } from 'node:fs';

const catalog = JSON.parse(readFileSync('docs/data/catalog-hm/catalog.json', 'utf8'));
const skus = catalog.flatMap(product => product.variants.map(variant => variant.sku)).sort();
if (skus.length !== 183 || new Set(skus).size !== skus.length) throw Error('Check the H&M SKU mapping');
const sales = new Map(skus.map(sku => [sku, new Map()]));
const day = 86_400_000;
const [, ...rows] = readFileSync('research/hm-demo/daily_units.csv', 'utf8').trim().split(/\r?\n/);
for (const row of rows) {
  const [date, key, count] = row.split(',');
  const byDate = sales.get(skus[Number(key.slice(1)) - 1]);
  const time = Date.parse(date);
  if (!/^S\d{3}$/.test(key) || !byDate || !Number.isFinite(time) || byDate.has(time) || !/^[1-9]\d*$/.test(count)) throw Error(row);
  byDate.set(time, Number(count));
}

// Anchor each SKU on its own last sale. A global cutoff would erase most seasonal items.
const lines = Array.from(sales, ([sku, byDate]) => {
  const end = Math.max(...byDate.keys());
  if (end - Math.min(...byDate.keys()) < 27 * day) throw Error('Less than 28 days for ' + sku);
  const units = Array.from({ length: 28 }, (_, i) => byDate.get(end - (27 - i) * day) ?? 0);
  return '  ' + JSON.stringify(sku) + ': ' + JSON.stringify({ last_sale: new Date(end).toISOString().slice(0, 10), units });
});
writeFileSync('apps/api/internal/modules/ai/hm_forecast_dataset.json', '{\n' + lines.join(',\n') + '\n}\n');
