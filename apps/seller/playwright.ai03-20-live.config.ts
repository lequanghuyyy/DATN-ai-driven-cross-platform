import { defineConfig } from '@playwright/test';
import base from './playwright.ai03.config';
export default defineConfig({
  ...base,
  testMatch: 'unified-orders.live.ts',
  outputDir: 'test-results/ai03-20-live-browser',
});
