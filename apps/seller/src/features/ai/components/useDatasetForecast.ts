import { useEffect, useRef, useState } from 'react';
import { simulateAiSkuForecasts, type AiSkuSimulation } from '../../../api/ai';
import { ApiRequestError } from '../../../core/api-error';

export function useDatasetForecast() {
  const [simulation, setSimulation] = useState<AiSkuSimulation>();
  const [running, setRunning] = useState(false);
  const [error, setError] = useState('');
  const request = useRef<AbortController | null>(null);
  useEffect(() => () => { request.current?.abort(); }, []);

  async function run(sku?: string) {
    if (request.current) return;
    const control = new AbortController();
    request.current = control;
    setRunning(true);
    setError('');
    try {
      const result = await simulateAiSkuForecasts(sku, control.signal);
      if (control.signal.aborted) return;
      if (!result.period.items.length) {
        setError(sku ? `Không có dữ liệu bán H&M cho SKU ${sku}.` : 'Không có SKU đang bán trùng với dữ liệu H&M.');
        return;
      }
      setSimulation(result);
      return result;
    } catch (cause) {
      if (!control.signal.aborted) {
        setError(cause instanceof ApiRequestError && cause.status === 503
          ? 'Dịch vụ dự báo AI-01 chưa sẵn sàng. Kiểm tra kết nối rồi thử lại.'
          : 'Không chạy được dự báo giả lập. Hãy thử lại.');
      }
    } finally {
      if (request.current === control) {
        request.current = null;
        if (!control.signal.aborted) setRunning(false);
      }
    }
  }

  function close() {
    request.current?.abort();
    request.current = null;
    setRunning(false);
    setError('');
    setSimulation(undefined);
  }

  return { simulation, running, error, run, close };
}
