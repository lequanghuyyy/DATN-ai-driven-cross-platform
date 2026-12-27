import { useEffect, useRef, useState } from 'react';
import { getAiSimulationSkus, simulateAiSkuForecasts, type AiSimulationSku, type AiSkuSimulation } from '../../../api/ai';
import { ApiRequestError } from '../../../core/api-error';

export function useDatasetForecast() {
  const [simulation, setSimulation] = useState<AiSkuSimulation>();
  const [running, setRunning] = useState(false);
  const [error, setError] = useState('');
  const [choices, setChoices] = useState<AiSimulationSku[]>([]);
  const [loadingChoices, setLoadingChoices] = useState(true);
  const [choicesFailed, setChoicesFailed] = useState(false);
  const [revision, setRevision] = useState(0);
  const reloadChoices = () => setRevision((prev) => prev + 1);
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    setLoadingChoices(true);
    setChoicesFailed(false);
    getAiSimulationSkus(signal).then(({ items }) => {
      if (!signal.aborted) setChoices(items);
    }).catch(() => {
      if (!signal.aborted) {
        setChoices([]);
        setChoicesFailed(true);
      }
    }).finally(() => {
      if (!signal.aborted) setLoadingChoices(false);
    });
    return () => controller.abort();
  }, [revision]);

  const request = useRef<AbortController | null>(null);
  useEffect(() => () => { request.current?.abort(); }, []);

  async function run(sku?: string) {
    if (request.current || loadingChoices || !choices.length || (sku && !choices.some((c) => c.sku === sku))) return;
    const control = new AbortController();
    request.current = control;
    setRunning(true);
    setError('');
    try {
      const result = await simulateAiSkuForecasts(sku, control.signal);
      if (control.signal.aborted) return;
      if (!result.period.items.length) {
        setError(sku ? `SKU ${sku} không còn đủ điều kiện phân bổ. Hãy kiểm tra lại liên kết và tồn trên các kênh.`
          : 'Hiện không có SKU đủ điều kiện giả lập.');
        reloadChoices();
        return;
      }
      if (!sku) reloadChoices();
      setSimulation(result);
      return result;
    } catch (cause) {
      if (!control.signal.aborted) {
        setError(cause instanceof ApiRequestError && cause.status === 503
          ? 'Dịch vụ dự báo nhu cầu chưa sẵn sàng. Kiểm tra kết nối rồi thử lại.'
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

  return { simulation, running, error, run, close, choices, loadingChoices, choicesFailed, reloadChoices };
}
