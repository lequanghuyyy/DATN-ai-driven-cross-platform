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
    <header className={cn('mb-7 flex flex-col justify-between gap-5 md:flex-row md:items-end', className)}>
      <div className="min-w-0">
        <p className="mb-2 font-body text-caption font-semibold uppercase tracking-[0.13em] text-graphite">{eyebrow}</p>
        <h1 className="m-0 whitespace-nowrap font-display text-2xl sm:text-3xl lg:text-headline-md font-bold leading-[1.08] tracking-[-0.035em] text-on-surface">{title}</h1>
        <p className="mt-3 max-w-2xl font-body text-base leading-6 text-on-surface-variant">{description}</p>
      </div>
      {children ? <div className="shrink-0">{children}</div> : null}
    </header>
  );
}
