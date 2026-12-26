import { describe, expect, it } from 'vitest';
import { importFailure, importProblem } from './product.import.messages';

describe('CSV import messages', () => {
  it('names the line, the column and an example', () => {
    expect(importFailure('invalid product query: line 2: color: must match ^[A-Z0-9][A-Z0-9._-]{0,63}$'))
      .toBe('Dòng 2: Màu (color) chỉ gồm chữ in hoa không dấu, số, dấu chấm, gạch dưới hoặc gạch ngang. Ví dụ: AO-01, DEN, XANH-NAVY, M.');
    expect(importFailure('invalid product query: line 4 repeats master_sku, color and size from line 3')).toBe('Dòng 4 trùng mã sản phẩm, màu và size với dòng 3.');
    expect(importFailure('invalid product query: header is missing name')).toContain('thiếu cột name');
    expect(importFailure('invalid product query')).toContain('Không đọc được tệp CSV');
  });

  it('translates a conflict of the dry run and keeps a message it does not know', () => {
    expect(importProblem('variant_sku', 'this SKU already belongs to another product; a SKU is sold under exactly one product')).toBe('Mã biến thể (variant_sku) đã thuộc về một sản phẩm khác.');
    expect(importProblem('name', 'something new')).toBe('something new');
    expect(importFailure('Phiên đăng nhập đã hết hạn.')).toBe('Phiên đăng nhập đã hết hạn.');
  });
});
