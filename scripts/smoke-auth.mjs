import assert from 'node:assert/strict';

export async function smokeBearer(baseInput) {
  const base = baseInput instanceof URL ? baseInput : new URL(baseInput);
  const email = process.env.SMOKE_AUTH_EMAIL;
  const password = process.env.SMOKE_AUTH_PASSWORD;
  assert.ok(email, 'SMOKE_AUTH_EMAIL is required for authenticated smoke tests');
  assert.ok(password, 'SMOKE_AUTH_PASSWORD is required for authenticated smoke tests');

  const response = await fetch(new URL('/api/v1/auth/mobile/login', base), {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Origin: 'capacitor://localhost',
    },
    body: JSON.stringify({ email, password }),
    signal: AbortSignal.timeout(10000),
  });
  const body = await response.json();
  assert.equal(response.status, 200, `smoke auth failed with ${response.status}: ${body?.error?.code || 'unknown'}`);
  assert.equal(body.user?.role, 'ADMIN', 'smoke user must be ADMIN for write coverage');
  assert.ok(body.session_token, 'mobile login did not return an opaque session token');
  return `Bearer ${body.session_token}`;
}
