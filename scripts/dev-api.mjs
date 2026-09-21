// Local developer helper, not a general dotenv parser. Never prints env values.
import { readFileSync } from 'node:fs';
import { spawn } from 'node:child_process';
import { fileURLToPath } from 'node:url';
const root = new URL('../', import.meta.url);
let lines;
try { lines = readFileSync(new URL('.env', root), 'utf8'); }
catch { console.error('Run node scripts/setup.mjs first.'); process.exit(1); }
const vars = {};
for (const line of lines.split(/\r?\n/)) {
  const match = line.match(/^([A-Z_]+)=(.*)$/);
  if (match) vars[match[1]] = match[2].trim();
}
const env = { ...process.env, APP_ENV: 'development', HTTP_ADDR: `127.0.0.1:${vars.API_PORT || '8080'}`, DB_HOST: '127.0.0.1', DB_PORT: vars.POSTGRES_PORT || '5432', DB_NAME: vars.POSTGRES_DB || 'datt', DB_USER: vars.POSTGRES_USER || 'datt', DB_PASSWORD: vars.POSTGRES_PASSWORD, DB_SSLMODE: 'disable' };
const child = spawn('go', ['run', './cmd/server'], { cwd: fileURLToPath(new URL('apps/api/', root)), env, stdio: 'inherit', shell: false });
child.on('error', () => { console.error('Go could not start. Check Go version and PATH.'); process.exit(1); });
child.on('exit', code => process.exit(code ?? 1));
