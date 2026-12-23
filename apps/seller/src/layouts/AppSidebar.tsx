import { Fragment } from 'react';
import type { Route } from '../app/routes';
import { href } from '../app/routes';
import octoflowMark from '../assets/octoflow-mark-dark.svg';
import { cn } from '../lib/cn';
import { isNavigationActive, visibleNavigationItems } from './navigation';
import type { AuthUser } from '../features/auth/auth.api';

export interface AppSidebarProps {
  route: Route;
  onNavigate: (path: string) => void;
  user?: AuthUser;
}

export function AppSidebar({ onNavigate, route, user }: AppSidebarProps) {
  const items = visibleNavigationItems(user);
  return (
    <aside className="sticky top-0 hidden h-dvh flex-col border-r border-outline-variant/50 bg-surface overflow-y-auto px-4 py-5 md:flex" aria-label="Điều hướng chính">
      <button className="flex items-center gap-3 rounded-control px-2 py-1 text-left transition-opacity hover:opacity-90 focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-brown" type="button" onClick={() => onNavigate('/')}>
        <span className="grid size-10 shrink-0 place-items-center rounded-lg bg-carbon"><img src={octoflowMark} alt="" className="size-8 object-contain" /></span>
        <span className="min-w-0"><span className="block font-display text-xl font-extrabold leading-5 tracking-[-0.055em] text-carbon">Octo<span className="text-channel-accent">Flow</span></span><small className="mt-1 block font-body text-[9px] font-semibold uppercase tracking-[0.12em] text-graphite">Bán hàng đa kênh</small></span>
      </button>
      <nav className="mt-6 grid gap-0.5" aria-label="Menu">
        {items.map((item, index) => {
          const active = isNavigationActive(route, item.name);
          return (
            <Fragment key={item.name}>
            {item.group && item.group !== items[index - 1]?.group ? <p className="mb-1 mt-4 px-3 font-body text-caption font-semibold text-graphite">{item.group}</p> : null}
            <button
              aria-label={item.label}
              aria-current={active ? 'page' : undefined}
              className={cn(
                'group flex min-h-10 items-center gap-3 rounded-control px-3 text-left font-body text-sm transition-colors',
                active ? 'bg-carbon font-semibold text-pure-white' : 'text-on-surface-variant hover:bg-surface-container',
              )}
              type="button"
              onClick={() => onNavigate(href({ name: item.name }))}
            >
              <span className={cn('material-symbols-outlined w-5 text-center text-xl transition-colors', active ? 'text-pure-white' : 'text-graphite')} aria-hidden="true">{item.icon}</span>
              {item.label}
            </button>
            </Fragment>
          );
        })}
      </nav>
    </aside>
  );
}
