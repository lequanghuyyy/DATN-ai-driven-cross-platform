import { reasonLabels } from '../listing-review/listing-review.adapter';
import { ProductSheet, type ProductLine } from '../ProductSheet';
import type { CatalogChange } from './catalog-import.types';

const platforms: Record<string, string> = {
  shopify: 'Shopify', woocommerce: 'WooCommerce', lazada: 'Lazada', tiki: 'Tiki',
};
const fields: Record<string, string> = {
  category: 'Danh mục', brand: 'Thương hiệu', description: 'Mô tả', currency: 'Tiền tệ',
  color_description: 'Mô tả màu', barcode: 'Mã vạch',
};

function details(values: Record<string, string>, omit: string[] = []) {
  return Object.entries(values).flatMap(([key, value]) => {
    if (!value || value === 'Chưa có' || omit.includes(key)) return [];
    const label = fields[key] ?? (/^[a-z_]+$/.test(key) ? 'Thông tin khác' : key);
    return [label + ' ' + value];
  });
}

function price(value?: string | null) {
  if (!value || value === 'Chưa có') return 'Chưa có giá';
  const vnd = /^(\d+) VND$/.exec(value);
  return vnd ? BigInt(vnd[1]!).toLocaleString('vi-VN') + ' ₫' : value;
}

function note(code: string, blocked: boolean) {
  if (Object.hasOwn(reasonLabels, code)) return reasonLabels[code]!;
  if (!/^[A-Z][A-Z0-9_:-]+$/.test(code)) return code;
  return blocked ? 'Kiểm tra lại thông tin biến thể và bản đăng trước khi nhập.'
    : 'Có thông tin từ kênh cần kiểm tra trước khi đồng bộ.';
}

type GalleryScope = { shopId: string; sessionId: string; previewId: string };

export function catalogLines(changes: CatalogChange[], receipt: boolean, accounts: Record<string, string>, gallery?: GalleryScope): ProductLine[] {
  return changes.map(change => {
    const { product, existingCore: core, blocked } = change;
    const skip = change.action === 'skip';
    const notes = change.reasons.map(code => note(code, blocked));
    const channels = change.links.map(link => {
      const name = accounts[link.channelId] || platforms[link.platform] || 'Kênh bán';
      const reasons = link.reasons.filter(code => code !== 'ACTIVATION_REQUIRES_SEPARATE_APPROVAL'
        && code !== 'EXISTING_MAPPING_PRESERVED' &&
        !(code === 'STOCK_UNKNOWN' && link.reasons.includes('STOCK_NOT_MANAGED')));
      const messages = [...new Set(reasons.map(code => note(code, blocked)))];
      if (messages.length) notes.push(name + ' · ' + messages.join(' '));
      return {
        name, sku: link.sku,
        note: link.active ? 'Đang hoạt động' : link.reasons.includes('EXISTING_MAPPING_PRESERVED')
          ? 'Giữ nguyên liên kết hiện có' : '',
      };
    });
    const master = product?.masterSku || core?.['SKU cha'];
    const priced = change.links.find(link => link.snapshotId === (change.priceSourceId || change.metadataSourceId));
    const info = [
      ...(master ? ['Mã sản phẩm ' + master] : []),
      ...(product ? details(product.metadata, ['currency', 'Tiền tệ']) : []),
      ...(core ? details(core, ['SKU cha','SKU Core','Tên sản phẩm','Giá','Màu','Size','Barcode']) : []),
    ];
    return {
      family: product && change.familyKey
        ? JSON.stringify([change.decisionId, change.familyKey, change.productId, master])
        : core && change.productId ? 'existing:' + change.productId : '',
      title: product?.name || core?.['Tên sản phẩm'] || (skip ? 'Bỏ qua bản đăng' : 'Sản phẩm đã chọn'),
      action: skip ? 'Không nhập' : product ? (receipt ? 'Đã nhập danh mục' : 'Tạo mới')
        : receipt ? 'Đã liên kết' : 'Liên kết với sản phẩm có sẵn',
      existing: Boolean(core), blocked, info, notes: [...new Set(notes)], channels,
      ...(receipt && !blocked && !skip && change.productId ? { productId: change.productId } : {}),
      ...(receipt && !blocked && product && change.productId && gallery ? {
        galleryLink: '/products/' + encodeURIComponent(change.productId) + '?' + new URLSearchParams({
          media: '1', reviewShop: gallery.shopId, reviewSession: gallery.sessionId, batch: gallery.previewId,
        }),
      } : {}),
      variants: product ? product.variants.map(variant => ({
        sku: variant.sku, color: variant.color, size: variant.size, price: price(variant.price),
        details: [
          ...(priced && variant.price ? ['Giá từ ' + (accounts[priced.channelId] || platforms[priced.platform] || 'kênh đã chọn')] : []),
          ...(variant.barcode ? ['Mã vạch ' + variant.barcode] : []), ...details(variant.metadata),
        ],
      })) : core ? [{
        sku: core['SKU Core'] ?? '', color: core['Màu'] ?? '', size: core.Size ?? '', price: price(core['Giá']),
        details: core.Barcode && core.Barcode !== 'Chưa có' ? ['Mã vạch ' + core.Barcode] : [],
      }] : [],
    };
  });
}

export function CatalogChanges({
  changes, receipt = false, accounts = {}, gallery,
}: {
  changes: CatalogChange[];
  receipt?: boolean;
  accounts?: Record<string, string>;
  gallery?: GalleryScope;
}) {
  const linkCount = changes.reduce((sum, change) => sum + change.links.length, 0);
  return (
    <div className="min-w-0 space-y-3 text-body-sm">
      <ProductSheet lines={catalogLines(changes, receipt, accounts, gallery)} />
      <div className="flex flex-wrap justify-between gap-x-4 gap-y-1 text-caption text-graphite">
        {changes.some(change => change.product) && <p>Tồn ban đầu của biến thể mới: 0</p>}
        {!receipt && changes.some(change => change.product) && <p>Sản phẩm mới sẽ là bản nháp. Bạn có thể thêm ảnh sau khi nhập.</p>}
        {changes.some(change => change.existingCore) && <p>Giữ nguyên thông tin và tồn OctoFlow hiện có.</p>}
        {linkCount > 0 && <p>{linkCount} liên kết ngoài · Không bật đồng bộ mới</p>}
      </div>
    </div>
  );
}
