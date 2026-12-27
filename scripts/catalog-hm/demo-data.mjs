// Tạo dữ liệu cho cửa hàng demo H&M từ các file có sẵn trong mã nguồn, không cần tải dataset.
// Chạy từ thư mục gốc: node scripts/catalog-hm/demo-data.mjs
// Kết quả nằm trong .hm-demo/: sales_daily.csv (số bán), images/ (trống) và runtime.env (mật khẩu ngẫu nhiên).
// File đã có được giữ nguyên. Muốn có ảnh sản phẩm thì dùng prepare_demo.py với bộ dữ liệu đầy đủ.
import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { randomBytes } from 'node:crypto';

const root = new URL('../../', import.meta.url);
const read = path => readFileSync(new URL(path, root), 'utf8');

const variants = JSON.parse(read('docs/data/catalog-hm/catalog.json')).flatMap(product => product.variants);
// daily_units.csv đánh số S001 đến S183 theo thứ tự sắp xếp của mã SKU (research/hm-demo/README.md).
variants.sort((a, b) => (a.sku < b.sku ? -1 : 1));
if (variants.length !== 183) throw new Error('Danh mục phải có đúng 183 SKU.');

const rows = read('research/hm-demo/daily_units.csv').trim().split(/\r?\n/).slice(1);
const lines = rows.map(row => {
  const [date, key, qty] = row.split(',');
  const variant = variants[Number(key.slice(1)) - 1];
  if (!variant || !/^\d{4}-\d{2}-\d{2}$/.test(date) || !/^[1-9]\d*$/.test(qty)) throw new Error('Dòng không hợp lệ: ' + row);
  return `${date},${variant.sku},${qty},${variant.price_minor}`;
});

mkdirSync(new URL('.hm-demo/images/', root), { recursive: true });
const save = (name, content, options) => {
  const target = new URL('.hm-demo/' + name, root);
  if (existsSync(target)) return console.log(`Giữ nguyên .hm-demo/${name}`);
  writeFileSync(target, content, options);
  console.log(`Đã tạo .hm-demo/${name}`);
};
save('sales_daily.csv', 'date,sku,qty,unit_price\n' + lines.join('\n') + '\n');
save('runtime.env', `HM_DB_PASSWORD=${randomBytes(24).toString('hex')}\nHM_ADMIN_PASSWORD=${randomBytes(12).toString('hex')}\n`, { mode: 0o600 });
console.log(`${variants.length} SKU, ${lines.length} dòng bán theo ngày.`);
