import type { TikiPublicationSpec, TikiPublicationAttribute } from '../../../api/tiki';

export const tikiOEMBrand = { id: '111461', name: 'OEM' } as const;

export const tikiManagedAttributes = new Set([
  'name', 'description', 'sku', 'image', 'price', 'brand', 'origin', 'Organization_name', 'Organization_address',
  'product_height', 'product_length', 'product_width', 'product_weight_kg',
]);

export const noExpiryAttribute = (field: TikiPublicationAttribute) =>
  field.input_type === 'boolean' && field.display_name?.toLocaleLowerCase('vi').includes('hạn sử dụng');

export const requiredTikiAttribute = (field: TikiPublicationAttribute) =>
  field.is_required || field.code === 'is_warranty_applied' && field.input_type === 'boolean';

export function withTikiDefaults(spec?: TikiPublicationSpec): TikiPublicationSpec {
  return {
    category_id: '', option_attributes: [], ...spec,
    brand_id: tikiOEMBrand.id,
    certificates: (spec?.certificates ?? []).filter((cert) => cert.type !== 'brand' || spec?.brand_id === tikiOEMBrand.id && spec.attributes.brand === tikiOEMBrand.name),
    attributes: { ...spec?.attributes, brand: tikiOEMBrand.name, Organization_name: 'octoflow', Organization_address: 'Octoflow', origin: 'Việt Nam' },
    image_urls: spec?.image_urls ?? [], operation_model: spec?.operation_model || 'dropship', warehouse_ids: ['425372'], initial_state: 'inactive',
  };
}
