// Runs the OctoFlow server as ordinary processes, without Docker:
// portable PostgreSQL 17 + migrations + Go API + web app (+ optional Python AI services).
// Everything it generates lives in .local/ (ignored by Git).
import { spawn, spawnSync } from 'node:child_process';
import { randomBytes } from 'node:crypto';
import { existsSync, mkdirSync, readFileSync, renameSync, rmSync, writeFileSync } from 'node:fs';
import { createConnection } from 'node:net';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const windows = process.platform === 'win32';
const exe = windows ? '.exe' : '';
const local = join(root, '.local');
const bin = join(local, 'bin');
const data = join(local, 'pgdata');
const apiDir = join(root, 'apps', 'api');
const sellerDir = join(root, 'apps', 'seller');
const aiDir = join(root, 'apps', 'ai');
const pgPackage = join(root, 'scripts', 'postgres');
const GOOSE = 'v3.27.3';
const GOOSE_TAGS = 'no_clickhouse no_libsql no_mssql no_mysql no_sqlite3 no_vertica no_ydb no_azuresql';

const usage = `Cách dùng: node scripts/server.mjs [lệnh] [tùy chọn]

  start (mặc định)      Chạy PostgreSQL, migration, API và web. Ctrl+C để dừng.
    --no-web            Không chạy web, đủ dùng cho app Windows/macOS.
    --ai                Chạy thêm dịch vụ dự báo và giám sát đồng bộ (cần Python 3.12).
    --seed              Nạp dữ liệu mẫu còn thiếu trước khi chạy.
    --external-db       Dùng PostgreSQL đã cài sẵn theo POSTGRES_* trong .env.
  create-admin EMAIL    Tạo tài khoản ADMIN và in mật khẩu ngẫu nhiên một lần.
  stop                  Dừng PostgreSQL còn chạy nền.`;

const args = process.argv.slice(2);
const command = args[0] && !args[0].startsWith('--') ? args.shift() : 'start';
const email = command === 'create-admin' ? args.shift() : undefined;
const known = ['--no-web', '--ai', '--seed', '--external-db'];
const has = flag => args.includes(flag);
const say = message => console.log(`[octoflow] ${message}`);

function check(condition, message) { if (!condition) throw new Error(message); }

function run(file, argv, options = {}) {
  const result = spawnSync(file, argv, { stdio: 'inherit', ...options });
  check(!result.error, `Không chạy được ${file}: ${result.error?.message}`);
  check(result.status === 0, `${file} ${argv[0] ?? ''} thất bại (mã ${result.status}).`);
}

function portOpen(port) {
  return new Promise(done => {
    const socket = createConnection({ host: '127.0.0.1', port });
    const finish = open => { socket.destroy(); done(open); };
    socket.setTimeout(1000, () => finish(false));
    socket.once('connect', () => finish(true));
    socket.once('error', () => finish(false));
  });
}

function loadEnv() {
  const file = join(root, '.env');
  if (!existsSync(file)) run(process.execPath, [join(root, 'scripts', 'setup.mjs')]);
  const vars = {};
  for (const line of readFileSync(file, 'utf8').split(/\r?\n/)) {
    const match = line.match(/^([A-Z][A-Z0-9_]*)=(.*)$/);
    if (match && match[2].trim()) vars[match[1]] = match[2].trim();
  }
  check(vars.POSTGRES_PASSWORD && !vars.POSTGRES_PASSWORD.startsWith('CHANGE_ME'), 'Chạy node scripts/setup.mjs trước để tạo mật khẩu trong .env.');
  return vars;
}

function settings() {
  const vars = loadEnv();
  const db = {
    port: Number(vars.POSTGRES_PORT || 5432), name: vars.POSTGRES_DB || 'datt',
    user: vars.POSTGRES_USER || 'datt', password: vars.POSTGRES_PASSWORD,
  };
  check(/^\w+$/.test(db.name) && /^\w+$/.test(db.user), 'POSTGRES_DB và POSTGRES_USER chỉ được gồm chữ, số và dấu gạch dưới.');
  const apiPort = Number(vars.API_PORT || 8080);
  const webPort = Number(vars.WEB_PORT || 5173);
  // Compose-only values must not leak into the API process.
  const passthrough = Object.fromEntries(Object.entries(vars)
    .filter(([key]) => !/^(POSTGRES_|COMPOSE_|WORDPRESS_|WOOCOMMERCE_DB_)/.test(key)));
  if (/^http:\/\/wordpress\/?$/.test(passthrough.WOOCOMMERCE_DEVELOPMENT_INTERNAL_URL ?? '')) {
    // "wordpress" only resolves inside the Compose network; reach the store by its own URL.
    delete passthrough.WOOCOMMERCE_DEVELOPMENT_INTERNAL_URL;
    passthrough.WOOCOMMERCE_DEVELOPMENT_HOST_ALLOWLIST = 'localhost,127.0.0.1';
  }
  const origins = [webPort, apiPort].flatMap(port => [`http://localhost:${port}`, `http://127.0.0.1:${port}`]);
  const env = {
    ...process.env, ...passthrough,
    APP_ENV: 'development', HTTP_ADDR: `127.0.0.1:${apiPort}`, WEB_ORIGINS: origins.join(','),
    DB_HOST: '127.0.0.1', DB_PORT: String(db.port), DB_NAME: db.name, DB_USER: db.user,
    DB_PASSWORD: db.password, DB_SSLMODE: 'disable',
    GOOSE_BIN: join(bin, `goose${exe}`),
  };
  return { db, env, apiPort, webPort };
}

function postgresTools() {
  const os = windows ? 'windows' : process.platform;
  const folder = join(pgPackage, 'node_modules', '@embedded-postgres', `${os}-${process.arch}`);
  if (!existsSync(folder)) {
    say('Tải PostgreSQL 17 portable (chỉ lần đầu)…');
    run('npm', ['ci', '--no-audit', '--no-fund'], { cwd: pgPackage, shell: windows });
    check(existsSync(folder), `Chưa có PostgreSQL portable cho ${os}-${process.arch}. Hãy cài PostgreSQL 17 rồi dùng --external-db.`);
    // npm may skip install scripts; macOS/Linux libraries need these symlinks.
    if (!windows) run(process.execPath, [join('scripts', 'hydrate-symlinks.js')], { cwd: folder });
  }
  return name => join(folder, 'native', 'bin', name + exe);
}

function initialise(tool, db) {
  say('Khởi tạo cơ sở dữ liệu tại .local/pgdata…');
  // Build aside and rename, so an interrupted first run never leaves half a cluster behind.
  const staging = `${data}.new`;
  const passwordFile = join(local, `pw-${randomBytes(6).toString('hex')}`);
  rmSync(staging, { recursive: true, force: true });
  writeFileSync(passwordFile, db.password, { mode: 0o600 });
  try {
    run(tool('initdb'), ['-D', staging, '-U', db.user, `--pwfile=${passwordFile}`, '-A', 'scram-sha-256', '-E', 'UTF8',
      '--locale=C', '--locale-provider=builtin', '--builtin-locale=C.UTF-8'], { stdio: ['ignore', 'ignore', 'inherit'] });
  } finally { rmSync(passwordFile, { force: true }); }
  if (db.name !== 'postgres') {
    run(tool('postgres'), ['--single', '-D', staging, 'postgres'], { input: `CREATE DATABASE "${db.name}"\n`, stdio: ['pipe', 'ignore', 'inherit'] });
  }
  renameSync(staging, data);
}

const isRunning = tool => existsSync(data) && spawnSync(tool('pg_ctl'), ['status', '-D', data], { stdio: 'ignore' }).status === 0;

/** Returns true when this call started PostgreSQL, so the caller knows whether to stop it. */
async function startPostgres(tool, db) {
  if (isRunning(tool)) { say('PostgreSQL đang chạy sẵn.'); return false; }
  check(!await portOpen(db.port), `Cổng ${db.port} đang được dùng. Đổi POSTGRES_PORT trong .env, hoặc dùng --external-db nếu đó là PostgreSQL của bạn.`);
  if (!existsSync(data)) initialise(tool, db);
  // Detached: Ctrl+C must reach the API first and leave the database up until the API has closed.
  const status = await new Promise((done, fail) => {
    spawn(tool('pg_ctl'), ['start', '-w', '-D', data, '-l', join(local, 'postgres.log'), '-o', `-p ${db.port} -h 127.0.0.1`],
      { stdio: 'ignore', detached: true, windowsHide: true }).once('error', fail).once('exit', done);
  });
  check(status === 0, 'PostgreSQL không khởi động được. Xem .local/postgres.log.');
  say(`PostgreSQL chạy tại 127.0.0.1:${db.port}.`);
  return true;
}

const stopPostgres = tool => run(tool('pg_ctl'), ['stop', '-w', '-m', 'fast', '-D', data], { stdio: 'ignore' });

function buildTools(names) {
  mkdirSync(bin, { recursive: true });
  const env = { ...process.env, CGO_ENABLED: '0' };
  if (!existsSync(join(bin, `goose${exe}`))) {
    say('Cài goose (chỉ lần đầu)…');
    run('go', ['install', `-tags=${GOOSE_TAGS}`, `github.com/pressly/goose/v3/cmd/goose@${GOOSE}`], { env: { ...env, GOBIN: bin } });
  }
  say('Biên dịch API…');
  for (const name of names) run('go', ['build', '-mod=readonly', '-o', join(bin, name + exe), `./cmd/${name}`], { cwd: apiDir, env });
}

const dbtool = (argv, env) => run(join(bin, `dbtool${exe}`), argv, { cwd: apiDir, env });

function preparePython() {
  const venv = join(local, 'ai-venv');
  const python = windows ? join(venv, 'Scripts', 'python.exe') : join(venv, 'bin', 'python');
  const marker = join(venv, '.requirements');
  const requirements = readFileSync(join(aiDir, 'requirements-serve.txt'), 'utf8');
  if (existsSync(marker) && readFileSync(marker, 'utf8') === requirements) return python;
  say('Cài thư viện Python cho AI vào .local/ai-venv…');
  const [base, prefix] = windows ? ['py', ['-3.12']] : ['python3.12', []];
  run(base, [...prefix, '-m', 'venv', venv]);
  run(python, ['-m', 'pip', 'install', '--quiet', '--disable-pip-version-check', '--only-binary=:all:', '-r', join(aiDir, 'requirements-serve.txt')]);
  writeFileSync(marker, requirements);
  return python;
}

async function waitFor(url, child, seconds = 60) {
  for (let i = 0; i < seconds * 2; i++) {
    if (child.exitCode !== null) break;
    try { if ((await fetch(url)).ok) return; } catch { /* not listening yet */ }
    await new Promise(done => setTimeout(done, 500));
  }
  throw new Error(`Dịch vụ không sẵn sàng: ${url}`);
}

async function start() {
  const { db, env, apiPort, webPort } = settings();
  const web = !has('--no-web');
  const ports = [apiPort, ...(web ? [webPort] : []), ...(has('--ai') ? [8091, 8092] : [])];
  for (const port of ports) check(!await portOpen(port), `Cổng ${port} đang được dùng. Tắt chương trình đó hoặc đổi cổng trong .env.`);

  const python = has('--ai') ? preparePython() : null;
  if (web && !existsSync(join(sellerDir, 'node_modules'))) run('npm', ['ci', '--no-audit', '--no-fund'], { cwd: sellerDir, shell: windows });
  buildTools(['server', 'dbtool']);

  const tool = has('--external-db') ? null : postgresTools();
  const children = [];
  let ownsPostgres = false;
  let stopping = false;
  let requestStop;
  const stopRequested = new Promise(done => { requestStop = done; });
  const interrupt = () => { stopping = true; requestStop(); };
  process.on('SIGINT', interrupt);
  process.on('SIGTERM', interrupt);

  const launch = (name, file, argv, options) => {
    const child = spawn(file, argv, { stdio: 'inherit', ...options });
    children.push(child);
    child.once('error', error => { console.error(`[octoflow] ${name}: ${error.message}`); requestStop(); });
    child.once('exit', code => {
      if (!stopping) { console.error(`[octoflow] ${name} đã dừng (mã ${code}).`); process.exitCode = 1; }
      requestStop();
    });
    return child;
  };

  try {
    if (tool) ownsPostgres = await startPostgres(tool, db);
    dbtool(['up'], env);
    if (has('--seed')) dbtool(['seed'], env);
    if (python) {
      const uvicorn = (app, port) => ['-m', 'uvicorn', app, '--host', '127.0.0.1', '--port', String(port), '--no-access-log'];
      const aiEnv = { ...process.env, SHOP_MODEL_DIR: join(aiDir, 'artifacts', 'forecast', 'shop-hm') };
      const forecast = launch('Dự báo', python, uvicorn('forecast.serve:app', 8092), { cwd: aiDir, env: aiEnv });
      const health = launch('Giám sát đồng bộ', python, uvicorn('sync_health.serve:app', 8091), { cwd: aiDir, env: aiEnv });
      await Promise.all([waitFor('http://127.0.0.1:8092/health', forecast), waitFor('http://127.0.0.1:8091/health', health)]);
      env.AI_LOCAL_URL = 'http://127.0.0.1:8092';
      env.AI_SYNC_HEALTH_URL = 'http://127.0.0.1:8091';
    }
    const api = launch('API', join(bin, `server${exe}`), [], { cwd: apiDir, env });
    await waitFor(`http://127.0.0.1:${apiPort}/health/ready`, api);
    if (web) {
      const vite = launch('Web', process.execPath, [join('node_modules', 'vite', 'bin', 'vite.js'), '--host', '127.0.0.1'],
        { cwd: sellerDir, env: { ...process.env, API_PORT: String(apiPort), WEB_PORT: String(webPort), VITE_API_URL: '' } });
      await waitFor(`http://127.0.0.1:${webPort}/`, vite);
    }
    say(`Sẵn sàng. API: http://127.0.0.1:${apiPort}${web ? ` · Web: http://127.0.0.1:${webPort}` : ''}. Nhấn Ctrl+C để dừng.`);
    await stopRequested;
  } finally {
    stopping = true;
    say('Đang dừng…');
    await Promise.all(children.map(child => new Promise(done => {
      if (child.exitCode !== null || child.signalCode !== null || !child.pid) return done();
      child.once('exit', done);
      // On Windows the console already delivered Ctrl+C; kill() there is immediate, so allow time to finish.
      if (!windows) child.kill('SIGTERM');
      setTimeout(() => child.kill('SIGKILL'), 5000).unref();
    })));
    if (tool && ownsPostgres) stopPostgres(tool);
  }
}

async function createAdmin() {
  check(/^\S+@\S+$/.test(email ?? ''), usage);
  const { db, env } = settings();
  buildTools(['dbtool']);
  const tool = has('--external-db') ? null : postgresTools();
  const owns = tool ? await startPostgres(tool, db) : false;
  try {
    dbtool(['up'], env);
    const password = randomBytes(12).toString('base64url');
    dbtool(['create-user', email, 'ADMIN'], { ...env, AUTH_PASSWORD: password });
    say(`Mật khẩu (chỉ hiện một lần): ${password}`);
  } finally { if (owns) stopPostgres(tool); }
}

try {
  mkdirSync(local, { recursive: true });
  if (has('--help') || !['start', 'create-admin', 'stop'].includes(command) || args.some(arg => !known.includes(arg))) {
    console.log(usage);
    if (!has('--help')) process.exitCode = 2;
  } else if (command === 'start') await start();
  else if (command === 'create-admin') await createAdmin();
  else {
    const tool = postgresTools();
    if (isRunning(tool)) { stopPostgres(tool); say('Đã dừng PostgreSQL.'); } else say('PostgreSQL không chạy.');
  }
} catch (error) {
  console.error(`[octoflow] ${error.message}`);
  process.exitCode = 1;
}
