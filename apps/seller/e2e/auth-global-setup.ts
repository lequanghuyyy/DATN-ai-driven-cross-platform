import { request } from '@playwright/test';
import { mkdir, rm, writeFile } from 'node:fs/promises';
import { dirname } from 'node:path';
import { authStatePath } from './auth-state-path';

// All UI E2E cases exercise protected Seller App routes. Use the same real
// ADMIN created by the Compose smoke step, and keep web auth as HttpOnly cookie.
// No localStorage tokens, mocked auth responses, or disabled API guards.
export default async function setupAuthenticatedBrowser() {
  const email = process.env.E2E_AUTH_EMAIL;
  const password = process.env.E2E_AUTH_PASSWORD;
  if (!email || !password) {
    throw new Error('E2E_AUTH_EMAIL and E2E_AUTH_PASSWORD are required for authenticated Playwright tests.');
  }

  const baseURL = process.env.E2E_BASE_URL?.trim() || 'http://127.0.0.1:5173';
  const context = await request.newContext({
    baseURL,
    extraHTTPHeaders: { Origin: new URL(baseURL).origin },
  });

  try {
    const response = await context.post('/api/v1/auth/login', {
      data: { email, password },
    });
    if (response.status() !== 200) {
      throw new Error(`E2E web login failed (HTTP ${response.status()}). Check the seeded ADMIN and WEB_ORIGINS.`);
    }

    const state = await context.storageState();
    if (!state.cookies.some(cookie => cookie.name === 'datt_session' && cookie.httpOnly)) {
      throw new Error('E2E login did not set the expected HttpOnly web session cookie.');
    }

    await mkdir(dirname(authStatePath), { recursive: true, mode: 0o700 });
    await writeFile(authStatePath, JSON.stringify(state), { mode: 0o600 });
  } finally {
    await context.dispose();
  }

  // The GitHub Actions evidence artifact includes test-results. Never archive a
  // live session cookie, even if its account is a throwaway CI fixture.
  return async () => {
    await rm(authStatePath, { force: true });
  };
}
