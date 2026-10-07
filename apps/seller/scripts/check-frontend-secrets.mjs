import { execFileSync } from 'node:child_process';
import { existsSync, readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = resolve(fileURLToPath(new URL('../../..', import.meta.url)));
const files = execFileSync('git', ['ls-files', '--cached', '--others', '--exclude-standard', '--', 'apps/seller'], { cwd: root, encoding: 'utf8' })
  .split(/\r?\n/)
  .filter(Boolean)
  .filter(file => !file.includes('/node_modules/') && !file.includes('\\node_modules\\') && !file.startsWith('apps/seller/dist/'));
const forbidden = /\bVITE_[A-Z0-9_]*(?:PASSWORD|SECRET|PRIVATE_KEY|API_KEY|TOKEN)\b|\b(?:VITE_OPENAI|VITE_NIXTLA|VITE_AWS_SECRET|VITE_DATABASE_URL)\b/i;
const unsafeSessionStorage = /\b(?:localStorage|sessionStorage)\s*\.\s*(?:setItem|getItem)\s*\([^\n)]*(?:auth|bearer|session|token)/i;
const findings = [];

for (const file of files) {
  if (!/\.(?:[cm]?[jt]sx?|json|ya?ml|env|html|css)$/i.test(file) || file.endsWith('.env.example') || file.endsWith('check-frontend-secrets.mjs')) continue;
  const absolutePath = resolve(root, file);
  if (!existsSync(absolutePath)) continue;
  const content = readFileSync(absolutePath, 'utf8');
  if (forbidden.test(content) || (!/\.test\.[cm]?[jt]sx?$/.test(file) && unsafeSessionStorage.test(content))) findings.push(file);
}

if (findings.length > 0) {
  console.error(`Frontend secret-name policy failed in ${findings.join(', ')}. Do not put secrets in VITE_* configuration.`);
  process.exit(1);
}

console.log(`PASS frontend secret-name policy (${files.length} tracked or untracked Seller files checked)`);
