import { Select, type SelectProps } from '../../../components/ui/Select';
import { normalizeProductColor, productColorLabel, productColors } from '../product.colors';

export function ProductColorSelect({ value, existingColors = [], label = 'Màu sắc', ...props }: Omit<SelectProps, 'value'> & { value: string; existingColors?: string[] }) {
  const choices = productColors.map((color) => ({ ...color, value: [...existingColors, value].find((entry) => normalizeProductColor(entry) === color.value) ?? color.value }));
  return <Select label={label} value={value} {...props}>
    <option value="">Chọn màu sắc</option>
    {value && !choices.some((color) => color.value === value) ? <option value={value}>{productColorLabel(value)}</option> : null}
    {choices.map((color) => <option key={color.value} value={color.value}>{color.label}</option>)}
  </Select>;
}
