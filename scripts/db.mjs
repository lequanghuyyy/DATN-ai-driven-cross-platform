// Cross-platform local CLI; uses root .env without logging credentials.
import { existsSync, readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { spawn } from 'node:child_process';
const root = new URL('../', import.meta.url);
let text;
try { text = readFileSync(new URL('.env', root), 'utf8'); }
catch { throw new Error('Run node scripts/setup.mjs first'); }
const vars = {};
for (const line of text.split(/\r?\n/)) {
  const m = line.match(/^([A-Z_]+)=(.*)$/);
  if (m) vars[m[1]] = m[2].trim();
}
const args = process.argv.slice(2);
if (!args.length) throw new Error('Usage: node scripts/db.mjs up|status|version|seed|seed-channels|down --confirm-destructive|reset-demo-stock --confirm-destructive');
const env = { ...process.env, APP_ENV: 'development', DB_HOST: '127.0.0.1', DB_PORT: vars.POSTGRES_PORT || '5432', DB_NAME: vars.POSTGRES_DB || 'datt', DB_USER: vars.POSTGRES_USER || 'datt', DB_PASSWORD: vars.POSTGRES_PASSWORD, DB_SSLMODE: 'disable' };
// Prefer the goose that scripts/server.mjs installed over requiring one on PATH.
const goose = fileURLToPath(new URL(`.local/bin/goose${process.platform === 'win32' ? '.exe' : ''}`, root));
if (!env.GOOSE_BIN && existsSync(goose)) env.GOOSE_BIN = goose;
const child = spawn('go', ['run', './cmd/dbtool', ...args], { cwd: fileURLToPath(new URL('apps/api/', root)), env, stdio: 'inherit', shell: false });
child.on('error', () => { console.error('Cannot start Go; install Go and goose or use Compose dbtools.'); process.exit(1); });
child.on('exit', code => process.exit(code ?? 1));
