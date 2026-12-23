// One entry point for the four packaged apps. Every target uses the same React source in apps/seller.
import { spawnSync } from 'node:child_process';
import { cpSync, existsSync, mkdirSync, rmSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { validateNativeApi } from './android-device.mjs';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const seller = join(root, 'apps', 'seller');
const desktop = join(root, 'apps', 'desktop');
const windows = process.platform === 'win32';
const target = process.argv[2];

function stop(message) { console.error(message); process.exit(1); }
function run(command, args, cwd, env = process.env) {
  console.log(`> ${command} ${args.join(' ')}`);
  const { status, error } = spawnSync(command, args, { cwd, env, stdio: 'inherit', shell: windows });
  if (error || status !== 0) stop(`Build ${target} thất bại ở bước: ${command} ${args[0]}`);
}
const install = dir => { if (!existsSync(join(dir, 'node_modules'))) run('npm', ['ci', '--no-audit', '--no-fund'], dir); };

function mobile(platform) {
  // The phone app talks to the API directly, so its HTTPS address is fixed at build time.
  const problem = validateNativeApi(process.env.VITE_API_URL);
  if (problem) stop(problem);
  install(seller);
  run('npm', ['run', 'build'], seller);
  run('npx', ['cap', 'sync', platform], seller);
}

const targets = {
  windows() { install(seller); install(desktop); run('npm', ['run', 'build:win'], desktop); return 'apps/desktop/release/*.exe'; },
  macos() {
    if (process.platform !== 'darwin') stop('Bản macOS phải build trên máy Mac, hoặc chạy workflow "Build apps" trên GitHub.');
    install(seller); install(desktop); run('npm', ['run', 'build:mac'], desktop); return 'apps/desktop/release/*.dmg';
  },
  android() {
    if (!process.env.ANDROID_HOME && !process.env.ANDROID_SDK_ROOT) stop('Chưa có Android SDK (ANDROID_HOME). Xem apps/seller/android/BUILD_GUIDE.md, hoặc chạy workflow "Build apps" trên GitHub.');
    mobile('android');
    const dir = join(seller, 'android');
    if (windows) run('gradlew.bat', ['assembleDebug', '--no-daemon'], dir);
    else run('sh', ['./gradlew', 'assembleDebug', '--no-daemon'], dir);
    return 'apps/seller/android/app/build/outputs/apk/debug/app-debug.apk';
  },
  ios() {
    if (process.platform !== 'darwin') stop('Bản iOS cần máy Mac có Xcode, hoặc chạy workflow "Build apps" trên GitHub.');
    mobile('ios');
    // Simulator build: needs no Apple account. A real iPhone needs signing in Xcode (npm run ios:open).
    run('xcodebuild', ['-project', 'App.xcodeproj', '-scheme', 'App', '-configuration', 'Debug', '-sdk', 'iphonesimulator',
      '-destination', 'generic/platform=iOS Simulator', '-derivedDataPath', 'build', 'CODE_SIGNING_ALLOWED=NO', 'build'], join(seller, 'ios', 'App'));
    return 'apps/seller/ios/App/build/Build/Products/Debug-iphonesimulator/App.app';
  },
  ipa() {
    if (process.platform !== 'darwin') stop('File IPA cần máy Mac có Xcode, hoặc chạy workflow "Build apps" trên GitHub.');
    mobile('ios');
    // Unsigned device build: compiles for a real iPhone, but iOS installs it only after it is signed with an Apple ID.
    const dir = join(seller, 'ios', 'App');
    const out = join(dir, 'build', 'ipa');
    run('xcodebuild', ['-project', 'App.xcodeproj', '-scheme', 'App', '-configuration', 'Release', '-sdk', 'iphoneos',
      '-destination', 'generic/platform=iOS', '-derivedDataPath', 'build', 'CODE_SIGNING_ALLOWED=NO', 'build'], dir);
    rmSync(out, { recursive: true, force: true });
    mkdirSync(join(out, 'Payload'), { recursive: true });
    cpSync(join(dir, 'build', 'Build', 'Products', 'Release-iphoneos', 'App.app'), join(out, 'Payload', 'App.app'), { recursive: true, verbatimSymlinks: true });
    run('zip', ['-qry', 'OctoFlow-unsigned.ipa', 'Payload'], out);
    return 'apps/seller/ios/App/build/ipa/OctoFlow-unsigned.ipa';
  },
};

if (!Object.hasOwn(targets, target ?? '')) stop('Cách dùng: node scripts/build-app.mjs windows|macos|android|ios|ipa\nAndroid và iOS cần biến VITE_API_URL là địa chỉ HTTPS của API.');
console.log(`Xong: ${targets[target]()}`);
