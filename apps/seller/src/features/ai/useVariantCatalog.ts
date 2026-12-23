import { useEffect, useState } from 'react';
import { listInventory } from '../../api/inventory';
import { variantText } from '../products/product.colors';

export type VariantInfo = { productId?: string | undefined; mediaId?: string | undefined; category?: string | undefined; name: string; variant: string };

const maxPages = 6;

/**
 * Product names and photos for the AI lists, whose own responses carry a SKU only. Decoration: when it cannot be read the
 * lists fall back to the SKU and nothing else changes.
 */
export function useVariantCatalog(): ReadonlyMap<string, VariantInfo> {
  const [catalog, setCatalog] = useState<ReadonlyMap<string, VariantInfo>>(() => new Map());
  useEffect(() => {
    const controller = new AbortController();
    void (async () => {
      const found = new Map<string, VariantInfo>();
      let cursor: string | null | undefined;
      for (let page = 0; page < maxPages; page += 1) {
        const result = await listInventory({ limit: 100, ...(cursor ? { cursor } : {}) }, controller.signal);
        for (const row of result.items) {
          found.set(row.variant_id, {
            productId: row.product_id, mediaId: row.primary_media_id, category: row.category,
            name: row.product_name ?? '', variant: variantText(row.color, row.size),
          });
        }
        cursor = result.nextCursor;
        if (!cursor) break;
      }
      if (!controller.signal.aborted) setCatalog(found);
    })().catch(() => undefined);
    return () => controller.abort();
  }, []);
  return catalog;
}
