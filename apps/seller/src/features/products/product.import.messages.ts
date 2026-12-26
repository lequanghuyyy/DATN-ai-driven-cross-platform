/** Vietnamese for what the CSV importer refuses. The server names the line, the column and the reason in English. */
const columns: Record<string, string> = {
  master_sku: 'mã sản phẩm (master_sku)', variant_sku: 'mã biến thể (variant_sku)', name: 'tên sản phẩm (name)',
  color: 'màu (color)', size: 'size', currency: 'tiền tệ (currency)', 'color,size': 'màu và size',
};

const reasons: [RegExp, string][] = [
  [/must match/, 'chỉ gồm chữ in hoa không dấu, số, dấu chấm, gạch dưới hoặc gạch ngang. Ví dụ: AO-01, DEN, XANH-NAVY, M'],
  [/no name/, 'đang để trống'],
  [/at most 200/, 'dài quá 200 ký tự'],
  [/must be VND/, 'phải là VND'],
  [/master SKU already belongs/, 'đã thuộc về một sản phẩm khác'],
  [/already belongs to another product/, 'đã thuộc về một sản phẩm khác'],
  [/color and size already/, 'đã có ở một SKU khác của sản phẩm này'],
  [/SKU or color and size already exist/, 'hoặc màu và size đã tồn tại'],
];

export function importProblem(field: string | undefined, message: string): string {
  const reason = reasons.find(([pattern]) => pattern.test(message))?.[1];
  if (!reason) return message;
  const column = columns[field ?? ''] ?? 'dữ liệu';
  return `${column.charAt(0).toUpperCase()}${column.slice(1)} ${reason}.`;
}

export function importFailure(message: string): string {
  const text = message.replace(/^invalid product query:\s*/, '');
  const line = /^line (\d+): (?:([a-z_,]+): )?(.+)$/.exec(text);
  if (line) return `Dòng ${line[1]}: ${importProblem(line[2], line[3] ?? '')}`;
  const repeated = /^line (\d+) repeats (the SKU|master_sku, color and size) from line (\d+)/.exec(text);
  if (repeated) return `Dòng ${repeated[1]} trùng ${repeated[2] === 'the SKU' ? 'mã biến thể' : 'mã sản phẩm, màu và size'} với dòng ${repeated[3]}.`;
  const unreadable = /^line (\d+) is not readable/.exec(text);
  if (unreadable) return `Không đọc được dòng ${unreadable[1]}. Kiểm tra dấu phẩy và dấu ngoặc kép.`;
  const missing = /^header is missing (\w+)/.exec(text);
  if (missing) return `Dòng tiêu đề thiếu cột ${missing[1]}. Bấm "Dùng mẫu CSV" để lấy đúng tên cột.`;
  const rows = /more than (\d+) rows/.exec(text);
  if (rows) return `Tệp có hơn ${rows[1]} dòng. Hãy chia thành nhiều tệp nhỏ hơn.`;
  if (text === 'invalid product query') return 'Không đọc được tệp CSV. Bấm "Dùng mẫu CSV" để lấy đúng định dạng.';
  return message;
}
