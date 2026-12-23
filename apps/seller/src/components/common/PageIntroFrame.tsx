import type { ReactNode } from 'react';
import { cn } from '../../lib/cn';

/** Plain introduction area for screens that lay out their own heading. New screens use PageTitle. */
export function PageIntroFrame({ children, className }: { children: ReactNode; className?: string }) {
  return <header className={cn('relative min-w-0', className)}>{children}</header>;
}
