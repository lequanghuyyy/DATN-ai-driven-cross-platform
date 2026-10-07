import { createContext, useContext, useEffect, useState, type ReactNode } from 'react';
import { ApiRequestError } from '../../core/api-error';
import { login as loginRequest, restoreSession, revokeSession, type AuthUser } from './auth.api';
import { clearRuntimeAuth, onUnauthorized, setRuntimeBearer, setRuntimeCSRF } from './auth-runtime';
import { isNativeSession, loadNativeSessionToken, removeNativeSessionToken, saveNativeSessionToken } from './native-session-storage';

type AuthStatus = 'loading' | 'authenticated' | 'anonymous' | 'error';

export interface AuthContextValue {
  status: AuthStatus;
  user: AuthUser | null;
  error: unknown;
  login(email: string, password: string): Promise<void>;
  logout(): Promise<void>;
  retry(): void;
}

export const AuthContext = createContext<AuthContextValue | null>(null);

function isCredentialInvalid(error: unknown): boolean {
  return error instanceof ApiRequestError && ['UNAUTHENTICATED', 'SESSION_EXPIRED'].includes(error.code);
}

export function AuthProvider({ children }: { children: ReactNode }) {
  const [status, setStatus] = useState<AuthStatus>('loading');
  const [user, setUser] = useState<AuthUser | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [attempt, setAttempt] = useState(0);

  useEffect(() => onUnauthorized(() => {
    clearRuntimeAuth();
    setUser(null);
    setStatus('anonymous');
    if (isNativeSession()) void removeNativeSessionToken();
  }), []);

  useEffect(() => {
    const controller = new AbortController();
    void (async () => {
      setStatus('loading');
      setError(null);
      try {
        if (isNativeSession()) {
          const token = await loadNativeSessionToken();
          if (!token) {
            setStatus('anonymous');
            return;
          }
          setRuntimeBearer(token);
        }
        const session = await restoreSession();
        if (controller.signal.aborted) return;
        setRuntimeCSRF('csrf_token' in session ? session.csrf_token ?? '' : '');
        setUser(session.user);
        setStatus('authenticated');
      } catch (nextError: unknown) {
        if (controller.signal.aborted) return;
        clearRuntimeAuth();
        if (isCredentialInvalid(nextError)) {
          if (isNativeSession()) await removeNativeSessionToken();
          setUser(null);
          setStatus('anonymous');
        } else {
          setError(nextError);
          setStatus('error');
        }
      }
    })();
    return () => controller.abort();
  }, [attempt]);

  const login = async (email: string, password: string) => {
    const session = await loginRequest(email, password);
    const token = 'session_token' in session ? session.session_token ?? '' : '';
    if (isNativeSession()) {
      if (!token) throw new Error('Mobile login did not return a session token.');
      await saveNativeSessionToken(token);
      setRuntimeBearer(token);
    }
    setRuntimeCSRF('csrf_token' in session ? session.csrf_token ?? '' : '');
    setUser(session.user);
    setError(null);
    setStatus('authenticated');
  };

  const logout = async () => {
    setError(null);
    try {
      await revokeSession();
      await removeNativeSessionToken();
      clearRuntimeAuth();
      setUser(null);
      setStatus('anonymous');
    } catch (nextError: unknown) {
      setError(nextError);
      setStatus('error');
    }
  };

  return <AuthContext.Provider value={{ status, user, error, login, logout, retry: () => setAttempt(value => value + 1) }}>{children}</AuthContext.Provider>;
}

export function useAuth(): AuthContextValue {
  const value = useContext(AuthContext);
  if (!value) throw new Error('useAuth must be used inside AuthProvider');
  return value;
}
