import { defineConfig } from '@playwright/test';
import base from './playwright.ai03.config';
export default defineConfig({
  ...base,
  testMatch: 'catalog-import.live.ts',
  timeout: 90000,
  expect: { timeout: 15000 },
  outputDir: 'test-results/ai03-17-live-browser',
});
