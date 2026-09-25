import { ApiRequestError, parseApiError } from './api-error';

export interface Health {
  status: 'ok' | 'ready' | 'not_ready';
  service: string;
  version: string;
  database?: 'up' | 'unavailable';
}

export interface SystemInfo {
  service: string;
  version: string;
  stage: 'foundation';
  inventory_ready: boolean;
  marketplace_connected: boolean;
  ai_ready: boolean;
}

export interface Snapshot { live: Health; ready: Health; system: SystemInfo }

function record(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

export function parseHealth(value: unknown): Health {
  if (!record(value) || !['ok', 'ready', 'not_ready'].includes(String(value.status)) ||
      typeof value.service !== 'string' || typeof value.version !== 'string' ||
      (value.database !== undefined && value.database !== 'up' && value.database !== 'unavailable')) {
    throw new Error('Phản hồi kiểm tra hệ thống không đúng định dạng.');
  }
  return value as unknown as Health;
}

export function parseSystem(value: unknown): SystemInfo {
  if (!record(value) || value.stage !== 'foundation' || typeof value.service !== 'string' ||
      typeof value.version !== 'string' || typeof value.inventory_ready !== 'boolean' ||
      typeof value.marketplace_connected !== 'boolean' || typeof value.ai_ready !== 'boolean') {
    throw new Error('Phản hồi thông tin phiên bản không đúng định dạng.');
  }
  return value as unknown as SystemInfo;
}

export function apiBase(raw: string = import.meta.env.VITE_API_URL ?? ''): string {
  if (!raw) return '';
  const url = new URL(raw);
  if (!['http:', 'https:'].includes(url.protocol) || url.username || url.password ||
      url.search || url.hash || (url.pathname !== '/' && url.pathname !== '')) {
    throw new Error('VITE_API_URL phải là origin HTTP(S), không có đường dẫn hoặc thông tin đăng nhập.');
  }
  return url.origin;
}

async function request(path: string, signal: AbortSignal, acceptUnavailable = false): Promise<unknown> {
  const response = await fetch(`${apiBase()}${path}`, {
    signal, headers: { Accept: 'application/json' }, cache: 'no-store',
  });
  if (!response.headers.get('content-type')?.includes('application/json')) {
    throw new Error('Địa chỉ đang trả trang web, không phải JSON của API.');
  }
  const body: unknown = await response.json();
  if (!response.ok && !(acceptUnavailable && response.status === 503)) {
    try {
      const error = parseApiError(body);
      throw new ApiRequestError(error);
    } catch (error) {
      if (error instanceof Error && error.message !== 'Phản hồi lỗi API không đúng định dạng.') throw error;
      throw new Error(`Không kết nối được API (HTTP ${response.status}).`);
    }
  }
  return body;
}

export async function loadSnapshot(signal: AbortSignal): Promise<Snapshot> {
  const [live, ready, system] = await Promise.all([
    request('/health/live', signal),
    request('/health/ready', signal, true),
    request('/api/v1/system', signal),
  ]);
  return { live: parseHealth(live), ready: parseHealth(ready), system: parseSystem(system) };
}
