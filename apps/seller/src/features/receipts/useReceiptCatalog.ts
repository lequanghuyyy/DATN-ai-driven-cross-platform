import { useEffect, useState } from 'react';
import { listInventory, type InventoryRow } from '../../api/inventory';

// Keep the datalist and the receiving form on the same inventory identities.
// Use the next cursor even if an intermediate page contains fewer than 100 rows.
export function useReceiptCatalog() {
  const [skuCatalog, setCatalog] = useState<InventoryRow[]>([]);
  const [catalogLoading, setLoading] = useState(true);
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    void (async () => {
      const rows = new Map<string, InventoryRow>();
      const visited = new Set<string>();
      let cursor: string | null = null;
      try {
        do {
          const page = await listInventory({ limit: 100, ...(cursor ? { cursor } : {}) }, signal);
          if (signal.aborted) return;
          for (const row of page.items) rows.set(row.variant_id, row);
          cursor = page.nextCursor;
          if (!cursor || visited.has(cursor)) break;
          visited.add(cursor);
        } while (!signal.aborted);
      } catch {
        // Keep the loaded suggestions. The server validates a manually entered SKU.
      } finally {
        if (!signal.aborted) {
          setCatalog([...rows.values()]);
          setLoading(false);
        }
      }
    })();
    return () => controller.abort();
  }, []);
  return { skuCatalog, catalogLoading };
}
