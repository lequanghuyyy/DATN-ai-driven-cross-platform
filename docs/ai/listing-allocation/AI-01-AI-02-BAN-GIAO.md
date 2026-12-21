# Bàn giao AI-01 và AI-02 (dự báo 24 giờ, gợi ý chuyển quota)

Ngày 2026-12-13. Nhánh `feat/ai-24h-sku-forecast`, tách từ `feat/ai01-ai02-multichannel`. Đặc tả gốc: [TASK-AI-01-AI-02-24H.md](TASK-AI-01-AI-02-24H.md).

Tài liệu này ghi **đã làm gì, bằng chứng ở mức nào, và chưa làm gì**. Đặc tả có 10 nhóm việc. Bản này là lát cắt chạy được từ dự báo đến một gợi ý chuyển quota trên dữ liệu demo. Phần connector thật và 12 hướng chuyển chưa làm; việc thực thi một kế hoạch chuyển vẫn do quản trị viên làm ở trang tồn kho (xem mục 6).

## 1. Lệch giữa đặc tả và repo

Đặc tả nhắc những thứ repo này không có: `listing_worker.go`, `listing_shadow.go`, `listing_optimizer.go`, `allocation_advice.go`, `forecast/listing/`, migration 00125–00130, `HANDOVER.md`, `REVIEW-*.md`, `export-dataset.sql`. Đã quét mọi nhánh remote, không nhánh nào có. Vì vậy phần "tổng SKU → tỷ trọng → một cặp chuyển" được viết mới, dùng lại `allocation.go` (ý tưởng RW), `VariantAllocationInputs`, `ChannelProfiles` và bảng `ai_allocation_proposals`. Không thêm migration.

## 2. Bốn mức bằng chứng

| Mức | Có gì | Kết luận được |
|---|---|---|
| Dữ liệu | H&M 183 biến thể, 734 ngày, `sha256 bb87bef0…`, danh mục chọn mẫu nên gắn `exploratory` | Chỉ thăm dò |
| Thực nghiệm | Poisson so Mean7 trên H&M; mô phỏng khép kín bốn kênh trên H&M (không phải M5) | Thăm dò |
| Tích hợp mô phỏng | Đơn trong DB demo → Python → Go → gợi ý → ghi audit → màn hình | Luồng chạy được |
| Connector | **Chưa kiểm** | Không kết luận gì |

## 3. AI-01: Poisson so Mean7 (H&M, 56 ngày cuối làm test)

Chia theo thời gian: 56 ngày cuối để chấm, 28 ngày trước đó để chọn điều chuẩn, phần trước để train. Nhãn là số chiếc bán trong đúng một ngày. Đặc trưng chỉ lấy từ các ngày trước ngày đó. Điều kiện đủ dùng chung cho cả hai phương pháp: có ít nhất 7 ngày liên tiếp đã biết. Giao thức khóa trong `results/sku24h/protocol.json` trước khi dựng dòng test.

| | Poisson | Mean7 |
|---|---|---|
| Điểm log âm (chính, thấp hơn là tốt hơn) | 0,4803 | 0,4814 |
| MAE | 0,373 | 0,369 |
| WAPE | 0,919 | 0,910 |
| Bias | +0,081 | +0,084 |
| Phủ [P10, P90] | 96,6% | 95,6% |

Chênh điểm log âm (Poisson trừ Mean7) = −0,0011, khoảng 95% theo cụm sản phẩm (120 cụm, 2.000 lần) là [−0,0061; +0,0033]. Chứa 0, nên **chưa phân biệt được**. Theo quy tắc của đặc tả, mặc định giữ Mean7; Poisson chỉ chạy so sánh (`shadow`).

Hai điều cần nói thẳng:

- Mức bán trung bình chỉ 0,41 chiếc/SKU/ngày, rất thưa. WAPE gần 0,9 nghĩa là sai số tuyệt đối gần bằng chính số bán. Khoảng P10–P90 phủ 96% vì dữ liệu đếm rời rạc, không phải khoảng "80%".
- Poisson tốt hơn rõ ở **SKU mới** (mục 5), nhưng đó là phân tích phụ.

Mô hình huấn luyện trên H&M cho ra số thấp hơn nhiều so với Mean7 trên dữ liệu demo của shop (ví dụ 2,6 so với 7,1 chiếc). Đây là bằng chứng nhỏ cho điều đặc tả đã cảnh báo: kết quả H&M không chuyển sang shop được. Ghi: **"Chưa đủ bằng chứng áp dụng cho shop"**.

## 4. AI-02: mô phỏng khép kín trên H&M (không phải bảng M5)

> **Cập nhật 20/12/2026:** nghiên cứu AI-02 làm lại trên số bán thật từng kênh (H&M và 28 ngày M5 chưa mở), cùng máy mô phỏng của AI-01. Xem [AI-02-NGHIEN-CUU.md](AI-02-NGHIEN-CUU.md). Kết quả: chuyển buổi sáng có duyệt chỉ gỡ được khoảng một nửa thiệt hại; cách tốt nhất là chia lại phần mỗi sáng theo dự báo, cộng tự chuyển trong ngày khi một kênh còn ≤ 2 chiếc. Phần dưới đây là nghiên cứu cũ ngày 13/12, giữ lại để đối chiếu.

M5 gốc không có trên máy (`data/m5` chỉ có ba panel mẫu ngẫu nhiên, không ghép được bốn cửa hàng cùng một item). Theo đặc tả, phần M5 chưa nghiệm thu. Thay vào đó chạy đúng mục "Demo H&M" của T06: tổng bán thật từng SKU/ngày được chia cho bốn kênh bằng Multinomial, với ba kịch bản (đều, lệch 50/10/30/10, đổi kênh giữa kỳ). Khởi tạo Q = 4, 8, 16. Nhập thêm mỗi hai ngày. Duyệt tức thì, tối đa 2 chiếc, nguồn giữ ít nhất 1. 183 SKU, 4 seed test, 56 ngày.

Ngưỡng chọn trên validation (2 seed): chọn **0,10 chiếc** (ít lượt cần xem nhất mà đáp ứng không giảm quá 0,5 điểm % so với D).

| Nhánh | Tỷ lệ đáp ứng | Lượt cần xem / 100 SKU-ngày |
|---|---|---|
| A · không chuyển | 68,7% | 0 |
| D · luật RW, chuyển khi từ 2 chiếc | 77,3% | 17,3 |
| F · Mean7 × RW tối ưu, ngưỡng 0,10 | 76,7% | 3,8 |
| G · Poisson × RW tối ưu | 76,8% | 3,9 |

| So sánh | Kết quả (khoảng 95% theo cụm sản phẩm) |
|---|---|
| F so D, đáp ứng | −0,60 điểm % [−1,16; −0,04] |
| F so D, công sức | `0,7·R_D − R_F` = 8,25 [6,62; 10,05] (đạt: số lượt giảm khoảng 78%) |
| G so F, đáp ứng | +0,11 điểm % [−0,12; +0,39] (không khác biệt) |
| F0 so F (ngưỡng 0 so 0,10) | đáp ứng +1,55 điểm % nhưng lượt cần xem 21,3 so 3,8 |

**Kết luận theo tiêu chí đã khóa: chưa đủ bằng chứng.** Công sức giảm rất rõ, nhưng cận dưới của chênh lệch đáp ứng (−1,16) thấp hơn biên −0,5 đã đặt trước. Theo từng mức khởi tạo: Q=4 −0,86 [−1,62; −0,19], Q=8 −0,35 [−0,91; +0,28], Q=16 −0,59 [−1,14; −0,08]. Chỉ Q=8 có ước lượng điểm trong biên, nhưng cận dưới vẫn thấp hơn −0,5. ML (G) không làm quyết định tốt hơn F. Theo quy tắc 4 của đặc tả: ML giữ ở chế độ so sánh, không đưa vào quyết định. Kết quả này là mô phỏng với tỷ lệ kênh do mình sinh ra, không phải hành vi mua thật.

## 5. SKU mới và dữ liệu thiếu

| Tình huống | Hành vi (đã có test) |
|---|---|
| Chưa từng có đơn | `insufficient_history`, không trả số 0 |
| Dưới 7 kỳ | `insufficient_history` kèm số kỳ đang có; giao diện ghi "mới có 3 kỳ, cần ít nhất 7" |
| 7–27 kỳ | Có dự báo, gắn `low_confidence`, **không đề xuất chuyển** (`new_sku_reference_only`) |
| Từ 28 kỳ | Đủ điều kiện đề xuất |
| Ngày trước khi SKU bán lần đầu | Chưa biết, không phải 0 (đã kiểm không bị dựng thành dòng huấn luyện) |
| Một kênh, ngân sách 0, toàn số 0 | `single_listing`, `no_budget`, `no_sales_evidence`: giữ quota |
| Hơn 4 kênh | `scope_too_large`, không tự bỏ bớt kênh |
| Có kênh lỗi (alarm) | `channel_alarm`, không tự bỏ kênh đó |
| Kỳ đã có đơn sau 08:00, hoặc quá 60 phút | Vẫn hiện nhưng `reference_only` |

Căn cứ của mốc 28 kỳ: thí nghiệm SKU mới trên H&M (huấn luyện chỉ trên SKU ra mắt trước 2019-08-01, chấm 60 SKU ra mắt sau đó). Điểm log âm của Poisson ở 7–13 ngày đầu là 4,13, 14–27 ngày là 3,98, từ ngày 28 là 1,34. Mean7 tệ hơn ở cả ba mức (4,62; 4,28; 1,41) và Poisson thắng có ý nghĩa ở cả ba (khoảng 95% đều dưới 0). Cả hai đều dự báo **thấp** cho SKU mới (bias âm ở 7–13 ngày), vì sản phẩm mới thường tăng tốc sau tuần đầu. Mốc 28 là ngưỡng thăm dò, chưa kiểm trên shop thật.

**Chưa xử lý được:** kênh mới thêm vào SKU cũ. Repo không lưu thời điểm listing tham gia chia hàng, nên không phân biệt được "kênh mới chưa có đơn" với "kênh có đơn bằng 0". Hiện kênh đó nhận phần chia rất nhỏ nhờ làm trơn. Cần Core bổ sung `joined_at`.

## 6. Đã làm, chưa làm

Đã làm:

- Python: `apps/ai/forecast/sku24h/` (dữ liệu, đặc trưng, mô hình, chỉ số, `run_hm.py`, `allocate.py`, `simulate_hm.py`, `serve24.py` với `POST /forecast/skus`). Dịch vụ tuần `/forecast` giữ nguyên.
- Go dùng `sku_transfer.go` (lõi tính), `sku_local.go`, `sku_service.go` và `sku_worker.go`. Migration `00149` (`00124` trên nhánh AI-01 trước khi gộp) tạo hai bảng `ai_sku_forecasts` và `ai_sku_transfer_decisions`. Các route gồm `POST/GET /api/v1/ai/sku-transfer/proposals`, `GET .../{id}`, `POST .../{id}/reject` và `POST .../{id}/preview` (staff hoặc admin, ghi có CSRF). Đã cập nhật truy vấn sqlc, OpenAPI và kiểu TypeScript.
- Dự báo lưu một dòng cho mỗi (SKU, kỳ), công bố một lần: gọi lại không tính lại và không đổi số. Worker chạy mỗi 10 phút (tắt bằng `AI_SKU_FORECAST_WORKER=off`): công bố dự báo kỳ hiện tại cho SKU có từ hai listing trở lên, đánh dấu `catch_up` nếu chạy trễ hơn 60 phút sau 08:00, cập nhật nhãn tạm sau khi kỳ kết thúc và **đóng băng nhãn đúng một lần ở T+48h**; đơn đến muộn sau đó không đổi nhãn.
- Vòng đời đề xuất: `proposed → previewed → (executing → completed)` hoặc `rejected`. Xem trước dùng đúng bản xem trước tồn kho có sẵn với `adjustment: transfer`; cặp kênh và số lượng do server lấy từ đề xuất đã lưu, client không gửi. Từ chối ghi người, lúc, lý do và chỉ được khi kế hoạch chưa chạy. Mỗi (SKU, kỳ) chỉ một đề xuất chuyển giữ chỗ xem trước (chỉ mục duy nhất một phần).
- Server từ chối xem trước (409) khi đề xuất: đã từ chối, chỉ để tham khảo, quá 60 phút sau 08:00, quota hoặc ngân sách đã đổi, đã có đơn bán từ mốc 08:00, hoặc kỳ này đã có một lần chuyển đang chạy/xong. Nếu quota hiện tại không khớp phiên bản tồn/phân bổ (`allocation_not_in_sync`) thì đề xuất chỉ để tham khảo, vì bản xem trước tồn kho sẽ báo `PLAN_STALE`.
- Seller: thẻ "Gợi ý chuyển quota cho 24 giờ tới" có nút "Xem trước phân bổ" và "Từ chối" (kèm lý do), hiện bản xem trước và trạng thái; không có nút thực thi trong thẻ này. Mobile hiện từng kênh dạng thẻ; sửa lỗi tràn ngang của trang Trợ lý AI trên mobile (ô chọn SKU và cách chia).
- Seller: thẻ "Gợi ý chuyển quota cho 24 giờ tới" trong AI → Chia hàng.
- Seed demo: `seed-ai-demo` ghi quota ban đầu chia đều khi chưa có; sửa `seed-hm-history --replace` để xóa cả đơn đã gắn lại kênh.
- Ca số bắt buộc của T05: tổng 4 giữ nguyên (gain 0,135 dưới ngưỡng 0,25), tổng 12 chuyển 2 chiếc từ kênh ID nhỏ hơn trong hai kênh 10% sang kênh 50% (gain 1,106). Python và Go cùng ra kết quả, cùng khớp vét cạn 300 ca ngẫu nhiên.

**Chưa làm** (đừng ghi là xong):

| Hạng mục | Lý do |
|---|---|
| Thực thi trên **kênh thật** (token thật, API thật) | Chưa có sandbox thật. Đã kiểm với kênh giả (xem mục 8): toàn bộ phía mình là thật, chỉ phía sàn là bản giả. Trạng thái connector: **chưa xác minh** |
| Phục hồi sau khi ghi một phần, ghi không rõ kết quả | Chỉ kiểm ca sàn từ chối ghi. Các ca mất phản hồi, ghi dở rồi sập tiến trình do module tồn kho phụ trách, chưa kiểm riêng cho chuyển quota |
| Chấm sai số các nhãn đã đóng băng trên shop, so với Mean7 | Có nhãn T+48h nhưng chưa có báo cáo tổng hợp; shop demo chưa có đủ kỳ thật |
| M5 và so sánh F so I, E, H | Thiếu dữ liệu M5; chưa cài nhánh E, H, I |
| Khóa kế hoạch dở khi thực thi | Đã chặn đề xuất thứ hai cho cùng SKU và kỳ ở bước xem trước; chưa kiểm khi thực thi song song vì thực thi ở module khác |
| Màn B (chi tiết SKU), màn lịch sử đề xuất | Mới có một thẻ trên màn Chia hàng. API danh sách đã có, chưa có màn. Đã kiểm desktop và 390×844 bằng Chrome; chưa kiểm bàn phím và trình đọc màn hình |
| QA01–QA28 | Chỉ phủ phần liên quan tới lõi tính, SKU mới, phạm vi, vai trò của endpoint (xem dưới) |
| Quyền theo shop | Phiên bản một shop; endpoint dùng quyền staff hoặc admin có sẵn |

Quota hiện tại lấy từ `channel_listings.target_quantity`. Nếu chưa có thì dừng với `quota_unknown`, không đoán.

## 7. Tái lập

```bash
# Python (apps/ai). Cần pandas, scipy, scikit-learn, fastapi.
# Model Poisson đang dùng (từ 14/12): học trên bộ H&M gốc của Kaggle, 200 mẫu bán chạy + 1.000 mẫu ngẫu nhiên,
# chọn bằng số bán 02/07/2019–30/06/2020 (trước kỳ validation/test).
python -m forecast.sku24h.prepare_hm --transactions transactions_train.csv.zip --articles articles.csv.zip --out <hm_mix1200> --top 200 --sample-rest 1000
python -m forecast.sku24h.run_hm --hm-root <hm_mix1200> --out results/sku24h_hm_mix1200 --model models/sku24h_hm.json
# Model cũ (học trên 183 SKU bán thưa của shop demo), giữ để so sánh:
python -m forecast.sku24h.run_hm --hm-root <octoflow_hm_products> --out results/sku24h --model models/sku24h_hm_v1_thua.json
python -m forecast.sku24h.simulate_hm --hm-root <octoflow_hm_products> --model models/sku24h_hm.json --out results/sku24h
python -m pytest tests            # 126 test

# Go (apps/api). Bản tích hợp cần Postgres: APP_ENV=test và không đặt PGOPTIONS
go test ./internal/modules/ai ./internal/transport
go test -tags integration ./internal/modules/ai/... ./internal/transport/...

# Seller (apps/seller)
npm run api:generate && npm run validate:contracts && npm run typecheck && npx vitest run src/features/ai
```

Bản chạy này: Python 3.14.4, numpy 2.4.4, scipy 1.17.1, scikit-learn 1.8.0, pandas 3.1.2. Seed: bootstrap 20261213, mô phỏng validation 100–101, test 200–203. `octoflow_hm_products` không commit (có trong `.gitignore`); dựng lại bằng `scripts/catalog-hm/select_hm_catalog.py`.

Chạy thử trên máy: `dbtool seed-hm-history --sales .../sales_daily.csv --end <hôm qua> --replace`, rồi `dbtool seed-ai-demo --variants 8`, đăng nhập Seller, vào **Trợ lý AI → Chia hàng**, chọn SKU và bấm "Xem gợi ý 24 giờ". Ví dụ đã chạy: HM-768931-BLACK, quota 3/3/3, dự báo Mean7 7,1 chiếc, đề xuất chuyển 2 từ shop-c sang shop-a (gain 1,24).

## 8. Điểm cần người đọc để ý

- Quy tắc kỳ: kỳ bắt đầu 08:00 giờ Việt Nam; nhóm theo ngày bắt đầu kỳ ở truy vấn SQL. Dự báo đã công bố không đổi; nhãn tạm cập nhật đến T+48h rồi đóng băng. Đơn đến muộn sau T+48h không đổi nhãn.
- Giới hạn chuyển (2 chiếc, nguồn giữ 1, ngưỡng 0,25) là mặc định trong `DefaultSKULimits`. Mô phỏng chọn ngưỡng 0,10 trên validation. Cần quyết định dùng giá trị nào cho demo; hiện code dùng 0,25 như fixture của T05.
- `sales_only`: H&M không có lịch sử còn hàng. Không suy ra nhu cầu bị bỏ lỡ.
- Kiểm thử không chạy được ở cửa sổ 60 phút trên máy thật (hôm nay đã quá 09:00). Đường duyệt (xem trước, từ chối, quá hạn, quota lệch, có đơn mới, một lần mỗi kỳ, nhãn T+48h, SKU mới) được kiểm bằng test tích hợp có đồng hồ giả và Postgres thật (`sku_lifecycle_integration_test.go`). Trên trình duyệt, nút xem trước/từ chối được kiểm với phản hồi đề xuất được chỉnh thành "còn hạn"; gọi thật vào `/inventory/allocations/preview` với đúng cặp của đề xuất cho kết quả shop-c 3→1, shop-a 3→5.
- Có hai nhóm test đang đỏ không liên quan tới việc này và đã đỏ sẵn trên HEAD: `internal/modules/tiki` (`TestOEMChoiceKeepsExactNameAndIDAfterLegacyWhitespaceEntries`) và các test Tiki/ProductDetail trong Seller.
- **Ma trận 12 hướng với kênh giả** (`sku_execute_integration_test.go`, Postgres thật): với mỗi cặp có thứ tự trong Shopify, WooCommerce, Lazada, Tiki, test dựng listing đủ điều kiện (ghép SKU, theo dõi tồn, đã đăng; Tiki có kết nối và kho đã xác minh), cho kênh đích bán nhiều nhất, rồi chạy: đề xuất → xem trước → `StartAllocation` → `Step` cho đến khi `verified` → kiểm số trên kênh giả đọc lại, `target_quantity` đã lưu, tổng quota không đổi, tồn Core không đổi, trạng thái đề xuất, và đề xuất thứ hai trong cùng kỳ bị từ chối. Cả 12 hướng qua. Chỉ phần sàn là giả (một bộ nhớ ghi và đọc lại số). Phần giả này **không** kiểm: giới hạn tốc độ, lỗi mạng thật, hay việc sàn thật có làm tròn, trễ hoặc từ chối theo luật riêng.
- Ca sàn từ chối ghi: thực thi dừng ở `blocked`, không bao giờ báo `verified` hay `completed`, đề xuất không báo thành công, tổng quota trên các kênh không vượt tổng ban đầu.
