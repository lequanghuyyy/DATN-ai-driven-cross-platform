// Used only during initial bootstrap. Pin direct npm dependencies to resolved lock versions.
import { readFileSync, writeFileSync } from 'node:fs';
const directory = new URL('../apps/seller/', import.meta.url);
const pkgPath = new URL('package.json', directory);
const lockPath = new URL('package-lock.json', directory);
const pkg = JSON.parse(readFileSync(pkgPath, 'utf8'));
const lock = JSON.parse(readFileSync(lockPath, 'utf8'));
for (const group of ['dependencies', 'devDependencies']) {
  for (const name of Object.keys(pkg[group] || {})) {
    const version = lock.packages[`node_modules/${name}`]?.version;
    if (!version) throw new Error(`Missing resolved version: ${name}`);
    pkg[group][name] = version;
    lock.packages[''][group][name] = version;
  }
}
writeFileSync(pkgPath, `${JSON.stringify(pkg, null, 2)}\n`);
writeFileSync(lockPath, `${JSON.stringify(lock, null, 2)}\n`);
