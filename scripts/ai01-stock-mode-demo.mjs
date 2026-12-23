// AI-01 demo scenario: put fake but traceable data into a running Octoflow so the shared-or-split screen has both
// kinds of case to show.
//
// What it does, all through the product's own API (nothing is written to the database directly):
//   1. reads today's stock mode advice (GET /api/v1/ai/stock-mode);
//   2. takes the best sellers among the SKUs the rule looked at and lowers their stock to a few units with a normal
//      inventory adjustment (POST /api/v1/inventory/adjust), so the ledger shows who changed what and why, and the sync
//      engine reacts exactly as it would to a real stocktake;
//   3. asks for the advice to be recomputed (POST /api/v1/ai/stock-mode/refresh) and prints the result.
//
// It changes stock, so it refuses to run against anything but a local address unless --allow-remote is given, and it
// changes nothing without --apply (the default is a dry run that only prints the plan).
//
//   SMOKE_AUTH_EMAIL=... SMOKE_AUTH_PASSWORD=... node scripts/ai01-stock-mode-demo.mjs --apply
//   --hm-simulated limits this scenario to shared H&M listings on hm-demo-a and hm-demo-b.
//   options: --tight 3 (how many SKUs to squeeze)  --units 2 (stock left on each)  --base http://127.0.0.1:8080
//
// Before it: import the sales history up to yesterday and list the demo products (apps/api):
//   go run ./cmd/dbtool seed-hm-history --sales PATH/sales_daily.csv --end <yesterday> --replace --fill-gap
//   go run ./cmd/dbtool seed-ai-demo --variants 8 --reset-today
// Without recent sales the forecast is low and the rule keeps every product on shared stock, however little is left.
//
// The script is a demonstration aid. The stock levels it creates are invented; nothing it prints is a measurement.
import { randomUUID } from 'node:crypto';
import { smokeBearer } from './smoke-auth.mjs';

function option(name, fallback) {
  const at = process.argv.indexOf(`--${name}`);
  return at > 0 && process.argv[at + 1] !== undefined ? process.argv[at + 1] : fallback;
}
const flag = (name) => process.argv.includes(`--${name}`);

const base = String(option('base', process.env.SMOKE_BASE_URL || 'http://127.0.0.1:8080')).replace(/\/$/, '');
const tight = Number(option('tight', 3));
const units = Number(option('units', 2));
const apply = flag('apply');
const hmSimulated = flag('hm-simulated');
const isHMSimulator = (item) => item.sku.startsWith('HM-') && item.channels.length === 2 &&
  ['hm-demo-a', 'hm-demo-b'].every((code) => item.channels.some((c) => c.channel === code));

if (!Number.isInteger(tight) || tight < 1 || tight > 20 || !Number.isInteger(units) || units < 1 || units > 50) {
  console.error('--tight must be 1-20 and --units 1-50');
  process.exit(2);
}
const host = new URL(base).hostname;
if (!['127.0.0.1', 'localhost', '::1', '[::1]'].includes(host) && (hmSimulated || !flag('allow-remote'))) {
  console.error(`Refusing to change stock on ${host}: this scenario is meant for a local demo. Pass --allow-remote to override.`);
  process.exit(2);
}

const authorization = await smokeBearer(base);
async function call(method, path, body, headers = {}) {
  const response = await fetch(`${base}${path}`, {
    method,
    headers: { Authorization: authorization, ...(body ? { 'Content-Type': 'application/json' } : {}), ...headers },
    body: body ? JSON.stringify(body) : undefined,
    signal: AbortSignal.timeout(120000),
  });
  const text = await response.text();
  let parsed;
  try { parsed = text ? JSON.parse(text) : undefined; } catch { parsed = undefined; }
  if (!response.ok) throw new Error(`${method} ${path} -> ${response.status} ${parsed?.error?.code ?? ''} ${parsed?.error?.message ?? ''}`.trim());
  return parsed;
}

const label = { shared: 'tồn chung', split: 'chia riêng' };
function table(report) {
  console.log(`\n${report.items.length} sản phẩm · đang tồn chung ${report.summary.shared_now} · đang chia riêng ${report.summary.split_now} · gợi ý đổi chế độ ${report.summary.to_shared + report.summary.to_split} · chia lại phần ${report.summary.resplit ?? 0}`);
  console.log(`cài đặt: ${report.setting.selected}, hệ số ${report.setting.coefficient}, độ trễ đơn ${report.setting.delay_seconds} giây\n`);
  console.log(['SKU'.padEnd(26), 'còn'.padStart(5), 'AI đoán'.padStart(8), 'đang dùng'.padEnd(11), 'AI gợi ý'.padEnd(11), 'lý do'].join('  '));
  for (const item of report.items) {
    console.log([
      item.sku.padEnd(26), String(item.stock).padStart(5), (item.expected == null ? '—' : item.expected.toFixed(item.expected < 1 ? 4 : 2)).padStart(8),
      label[item.current_mode].padEnd(11), (item.resplit && item.current_mode === 'split' && item.recommended_mode === 'split' ? 'chia lại' : label[item.recommended_mode]).padEnd(11), item.reason,
    ].join('  '));
  }
}

async function run() {
  let report = await call('GET', '/api/v1/ai/stock-mode');
  if (report.setting.selected === 'off') {
    console.error('Chế độ tồn kho đang tắt trong Cài đặt AI. Bật "Chỉ gợi ý" rồi chạy lại.');
    process.exitCode = 1;
    return;
  }
  if (apply && (report.items.length === 0 || (hmSimulated && !report.items.some(isHMSimulator)))) {
    report = await call('POST', '/api/v1/ai/stock-mode/refresh');
  }
  if (report.items.length === 0 || (hmSimulated && !report.items.some(isHMSimulator))) {
    console.error('Chưa có sản phẩm nào bán trên 2 đến 4 kênh. Chạy `dbtool seed-ai-demo` trước.');
    process.exitCode = 1;
    return;
  }
  console.log('TRƯỚC KHI BƠM DỮ LIỆU');
  table(report);

  // The best sellers with a forecast are the ones where running low matters; a product that hardly sells stays shared
  // whatever its stock.
  const targets = report.items
    .filter((item) => !hmSimulated || (isHMSimulator(item) && item.current_mode === 'shared' &&
      !item.plan_id && item.status === 'in_effect' && item.reason === 'cost_rule'))
    .filter((item) => item.expected != null && item.expected > 0 && item.stock > units)
    .sort((a, b) => b.expected - a.expected)
    .slice(0, tight);
  if (targets.length === 0) {
    console.log(`\nKhông có sản phẩm nào vừa có dự báo vừa còn hơn ${units} cái. Không có gì để bơm.`);
    return;
  }

  console.log(`\nKẾ HOẠCH: hạ tồn của ${targets.length} sản phẩm bán chạy nhất xuống còn ${units} cái bán online`);
  for (const item of targets) console.log(`  ${item.sku}: ${item.stock} → ${units} (điều chỉnh ${units - item.stock})`);
  if (!apply) {
    console.log('\nChạy thử: chưa thay đổi gì. Thêm --apply để thực hiện.');
    return;
  }

  for (const item of targets) {
    // The adjustment is conditional on the version just read, so a sale that lands in between is not overwritten.
    const snapshot = await call('GET', `/api/v1/inventory/${encodeURIComponent(item.sku)}`);
    if (hmSimulated && (snapshot.variant_id !== item.variant_id || snapshot.stock_mode !== 'shared' ||
      snapshot.online_budget !== item.stock)) {
      throw new Error(`Tồn của ${item.sku} đã thay đổi. Kiểm tra lại trước khi chạy demo.`);
    }
    const delta = units - snapshot.online_budget;
    if (delta >= 0) {
      console.log(`  ${item.sku}: đã còn ${snapshot.online_budget} cái, bỏ qua`);
      continue;
    }
    await call('POST', '/api/v1/inventory/adjust',
      { sku: item.sku, delta, reason: 'AI-01 demo: kịch bản sắp hết hàng (dữ liệu giả lập)', expected_version: snapshot.version },
      { 'Idempotency-Key': randomUUID() });
    console.log(`  ${item.sku}: đã điều chỉnh ${delta} (ghi trong sổ tồn kho)`);
  }

  report = await call('POST', '/api/v1/ai/stock-mode/refresh');
  console.log('\nSAU KHI BƠM DỮ LIỆU VÀ TÍNH LẠI');
  table(report);
  console.log('\nMở tab "Tồn chung / chia riêng" trong Trợ lý AI để xem. Số tồn vừa tạo là dữ liệu giả lập cho buổi demo.');
}

await run();
