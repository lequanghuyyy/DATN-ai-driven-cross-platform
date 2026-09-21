# Quản lý dependency — 21/09/2026

Dùng `go.mod`/`go.sum` và `package-lock.json` đã commit. CI cài lại từ lock và chạy kiểm thử, không mặc định cài `latest` khi phát hành.

## UUID trong công cụ Capacitor

Lượt kiểm tra ban đầu phát hiện 3 cảnh báo mức moderate cùng chuỗi `@capacitor/cli -> xcode -> uuid@7.0.3`. Advisory: https://github.com/advisories/GHSA-w5hq-g745-h8pq . Phiên bản vá hỗ trợ nhánh CommonJS là uuid 11.1.1.

`package.json` đặt override UUID 11.1.1. Có test gọi thật bộ sinh ID của package `xcode` để kiểm tra tương thích; đây chỉ là test công cụ, không chứng minh ứng dụng đã build/chạy trên iOS. Sau cập nhật phải chạy lại audit, unit, build, Compose và E2E. Không dùng `npm audit fix --force` để nâng cả hệ dependency mà không kiểm chứng.

Cảnh báo nằm trong dependency công cụ native; không gọi nó là lỗi đã khai thác trên Inventory Core. Bản nền chưa có Inventory Core và chưa dùng dữ liệu bán hàng thật.

## Go

CI và Docker builder dùng cùng Go 1.26.8 thay vì giữ bản 1.26.0 ban đầu. Lịch sử bản vá: https://go.dev/doc/devel/release . Nâng phiên bản phải kèm test, không chỉ sửa tên image.

## Giới hạn của audit

Không có cảnh báo npm tại một thời điểm không có nghĩa toàn bộ sản phẩm an toàn hoặc không có lỗi mới. Kiểm tra phân quyền, webhook, secrets, transaction và mobile vẫn là các công việc riêng trong Plan. Các SDK mobile và image còn phải được rà trước phát hành.
