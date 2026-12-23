import type { ReactNode } from 'react';
import { cn } from '../../lib/cn';

export interface PageHeaderProps {
  eyebrow: string;
  title: string;
  description: string;
  children?: ReactNode;
  className?: string;
}

export function PageHeader({ children, className, description, eyebrow, title }: PageHeaderProps) {
  return (
    <header className={cn('mb-6 flex flex-col justify-between gap-4 md:flex-row md:items-start native:mb-4 native:gap-3', className)}>
      <div className="min-w-0">
        <p className="mb-1 font-body text-caption font-semibold text-channel-accent-ink">{eyebrow}</p>
        <h1 className="m-0 font-display text-2xl font-bold leading-8 tracking-tight text-on-surface sm:text-headline-md">{title}</h1>
        <p className="mt-1 max-w-2xl font-body text-body-sm text-graphite">{description}</p>
      </div>
      {children ? <div className="shrink-0 md:pl-4">{children}</div> : null}
    </header>
  );
}
