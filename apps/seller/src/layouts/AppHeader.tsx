import type { Route } from '../app/routes';
import { currentNavigationLabel } from './navigation';
import type { AuthUser } from '../features/auth/auth.api';
import { Button } from '../components/ui/Button';

export function AppHeader({ route, user, onLogout }: { route: Route; user?: AuthUser; onLogout?: () => void }) {
  return (
    <header className="flex min-h-14 items-center justify-between gap-3 border-b border-metric-ink py-2">
      <p className="min-w-0 truncate font-body text-body-sm text-graphite">OctoFlow<span aria-hidden="true" className="mx-2 text-outline-variant">/</span><span className="font-semibold text-on-surface">{currentNavigationLabel(route)}</span></p>
      {user ? <div className="flex min-w-0 items-center gap-2.5 native:gap-1.5" title={`${user.email} · ${user.role === 'ADMIN' ? 'Quản trị viên' : 'Nhân viên'}`}>
        <span className="grid size-8 shrink-0 place-items-center rounded-full bg-carbon font-display text-sm font-bold uppercase text-pure-white" aria-hidden="true">{user.email.slice(0, 1)}</span>
        <span className="hidden min-w-0 sm:block"><strong className="block max-w-[38vw] truncate font-body text-xs font-semibold leading-4 text-on-surface sm:max-w-56 sm:text-sm">{user.email}</strong><small className="block font-body text-caption leading-4 text-graphite">{user.role === 'ADMIN' ? 'Quản trị viên' : 'Nhân viên'}</small></span>
        <Button variant="ghost" size="sm" aria-label="Đăng xuất" onClick={onLogout} className="shrink-0 px-2.5 text-xs native:min-h-11 native:min-w-11"><span className="material-symbols-outlined text-xl sm:hidden" aria-hidden="true">logout</span><span className="hidden sm:inline">Đăng xuất</span></Button>
      </div> : null}
    </header>
  );
}
