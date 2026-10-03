import { useEffect, useState } from 'react';
import { getInventoryBySku, type InventorySnapshot } from '../../../api/inventory';

type SnapshotState = 'loading' | 'success' | 'error';

export function useInventoryDetailSnapshot(sku: string) {
  const [requestVersion, setRequestVersion] = useState(0);
  const [state, setState] = useState<SnapshotState>('loading');
  const [snapshot, setSnapshot] = useState<InventorySnapshot | null>(null);
  const [error, setError] = useState<unknown>(null);

  useEffect(() => {
    const controller = new AbortController();
    setState('loading');
    setSnapshot(null);
    setError(null);
    void getInventoryBySku(sku, controller.signal).then((result) => {
      if (controller.signal.aborted) return;
      setSnapshot(result);
      setState('success');
    }).catch((nextError: unknown) => {
      if (controller.signal.aborted) return;
      setError(nextError);
      setState('error');
    });
    return () => controller.abort();
  }, [requestVersion, sku]);

  return { error, refresh: () => setRequestVersion((value) => value + 1), snapshot, state };
}
