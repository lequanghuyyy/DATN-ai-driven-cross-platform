import type { ProductApiDetail } from '../product.detail.api';
import { ProductPublicationPanel } from './ProductPublicationPanel';

export function TikiProductPanel({ product, canWrite, channelId }: {
  product: ProductApiDetail; canWrite: boolean; channelId?: string;
}) {
  return <section className="grid min-w-0 gap-4" aria-label="Quản lý sản phẩm Tiki">
    <ProductPublicationPanel productId={product.id} productVersion={product.productVersion} canWrite={canWrite} channelFilter={channelId} channelCodeFilter="tiki" />
  </section>;
}
