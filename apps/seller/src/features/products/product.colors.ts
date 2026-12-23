export const productColors = [
  { value: 'DEN', label: 'Đen' }, { value: 'TRANG', label: 'Trắng' },
  { value: 'XAM', label: 'Xám' }, { value: 'BE', label: 'Be / Kem' },
  { value: 'NAU', label: 'Nâu' }, { value: 'DO', label: 'Đỏ' },
  { value: 'HONG', label: 'Hồng' }, { value: 'CAM', label: 'Cam' },
  { value: 'VANG', label: 'Vàng' }, { value: 'XANH-LA', label: 'Xanh lá' },
  { value: 'XANH-DUONG', label: 'Xanh dương' }, { value: 'XANH-NAVY', label: 'Xanh navy' },
  { value: 'TIM', label: 'Tím' }, { value: 'NHIEU-MAU', label: 'Nhiều màu' },
  { value: 'DEFAULT', label: 'Không phân loại màu' },
] as const;

export function productColorLabel(value: string) {
  return productColors.find((color) => color.value === value || color.value === normalizeProductColor(value))?.label ?? value;
}

const shades: Record<string, string> = { DARK: 'đậm', LIGHT: 'nhạt', GREYISH: 'pha xám', BLUEISH: 'pha xanh' };

/** A stored colour as a shopper would say it: "DARK-BLUE" reads "Xanh dương đậm". An unknown name keeps its own words. */
export function displayColor(value: string) {
  const known = productColorLabel(value);
  if (known !== value) return known;
  const [first = '', ...rest] = value.trim().toUpperCase().split(/[\s_-]+/);
  const base = rest.length && shades[first] ? productColorLabel(rest.join('-')) : '';
  if (base && base !== rest.join('-')) return `${base} ${shades[first]}`;
  return /^[A-Z\s_-]+$/.test(value) ? value.charAt(0) + value.slice(1).toLowerCase().replace(/[-_]/g, ' ') : value;
}

const oneSize = new Set(['FREE', 'FREESIZE', 'DEFAULT', 'ONE SIZE', 'ONESIZE']);

/** "Trắng · M". A single-size product shows its colour only. */
export function variantText(color?: string | null, size?: string | null) {
  return [color && color !== 'DEFAULT' ? displayColor(color) : '', size && !oneSize.has(size.toUpperCase()) ? size : '']
    .filter(Boolean).join(' · ');
}

export function normalizeProductColor(value: string) {
  const code = value.normalize('NFD').replace(/[\u0300-\u036f]/g, '').replace(/đ/gi, 'd').trim().toUpperCase().replace(/[\s_]+/g, '-');
  const aliases: Record<string, string> = { BLACK: 'DEN', BLK: 'DEN', WHITE: 'TRANG', WHT: 'TRANG', GREY: 'XAM', GRAY: 'XAM', RED: 'DO', BLUE: 'XANH-DUONG', GREEN: 'XANH-LA', NAVY: 'XANH-NAVY', PINK: 'HONG', YELLOW: 'VANG', PURPLE: 'TIM', BROWN: 'NAU', ORANGE: 'CAM', BEIGE: 'BE', CREAM: 'BE', 'OFF-WHITE': 'BE', MULTI: 'NHIEU-MAU' };
  const normalized = aliases[code] ?? code;
  return productColors.some((color) => color.value === normalized) ? normalized : '';
}
