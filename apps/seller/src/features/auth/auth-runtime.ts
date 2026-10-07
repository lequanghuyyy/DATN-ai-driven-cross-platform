let csrfToken = '';
let bearerToken = '';
const unauthorizedListeners = new Set<() => void>();

export function setRuntimeCSRF(value: string): void {
  csrfToken = value;
}

export function runtimeCSRF(): string {
  return csrfToken;
}

export function setRuntimeBearer(value: string): void {
  bearerToken = value;
}

export function runtimeBearer(): string {
  return bearerToken;
}

export function clearRuntimeAuth(): void {
  csrfToken = '';
  bearerToken = '';
}

export function onUnauthorized(listener: () => void): () => void {
  unauthorizedListeners.add(listener);
  return () => unauthorizedListeners.delete(listener);
}

export function notifyUnauthorized(): void {
  for (const listener of unauthorizedListeners) listener();
}
