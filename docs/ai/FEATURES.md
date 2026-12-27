# Chức năng AI của Octoflow: bản tổng hợp

Cập nhật 2026-11-18, sau khi hoàn thành phần AI. Tài liệu này thay cho cách mô tả rải rác trong `MODEL_CARDS.md`, các `PROTOCOL*.md` và `Plan.xlsx`. Khi có mâu thuẫn, tài liệu này là bản đúng.

## 1. AI làm gì (một đoạn)

Khi một sản phẩm bán trên nhiều kênh, AI **gợi ý mỗi kênh nên được giữ bao nhiêu hàng**, dựa trên số bán gần đây của từng kênh và tình trạng đồng bộ của kênh đó. Người bán xem đề xuất, xem trước bằng luồng phân bổ có sẵn, rồi duyệt và thực thi ở trang tồn kho. **AI không bao giờ ghi vào tồn kho**; có test kiểm điều này. Người dùng chọn cách làm của từng tính năng ngay trên giao diện (yêu cầu của thầy ở báo cáo 26/09).

**Ngoại lệ duy nhất, thêm 2026-12-19, cập nhật 2026-12-27:** tính năng "Chế độ tồn kho từng sản phẩm" (AI-02) có hai lựa chọn tự áp dụng: **khi nhập hàng**, hoặc **khi nhập hàng và mỗi sáng**. Khi đó hệ thống tự tạo và chạy kế hoạch phân bổ (qua đúng luồng phân bổ có sẵn, không ghi thẳng vào tồn kho). Tự áp dụng khi nhập hàng là mặc định nếu đồng bộ tồn tự động đang chạy, đã cấu hình dịch vụ dự báo cục bộ và shop chưa lưu lựa chọn. Các trường hợp khác mặc định chỉ gợi ý. Gợi ý buổi sáng cần quản trị viên duyệt, trừ khi bật lựa chọn thứ hai. Chi tiết: `docs/ai/stock-mode/README.md`.

## 2. Các tính năng và lựa chọn

| Tính năng | Câu hỏi | Lựa chọn (mặc định in đậm) | Mã |
|---|---|---|---|
| **Dự báo bán hàng** | Tuần tới mỗi sản phẩm bán bao nhiêu? | **Tự chọn theo cổng của shop** · SES đã chỉnh · Lặp lại tuần trước · LSTM nhỏ (mạng nơ-ron, chỉ khi dịch vụ đã nạp trọng số) | `apps/ai/forecast`, `modules/ai/local.go` |
| **Chia hàng theo kênh** | Mỗi kênh nên giữ bao nhiêu hàng? | **Theo cấu hình hiện tại** · Theo tỉ trọng bán 28 ngày · Theo bán gần đây, ưu tiên ngày mới | `modules/ai/allocation.go`, `allocservice.go` |
| **Giám sát đồng bộ** | Việc cập nhật tồn giữa các kênh có ổn không? | **Isolation Forest + luật** · Độ trễ và tỉ lệ lỗi từng kênh | `apps/ai/sync_health`, `modules/ai/channelprofile.go` |
| **Hàng đệm an toàn** | Có nên chừa thêm hàng khi đồng bộ chậm không? | **Tắt** · Động theo độ trễ đo thật | `modules/ai/buffer.go`, `bufferselect.go` |
| **Chế độ tồn kho từng sản phẩm** (AI-02, thêm 2026-12-19, dùng dự báo 24 giờ của AI-01) | Sáng nay mỗi sản phẩm nên để tồn chung cho mọi nơi bán, tính cả quầy, hay chia riêng? | **Tự áp dụng khi nhập hàng** (khi đủ điều kiện ở mục 1, còn lại **Chỉ gợi ý**) · Tự áp dụng khi nhập hàng và mỗi sáng · Tắt | `modules/ai/stock_mode.go`, `stock_mode_service.go`, `stock_mode_restock.go`; xem `docs/ai/stock-mode/README.md` |

- Lựa chọn lưu trên máy chủ (bảng `ai_feature_settings`), chỉ quản trị viên đổi được, mỗi lần đổi ghi vào lịch sử (`ai_feature_setting_events`). Mỗi lần chạy dự báo ghi cả lựa chọn được yêu cầu (`requested_option`) lẫn mô hình thực trả lời.
- Một lựa chọn mà môi trường này không chạy được (ví dụ chưa kết nối dịch vụ Python) vẫn hiện nhưng bị khoá kèm lý do và không lưu được. Nếu lựa chọn đã lưu không chạy được thì tính năng báo "chưa sẵn sàng", không đưa số thay thế.
- API: `GET /api/v1/ai/settings`, `PUT /api/v1/ai/settings/{feature}`, `GET /api/v1/ai/settings/history`, `POST /api/v1/ai/allocation/proposals`, `GET /api/v1/ai/channel-profiles`. Giao diện: tab **Chia hàng** và **Chọn mô hình** của trang Trợ lý AI.

### Luồng đề xuất chia hàng

```
Đơn theo kênh (28 ngày) ─┐
Tình trạng từng kênh ────┼─► ĐỀ XUẤT tỉ lệ từng kênh ─► bộ kiểm ─► người bán xem
Tồn còn bán được, POS ───┘                                            │
                                                  xem trước (luồng có sẵn) ─► duyệt, thực thi ở trang tồn kho
```

Bộ kiểm từ chối đề xuất (HTTP 422, không lưu) nếu: tổng hạn ngạch vượt tồn còn bán được trừ phần POS dành riêng; có kênh bị lỗi, mất kết nối hoặc đang báo động mà vẫn nhận hàng; trọng số ngoài khoảng; kênh lạ. Kênh lỗi không nhận hàng nhưng vẫn nằm trong danh sách xem trước để không bị loại khỏi kế hoạch.

## 3. Đã đo được gì

| Thí nghiệm | Kết quả | Tài liệu |
|---|---|---|
| Phép thử dịch vụ đang phục vụ, shop H&M thật, 12 tuần gốc, 2.196 cặp | SES (đang chạy) sai số 0,544; lặp lại tuần trước 0,554; **LSTM 0,505** (tốt hơn SES ở 11/12 tuần, nhưng dự báo thấp hơn thực tế 10%); khoảng 80% trúng 85–86%. Cổng vẫn giữ SES làm mặc định; LSTM là lựa chọn của người bán | `docs/ai/forecast/RESULTS_SERVING_BACKTEST.md` |
| EX02: LSTM nhỏ so với SES | Thắng SES chưa chỉnh khoảng 7% (M5) và 26–29% (H&M), 6/6 seed. **Hoà** với SES đã chỉnh trên shop H&M thật (0,563 so với 0,568) nên cổng giữ SES | `docs/ai/forecast/RESULTS_EX02*.md` |
| EX03: hàng đệm | Bán vượt tồn do độ trễ hiếm; hàng đệm chỉ có lợi khi đồng bộ từ 60 phút và phạt bán vượt từ 25 lần | `docs/ai/buffer/RESULTS.md` |
| Giám sát (60 ngày mô phỏng) | Isolation Forest bắt 69,6% lỗi, bỏ sót lỗi độ trễ; kết hợp luật 94,3% | `docs/ai/sync_health/` |
| Reservation Lock | Chỉ có lợi khi đồng bộ khoảng 5 phút; không đưa vào ứng dụng | `docs/ai/reservation_lock/` |
| **EX-ALLOC** (chia hàng, 24 ô, 30 seed) | `recent_share` thắng chia đều ở 9 ô tồn sát có nhu cầu lệch và hoà ở 3 ô nhu cầu cân bằng (H1 ủng hộ). **Hàng đệm theo độ trễ không có tác dụng**: bán vượt tồn = 0 ở cả 24 ô, hàng đệm chỉ làm mất đơn (H2, H3 không ủng hộ) | `docs/ai/allocation/PROTOCOL.md`, `RESULTS.md` |
| **EX-ALLOC-2** (bỏ hàng đệm, seed mới 101–130) | `recency_weighted` không thua `recent_share` ở ô nào, thắng ở `shift`; thắng chia đều ở 9 ô tồn sát có nhu cầu lệch, hoà ở 3 ô cân bằng; không gây thêm bán vượt tồn (H4–H6 ủng hộ) | `docs/ai/allocation/PROTOCOL_2.md`, `RESULTS_2.md` |
| **EX-ALLOC-3** (kho dùng chung, 27 ô, 30 seed mới 201–230) | Khi các kênh cùng hiển thị một tồn dùng chung (không chia hạn ngạch), **cách hiện tại có bán nhầm** và nó tăng theo lưu lượng và độ trễ: trung bình 0,84 / 6,1 / 14,5 đơn vị mỗi hai tuần ở 6000 đơn vị/ngày với độ trễ 15 giây / 5 phút / 60 phút (khoảng 0,02% số bán). Giới hạn số hiển thị **theo từng kênh** (`ai.ExposureReserves`) đưa bán nhầm về gần 0 mà chỉ giảm 1,8–16 đơn vị bán; hàng đệm chung hiện có cũng triệt bán nhầm nhưng giảm 31–407 đơn vị bán. Chia hạn ngạch riêng (`partition`, như chức năng chia hàng ở trên) cũng không bán nhầm và không mất đơn. Ở shop 60 đơn vị/ngày không có gì để sửa (H8–H11 ủng hộ; H7 lệch ở 2/9 ô, chênh lệch dưới 1 đơn vị) | `docs/ai/allocation/PROTOCOL_3.md`, `RESULTS_3.md` |

**Mức độ lợi ích của chia theo nhu cầu, nói đúng quy mô:** khi tồn sát (bằng khoảng 95% nhu cầu kỳ vọng), `recency_weighted` bán thêm khoảng 2–5 đơn vị trong 800 (0,3–0,6%) so với chia đều, và số khách bị từ chối trong khi kho vẫn còn hàng giảm khoảng 3–5 lần (ví dụ 35 xuống 7). Khi tồn dư hoặc nhu cầu cân bằng thì không có khác biệt. Đây là lợi ích nhỏ về doanh số, rõ hơn về trải nghiệm khách.

**Kết luận gộp của ba thí nghiệm (điều đáng nói với hội đồng):** (1) chia **hạn ngạch riêng cho từng kênh** (cơ chế phân bổ sẵn có của hệ thống) triệt bán nhầm theo cấu trúc, và AI làm cho nó không mất đơn bằng cách chia theo nhu cầu; (2) nếu vận hành kho dùng chung thì bán nhầm là có thật nhưng nhỏ (dưới 0,02% số bán ở mức giả định lớn nhất), và giới hạn theo từng kênh xử lý tốt hơn hàng đệm chung; (3) độ trễ đồng bộ chỉ đáng kể khi lưu lượng đơn và độ trễ cùng lớn. Phần (2) **chưa** có trong ứng dụng: hệ thống chỉ có một hàng đệm chung và đưa vào cần đổi cách đẩy tồn lên kênh, ngoài phạm vi AI.

**Hệ quả với sản phẩm:** gợi ý chia hàng **không còn kèm hàng đệm**. Phần hàng đệm vẫn là tính năng riêng (mặc định tắt, theo EX03) với độ trễ đo thật. Dự báo không đổi tỉ lệ chia (tỉ lệ chỉ phụ thuộc số bán theo kênh); nó chỉ cho biết kho đủ bán bao nhiêu ngày (`cover_days`), là thông tin chứ không phải ngưỡng.

## 4. Điều phải nói đúng khi báo cáo

1. Mọi số liệu đến từ mô phỏng hoặc dữ liệu công khai (M5, H&M). **Chưa có doanh số thật của shop Việt Nam.** Độ trễ đồng bộ "đo thật" là của kênh mô phỏng, chỉ cho các job đã giao thành công.
2. EX-ALLOC là mô phỏng với nhu cầu Poisson độc lập giữa các kênh, độ trễ đo hoàn hảo, không đẩy thất bại, không huỷ đơn. **Bán vượt tồn bằng 0 là hệ quả của mô hình, không phải bằng chứng rằng nó không xảy ra ở shop thật.** Shop lớn hơn hoặc đồng bộ chậm nhiều giờ cần thí nghiệm riêng.
3. Giao thức EX-ALLOC có một sửa đổi trước khi chạy (tồn 500→800, chu kỳ chia lại 6→24 giờ) vì thước đo ban đầu bão hoà; ghi ở mục 9 của `PROTOCOL.md`. Giao thức 2 do kết quả của lần 1 gợi ý, nên dùng seed mới.
4. Các chính sách chia hàng là chính sách thống kê, không phải mô hình học: đừng gọi chúng là mạng nơ-ron.
5. Giám sát Isolation Forest huấn luyện trên log mô phỏng, chưa kiểm trên kênh thật. Phương án "độ trễ và tỉ lệ lỗi" là luật đọc được, so với mức nền 7 ngày của chính kênh.
6. Dự báo: LSTM thắng cách đoán đơn giản trên dữ liệu công khai. Trên shop H&M thật, quy trình huấn luyện có hiệu chỉnh cho kết quả hoà với SES, còn LSTM thô qua dịch vụ phục vụ tốt hơn SES (0,505 so với 0,544) nhưng dự báo thấp hơn 10% và chỉ có một shop, 12 tuần. Hệ thống mặc định chạy SES theo cổng; LSTM là lựa chọn người bán đổi được.
7. Reservation Lock không được khuyến nghị bật; đó là kết quả, không phải thiếu sót.
8. Các API ngoài (nhà cung cấp mô hình hosted) còn nguyên mã nhưng không có khoá nên không thử; SKU Matcher, EX06, EX08 không làm.

## 5. Kiểm thử (2026-11-18)

| Phần | Lệnh | Kết quả |
|---|---|---|
| Go, test đơn vị | `cd apps/api && go test ./...` | qua (55 test trong `modules/ai` và `allocsim`) |
| Go, test tích hợp (Postgres thật) | `go test -tags integration ./...` với `APP_ENV=test` và `DB_*` | qua (99 test trong `modules/ai` và `allocsim`) |
| Python | `cd apps/ai && python -m pytest -q` | 99 qua |
| Seller | `cd apps/seller && npx tsc --noEmit && npx vitest run` | kiểu đúng; 53 test qua |
| Bản dựng | `npm run build` | qua |
| Migration | `migration_integration_test.go` | Down rồi Up lại đều chạy |

Hai điều không thuộc phần AI nhưng cần biết:

- `npm run validate:contracts` **thất bại sẵn trên `origin/main`**: schema `confirm` của hai route eBay `inventory-locations` không hợp lệ. Không liên quan thay đổi này; các route AI mới không có lỗi.
- Ngày 17/11 commit `0a98c07` trên `main` đã **xoá toàn bộ file test** của repo, gồm cả test của phần AI. Test của phần AI đã được khôi phục và mở rộng trong nhánh này; có nên giữ chúng trong repo là quyết định của nhóm.

## 6. Chạy lại

```
# thí nghiệm
cd apps/api
go run ./cmd/allocsim -protocol ../../docs/ai/allocation/PROTOCOL.md -out ../../docs/ai/allocation/results/allocsim.json -md ../../docs/ai/allocation/RESULTS.md
go run ./cmd/allocsim -experiment 2 -protocol ../../docs/ai/allocation/PROTOCOL_2.md -out ../../docs/ai/allocation/results/allocsim2.json -md ../../docs/ai/allocation/RESULTS_2.md
go run ./cmd/allocsim -experiment 3 -protocol ../../docs/ai/allocation/PROTOCOL_3.md -out ../../docs/ai/allocation/results/allocsim3.json -md ../../docs/ai/allocation/RESULTS_3.md
```

Cả ba chạy trong vài giây và cho kết quả giống hệt từng lần (seed cố định; đã kiểm tra chạy lại sau khi sửa mã).
