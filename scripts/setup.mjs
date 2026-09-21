import { existsSync, readFileSync, writeFileSync } from 'node:fs';
import { randomBytes } from 'node:crypto';
import { fileURLToPath } from 'node:url';
const root = new URL('../', import.meta.url);
const target = new URL('.env', root);
if (existsSync(target)) {
  console.log('.env already exists; it was not overwritten.');
} else {
  const template = readFileSync(new URL('.env.example', root), 'utf8');
  writeFileSync(target, template.replace('CHANGE_ME_WITH_SETUP_SCRIPT', randomBytes(24).toString('hex')), { mode: 0o600, flag: 'wx' });
  console.log(`Created ${fileURLToPath(target)} with a random local password. Do not commit this file.`);
}
console.log('Next: docker compose up --build -d --wait');
