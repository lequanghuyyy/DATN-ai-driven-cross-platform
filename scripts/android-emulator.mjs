// Builds the Android app against the API on this computer, installs it on an emulator (MuMu, Android Studio…)
// and keeps the HTTPS bridge open. Start the API first: node scripts/server.mjs
import { spawn, spawnSync } from 'node:child_process';
import { copyFileSync, existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { parseAdbDevices } from './android-device.mjs';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const windows = process.platform === 'win32';
const exe = windows ? '.exe' : '';
const local = join(root, '.local');
const seller = join(root, 'apps', 'seller');
const android = join(seller, 'android');
const tls = join(local, 'devtls');
const overlay = join(tls, 'android');
const devtls = join(local, 'bin', `devtls${exe}`);
const apk = join(android, 'app', 'build', 'outputs', 'apk', 'debug', 'app-debug.apk');
const ORIGIN = 'https://10.0.2.2:8443';
const args = process.argv.slice(2);
const option = name => { const i = args.indexOf(name); return i < 0 ? undefined : args[i + 1]; };

function run(file, argv, options = {}) {
  const result = spawnSync(file, argv, { stdio: 'inherit', ...options });
  if (result.error || result.status !== 0) throw new Error(`Lỗi khi chạy ${file} ${argv[0]}: ${result.error?.message ?? `mã ${result.status}`}`);
  return result.stdout?.toString() ?? '';
}

function certificates() {
  run('go', ['build', '-o', devtls, './cmd/devtls'], { cwd: join(root, 'apps', 'api'), env: { ...process.env, CGO_ENABLED: '0' } });
  if (!existsSync(join(tls, 'ca.crt'))) run(devtls, ['init', tls]);
  // Merged only when the Gradle property below is set, so an ordinary APK never trusts this CA.
  mkdirSync(join(overlay, 'res', 'xml'), { recursive: true });
  mkdirSync(join(overlay, 'res', 'raw'), { recursive: true });
  copyFileSync(join(tls, 'ca.crt'), join(overlay, 'res', 'raw', 'octoflow_dev_ca.crt'));
  writeFileSync(join(overlay, 'AndroidManifest.xml'), `<manifest xmlns:android="http://schemas.android.com/apk/res/android">
  <application android:networkSecurityConfig="@xml/octoflow_dev_network" />
</manifest>\n`);
  writeFileSync(join(overlay, 'res', 'xml', 'octoflow_dev_network.xml'), `<network-security-config>
  <domain-config><domain>10.0.2.2</domain><trust-anchors><certificates src="@raw/octoflow_dev_ca" /></trust-anchors></domain-config>
</network-security-config>\n`);
}

function connect(adb) {
  const serial = option('--serial');
  if (serial?.includes(':')) run(adb, ['connect', serial]);
  // MuMu listens on 16384 but adb does not find that port by itself.
  else if (!serial) spawnSync(adb, ['connect', '127.0.0.1:16384'], { stdio: 'ignore', timeout: 10000 });
  const online = parseAdbDevices(run(adb, ['devices'], { stdio: 'pipe' })).filter(device => device.status === 'device');
  const found = serial ? online.find(device => device.serial === serial)
    : online.find(device => device.serial.startsWith('emulator-')) ?? online.find(device => device.serial === '127.0.0.1:16384');
  if (!found) throw new Error('Không thấy máy ảo Android. Mở MuMu trước, hoặc truyền --serial 127.0.0.1:<cổng ADB>.');
  return found.serial;
}

async function main() {
  if (args.includes('--help')) return console.log('Cách dùng: node scripts/android-emulator.mjs [--skip-build] [--serial <ADB>]');
  const bundled = join(local, 'android-sdk');
  const sdk = process.env.ANDROID_HOME || process.env.ANDROID_SDK_ROOT || (existsSync(bundled) ? bundled : '');
  if (!sdk) throw new Error('Chưa có Android SDK. Đặt ANDROID_HOME hoặc cài vào .local/android-sdk (xem docs/da-nen-tang.md).');
  const adb = join(sdk, 'platform-tools', `adb${exe}`);
  const serial = connect(adb);
  console.log(`Máy ảo: ${serial}`);

  const env = existsSync(join(root, '.env')) ? readFileSync(join(root, '.env'), 'utf8') : '';
  const api = `http://127.0.0.1:${env.match(/^API_PORT=(\d+)/m)?.[1] ?? 8080}`;
  const ready = await fetch(`${api}/health/ready`).then(reply => reply.ok, () => false);
  if (!ready) throw new Error(`API chưa chạy tại ${api}. Mở cửa sổ khác và chạy: node scripts/server.mjs`);

  certificates();
  if (!args.includes('--skip-build') || !existsSync(apk)) {
    run('npm', ['run', 'build'], { cwd: seller, shell: windows, env: { ...process.env, VITE_API_URL: ORIGIN } });
    run('npx', ['cap', 'sync', 'android'], { cwd: seller, shell: windows });
    const java = process.env.JAVA_HOME ? join(process.env.JAVA_HOME, 'bin', `java${exe}`) : 'java';
    run(java, ['-cp', join(android, 'gradle', 'wrapper', 'gradle-wrapper.jar'), 'org.gradle.wrapper.GradleWrapperMain',
      'assembleDebug', '--no-daemon', `-PoctoflowDevOverlay=${overlay}`], { cwd: android, env: { ...process.env, ANDROID_HOME: sdk } });
  }

  const bridge = spawn(devtls, ['serve', tls, '127.0.0.1:8443', api], { stdio: 'inherit' });
  const ended = new Promise(done => bridge.once('exit', done));
  process.once('exit', () => bridge.kill());
  run(adb, ['-s', serial, 'install', '-r', apk]);
  run(adb, ['-s', serial, 'shell', 'am', 'start', '-n', 'com.datt.seller/.MainActivity']);
  console.log('App đã mở trên máy ảo. Giữ cửa sổ này khi dùng app, nhấn Ctrl+C để dừng.');
  process.once('SIGINT', () => bridge.kill());
  await ended;
}

main().catch(error => { console.error(error.message); process.exit(1); });
