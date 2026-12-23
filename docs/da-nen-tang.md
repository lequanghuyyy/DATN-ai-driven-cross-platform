# Chạy server không cần Docker và build app đa nền tảng

Một giao diện React (`apps/seller`) dùng chung cho web, Android, iOS, Windows và macOS. Mọi app kết nối tới cùng một API Go.

| Nền tảng | Lớp vỏ | Build ở đâu | Kết quả |
|---|---|---|---|
| Windows | Electron (`apps/desktop`) | Windows | `apps/desktop/release/*.exe` (bộ cài và bản portable) |
| macOS | Electron (`apps/desktop`) | máy Mac hoặc GitHub Actions | `apps/desktop/release/*.dmg` (Apple Silicon và Intel) |
| Android | Capacitor (`apps/seller/android`) | máy có Android SDK và JDK 21, hoặc GitHub Actions | `app-debug.apk` |
| iOS | Capacitor (`apps/seller/ios`) | máy Mac có Xcode 26, hoặc GitHub Actions | app cho iOS Simulator |

## 1. Chạy server

Cần Node.js 24 và Go. Không cần Docker hay cài PostgreSQL. Lần đầu script tải PostgreSQL 17 portable, goose và tạo `.env`.

```powershell
node scripts/server.mjs create-admin ban@example.com   # một lần, in mật khẩu ra màn hình
node scripts/server.mjs --seed                         # các lần sau bỏ --seed
```

Mở http://127.0.0.1:5173. Nhấn Ctrl+C để dừng tất cả.

| Tùy chọn | Tác dụng |
|---|---|
| `--no-web` | Chỉ chạy PostgreSQL và API. Đủ cho app Windows/macOS. |
| `--ai` | Chạy thêm dự báo (Mean7, Poisson, LightGBM) và giám sát đồng bộ. Cần Python 3.12. |
| `--external-db` | Dùng PostgreSQL đã cài sẵn theo `POSTGRES_*` trong `.env`. |
| lệnh `stop` | Dừng PostgreSQL nếu cửa sổ bị đóng đột ngột. |

- Dữ liệu nằm trong `.local/pgdata`, tách biệt với volume của Docker. Xóa thư mục này sẽ mất dữ liệu. Các lệnh `node scripts/db.mjs …` dùng được khi server đang chạy.
- Nếu báo cổng đang được dùng, tắt bản Docker (`docker compose down`) hoặc đổi `POSTGRES_PORT`, `API_PORT`, `WEB_PORT` trong `.env`.
- Mô hình ghép SKU (AI-03) và cửa hàng WooCommerce thử nghiệm vẫn chạy bằng Docker Compose.

## 2. Windows và macOS

```powershell
node scripts/build-app.mjs windows
node scripts/build-app.mjs macos      # chỉ trên máy Mac
```

App mặc định kết nối `http://127.0.0.1:8080`. Đổi trong menu **Ứng dụng → Địa chỉ máy chủ** (macOS: menu **OctoFlow**). Máy chủ ở máy khác phải dùng HTTPS. Địa chỉ này phải là origin nằm trong `WEB_ORIGINS` của API.

App chưa ký số. Windows SmartScreen có thể cảnh báo khi mở, chọn **More info → Run anyway**. Trên macOS, mở **System Settings → Privacy & Security → Open Anyway**. Muốn phát hành cần chứng chỉ của Microsoft/Apple.

Khi phát triển: `cd apps/desktop`, `npm ci`, `npm start`. Kiểm thử bằng `npm test`.

## 3. Android và iOS

App điện thoại gọi thẳng API nên cần **địa chỉ HTTPS** lúc build. Khi demo từ máy cá nhân, có thể mở một đường hầm tới API, ví dụ `cloudflared tunnel --url http://127.0.0.1:8080`. Đường hầm này đưa API ra Internet, chỉ bật khi demo.

```powershell
$env:VITE_API_URL = "https://dia-chi-api-cua-ban"
node scripts/build-app.mjs android
node scripts/build-app.mjs ios        # chỉ trên máy Mac
```

Địa chỉ được ghi vào app, nên đổi địa chỉ thì phải build lại. Cài lên điện thoại Android qua USB: `node scripts/android-device.mjs`. Cài lên iPhone thật: chạy `npm run ios:open` trong `apps/seller`, chọn Team Apple ở **Signing & Capabilities**, rồi bấm Run.

### Thử Android bằng MuMu hoặc máy ảo khác

Không cần điện thoại, cáp USB hay đường hầm. Mở MuMu, rồi chạy ở hai cửa sổ:

```powershell
node scripts/server.mjs
node scripts/android-emulator.mjs     # lần sau thêm --skip-build nếu không sửa code
```

Script build APK, cài vào máy ảo và giữ một cổng HTTPS nội bộ (`https://10.0.2.2:8443`) tới API trên máy. Chứng chỉ tạo riêng trong `.local/devtls` và chỉ APK do script này build mới tin. APK đó chỉ dùng được với máy ảo trên cùng máy tính. Nếu không nhận ra máy ảo, truyền `--serial 127.0.0.1:<cổng ADB>`.

Script dùng `ANDROID_HOME`, nếu không có thì dùng `.local/android-sdk`. SDK cần `platform-tools`, `platforms;android-36` và `build-tools;36.0.0`.

## 4. Build trên GitHub khi không có máy Mac

Vào **Actions → Build apps → Run workflow**. Bỏ trống `api_url` thì chỉ build Windows và macOS, nhập địa chỉ HTTPS thì build cả bốn. Tải kết quả ở mục **Artifacts**. Workflow xuất hiện sau khi `.github/workflows/apps.yml` có trên nhánh `main`.

## Icon

`node apps/seller/scripts/generate-app-icons.mjs` tạo lại icon desktop và iOS từ logo web. Đặt `PLAYWRIGHT_CHANNEL=msedge` để dùng Edge có sẵn.
