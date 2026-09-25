# Kết quả kiểm chứng ngày 21/09/2026 — Hoàng

## Lượt đã quan sát sau vá dependency

Run: https://github.com/lequanghuyyy/DATT-ai-driven-cross-platform/actions/runs/35578951176

Commit đầu vào: `1c3834809324c9046eab04f4045891246e918880`. Job kiểm chứng và job ghi lockfile đều **success**. Lockfile được commit tại `a1d993104ee0bed9e7784198a832ee2ed6eff353`. Sau khi hoàn tất bootstrap, workflow đã được chuyển về chỉ đọc: dùng lock đã commit, không tự push.

| Kiểm tra thực tế | Kết quả đã quan sát |
|---|---|
| Go vet và build | Đạt với Go 1.26.8 |
| `go test -race -tags=integration -count=1` | Đạt; 37 mục PASS tính cả subtest, 4 package có test |
| PostgreSQL thật | Kết nối, Ping và SELECT 1 đạt; không chỉ dùng mock |
| Vitest | 10/10, gồm kiểm hợp đồng API và tương thích công cụ xcode/UUID |
| TypeScript + Vite build | Đạt |
| Docker Compose | API + PostgreSQL + nginx/web khởi động, health đạt |
| Smoke API và qua web proxy | Cả hai đạt 3 kiểm tra health/live, health/ready, system |
| Playwright | 4/4 trên Chromium desktop và mobile browser viewport |
| npm audit | 0 cảnh báo tại thời điểm kiểm tra; không bảo đảm an toàn tuyệt đối hoặc vĩnh viễn |

Toolchain ghi trong artifact: Go 1.26.8, Node 24.20.0, npm 11.19.0, Docker Compose 2.38.2. Ảnh chụp UI từ browser chạy thật, không dựng ảnh kết quả giả.

## Theo dõi bằng chứng

Artifact `foundation-evidence` chứa toolchain, test, smoke, audit, ảnh và source ZIP không có `.env`. Artifact trên Actions được giữ 14 ngày; lưu bản bàn giao cần thiết trước khi hết hạn. ZIP của các run sau có `SOURCE_COMMIT.txt` để xác định phiên bản.

Các thay đổi tài liệu/workflow sau run này phải xem trạng thái đúng commit trên Actions, không suy kết quả từ bảng lịch sử. Source, lockfile và test được lưu trong repo; không chỉ giao ảnh chụp.

## Đối chiếu công việc hôm nay

Có khung Go/chi, PostgreSQL/Compose, hướng dẫn chạy, test nền và biên bản kiểm kê theo hai báo cáo/Plan. Đủ đầu ra của **công việc nền ngày 21/09 của Hoàng**. Không đổi trạng thái công việc của Huy và không đánh dấu nghiệp vụ tồn kho đã xong.

## Chưa kiểm chứng hoặc chưa triển khai

## Kiểm tra đường mobile ngày 24/09/2026

`apps/seller` đã build production thành công và `npx cap sync android` đã copy bundle vào `android/app/src/main/assets/public`. Bằng chứng được tạo bởi `npm run mobile:verify`; native Android run bị **Blocked** trên máy Windows hiện tại vì chưa có `ANDROID_SDK_ROOT`/`ANDROID_HOME` và `adb`, nên chưa có APK/device log. iOS native cũng **Blocked** vì máy hiện tại không phải macOS và không có Xcode. Lịch máy macOS/Xcode nằm ở `docs/mobile/ios-machine-schedule.md`. Lượt chạy quan sát ghi Node v24.9.0, npm 11.17.0, Capacitor 8.5.2, Java 21.0.1, Windows 11 build 26200; Gradle/adb/Xcode không khả dụng.

Playwright `mobile-web-viewport` vẫn chỉ là browser evidence, không phải Android APK hoặc iOS native.

Android APK, iOS native, máy Windows thực tế và PowerShell helper chưa được chạy trong môi trường soạn code. Test xcode chỉ kiểm công cụ sinh ID, không phải build iOS. Mobile viewport không phải ứng dụng native.

Chưa có Inventory Core, reserve/confirm, đăng nhập, POS, adapter thật, worker, AI. Test DB hiện tại không chứng minh chống oversell, xử lý đơn nhiều SKU hoặc transaction nghiệp vụ. Đây là bản nền development, không phải sản phẩm production.
