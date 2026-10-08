import { spawnSync } from 'node:child_process';
import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { arch, hostname, platform, release, version } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const app = join(root, 'apps', 'seller');
const evidenceDir = join(root, 'evidence', 'mobile');
const packageJson = JSON.parse(readFileSync(join(app, 'package.json'), 'utf8'));
const capacitorConfig = readFileSync(join(app, 'capacitor.config.ts'), 'utf8');
const timestamp = new Date().toISOString();
const requireNativeAPI = process.argv.includes('--require-native-api');
const requireNativeEvidence = process.argv.includes('--require-native-evidence');

function nativeAPIConfiguration() {
  const raw = process.env.VITE_API_URL?.trim() ?? '';
  if (!raw) return { status: 'BLOCKED', reason: 'VITE_API_URL is required for a packaged native build.' };
  try {
    const url = new URL(raw);
    const host = url.hostname.toLowerCase();
    if (url.protocol !== 'https:' || url.username || url.password || url.pathname !== '/' || url.search || url.hash ||
        host === 'localhost' || host === '::1' || /^127(?:\.\d{1,3}){3}$/.test(host)) {
      return { status: 'BLOCKED', reason: 'VITE_API_URL must be an origin-only, non-loopback HTTPS URL.' };
    }
    return { status: 'READY', origin: url.origin };
  } catch {
    return { status: 'BLOCKED', reason: 'VITE_API_URL is not a valid URL.' };
  }
}

mkdirSync(evidenceDir, { recursive: true });

function commandLabel(command, args = []) {
  return [command, ...args].join(' ');
}

function run(command, args = [], cwd = root) {
  try {
    const result = spawnSync(command, args, {
      cwd,
      encoding: 'utf8',
      windowsHide: true,
      shell: process.platform === 'win32',
    });
    const output = [result.stdout, result.stderr].filter(Boolean).join('').trim();
    return {
      command: commandLabel(command, args),
      cwd,
      status: typeof result.status === 'number' ? result.status : 1,
      output: output || (result.error?.message ?? ''),
    };
  } catch (error) {
    return {
      command: commandLabel(command, args),
      cwd,
      status: typeof error.status === 'number' ? error.status : 1,
      output: [error.stdout, error.stderr, error.message].filter(Boolean).join('').trim(),
    };
  }
}

function firstLine(result) {
  return result.output.split(/\r?\n/, 1)[0] || 'NOT_FOUND';
}

function isAvailable(result) {
  return result.status === 0;
}

function writeLog(name, lines) {
  writeFileSync(join(evidenceDir, name), `${lines.filter(Boolean).join('\n')}\n`, 'utf8');
}

const toolchain = {
  node: firstLine(run(process.execPath, ['--version'])),
  npm: firstLine(run(process.platform === 'win32' ? 'npm.cmd' : 'npm', ['--version'], app)),
  capacitor: firstLine(run(process.platform === 'win32' ? 'npx.cmd' : 'npx', ['cap', '--version'], app)),
  java: firstLine(run(process.platform === 'java' ? 'java' : 'java', ['-version'])),
  gradle: firstLine(run(process.platform === 'win32' ? 'gradle.bat' : 'gradle', ['--version'])),
  adb: firstLine(run(process.platform === 'win32' ? 'adb.exe' : 'adb', ['version'])),
  xcodebuild: firstLine(run('xcodebuild', ['-version'])),
};

const configChecks = [];
configChecks.push({ name: 'capacitor_webDir_is_dist', passed: /webDir:\s*['"]dist['"]/.test(capacitorConfig) });
configChecks.push({ name: 'capacitor_has_no_server_url', passed: !/server\s*:\s*\{[^}]*\burl\s*:/.test(capacitorConfig) });
configChecks.push({ name: 'production_bundle_exists', passed: existsSync(join(app, 'dist', 'index.html')) });
configChecks.push({ name: 'capacitor_dependencies_are_declared', passed: Boolean(packageJson.dependencies?.['@capacitor/core'] && packageJson.dependencies?.['@capacitor/android'] && packageJson.dependencies?.['@capacitor/ios']) });

const results = {
  generated_at: timestamp,
  commit: firstLine(run('git', ['rev-parse', 'HEAD'])),
  machine: { hostname: hostname(), platform: platform(), release: release(), arch: arch(), os_version: version() },
  toolchain,
  frontend: { status: 'NOT_RUN', checks: configChecks },
  native_api: nativeAPIConfiguration(),
  android: { status: 'NOT_RUN', project: existsSync(join(app, 'android')), build: null, run: null },
  ios: { status: process.platform === 'darwin' ? 'NOT_RUN' : 'BLOCKED', reason: process.platform === 'darwin' ? null : 'iOS native build requires macOS and Xcode; this machine is not macOS.' },
  browser_viewport: { status: 'NOT_NATIVE_EVIDENCE', note: 'Playwright mobile-web-viewport is browser evidence only; it is not Android or iOS native evidence.' },
};

const build = run(process.platform === 'win32' ? 'npm.cmd' : 'npm', ['run', 'build'], app);
writeLog('web-build.log', [`# ${timestamp}`, `$ ${build.command}`, build.output]);
results.frontend.status = isAvailable(build) && configChecks.every((check) => check.passed) ? 'PASS' : 'FAIL';
results.frontend.build = { status: build.status, output: build.output };

if (results.frontend.status === 'PASS') {
  if (!existsSync(join(app, 'android'))) {
    const add = run(process.platform === 'win32' ? 'npx.cmd' : 'npx', ['cap', 'add', 'android'], app);
    writeLog('android-add.log', [`# ${timestamp}`, `$ ${add.command}`, add.output]);
    results.android.project = existsSync(join(app, 'android'));
    if (!results.android.project) results.android.add = { status: 'FAIL', output: add.output };
  }

  if (results.android.project) {
    const sync = run(process.platform === 'win32' ? 'npx.cmd' : 'npx', ['cap', 'sync', 'android'], app);
    writeLog('android-sync.log', [`# ${timestamp}`, `$ ${sync.command}`, sync.output]);
    results.android.sync = { status: sync.status, output: sync.output };
  }
}

const sdkRoot = process.env.ANDROID_SDK_ROOT || process.env.ANDROID_HOME;
const adb = run(process.platform === 'win32' ? 'adb.exe' : 'adb', ['devices'], app);
const androidPrerequisites = [
  sdkRoot ? null : 'ANDROID_SDK_ROOT/ANDROID_HOME is not set',
  isAvailable(adb) ? null : 'adb is not available',
].filter(Boolean);

if (!results.android.project || results.frontend.status === 'FAIL') {
  results.android.status = 'BLOCKED';
  results.android.reason = results.frontend.status === 'FAIL' ? 'Production Web build/configuration failed.' : 'Capacitor Android project could not be generated.';
} else if (androidPrerequisites.length > 0) {
  results.android.status = 'BLOCKED';
  results.android.reason = androidPrerequisites.join('; ');
  results.android.run = { status: 'BLOCKED', reason: results.android.reason };
} else {
  const devices = adb.output.split(/\r?\n/).filter((line) => /^\S+\s+device$/.test(line));
  const gradle = join(app, 'android', process.platform === 'win32' ? 'gradlew.bat' : 'gradlew');
  if (!existsSync(gradle)) {
    results.android.status = 'BLOCKED';
    results.android.reason = 'Gradle wrapper is missing from the generated Android project.';
  } else {
    const assemble = run(gradle, ['assembleDebug'], join(app, 'android'));
    writeLog('android-build.log', [`# ${timestamp}`, `$ ${assemble.command}`, assemble.output]);
    results.android.build = { status: assemble.status, output: assemble.output };
    if (!isAvailable(assemble)) {
      results.android.status = 'FAIL';
      results.android.reason = 'Android debug APK build failed.';
    } else if (devices.length === 0) {
      results.android.status = 'BLOCKED';
      results.android.reason = 'Android SDK is available, but no emulator or USB device is connected.';
      results.android.run = { status: 'BLOCKED', reason: results.android.reason, devices: [] };
    } else {
      const apk = join(app, 'android', 'app', 'build', 'outputs', 'apk', 'debug', 'app-debug.apk');
      const install = run(process.platform === 'win32' ? 'adb.exe' : 'adb', ['install', '-r', apk], app);
      const launch = run(process.platform === 'win32' ? 'adb.exe' : 'adb', ['shell', 'am', 'start', '-n', 'com.datt.seller/.MainActivity'], app);
      const logcat = run(process.platform === 'win32' ? 'adb.exe' : 'adb', ['logcat', '-d', '-t', '300', '-s', 'Capacitor:V', 'chromium:W', 'AndroidRuntime:E'], app);
      writeLog('android-run.log', [`# ${timestamp}`, `$ ${install.command}`, install.output, `$ ${launch.command}`, launch.output, '$ adb logcat -d (filtered)', logcat.output]);
      results.android.run = { status: install.status === 0 && launch.status === 0 ? 'PASS' : 'FAIL', devices, install, launch, logcat: logcat.output };
      results.android.status = results.android.run.status;
    }
  }
}

if (process.platform === 'darwin') {
  const xcode = run('xcodebuild', ['-version']);
  const xcodeSelect = run('xcode-select', ['-p']);
  const simulator = run('xcrun', ['simctl', 'list', 'devices', 'available']);
  results.ios.toolchain = { xcode, xcodeSelect, simulator };
  results.ios.status = isAvailable(xcode) && isAvailable(xcodeSelect) ? 'READY_FOR_NATIVE_CHECK' : 'BLOCKED';
  if (results.ios.status === 'BLOCKED') results.ios.reason = 'Xcode command line tools are not available.';
  writeLog('ios-host-check.log', [`# ${timestamp}`, '$ xcodebuild -version', xcode.output, '$ xcode-select -p', xcodeSelect.output, '$ xcrun simctl list devices available', simulator.output]);
}

if (!existsSync(join(evidenceDir, 'android-run.log'))) {
  writeLog('android-run.log', [
    `# ${timestamp}`,
    `status=${results.android.status}`,
    results.android.reason ? `reason=${results.android.reason}` : '',
    'A native Android PASS requires a real APK build and emulator/device launch. Browser viewport tests do not satisfy this check.',
  ]);
}
writeLog('android-run-status.txt', [
  `# ${timestamp}`,
  `status=${results.android.status}`,
  results.android.reason ? `reason=${results.android.reason}` : '',
  'A native Android PASS requires a real APK build and emulator/device launch. Browser viewport tests do not satisfy this check.',
]);
writeFileSync(join(evidenceDir, 'mobile-verification.json'), `${JSON.stringify(results, null, 2)}\n`, 'utf8');
console.log(JSON.stringify(results, null, 2));

if (results.frontend.status === 'FAIL' || results.android.status === 'FAIL' ||
    (requireNativeAPI && results.native_api.status !== 'READY') ||
    (requireNativeEvidence && (results.native_api.status !== 'READY' || results.android.status !== 'PASS' || results.ios.status !== 'PASS'))) {
  process.exitCode = 1;
}
