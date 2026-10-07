import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { ApiRequestError } from '../../core/api-error';

const mocks = vi.hoisted(() => ({
  restoreSession: vi.fn(), login: vi.fn(), revokeSession: vi.fn(),
  loadToken: vi.fn(), saveToken: vi.fn(), removeToken: vi.fn(),
  native: { value: false },
}));

vi.mock('./auth.api', () => ({
  restoreSession: mocks.restoreSession,
  login: mocks.login,
  revokeSession: mocks.revokeSession,
}));
vi.mock('./native-session-storage', () => ({
  isNativeSession: () => mocks.native.value,
  loadNativeSessionToken: mocks.loadToken,
  saveNativeSessionToken: mocks.saveToken,
  removeNativeSessionToken: mocks.removeToken,
}));

import { AuthProvider, useAuth } from './AuthProvider';

const user = { id: '10000000-0000-4000-8000-000000000001', email: 'admin@example.test', role: 'ADMIN' as const };

function Probe() {
  const auth = useAuth();
  return <div><span>{auth.status}</span><span>{auth.user?.role}</span><button onClick={() => void auth.login('admin@example.test', 'password')}>login</button><button onClick={() => void auth.logout()}>logout</button></div>;
}

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  mocks.native.value = false;
});

it('restores a native session from secure storage before asking the server', async () => {
  mocks.native.value = true;
  mocks.loadToken.mockResolvedValue('persisted-native-token');
  mocks.restoreSession.mockResolvedValue({ user });
  render(<AuthProvider><Probe /></AuthProvider>);
  await waitFor(() => expect(screen.getByText('authenticated')).toBeInTheDocument());
  expect(mocks.loadToken).toHaveBeenCalledTimes(1);
  expect(mocks.restoreSession).toHaveBeenCalledTimes(1);
});

it('keeps protected content loading until the server validates the session', async () => {
  let resolveSession: ((value: { user: typeof user; csrf_token: string }) => void) | undefined;
  mocks.restoreSession.mockReturnValue(new Promise(resolve => { resolveSession = resolve; }));
  render(<AuthProvider><Probe /></AuthProvider>);
  expect(screen.getByText('loading')).toBeInTheDocument();
  resolveSession?.({ user, csrf_token: 'csrf' });
  await waitFor(() => expect(screen.getByText('authenticated')).toBeInTheDocument());
  expect(screen.getByText('ADMIN')).toBeInTheDocument();
});

it('supports login and server-revoked logout without persisting a web token', async () => {
  mocks.restoreSession.mockRejectedValue(new ApiRequestError({ code: 'UNAUTHENTICATED', message: 'required', request_id: 'req' }));
  mocks.login.mockResolvedValue({ user, csrf_token: 'csrf' });
  mocks.revokeSession.mockResolvedValue(undefined);
  render(<AuthProvider><Probe /></AuthProvider>);
  await waitFor(() => expect(screen.getByText('anonymous')).toBeInTheDocument());
  fireEvent.click(screen.getByRole('button', { name: 'login' }));
  await waitFor(() => expect(screen.getByText('authenticated')).toBeInTheDocument());
  expect(mocks.saveToken).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole('button', { name: 'logout' }));
  await waitFor(() => expect(screen.getByText('anonymous')).toBeInTheDocument());
  expect(mocks.revokeSession).toHaveBeenCalledTimes(1);
});
