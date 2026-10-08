import { execFileSync } from 'node:child_process';
import { existsSync, readFileSync, readdirSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = resolve(fileURLToPath(new URL('../../..', import.meta.url)));
const trackedFiles = execFileSync('git', ['ls-files', '--cached', '--others', '--exclude-standard', '--', 'apps/seller'], { cwd: root, encoding: 'utf8' })
  .split(/\r?\n/)
  .filter(Boolean)
  .filter(file => !file.includes('/node_modules/') && !file.includes('\\node_modules\\'));
const localEnvFiles = ['.env', '.env.local', '.env.development', '.env.production']
  .map(name => `apps/seller/${name}`)
  .filter(file => existsSync(resolve(root, file)));
const bundleFiles = [];
function collectBundleFiles(directory) {
  if (!existsSync(directory)) return;
  for (const entry of readdirSync(directory, { withFileTypes: true })) {
    const path = join(directory, entry.name);
    if (entry.isDirectory()) collectBundleFiles(path);
    else bundleFiles.push(path);
  }
}
collectBundleFiles(resolve(root, 'apps/seller/dist'));
const files = [...new Set([...trackedFiles, ...localEnvFiles, ...bundleFiles])];
const forbidden = /\bVITE_[A-Z0-9_]*(?:PASSWORD|SECRET|PRIVATE_KEY|API_KEY|TOKEN)\b|\b(?:VITE_OPENAI|VITE_NIXTLA|VITE_AWS_SECRET|VITE_DATABASE_URL)\b/i;
const viteVariable = /\bVITE_[A-Z0-9_]+\b/g;
const unsafeSessionStorage = /\b(?:localStorage|sessionStorage)\s*\.\s*(?:setItem|getItem)\s*\([^\n)]*(?:auth|bearer|session|token)/i;
const findings = [];

for (const file of files) {
  if (!/\.(?:[cm]?[jt]sx?|json|ya?ml|env|html|css)$/i.test(file) || file.endsWith('.env.example') || file.endsWith('check-frontend-secrets.mjs')) continue;
  const absolutePath = file.startsWith(root) ? file : resolve(root, file);
  if (!existsSync(absolutePath)) continue;
  const content = readFileSync(absolutePath, 'utf8');
  const variables = [...content.matchAll(viteVariable)].map(match => match[0]);
  const unexpectedViteVariable = variables.some(name => name !== 'VITE_API_URL');
  if (forbidden.test(content) || unexpectedViteVariable || (!/\.test\.[cm]?[jt]sx?$/.test(file) && unsafeSessionStorage.test(content))) findings.push(file);
}

if (findings.length > 0) {
  console.error(`Frontend secret-name policy failed in ${findings.join(', ')}. Do not put secrets in VITE_* configuration.`);
  process.exit(1);
}

console.log(`PASS frontend secret policy (${files.length} Seller source, local env, or bundle files checked)`);
