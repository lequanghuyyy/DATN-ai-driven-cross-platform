import { describe, expect, it } from 'vitest';
import { apiBase } from './env';

describe('public API environment', () => {
  it('uses the Vite proxy when no public API origin is configured', () => {
    expect(apiBase('')).toBe('');
  });

  it('normalizes an origin-only HTTP(S) base URL', () => {
    expect(apiBase('https://api.example.test/')).toBe('https://api.example.test');
  });

  it.each([
    'file:///tmp/api',
    'https://user:password@example.test',
    'https://api.example.test/api',
    'https://api.example.test?key=value',
    'https://api.example.test#fragment',
  ])('rejects unsafe public API configuration: %s', (value) => {
    expect(() => apiBase(value)).toThrow();
  });
});
