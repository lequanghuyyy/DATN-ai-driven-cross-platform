import { readFileSync, writeFileSync } from 'node:fs';
import { createInterface } from 'node:readline';

const env = new URL('../.env', import.meta.url);

function configure(origin) {
  if (!/^https:\/\/[a-z0-9-]+\.trycloudflare\.com$/.test(origin)) {
    throw new Error('Expected a Quick Tunnel HTTPS origin.');
  }
  const callback = origin + '/api/v1/integrations/lazada/oauth/callback';
  const contents = readFileSync(env, 'utf8');
  const setting = /^LAZADA_CALLBACK_URL=[^\r\n]*/gm;
  if (contents.match(setting)?.length !== 1) {
    throw new Error('Expected exactly one LAZADA_CALLBACK_URL in .env');
  }
  const updated = contents.replace(setting, 'LAZADA_CALLBACK_URL=' + callback);
  if (updated !== contents) writeFileSync(env, updated);
  console.log('Callback URL:', callback);
  console.log('Push URL:', origin + '/api/v1/webhooks/lazada');
}

if (process.argv[2]) {
  configure(process.argv[2].replace(/\/$/, ''));
} else {
  let origin, configured = false;
  for await (const line of createInterface({ input: process.stdin })) {
    console.error(line);
    origin ??= line.match(/https:\/\/[a-z0-9-]+\.trycloudflare\.com\b/)?.[0];
    if (!configured && origin && line.includes('Registered tunnel connection')) {
      configure(origin);
      configured = true;
    }
  }
  if (!configured) process.exitCode = 1;
}
