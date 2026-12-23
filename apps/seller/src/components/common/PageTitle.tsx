import type { ReactNode } from 'react';
import { cn } from '../../lib/cn';

/** The one page heading: what this page is, one line on what to do here, and the page's main actions on the right. */
export function PageTitle({ title, description, actions, badge, className }: {
  title: string;
  description?: ReactNode;
  actions?: ReactNode;
  badge?: ReactNode;
  className?: string;
}) {
  return (
    <header className={cn('flex min-w-0 flex-col justify-between gap-4 lg:flex-row lg:items-start', className)}>
      <div className="min-w-0">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
          <h1 className="font-display text-2xl font-bold leading-8 tracking-tight text-on-surface sm:text-headline-md">{title}</h1>
          {badge}
        </div>
        {description ? <p className="mt-1 max-w-2xl font-body text-body-sm text-graphite">{description}</p> : null}
      </div>
      {actions ? <div className="flex min-w-0 flex-wrap items-center gap-2 lg:shrink-0 lg:justify-end">{actions}</div> : null}
    </header>
  );
}
