import { clsx, type ClassValue } from 'clsx';
import { extendTailwindMerge, twMerge } from 'tailwind-merge';
import { Capacitor } from '@capacitor/core';

const merge = extendTailwindMerge({
  extend: {
    classGroups: {
      'font-size': [{ text: ['caption', 'body-sm', 'subheading', 'headline-md'] }],
    },
  },
});

export function cn(...inputs: ClassValue[]): string {
  const classes = clsx(inputs);
  return Capacitor.isNativePlatform() ? merge(classes) : twMerge(classes);
}
