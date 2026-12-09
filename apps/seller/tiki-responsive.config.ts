import { defineConfig } from '@playwright/test';

// Synthetic API responses only; this suite never contacts a seller or changes Core data.
export default defineConfig({
  testDir: './e2e',
  testMatch: 'tiki-responsive.spec.ts',
  workers: 1,
  timeout: 90000,
  use: {
    baseURL: process.env.E2E_BASE_URL || 'http://127.0.0.1:5173',
    browserName: 'chromium',
    launchOptions: process.env.E2E_BROWSER_PATH ? { executablePath: process.env.E2E_BROWSER_PATH } : {},
  },
});
