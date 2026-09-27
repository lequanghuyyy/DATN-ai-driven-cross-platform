# Rà mốc tuần 1 và vướng mắc — Hoàng — 27/09/2026

## 1. Mục tiêu review

Công việc trong Plan ngày 27/09/2026 của Hoàng:

- Đối chiếu nền Go, API Core bước đầu và hồ sơ sandbox với mốc `TONG_QUAN`.
- Ghi rõ phần đạt/chưa đạt, người xử lý và hạn.
- Không chuyển việc thiếu bằng chứng sang "Đã xong".

Mốc `TONG_QUAN` ngày 27/09 là **Nền tảng + Core bước đầu** với điều kiện: Go/API/test nền, đọc tồn và giữ/xác nhận bước đầu; hồ sơ quyền sandbox; stack mới được ghi rõ.

Review này không thay cho nghiệm thu Inventory Core đầy đủ ngày 04/10 và không mở sớm EDA/marketplace/AI.

## 2. Điểm chụp để review

Tại thời điểm bắt đầu review:

- `main`: `a0136c6dc3c104323219469c8989ebaea5e67470`.
- CI mới nhất của đúng SHA trên: **success** — https://github.com/lequanghuyyy/DATT-ai-driven-cross-platform/actions/runs/36245662953
- Issue sandbox/phạm vi: **#2 đang mở**, gán cho Hoàng, hạn xác minh API 04/10 — https://github.com/lequanghuyyy/DATT-ai-driven-cross-platform/issues/2
- Báo cáo 19/09 xác định thứ tự triển khai: ưu tiên Inventory Core hoạt động đúng trước khi thêm EDA, marketplace adapter và module AI.

Các commit frontend mới của Huy đã có trên `main`; review của Hoàng không đổi trạng thái công việc của Huy. CI hiện hành đã chạy lại toàn bộ pipeline sau các thay đổi đó.

## 3. Đối chiếu mốc tuần 1

| Hạng mục | Kết luận | Bằng chứng / giới hạn |
|---|---|---|
| Nền Go + chi, cấu hình, PostgreSQL, health, Compose | **Đạt** | Bản nền 21/09 đã có; pipeline hiện hành tiếp tục chạy Go test/vet/build, PostgreSQL integration và Compose thành công. |
| Product/Variant/SKU + schema tồn | **Đạt phạm vi tuần 1** | Migration/schema, canonical SKU, UUID, 4 SKU seed và ràng buộc DB đã được kiểm từ 24/09. |
| API đọc tồn | **Đạt** | GET tồn đọc PostgreSQL thật và trả on_hand/reserved/safety_buffer/available_to_sell. |
| Reserve/confirm | **Đạt phạm vi bước đầu** | Transaction PostgreSQL, replay/idempotency tối thiểu, ATS=0 vẫn confirm hàng đã giữ, rollback và lazy expiry đã có từ 25/09. |
| Hai request tranh sản phẩm cuối | **Đạt** | 26/09 đã kiểm bằng nhiều kết nối/PID PostgreSQL và lặp contention; không dùng test mock để nhận kết quả. |
| Stack React/Capacitor + Go | **Đã ghi rõ** | ADR và README ghi thay đổi khỏi Flutter/FastAPI; không nói đây là stack được GVHD phê duyệt. |
| Hồ sơ sandbox | **Đã chuẩn bị** | Có nền tảng dự kiến, checklist quyền/API, draft hỏi GVHD và đầu mối Issue #2. |
| Tài khoản/quyền sandbox + request API thật | **Chưa đạt** | Chưa có bằng chứng Partner Center/app/shop được cấp quyền hoặc request đọc sandbox thành công. Giữ blocker, không giả lập thành sandbox thật. |

### Kết luận mốc 27/09

**Đủ điều kiện chuyển sang tuần 2 để tiếp tục hoàn thiện Inventory Core.** Phần nền tảng và Core bước đầu đã có bằng chứng. Nhánh sandbox có hồ sơ và blocker được theo dõi, nhưng **quyền sandbox thực tế chưa hoàn tất**; không được dùng kết luận tuần 1 để coi marketplace adapter đã sẵn sàng.

Công việc review ngày 27/09 có thể đóng khi biên bản này được commit và Plan dẫn tới bằng chứng. Việc 22/09 của Hoàng vẫn phải giữ **Bị chặn** cho tới khi hoàn thành các bước ngoài repo trong Issue #2.

## 4. Việc chưa đạt, người xử lý và hạn

| Việc còn mở | Người xử lý | Hạn | Điều kiện đóng |
|---|---|---:|---|
| Đăng ký/xác minh TikTok Shop Development Shop hoặc sandbox chính thức | **Hoàng** | **04/10** | Có mã hồ sơ/app/shop không nhạy cảm, quyền API cần thiết và ít nhất một request đọc thành công; nếu nền tảng không cấp thì ghi blocker + phương án thay thế hợp lệ. |
| Xác nhận phạm vi số kênh với GVHD | **Hoàng** | **04/10** | Gửi câu hỏi qua kênh đã xác minh và lưu phản hồi/trạng thái chờ; không gửi tới địa chỉ đoán. |
| Release/cancel/expire và tranh chấp trạng thái | **Hoàng** | **28/09** | Chỉ một chuyển trạng thái có hiệu lực; không hoàn reserved hai lần. |
| Idempotency đầy đủ + reservation nhiều SKU | **Hoàng** | **29/09** | Cùng key/cùng input không giữ lại; key khác input bị từ chối; thiếu một SKU rollback cả giao dịch. |
| Ledger và điều chỉnh kho | **Hoàng** | **30/09** | Balance khớp nhật ký; mọi thay đổi tồn đi qua service/transaction; có test lỗi. |
| Auth/phân quyền backend | **Hoàng** | **01/10** | Quyền bị kiểm tại server; login/logout/hết hạn có test; không lộ secret. |
| Hồi quy PostgreSQL + race + ledger/multi-SKU | **Hoàng** | **02/10** | Không âm/lặp tồn trên các luồng mới; race detector không được dùng thay test DB. |
| Chốt API Core và ứng viên nghiệm thu | **Hoàng** | **03/10** | Clone sạch chạy test; OpenAPI/sqlc không drift; frontend gọi đúng hợp đồng. |
| Nghiệm thu Core + trạng thái sandbox | **Hoàng** | **04/10** | Có checklist giữ/xác nhận/hủy/hết hạn/lặp/tranh chấp; sandbox có API thật hoặc blocker/phương án thay thế được ghi rõ. |

Các việc native Android/iOS và giao diện do Huy phụ trách tiếp tục theo Plan của Huy; review này không tự đổi trạng thái các mục đó.

## 5. Rủi ro cần giữ trong tuần 2

1. **Sandbox là phụ thuộc ngoài repo.** Không để chờ quyền sàn chặn việc hoàn thiện Core, nhưng cũng không được gọi simulator là sandbox.
2. **Inventory Core chưa hoàn chỉnh.** Release/cancel, sweeper/expire chủ động, nhiều SKU, ledger và auth vẫn còn trong lịch; reserve/confirm một SKU không đồng nghĩa Core đã nghiệm thu.
3. **Frontend đang thay đổi song song.** Mọi thay đổi backend phải chạy CI trên `main` mới nhất để tránh kết luận từ SHA cũ.
4. **Native mobile cần bằng chứng riêng.** Browser viewport hoặc bước kiểm prerequisite thành công không thay bằng chứng build/run Android/iOS.
5. **Không mở EDA/AI sớm.** Báo cáo 19/09 đặt Inventory Core trước EDA, marketplace adapter và AI; tuần 2 tiếp tục đúng thứ tự này.

## 6. Quy tắc nghiệm thu tiếp theo

- Chỉ ghi "Đã xong" khi có commit/test/log hoặc bằng chứng ngoài repo phù hợp.
- CI xanh là điều kiện hồi quy, không tự chứng minh một nghiệp vụ chưa có test.
- Không reset/xóa dữ liệu để làm test pass nếu hành vi đó khác production.
- Không commit token, credential marketplace/model hoặc dữ liệu cá nhân.
- Khi Huy có commit mới trên `main`, Hoàng phải rebase/đọc diff và chạy pipeline trên SHA mới trước khi chốt backend.

## 7. Kết luận công việc 27/09

**Review tuần 1 hoàn tất.** Nền tảng + Core bước đầu đạt đủ để tiếp tục tuần 2; sandbox thật còn blocker #2 do Hoàng xử lý trước 04/10. Không có công việc thiếu bằng chứng nào được chuyển sang hoàn thành bởi biên bản này.
