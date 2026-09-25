# Lịch kiểm tra máy macOS/Xcode cho iOS

## Trạng thái hiện tại

- **Ngày ghi:** 24/09/2026
- **Máy soạn code hiện tại:** Windows 11 (`win32`)
- **iOS native:** **Bị chặn / Blocked** — không có macOS và Xcode trong môi trường hiện tại.
- **Không thay thế:** Chromium mobile viewport không phải iOS Simulator/iPhone và không được ghi là iOS đã chạy.

## Lịch máy cần đặt

| Trường | Giá trị cần ghi trước khi chạy |
|---|---|
| Người phụ trách / máy | `<owner> / <mac-host-label>` |
| Khung giờ | `<YYYY-MM-DD HH:mm timezone>` |
| macOS | output `sw_vers` |
| Xcode | output `xcodebuild -version` |
| Xcode path | output `xcode-select -p` |
| Node/npm | output `node --version`, `npm --version` |
| Capacitor | output `npx cap --version` |
| CocoaPods | output `pod --version` nếu dùng |
| Simulator/device | model, OS version, UDID |
| Evidence | `evidence/mobile/ios-host-check.log`, build/smoke logs |

Lịch này là kế hoạch điều phối máy, không phải bằng chứng iOS. Điền các trường sau khi có người/máy được xác nhận; không đoán tên máy hoặc lịch.

## Checklist thực thi trên macOS

Từ `apps/seller`:

```bash
npm ci
npm run build
npx cap add ios                 # chỉ lần đầu nếu apps/seller/ios chưa có
npx cap sync ios
npx cap open ios
```

Trong Xcode:

1. Chọn scheme `App` và simulator/device đã ghi ở trên.
2. Kiểm signing/team theo môi trường thử nghiệm; không commit certificate/provisioning profile.
3. Build và chạy native app.
4. Xác nhận app mở frontend từ bundle `dist`, không dùng Vite dev server.
5. Lưu build log, simulator/device log và timestamp cùng commit SHA.

## Tiêu chí kết luận

- **PASS:** Xcode build và app chạy trên Simulator/iPhone thật, có log gắn đúng commit.
- **BLOCKED:** thiếu máy macOS/Xcode, simulator/device, signing hoặc quyền cần thiết; ghi nguyên nhân, không che bằng browser test.
- **FAIL:** máy đủ điều kiện nhưng native build/run lỗi; lưu lỗi để sửa.
