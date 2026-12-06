import type { TikiPublicationSpec, TikiPublicationAttribute } from '../../../api/tiki';

export const tikiManagedAttributes = new Set([
  'name', 'description', 'sku', 'image', 'price', 'origin', 'Organization_name', 'Organization_address',
  'product_height', 'product_length', 'product_width', 'product_weight_kg',
]);

export const noExpiryAttribute = (field: TikiPublicationAttribute) =>
  field.input_type === 'boolean' && field.display_name?.toLocaleLowerCase('vi').includes('hạn sử dụng');

export function withTikiDefaults(spec?: TikiPublicationSpec): TikiPublicationSpec {
  return {
    category_id: '', brand_id: '', certificates: [], option_attributes: [], ...spec,
    attributes: { ...spec?.attributes, Organization_name: 'octoflow', Organization_address: 'Octoflow', origin: 'Việt Nam' },
    image_urls: [], operation_model: 'dropship', warehouse_ids: ['425372'], initial_state: 'inactive',
  };
}
