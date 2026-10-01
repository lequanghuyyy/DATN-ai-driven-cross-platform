import { Input } from '../../../components/ui/Input';
import { Select } from '../../../components/ui/Select';
import { Card } from '../../../components/ui/Card';
import { categoryOptions, channelOptions, inventoryOptions, statusOptions } from '../products.constants';
import type { ProductFilters } from '../product.types';

export interface ProductFiltersPanelProps {
  filters: ProductFilters;
  onChange: (filters: ProductFilters) => void;
}

export function ProductFiltersPanel({ filters, onChange }: ProductFiltersPanelProps) {
  return (
    <Card className="grid gap-4 p-4">
      <Input
        label="Tìm kiếm catalog"
        value={filters.query}
        onChange={(event) => onChange({ ...filters, query: event.target.value })}
        placeholder="Tên sản phẩm, master SKU, variant SKU, thương hiệu hoặc danh mục…"
        leading={<span className="material-symbols-outlined text-xl">search</span>}
      />
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <Select label="Danh mục" value={filters.category} onChange={(event) => onChange({ ...filters, category: event.target.value })}>
          {categoryOptions.map((category) => <option key={category} value={category}>{category === 'all' ? 'Tất cả danh mục' : category}</option>)}
        </Select>
        <Select label="Trạng thái sản phẩm" value={filters.status} onChange={(event) => onChange({ ...filters, status: event.target.value as ProductFilters['status'] })}>
          {statusOptions.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
        </Select>
        <Select label="Kênh bán" value={filters.channel} onChange={(event) => onChange({ ...filters, channel: event.target.value as ProductFilters['channel'] })}>
          {channelOptions.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
        </Select>
        <Select label="Trạng thái tồn" value={filters.inventory} onChange={(event) => onChange({ ...filters, inventory: event.target.value as ProductFilters['inventory'] })}>
          {inventoryOptions.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
        </Select>
      </div>
    </Card>
  );
}
