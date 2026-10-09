// Build and run the checked-in Capacitor Android app using the Android SDK CLI,
// JDK 21+, Gradle Wrapper and a USB-connected Android phone. Android Studio is not required.
// This script never records credentials, changes Android security settings, or uses a dev server.
import { spawnSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { existsSync, readFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const appDir = join(root, 'apps', 'seller');
const androidDir = join(appDir, 'android');
const apkPath = join(androidDir, 'app', 'build', 'outputs', 'apk', 'debug', 'app-debug.apk');
const appId = 'com.datt.seller';
const activity = appId + '/.MainActivity';
const platformIsWindows = process.platform === 'win32';

export function validateNativeApi(raw) {
  if (!raw || !raw.trim()) return 'Thiếu VITE_API_URL: cần HTTPS origin của Go API truy cập được từ điện thoại.';
  try {
    const url = new URL(raw.trim());
    const host = url.hostname.toLowerCase().replace(/^\[|\]$/g, '').replace(/\.$/, '');
    if (url.protocol !== 'https:' || url.username || url.password || url.search || url.hash ||
        url.pathname !== '/' || host === 'localhost' || host === '::1' ||
        /^127(?:\.\d{1,3}){3}$/.test(host)) {
      return 'VITE_API_URL phải là HTTPS origin không chứa đường dẫn, credentials hoặc địa chỉ loopback.';
    }
  } catch {
    return 'VITE_API_URL không phải URL hợp lệ.';
  }
  return null;
}

export function parseAdbDevices(output) {
  return output.split(/\r?\n/)
    .map(line => line.trim())
    .filter(line => line && !line.startsWith('List of devices') && !line.startsWith('*'))
    .map(line => {
      const match = line.match(/^(\S+)\s+(device|unauthorized|offline|no permissions)(?:\s|$)/);
      return match ? { serial: match[1], status: match[2] } : null;
    })
    .filter(Boolean);
}

export function selectDevice(devices, requestedSerial = '') {
  const online = devices.filter(device => device.status === 'device');
  if (requestedSerial) {
    const match = online.find(device => device.serial === requestedSerial);
    if (!match) throw new Error('ADB không tìm thấy thiết bị đã được cấp quyền với serial được chọn: ' + requestedSerial);
    return match.serial;
  }
  if (online.length === 1) return online[0].serial;
  if (online.length > 1) throw new Error('Nhiều thiết bị ADB đang kết nối; chọn bằng --serial <serial> hoặc ANDROID_SERIAL.');
  const blocked = devices.map(device => device.serial + ' (' + device.status + ')').join(', ');
  throw new Error('Chưa có thiết bị Android được cấp quyền ADB. ' + (blocked || 'Bật USB debugging, kết nối USB và chấp nhận RSA prompt trên điện thoại.'));
}

export function parseJavaMajor(output) {
  const match = output.match(/\bversion\s+"?(\d+)/) || output.match(/\bopenjdk\s+(\d+)/);
  if (!match) return null;
  const major = Number(match[1]);
  return major === 1 ? Number(output.match(/version\s+"1\.(\d+)/)?.[1] ?? 1) : major;
}

function execute(command, args, options = {}) {
  const proc = spawnSync(command, args, {
    cwd: options.cwd ?? root,
    encoding: options.capture ? 'utf8' : undefined,
    stdio: options.capture ? 'pipe' : 'inherit',
    shell: options.shell ?? false,
    windowsHide: true,
    env: process.env,
  });
  if (proc.error) throw new Error(options.title + ': ' + proc.error.message);
  if (proc.status !== 0) {
    if (options.capture) throw new Error(options.title + ' thất bại: ' + (proc.stderr || proc.stdout || '').trim());
    throw new Error(options.title + ' thất bại (exit code ' + String(proc.status) + ').');
  }
  return options.capture ? String(proc.stdout || '') + String(proc.stderr || '') : '';
}

function printCheck(label, passed, detail) {
  console.log((passed ? '[PASS] ' : '[FAIL] ') + label + (detail ? ': ' + detail : ''));
  return passed;
}

function javaExecutable() {
  return process.env.JAVA_HOME
    ? join(process.env.JAVA_HOME, 'bin', platformIsWindows ? 'java.exe' : 'java')
    : 'java';
}

function sdkDirectory() {
  return process.env.ANDROID_HOME || process.env.ANDROID_SDK_ROOT || '';
}

function checkEnvironment({ installOnly = false } = {}) {
  const sdk = sdkDirectory();
  const errors = [];
  const info = (name, passed, detail, hint) => {
    if (!printCheck(name, passed, detail)) errors.push(hint);
  };
  const adb = sdk ? join(sdk, 'platform-tools', platformIsWindows ? 'adb.exe' : 'adb') : '';
  info('ANDROID_HOME / ANDROID_SDK_ROOT', Boolean(sdk && existsSync(sdk)), sdk || 'chưa cấu hình',
    'Cài Android SDK Command-line Tools và đặt ANDROID_HOME vào thư mục SDK.');
  info('ADB / platform-tools', Boolean(adb && existsSync(adb)), '',
    'Chạy sdkmanager "platform-tools" và kết nối điện thoại với USB debugging.');
  if (!installOnly) {
    info('Node.js >= 24', Number(process.versions.node.split('.')[0]) >= 24, process.version,
      'Cài Node.js 24 theo .nvmrc của dự án.');
    const java = javaExecutable();
    let version = null;
    try {
      version = parseJavaMajor(execute(java, ['-version'], { capture: true, title: 'Java version' }));
    } catch {
      // Report the environment failure, without invoking Gradle.
    }
    info('JDK >= 21', version !== null && version >= 21, version === null ? 'không tìm thấy Java' : 'Java ' + version,
      'Cài JDK 21 và cấu hình JAVA_HOME/PATH. Capacitor 8 Android cần Java 21.');
    info('Android Platform 36', Boolean(sdk && existsSync(join(sdk, 'platforms', 'android-36', 'android.jar'))), '',
      'Chạy sdkmanager "platforms;android-36".');
    info('Android Build Tools 36.0.0', Boolean(sdk && existsSync(join(sdk, 'build-tools', '36.0.0'))), '',
      'Chạy sdkmanager "build-tools;36.0.0".');
    info('Android Command-line Tools', Boolean(sdk && existsSync(join(sdk, 'cmdline-tools', 'latest', 'bin', platformIsWindows ? 'sdkmanager.bat' : 'sdkmanager'))), '',
      'Đặt Android command-line tools ở ANDROID_HOME/cmdline-tools/latest/.');
    info('Capacitor dependency', existsSync(join(appDir, 'node_modules', '@capacitor', 'cli', 'package.json')), '',
      'Chạy npm ci trong apps/seller.');
    info('Checked-in Gradle wrapper', existsSync(join(androidDir, 'gradle', 'wrapper', 'gradle-wrapper.jar')) &&
      existsSync(join(androidDir, platformIsWindows ? 'gradlew.bat' : 'gradlew')), '',
      'Khôi phục Android Gradle Wrapper từ repo; không cần cài Gradle toàn cục.');
    const configError = validateNativeApi(process.env.VITE_API_URL || '');
    info('HTTPS Go API origin', !configError, configError ? configError : 'đúng định dạng',
      'Đặt VITE_API_URL=https://<backend-truy-cap-duoc-tu-dien-thoai>; không dùng localhost, HTTP hoặc API keys.');
  }
  if (errors.length) {
    console.error('\nCần xử lý trước khi tiếp tục:');
    for (const e of errors) console.error('- ' + e);
    return { ok: false, adb, sdk };
  }
  return { ok: true, adb, sdk };
}

function listDevices(adb) {
  const output = execute(adb, ['devices', '-l'], { capture: true, title: 'adb devices' });
  return parseAdbDevices(output);
}

function selectedDevice(adb, serial) {
  const devices = listDevices(adb);
  console.log('ADB devices: ' + (devices.map(d => d.serial + ' [' + d.status + ']').join(', ') || '(none)'));
  return selectDevice(devices, serial);
}

function adbCommand(adb, serial, args, title) {
  return execute(adb, ['-s', serial, ...args], { title });
}

function buildApk() {
  const error = validateNativeApi(process.env.VITE_API_URL || '');
  if (error) throw new Error(error);
  console.log('\nBuilding the React production bundle (no Vite dev server)...');
  execute(platformIsWindows ? 'npm.cmd' : 'npm', ['run', 'build'], {
    cwd: appDir, title: 'Frontend build', shell: platformIsWindows,
  });
  console.log('\nChecking the generated bundle for forbidden client secrets...');
  execute(platformIsWindows ? 'npm.cmd' : 'npm', ['run', 'check:secrets'], {
    cwd: appDir, title: 'Frontend secret scan', shell: platformIsWindows,
  });
  console.log('\nSyncing production web assets into the Android native project...');
  execute(platformIsWindows ? 'npm.cmd' : 'npm', ['exec', '--', 'cap', 'sync', 'android'], {
    cwd: appDir, title: 'Capacitor Android sync', shell: platformIsWindows,
  });
  console.log('\nBuilding Android DEBUG APK using the checked-in Gradle Wrapper...');
  execute(javaExecutable(), ['-cp', join(androidDir, 'gradle', 'wrapper', 'gradle-wrapper.jar'),
    'org.gradle.wrapper.GradleWrapperMain', 'assembleDebug', '--no-daemon'], {
    cwd: androidDir, title: 'Gradle assembleDebug',
  });
  if (!existsSync(apkPath)) throw new Error('Gradle kết thúc nhưng không tìm thấy debug APK: ' + apkPath);
  const digest = createHash('sha256').update(readFileSync(apkPath)).digest('hex');
  console.log('\nAPK: ' + apkPath);
  console.log('APK SHA-256: ' + digest);
  console.log('Debug APK được ký bằng debug signing key của Android/Gradle, chỉ dùng để test; không phải release APK.');
}

function installAndLaunch(adb, serial, restartOnly) {
  const device = selectedDevice(adb, serial);
  if (!restartOnly) {
    if (!existsSync(apkPath)) throw new Error('Chưa có APK. Chạy npm run android:device:build trước.');
    console.log('Installing debug APK on ' + device + ' (adb install -r giữ lại dữ liệu ứng dụng)...');
    adbCommand(adb, device, ['install', '-r', apkPath], 'ADB install');
  } else {
    console.log('Force-stopping app to test session restoration on ' + device + '...');
    adbCommand(adb, device, ['shell', 'am', 'force-stop', appId], 'ADB force-stop');
  }
  console.log('Launching ' + activity + '...');
  adbCommand(adb, device, ['shell', 'am', 'start', '-n', activity], 'ADB launch');
  console.log('\n[APK INSTALLED/LAUNCHED] Đây KHÔNG phải bằng chứng login/logout đã PASS.');
  console.log('Trên điện thoại: login -> đóng hẳn app -> mở lại -> logout -> mở lại -> thử offline/online.');
  console.log('Đảm bảo Go API HTTPS thật truy cập được từ điện thoại và WEBVIEW_ORIGINS chứa https://localhost.');
}

function parseArgs(argv) {
  const [mode = 'doctor', ...rest] = argv;
  if (!['doctor', 'build', 'install', 'test', 'restart'].includes(mode)) throw new Error('Mode không hợp lệ: ' + mode);
  let serial = process.env.ANDROID_SERIAL || '';
  for (let i = 0; i < rest.length; i++) {
    if (rest[i] !== '--serial' || !rest[i + 1]) throw new Error('Chỉ hỗ trợ --serial <ADB_DEVICE_SERIAL>.');
    serial = rest[++i];
  }
  if (serial && !/^[A-Za-z0-9_.:-]{1,128}$/.test(serial)) throw new Error('Serial thiết bị ADB không hợp lệ.');
  return { mode, serial };
}

export function main(argv = process.argv.slice(2)) {
  const { mode, serial } = parseArgs(argv);
  console.log('DATT Seller Android CLI / ' + mode + '\n');
  const environment = checkEnvironment({ installOnly: mode === 'install' || mode === 'restart' });
  if (!environment.ok) {
    process.exitCode = 1;
    return;
  }
  if (mode === 'doctor') {
    console.log('\nAndroid CLI toolchain đã sẵn sàng. Thiết bị:');
    const devices = listDevices(environment.adb);
    console.log(devices.length ? devices.map(d => '  ' + d.serial + ' [' + d.status + ']').join('\n') : '  Chưa cắm điện thoại; vẫn có thể build APK.');
    return;
  }
  if (mode === 'build' || mode === 'test') buildApk();
  if (mode === 'install' || mode === 'test' || mode === 'restart') {
    installAndLaunch(environment.adb, serial, mode === 'restart');
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  try {
    main();
  } catch (error) {
    console.error('[FAIL] ' + (error instanceof Error ? error.message : String(error)));
    process.exitCode = 1;
  }
}
