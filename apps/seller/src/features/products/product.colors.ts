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

export function normalizeProductColor(value: string) {
  const code = value.normalize('NFD').replace(/[\u0300-\u036f]/g, '').replace(/đ/gi, 'd').trim().toUpperCase().replace(/[\s_]+/g, '-');
  const aliases: Record<string, string> = { BLACK: 'DEN', BLK: 'DEN', WHITE: 'TRANG', WHT: 'TRANG', GREY: 'XAM', GRAY: 'XAM', RED: 'DO', BLUE: 'XANH-DUONG', GREEN: 'XANH-LA', NAVY: 'XANH-NAVY', PINK: 'HONG', YELLOW: 'VANG', PURPLE: 'TIM', BROWN: 'NAU', ORANGE: 'CAM', MULTI: 'NHIEU-MAU' };
  const normalized = aliases[code] ?? code;
  return productColors.some((color) => color.value === normalized) ? normalized : '';
}
