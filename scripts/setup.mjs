import { existsSync, readFileSync, writeFileSync } from 'node:fs';
import { randomBytes } from 'node:crypto';
import { fileURLToPath } from 'node:url';
const root = new URL('../', import.meta.url);
const target = new URL('.env', root);
const template = readFileSync(new URL('.env.example', root), 'utf8');
const secretKeys = new Map([
  ['POSTGRES_PASSWORD', 'CHANGE_ME_WITH_SETUP_SCRIPT'],
  ['WOOCOMMERCE_DB_PASSWORD', 'CHANGE_ME_WOOCOMMERCE_DB_WITH_SETUP_SCRIPT'],
  ['WOOCOMMERCE_DB_ROOT_PASSWORD', 'CHANGE_ME_WOOCOMMERCE_ROOT_WITH_SETUP_SCRIPT'],
  ['WORDPRESS_ADMIN_PASSWORD', 'CHANGE_ME_WORDPRESS_ADMIN_WITH_SETUP_SCRIPT'],
]);
const adminUserPlaceholder = 'CHANGE_ME_ADMIN_USER_WITH_SETUP_SCRIPT';
const adminEmailPlaceholder = 'CHANGE_ME_ADMIN_EMAIL_WITH_SETUP_SCRIPT';
const envKeys = ['WORDPRESS_PORT', 'WOOCOMMERCE_DB_NAME', 'WOOCOMMERCE_DB_USER', 'WORDPRESS_ADMIN_USER', 'WORDPRESS_ADMIN_EMAIL', ...secretKeys.keys()];
const generatedPassword = () => randomBytes(24).toString('hex');
const templateValue = (key) => template.split(/\r?\n/).find((line) => line.startsWith(`${key}=`))?.slice(key.length + 1);

let contents;
const existed = existsSync(target);
if (existed) {
  contents = readFileSync(target, 'utf8');
} else {
  contents = template;
}

const lines = contents.split(/\r?\n/);
if (process.argv.includes('--ai03')) {
  // Opt in locally. A clean checkout/CI has no frozen model artifacts.
  const options = {
    COMPOSE_PATH_SEPARATOR: ',',
    COMPOSE_FILE: 'compose.yaml,compose.ai03.yaml',
    SKU_MATCHER_API_KEY: generatedPassword(),
    AI03_GRANT_SINGLE_ADMIN: process.argv.includes('--grant-single-admin') ? 'true' : 'false',
  };
  for (const [key, value] of Object.entries(options)) {
    const index = lines.findIndex(line => line.startsWith(key + '='));
    const current = lines[index]?.slice(key.length + 1);
    if (index < 0) lines.push(key + '=' + value);
    else if (!current) lines[index] = key + '=' + value;
    else if (key.startsWith('COMPOSE_') && current !== value)
      throw new Error('Existing ' + key + ' conflicts with the AI-03 stack. No changes written.');
    else if (key === 'AI03_GRANT_SINGLE_ADMIN' && value === 'true') lines[index] = key + '=true';
  }
}
const existingAdminUser = lines.find((line) => line.startsWith('WORDPRESS_ADMIN_USER='))?.slice('WORDPRESS_ADMIN_USER='.length);
const generatedAdminUser = existingAdminUser && existingAdminUser !== adminUserPlaceholder
  ? existingAdminUser
  : `octoflow-${randomBytes(4).toString('hex')}`;
const localDefaults = new Map([
  ['WORDPRESS_ADMIN_USER', generatedAdminUser],
  ['WORDPRESS_ADMIN_EMAIL', `${generatedAdminUser}@octoflow.test`],
]);
for (const key of envKeys) {
  const index = lines.findIndex((line) => line.startsWith(`${key}=`));
  const current = index === -1 ? undefined : lines[index].slice(key.length + 1);
  const placeholder = secretKeys.get(key);
  if (index === -1) {
    const value = placeholder ? generatedPassword() : (localDefaults.get(key) ?? templateValue(key));
    lines.push(`${key}=${value}`);
  } else if (placeholder && (!current || current === placeholder)) {
    lines[index] = `${key}=${generatedPassword()}`;
  } else if (key === 'WORDPRESS_ADMIN_USER' && (!current || current === adminUserPlaceholder)) {
    lines[index] = `${key}=${generatedAdminUser}`;
  } else if (key === 'WORDPRESS_ADMIN_EMAIL' && (!current || current === adminEmailPlaceholder)) {
    lines[index] = `${key}=${generatedAdminUser}@octoflow.test`;
  }
}

contents = `${lines.join('\n').replace(/\n+$/, '')}\n`;
writeFileSync(target, contents, { mode: 0o600, flag: existed ? 'w' : 'wx' });
console.log(`${existed ? 'Updated' : 'Created'} ${fileURLToPath(target)} with local development passwords. Existing non-placeholder values were preserved. Do not commit this file.`);
console.log(process.argv.includes('--ai03') ? 'Next: docker compose up' : 'Next: node scripts/server.mjs (no Docker) or docker compose up --build -d --wait');
