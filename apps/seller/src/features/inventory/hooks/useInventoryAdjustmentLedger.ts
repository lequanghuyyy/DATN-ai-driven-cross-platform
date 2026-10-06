import { useEffect, useState } from 'react';
import { getInventoryAdjustmentLedger, type InventoryAdjustmentLedgerEntry } from '../../../api/inventory';

type LedgerState = 'loading' | 'success' | 'error';

export function useInventoryAdjustmentLedger(sku: string) {
  const [requestVersion, setRequestVersion] = useState(0);
  const [state, setState] = useState<LedgerState>('loading');
  const [entries, setEntries] = useState<InventoryAdjustmentLedgerEntry[]>([]);
  const [error, setError] = useState<unknown>(null);

  useEffect(() => {
    const controller = new AbortController();
    setState('loading');
    setEntries([]);
    setError(null);
    void getInventoryAdjustmentLedger(sku, controller.signal).then((result) => {
      if (controller.signal.aborted) return;
      setEntries(result);
      setState('success');
    }).catch((nextError: unknown) => {
      if (controller.signal.aborted) return;
      setError(nextError);
      setState('error');
    });
    return () => controller.abort();
  }, [requestVersion, sku]);

  return { entries, error, refresh: () => setRequestVersion((value) => value + 1), state };
}
