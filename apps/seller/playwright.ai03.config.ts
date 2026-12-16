import { defineConfig } from '@playwright/test';

// Isolated UI fixture runner: never authenticates against an operational backend.
export default defineConfig({
  testDir: './e2e',
  testMatch: 'listing-review.visual.ts',
  workers: 1,
  // A cold Vite transform on this Windows host can exceed the default 30s navigation budget.
  timeout: 60000,
  expect: { timeout: 10000 },
  reporter: [['list']],
  outputDir: 'test-results/ai03-16',
  use: { baseURL: 'http://127.0.0.1:5186', browserName: 'chromium' },
  webServer: {
    command: 'npm run dev -- --port 5186',
    url: 'http://127.0.0.1:5186',
    reuseExistingServer: false,
  },
  projects: [
    { name: 'desktop', use: { viewport: { width: 1440, height: 1000 } } },
    {
      name: 'mobile',
      use: {
        viewport: { width: 390, height: 844 },
        isMobile: true,
        hasTouch: true,
      },
    },
  ],
});
