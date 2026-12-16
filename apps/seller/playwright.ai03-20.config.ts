import { defineConfig } from '@playwright/test';
import base from './playwright.ai03.config';
export default defineConfig({
  ...base,
  testMatch: 'unified-orders.visual.ts',
  outputDir: 'test-results/ai03-20-browser',
});
