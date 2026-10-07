import type { Route } from '../app/routes';
import { currentNavigationLabel } from './navigation';
import type { AuthUser } from '../features/auth/auth.api';
import { Button } from '../components/ui/Button';

export function AppHeader({ route, user, onLogout }: { route: Route; user?: AuthUser; onLogout?: () => void }) {
  return (
    <header className="flex min-h-16 items-center justify-between border-b border-outline-variant/50 font-body text-[10px] uppercase tracking-[0.1em] text-graphite md:min-h-[76px]">
      <span>Workspace / {currentNavigationLabel(route)}</span>
      {user ? <div className="flex items-center gap-2 normal-case tracking-normal"><span className="hidden text-right sm:block"><strong className="block text-on-surface">{user.email}</strong><small>{user.role}</small></span><Button variant="ghost" onClick={onLogout}>Đăng xuất</Button></div> : <span className="hidden rounded-full border border-outline-variant/60 px-3 py-2 normal-case tracking-normal sm:inline-flex">Responsive WebView UI</span>}
    </header>
  );
}
