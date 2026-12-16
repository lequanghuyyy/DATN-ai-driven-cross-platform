import { defineConfig } from '@playwright/test';
import base from './playwright.ai03.config';
export default defineConfig({
  ...base,
  testMatch: 'onboarding-wizard.visual.ts',
  outputDir: 'test-results/ai03-24-browser',
});
