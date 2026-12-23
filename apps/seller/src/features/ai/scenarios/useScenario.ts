import { useEffect, useRef, useState } from 'react';
import { loadCatalog, preview, type Catalog, type Preview, type Scenario } from './scenarioApi';

export function useCatalog() {
  const [catalog, setCatalog] = useState<Catalog>();
  const [error, setError] = useState('');
  const [version, setVersion] = useState(0);
  useEffect(() => {
    const request = new AbortController();
    loadCatalog(request.signal).then(value => {
      if (!request.signal.aborted) setCatalog(value);
    }).catch(e => {
      if (!request.signal.aborted) setError(e.message);
    });
    return () => request.abort();
  }, [version]);
  function refresh() {
    setCatalog(undefined);
    setError('');
    setVersion(n => n + 1);
  }
  return { catalog, error, refresh };
}

export function useScenario() {
  const pending = useRef<AbortController | null>(null);
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<Preview>();
  const [error, setError] = useState('');
  useEffect(() => () => pending.current?.abort(), []);

  function clear() {
    pending.current?.abort();
    pending.current = null;
    setBusy(false);
    setError('');
    setResult(undefined);
  }

  async function run(input: Scenario) {
    if (pending.current) return;
    clear();
    const request = new AbortController();
    pending.current = request;
    setBusy(true);
    try {
      const value = await preview(input, request.signal);
      if (value.source !== 'SIMULATED' || value.can_apply !== false || value.variant.variant_id !== input.variant_id
        || value.variant.snapshot_version !== input.snapshot_version
        || (value.input.simulated_receipt ?? 0) !== (input.simulated_receipt ?? 0)
        || !!value.before_receipt !== !!input.simulated_receipt
        || value.detail.stock !== value.variant.budget + (input.simulated_receipt ?? 0)) throw Error('Dữ liệu đã thay đổi. Hãy tải lại.');
      if (!request.signal.aborted) setResult(value);
    } catch (e) {
      if (!request.signal.aborted) setError(e instanceof Error ? e.message : 'Không thể chạy thử.');
    } finally {
      if (!request.signal.aborted) {
        pending.current = null;
        setBusy(false);
      }
    }
  }
  return { busy, result, error, clear, run, setError };
}
