# Kiểm chứng đường build mobile

## Mục tiêu

Seller App dùng một frontend React/TypeScript/Vite cho Web và Capacitor WebView cho Android/iOS:

```text
React + Vite production build
          ↓
       apps/seller/dist
          ↓
      Capacitor sync
       ↙          ↘
 Android WebView  iOS WebView
```

`apps/seller/capacitor.config.ts` phải trỏ tới `webDir: 'dist'` và không được có `server.url`. Mobile production không tải Vite dev server từ xa.

## Lệnh kiểm tra

Từ `apps/seller`:

```powershell
npm ci
npm test
npm run build
npm run mobile:verify
```

`mobile:verify` ghi bằng chứng vào `evidence/mobile/`:

- `mobile-verification.json`: commit, timestamp, máy, OS/arch và version toolchain.
- `web-build.log`: build static frontend.
- `android-add.log`, `android-sync.log`, `android-build.log`: đường tạo/sync/build native Android nếu có.
- `android-run.log`: cài/chạy APK và logcat nếu có emulator hoặc thiết bị thật.
- `ios-host-check.log`: kiểm tra macOS/Xcode khi chạy trên macOS.

## Ý nghĩa trạng thái

- `PASS`: có bằng chứng thật của bước đó.
- `BLOCKED`: thiếu prerequisite hoặc host native; phải ghi nguyên nhân cụ thể.
- `FAIL`: bước có thể chạy nhưng bị lỗi.
- `NOT_NATIVE_EVIDENCE`: browser viewport/Playwright, không phải native mobile.

Playwright project `mobile-web-viewport` chỉ kiểm giao diện trong Chromium ở kích thước điện thoại. Nó không chứng minh APK Android, iOS Simulator hoặc iPhone đã build/chạy.

## Android không cần Android Studio (SDK Command-line Tools + điện thoại thật)

Xem hướng dẫn [Build APK và chạy trên điện thoại qua USB không cần Android Studio](android-command-line.md).

Lệnh ngắn (sau khi cài JDK 21, SDK API 36, Build Tools, Platform Tools, kết nối ADB và cấu hình HTTPS VITE_API_URL):

~~~powershell
cd apps/seller
npm ci
npm run android:device:doctor
npm run android:device:test
~~~

Android Gradle Wrapper đã nằm trong repo, không cần cài Gradle toàn cục hoặc chạy Android Studio. Script này không tự xác nhận login/secure storage PASS; cần thao tác kiểm tra trên điện thoại như checklist trong hướng dẫn.

## Android (Capacitor CLI và kiểm tra legacy)

Khi có Android SDK, `adb`, Gradle wrapper và emulator/thiết bị thật:

```powershell
npm run build
npx cap add android       # chỉ lần đầu nếu apps/seller/android chưa có
npx cap sync android
npm run mobile:android:build
npm run mobile:android:run
```

Một Android native `PASS` cần debug APK build thành công và package `com.datt.seller` được cài/chạy trên emulator hoặc thiết bị. SDK version, device list, lệnh và logcat phải có trong evidence. Không commit `android/.gradle`, `android/**/build` hoặc `android/local.properties`.

## iOS

iOS native cần máy macOS có Xcode phù hợp. Trên Windows/Linux, kết quả đúng là `BLOCKED`; không đổi thành `PASS` bằng browser hoặc mobile viewport. Lịch máy và checklist bàn giao nằm tại [`ios-machine-schedule.md`](ios-machine-schedule.md).

Trên macOS, người chạy cần ghi `sw_vers`, `xcodebuild -version`, `xcode-select -p`, simulator/device, Node/npm, Capacitor và CocoaPods (nếu dùng), sau đó chạy build/sync iOS và smoke native. Chỉ log từ đường này mới được dùng làm iOS evidence.
