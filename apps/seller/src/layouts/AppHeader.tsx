import type { Route } from '../app/routes';
import { currentNavigationLabel } from './navigation';

export function AppHeader({ route }: { route: Route }) {
  return (
    <header className="flex min-h-16 items-center justify-between border-b border-outline-variant/50 font-body text-[10px] uppercase tracking-[0.1em] text-graphite md:min-h-[76px]">
      <span>Workspace / {currentNavigationLabel(route)}</span>
      <span className="hidden rounded-full border border-outline-variant/60 px-3 py-2 normal-case tracking-normal sm:inline-flex">Responsive WebView UI</span>
    </header>
  );
}
