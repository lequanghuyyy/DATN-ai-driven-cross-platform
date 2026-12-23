// Builds the shared React app into apps/desktop/renderer, separate from the mobile dist/.
import { spawnSync } from 'node:child_process';
import { existsSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const desktop = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const seller = resolve(desktop, '..', 'seller');
if (!existsSync(join(seller, 'node_modules'))) {
  console.error('Chạy npm ci trong apps/seller trước.');
  process.exit(1);
}
// The desktop shell proxies /api, so a mobile VITE_API_URL must never be baked in here.
const env = { ...process.env, VITE_API_URL: '' };
for (const argv of [
  [join('node_modules', 'typescript', 'bin', 'tsc'), '--noEmit'],
  [join('node_modules', 'vite', 'bin', 'vite.js'), 'build', '--outDir', join(desktop, 'renderer'), '--emptyOutDir'],
]) {
  const { status } = spawnSync(process.execPath, argv, { cwd: seller, env, stdio: 'inherit' });
  if (status !== 0) process.exit(status ?? 1);
}
