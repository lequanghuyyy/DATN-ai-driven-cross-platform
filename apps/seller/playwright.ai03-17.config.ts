import { defineConfig } from '@playwright/test';
import base from './playwright.ai03.config';
export default defineConfig({
  ...base,
  testMatch: 'catalog-import.visual.ts',
  outputDir: 'test-results/ai03-17-ui',
});
