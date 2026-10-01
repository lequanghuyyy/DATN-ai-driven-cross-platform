import type { ReactNode } from 'react';
import { cn } from '../../lib/cn';

export interface TabItem<T extends string> {
  value: T;
  label: ReactNode;
  disabled?: boolean;
}

export interface TabsProps<T extends string> {
  items: readonly TabItem<T>[];
  value: T;
  onValueChange: (value: T) => void;
  ariaLabel: string;
  className?: string;
}

export function Tabs<T extends string>({ ariaLabel, className, items, onValueChange, value }: TabsProps<T>) {
  return (
    <div className={cn('flex max-w-full gap-1 overflow-x-auto rounded-control bg-surface-container-low p-1', className)} role="tablist" aria-label={ariaLabel}>
      {items.map((item) => (
        <button
          key={item.value}
          type="button"
          role="tab"
          aria-selected={value === item.value}
          disabled={item.disabled}
          className={cn(
            'min-h-9 shrink-0 rounded-md px-3 font-body text-body-sm font-semibold transition-colors disabled:cursor-not-allowed disabled:opacity-50',
            value === item.value ? 'bg-pure-white text-on-surface shadow-sm' : 'text-graphite hover:text-on-surface',
          )}
          onClick={() => onValueChange(item.value)}
        >
          {item.label}
        </button>
      ))}
    </div>
  );
}
