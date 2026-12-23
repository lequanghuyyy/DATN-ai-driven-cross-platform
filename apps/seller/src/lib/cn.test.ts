import { describe, expect, it } from 'vitest';
import { cn } from './cn';

describe('OctoFlow typography class merging', () => {
  it('keeps the custom font size when applying a text color', () => {
    expect(cn('text-caption', 'text-graphite')).toBe('text-caption text-graphite');
    expect(cn('text-body-sm', 'text-on-surface')).toBe('text-body-sm text-on-surface');
  });

  it('replaces a font size independently of its color', () => {
    expect(cn('text-headline-md text-graphite', 'text-body-sm')).toBe('text-graphite text-body-sm');
    expect(cn('text-sm text-error', 'text-caption text-on-surface')).toBe('text-caption text-on-surface');
  });
});
