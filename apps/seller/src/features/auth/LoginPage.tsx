import { useRef, useState, type FormEvent } from 'react';
import { ApiRequestError, presentApiError } from '../../core/api-error';
import { Button } from '../../components/ui/Button';
import { Input } from '../../components/ui/Input';
import { useAuth } from './AuthProvider';

export function LoginPage({ onSuccess }: { onSuccess: () => void }) {
  const { login } = useAuth();
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const submittingRef = useRef(false);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (!email.trim() || !password || submittingRef.current) return;
    submittingRef.current = true;
    setSubmitting(true);
    setError(null);
    try {
      await login(email, password);
      onSuccess();
    } catch (nextError: unknown) {
      setError(nextError);
    } finally {
      submittingRef.current = false;
      setSubmitting(false);
    }
  };

  const message = error instanceof ApiRequestError && error.code === 'INVALID_CREDENTIALS'
    ? { title: 'Đăng nhập không thành công', detail: 'Thông tin đăng nhập không hợp lệ.' }
    : error ? presentApiError(error) : null;

  return (
    <main className="grid min-h-dvh place-items-center bg-surface-container-low px-5 py-10">
      <section className="w-full max-w-md rounded-card bg-pure-white p-7 shadow-card ring-1 ring-black/5" aria-labelledby="login-title">
        <p className="font-mono text-caption font-bold uppercase tracking-[0.16em] text-primary">DATT Seller Security</p>
        <h1 id="login-title" className="mt-3 font-display text-3xl font-bold text-on-surface">Đăng nhập workspace</h1>
        <p className="mt-2 font-body text-body-sm text-graphite">Phiên web dùng cookie HttpOnly. Ứng dụng di động lưu phiên trong Keychain hoặc Keystore.</p>
        <form className="mt-7 grid gap-4" onSubmit={event => void submit(event)}>
          <Input label="Email" type="email" autoComplete="username" value={email} onChange={event => setEmail(event.target.value)} required />
          <Input label="Mật khẩu" type="password" autoComplete="current-password" value={password} onChange={event => setPassword(event.target.value)} required />
          {message ? <div role="alert" className="rounded-lg border border-error/25 bg-error/5 p-3 font-body text-body-sm text-error"><strong>{message.title}</strong><p>{message.detail}</p></div> : null}
          <Button type="submit" disabled={submitting || !email.trim() || !password}>{submitting ? 'Đang xác thực…' : 'Đăng nhập'}</Button>
        </form>
      </section>
    </main>
  );
}
