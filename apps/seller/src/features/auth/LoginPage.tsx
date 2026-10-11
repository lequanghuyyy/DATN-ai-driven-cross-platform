import { useRef, useState, type FormEvent } from 'react';
import octoflowMark from '../../assets/octoflow-mark-dark.svg';
import octoflowWordmark from '../../assets/octoflow-wordmark-dark.svg';
import { ApiRequestError, presentApiError } from '../../core/api-error';
import { useAuth } from './AuthProvider';

export function LoginPage({ onSuccess }: { onSuccess: () => void }) {
  const { login } = useAuth();
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [showPassword, setShowPassword] = useState(false);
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

  const quickFillEmail = (targetEmail: string) => {
    setEmail(targetEmail);
    setError(null);
  };

  return (
    <main className="relative min-h-dvh overflow-x-hidden bg-[#090A0E] text-[#F5F2ED] selection:bg-[#F59E0B]/30 selection:text-[#F5F2ED]">
      {/* Ambient background meshes and technical telemetry grid */}
      <div
        className="pointer-events-none absolute -top-44 left-1/2 -translate-x-1/2 h-[580px] w-[960px] rounded-full bg-[radial-gradient(circle_at_center,rgba(238,90,41,0.16)_0%,rgba(245,158,11,0.06)_45%,transparent_70%)] blur-3xl motion-reduce:opacity-50"
        aria-hidden="true"
      />
      <div
        className="pointer-events-none absolute -bottom-36 left-4 h-96 w-96 rounded-full bg-[radial-gradient(circle_at_center,rgba(245,158,11,0.07)_0%,transparent_70%)] blur-3xl motion-reduce:opacity-50"
        aria-hidden="true"
      />
      <div
        className="pointer-events-none absolute inset-0 opacity-[0.035] bg-[radial-gradient(#F5F2ED_1px,transparent_1px)] [background-size:24px_24px]"
        aria-hidden="true"
      />

      <div className="relative mx-auto grid min-h-dvh max-w-7xl grid-cols-1 items-center px-4 py-8 sm:px-6 lg:grid-cols-12 lg:gap-12 lg:px-8 xl:gap-16">
        {/* Left Column: Brand Thesis & Mission-Critical Telemetry (Desktop) */}
        <section className="hidden lg:col-span-6 xl:col-span-7 lg:flex lg:flex-col lg:justify-between py-10 pr-4">
          <div>
            <div className="flex items-center gap-3">
              <img
                src={octoflowWordmark}
                alt="Octoflow Wordmark"
                className="h-11 w-auto max-w-[260px] object-contain drop-shadow-sm"
              />
            </div>

            <div className="mt-8 inline-flex items-center gap-2 rounded-full border border-amber-500/25 bg-amber-500/10 px-3.5 py-1 text-xs font-mono font-medium text-amber-300">
              <span className="size-2 rounded-full bg-amber-400 animate-pulse motion-reduce:animate-none" />
              OMNICHANNEL SYNC ENGINE · v0.4.0
            </div>

            <h2 className="mt-5 font-display text-4xl xl:text-5xl font-extrabold tracking-tight text-[#F5F2ED] leading-[1.14]">
              Smarter Inventory.
              <span className="block mt-1 bg-gradient-to-r from-[#EE5A29] via-[#F59E0B] to-[#D97706] bg-clip-text text-transparent">
                Bigger Opportunities.
              </span>
            </h2>

            <p className="mt-5 max-w-xl font-body text-sm xl:text-base text-[#9CA3AF] leading-relaxed">
              Hệ thống đồng bộ tồn kho đa kênh thời gian thực. Cơ chế khóa phân bổ mềm (Soft-Lock) và tính toán khả dụng tức thời (ATS) loại bỏ triệt để xung đột bán vượt tồn giữa sàn TMĐT và điểm bán POS.
            </p>

            {/* Architectural Telemetry Cards */}
            <div className="mt-8 grid max-w-xl grid-cols-3 gap-3">
              <div className="rounded-xl border border-white/10 bg-[#12141A]/80 p-3.5 backdrop-blur-md">
                <span className="material-symbols-outlined text-amber-400 text-xl" aria-hidden="true">bolt</span>
                <p className="mt-2 font-display text-xs font-bold text-[#F5F2ED]">Real-time Sync</p>
                <p className="mt-1 text-[11px] text-[#9CA3AF] leading-tight">Đồng bộ đa sàn dưới 1.2s</p>
              </div>

              <div className="rounded-xl border border-white/10 bg-[#12141A]/80 p-3.5 backdrop-blur-md">
                <span className="material-symbols-outlined text-amber-400 text-xl" aria-hidden="true">lock</span>
                <p className="mt-2 font-display text-xs font-bold text-[#F5F2ED]">Dual Perimeter</p>
                <p className="mt-1 text-[11px] text-[#9CA3AF] leading-tight">Cookie HttpOnly & Keystore</p>
              </div>

              <div className="rounded-xl border border-white/10 bg-[#12141A]/80 p-3.5 backdrop-blur-md">
                <span className="material-symbols-outlined text-amber-400 text-xl" aria-hidden="true">layers</span>
                <p className="mt-2 font-display text-xs font-bold text-[#F5F2ED]">Soft-Lock ATS</p>
                <p className="mt-1 text-[11px] text-[#9CA3AF] leading-tight">Chặn overselling 100%</p>
              </div>
            </div>
          </div>

          {/* Active Connected Nodes */}
          <div className="mt-12 border-t border-white/10 pt-6">
            <p className="text-[11px] font-mono uppercase tracking-widest text-zinc-500">Kênh kết nối đồng bộ chủ động:</p>
            <div className="mt-3 flex flex-wrap items-center gap-3 text-xs font-mono text-[#9CA3AF]">
              <span className="inline-flex items-center gap-1.5 rounded-md bg-white/5 px-2.5 py-1 border border-white/10">
                <span className="size-1.5 rounded-full bg-emerald-400" />Shopee
              </span>
              <span className="inline-flex items-center gap-1.5 rounded-md bg-white/5 px-2.5 py-1 border border-white/10">
                <span className="size-1.5 rounded-full bg-emerald-400" />TikTok Shop
              </span>
              <span className="inline-flex items-center gap-1.5 rounded-md bg-white/5 px-2.5 py-1 border border-white/10">
                <span className="size-1.5 rounded-full bg-emerald-400" />Lazada
              </span>
              <span className="inline-flex items-center gap-1.5 rounded-md bg-white/5 px-2.5 py-1 border border-white/10">
                <span className="size-1.5 rounded-full bg-emerald-400" />POS Terminal
              </span>
            </div>
          </div>
        </section>

        {/* Right Column: Precision Authentication Terminal (Mobile & Desktop) */}
        <div className="lg:col-span-6 xl:col-span-5 flex justify-center py-4 sm:py-8">
          <section
            className="w-full max-w-[440px] rounded-2xl border border-white/15 bg-[#12141A]/95 p-6 sm:p-9 shadow-[0_25px_60px_-15px_rgba(0,0,0,0.85)] backdrop-blur-xl ring-1 ring-white/5 relative"
            aria-labelledby="login-title"
          >
            {/* Mobile Header with Wordmark */}
            <div className="mb-6 flex lg:hidden items-center justify-between">
              <img
                src={octoflowWordmark}
                alt="Octoflow"
                className="h-9 w-auto max-w-[200px] object-contain"
              />
              <span className="inline-flex items-center gap-1.5 rounded-full border border-emerald-500/25 bg-emerald-500/10 px-2.5 py-0.5 font-mono text-[10px] font-semibold text-emerald-400">
                <span className="size-1.5 rounded-full bg-emerald-400 animate-pulse motion-reduce:animate-none" />
                ONLINE
              </span>
            </div>

            {/* Desktop Brand Badge */}
            <div className="hidden lg:flex items-center justify-between mb-5">
              <div className="flex items-center gap-3">
                <div className="grid size-11 place-items-center rounded-xl border border-white/10 bg-white/5 p-1 shadow-inner">
                  <img src={octoflowMark} alt="Octoflow Mark" className="size-8 object-contain" />
                </div>
                <div>
                  <span className="block font-display text-sm font-bold tracking-tight text-[#F5F2ED]">Octoflow</span>
                  <span className="block font-mono text-[10px] tracking-wider text-[#9CA3AF] uppercase">Security Perimeter</span>
                </div>
              </div>
              <span className="inline-flex items-center gap-1.5 rounded-full border border-emerald-500/25 bg-emerald-500/10 px-2.5 py-0.5 font-mono text-[10px] font-semibold text-emerald-400">
                <span className="size-1.5 rounded-full bg-emerald-400 animate-pulse motion-reduce:animate-none" />
                READY
              </span>
            </div>

            <h1 id="login-title" className="font-display text-2xl sm:text-3xl font-bold tracking-tight text-[#F5F2ED]">
              Đăng nhập workspace
            </h1>
            <p className="mt-2 font-body text-xs text-[#9CA3AF] leading-relaxed">
              Phiên web dùng cookie HttpOnly. Ứng dụng di động lưu phiên trong Keychain hoặc Keystore.
            </p>

            <form className="mt-6 grid gap-4" onSubmit={event => void submit(event)}>
              {/* Email Input */}
              <div className="grid gap-1.5 font-body text-xs">
                <label htmlFor="email" className="font-semibold uppercase tracking-wider text-[#A1A7B5]">
                  Email
                </label>
                <div className="relative flex items-center">
                  <span className="material-symbols-outlined pointer-events-none absolute left-3.5 text-lg text-zinc-400" aria-hidden="true">
                    mail
                  </span>
                  <input
                    id="email"
                    type="email"
                    autoComplete="username"
                    required
                    value={email}
                    onChange={event => setEmail(event.target.value)}
                    placeholder="admin@example.test"
                    className="min-h-12 w-full rounded-xl border border-white/15 bg-[#090A0E]/80 pl-11 pr-4 font-body text-sm text-[#F5F2ED] placeholder:text-zinc-600 focus:border-amber-500 focus:bg-[#090A0E] focus:outline-none focus:ring-2 focus:ring-amber-500/20 transition-all"
                  />
                </div>
              </div>

              {/* Password Input */}
              <div className="grid gap-1.5 font-body text-xs">
                <div className="flex items-center justify-between">
                  <label htmlFor="password" className="font-semibold uppercase tracking-wider text-[#A1A7B5]">
                    Mật khẩu
                  </label>
                  <span className="text-[10px] font-mono text-zinc-500">Bảo mật cấp cao</span>
                </div>
                <div className="relative flex items-center">
                  <span className="material-symbols-outlined pointer-events-none absolute left-3.5 text-lg text-zinc-400" aria-hidden="true">
                    lock
                  </span>
                  <input
                    id="password"
                    type={showPassword ? 'text' : 'password'}
                    autoComplete="current-password"
                    required
                    value={password}
                    onChange={event => setPassword(event.target.value)}
                    placeholder="••••••••••••"
                    className="min-h-12 w-full rounded-xl border border-white/15 bg-[#090A0E]/80 pl-11 pr-11 font-body text-sm text-[#F5F2ED] placeholder:text-zinc-600 focus:border-amber-500 focus:bg-[#090A0E] focus:outline-none focus:ring-2 focus:ring-amber-500/20 transition-all font-mono"
                  />
                  <button
                    type="button"
                    onClick={() => setShowPassword(prev => !prev)}
                    aria-label={showPassword ? 'Ẩn mật khẩu' : 'Hiện mật khẩu'}
                    className="absolute right-3.5 p-1 text-zinc-400 hover:text-zinc-200 focus:outline-none focus:text-amber-400 transition-colors"
                  >
                    <span className="material-symbols-outlined text-lg" aria-hidden="true">
                      {showPassword ? 'visibility_off' : 'visibility'}
                    </span>
                  </button>
                </div>
              </div>

              {/* Error Alert */}
              {message ? (
                <div
                  role="alert"
                  className="rounded-xl border border-red-500/35 bg-red-500/10 p-3.5 text-xs text-red-200 flex items-start gap-2.5 animate-fadeIn"
                >
                  <span className="material-symbols-outlined text-red-400 text-lg shrink-0 mt-0.5" aria-hidden="true">
                    error
                  </span>
                  <div>
                    <strong className="block font-semibold text-red-200">{message.title}</strong>
                    <p className="mt-0.5 text-red-300/90 leading-relaxed">{message.detail}</p>
                  </div>
                </div>
              ) : null}

              {/* Submit Button */}
              <button
                type="submit"
                disabled={submitting || !email.trim() || !password}
                className="group relative mt-2 inline-flex min-h-12 w-full items-center justify-center gap-2 overflow-hidden rounded-xl bg-gradient-to-r from-[#EE5A29] via-[#F59E0B] to-[#D97706] px-5 font-body text-sm font-semibold text-white shadow-[0_4px_22px_rgba(238,90,41,0.35)] transition-all hover:brightness-110 hover:shadow-[0_6px_28px_rgba(245,158,11,0.45)] active:scale-[0.99] disabled:opacity-50 disabled:cursor-not-allowed disabled:hover:brightness-100 disabled:hover:shadow-none"
              >
                {submitting ? (
                  <>
                    <span className="size-4 animate-spin rounded-full border-2 border-white border-r-transparent motion-reduce:animate-none" aria-hidden="true" />
                    <span>Đang xác thực…</span>
                  </>
                ) : (
                  <span>Đăng nhập</span>
                )}
              </button>
            </form>

            {/* Quick Fill Pills for Verification & Touch Devices */}
            <div className="mt-5 border-t border-white/10 pt-4">
              <p className="text-[10px] font-mono uppercase tracking-wider text-zinc-500 mb-2">Điền nhanh email kiểm thử:</p>
              <div className="flex flex-wrap gap-2">
                <button
                  type="button"
                  onClick={() => quickFillEmail('device.admin@example.test')}
                  className="rounded-lg border border-white/10 bg-white/5 px-2.5 py-1 text-[11px] font-mono text-zinc-300 hover:border-amber-500/40 hover:bg-amber-500/10 hover:text-amber-300 transition-colors"
                >
                  <span className="text-amber-400 font-semibold mr-1.5">[ADMIN]</span>device.admin
                </button>
                <button
                  type="button"
                  onClick={() => quickFillEmail('device.staff@example.test')}
                  className="rounded-lg border border-white/10 bg-white/5 px-2.5 py-1 text-[11px] font-mono text-zinc-300 hover:border-amber-500/40 hover:bg-amber-500/10 hover:text-amber-300 transition-colors"
                >
                  <span className="text-zinc-400 font-semibold mr-1.5">[STAFF]</span>device.staff
                </button>
              </div>
            </div>

            {/* Security Guarantee Note */}
            <div className="mt-4 flex items-center justify-center gap-1.5 text-[11px] text-zinc-500 font-mono">
              <span className="material-symbols-outlined text-sm text-zinc-500" aria-hidden="true">
                verified_user
              </span>
              <span>Octoflow Zero-Trust Protocol</span>
            </div>
          </section>
        </div>
      </div>
    </main>
  );
}
