// Bootstrap dependency locks when starting from an initial source export.
// Existing locks are respected; this is not a dependency-upgrade command.
import { existsSync } from 'node:fs';
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const root = new URL('../', import.meta.url);
const api = new URL('apps/api/', root);
const seller = new URL('apps/seller/', root);

function run(command, args, cwd) {
  const windowsNpm = process.platform === 'win32' && command === 'npm';
  // These npm subcommands are constants, not user input.
  const executable = windowsNpm ? (process.env.ComSpec || 'cmd.exe') : command;
  const parameters = windowsNpm ? ['/d', '/s', '/c', `npm ${args.join(' ')}`] : args;
  const result = spawnSync(executable, parameters, {
    cwd: fileURLToPath(cwd), stdio: 'inherit', shell: false,
  });
  if (result.error || result.status !== 0) {
    console.error(`Could not complete ${command}. Check the required version, PATH and network access.`);
    process.exit(result.status || 1);
  }
}

run('go', existsSync(new URL('go.sum', api)) ? ['mod', 'download'] : ['mod', 'tidy'], api);
run('npm', [existsSync(new URL('package-lock.json', seller)) ? 'ci' : 'install'], seller);
console.log('Dependency files are ready. Review and commit any newly generated lockfiles.');
