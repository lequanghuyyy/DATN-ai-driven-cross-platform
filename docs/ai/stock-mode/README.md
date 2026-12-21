# AI-01: tồn chung hay chia riêng cho từng sản phẩm

Bản tích hợp ngày 21/12/2026 dùng LightGBM 22 đặc trưng của nhánh `ai01-hm-lightgbm-walk-forward` tại commit `e10b47a1`. Có thể xem bản bàn giao bằng lệnh `git show e10b47a1:docs/ai/forecast/hm_full/final/HANDOFF.md` trong kho có nhánh nghiên cứu.

## 1. Tính năng làm gì

Một sản phẩm bán trên nhiều kênh có hai cách hiện số tồn:

| Chế độ | Ví dụ còn 10 cái, bán trên Shopify và Lazada | Được | Mất |
|---|---|---|---|
| **Tồn chung** (`shared`) | Shopify hiện 10, Lazada hiện 10 | Không kênh nào hết hàng sớm | Hai kênh có thể cùng bán cái cuối (bán trùng) |
| **Chia riêng** (`split`) | Shopify giữ 7, Lazada giữ 3 | Không bán trùng | Kênh hết phần phải ngừng bán dù kênh kia còn hàng |

Mỗi sáng lúc 8:00 (giờ Việt Nam), với từng sản phẩm đang bán trên **2 đến 4 kênh**, hệ thống dùng dự báo 24 giờ của sản phẩm đó để chọn chế độ ít thiệt hơn cho ngày hôm đó, rồi:

- **Chỉ gợi ý** (mặc định): hiện gợi ý kèm lý do ở tab **Tồn chung / chia riêng**; quản trị viên bấm áp dụng.
- **Tự áp dụng mỗi sáng** chỉ xét gợi ý đủ điều kiện từ 8 giờ đến trước 9 giờ, khi kỳ chưa phát sinh giao dịch. Hệ thống bỏ qua gợi ý tính muộn.
- **Tắt**: không tính.

Mục tiêu là giảm bán vượt tồn đồng thời hạn chế mất đơn do hàng nằm sai kênh. Dự báo cho biết nhu cầu 24 giờ. Luật quyết định tính rủi ro bán vượt tồn trong khoảng trễ đồng bộ. Không dùng số liệu ngày để khẳng định khả năng dự báo chính xác giờ cao điểm hoặc flash sale.

## 2. Luật quyết định

```
chênh = hệ_số × (số cái dự kiến bán trùng nếu TỒN CHUNG) − (số cái dự kiến mất bán nếu CHIA RIÊNG)
chênh > 0  → chia riêng        chênh ≤ 0 → tồn chung
```

Đầu vào của một sản phẩm:

| Đầu vào | Lấy từ đâu |
|---|---|
| Tồn bán online `S` | Tồn thực trừ hàng đã giữ chỗ, tồn an toàn, phần dành cho quầy và hàng online giữ lại (`held_online`), tối thiểu bằng 0 |
| Dự báo 24 giờ `μ` và độ phân tán `α` | Cùng kết quả đã công bố ở màn hình dự báo. Mặc định là `lgbm_nb`. Các nguồn trong `shadow` phục vụ so sánh |
| Tỉ lệ bán của từng kênh | Số bán 28 ngày, ưu tiên ngày gần (chu kỳ bán rã 7 ngày) |
| Độ trễ | Thời gian đơn về hệ thống (cài đặt, mặc định 300 giây) + p95 thời gian đẩy tồn của kênh chậm nhất trong 7 ngày (đo được, cần ít nhất 20 lần đẩy) |
| Hệ số `k` | Backend dùng 5 cho bản LightGBM đã xác minh. Nguồn khác dùng hệ số trước đây của shop hoặc 20 khi chưa có cấu hình |

- "Bán trùng dự kiến" tính trên lượng bán trong khoảng độ trễ quanh thời điểm hết hàng (hệ số giờ cao điểm 2,0); "mất bán dự kiến" tính trên phần chia cho từng kênh so với nhu cầu của kênh đó. Phân phối nhu cầu là nhị thức âm (NB2), hoặc Poisson khi `α = 0`.
- Phần chia khi chia riêng: mỗi kênh ít nhất 1 cái khi đủ hàng, phần còn lại theo tỉ lệ bán. Ví dụ 10 cái, tỉ lệ 0,8/0,2 → 7 và 3.
- Chống đổi qua đổi lại: nếu hôm trước luật đã gợi ý chia riêng thì khi hai bên gần bằng nhau vẫn giữ chia riêng.
- Giữ nguyên chế độ khi chưa đủ 7 ngày, chưa có đơn trên các kênh đang xét, thiếu dự báo hợp lệ, hết hàng, trùng mã kênh hoặc danh sách kênh đã đổi. Chỉ gợi ý có lý do `cost_rule` mới đủ điều kiện đổi.
- Bản Go (`apps/api/internal/modules/ai/stock_mode.go`) được kiểm với 369 trường hợp sinh từ bộ mô phỏng nghiên cứu (`testdata/stock_mode_golden.json`), sai lệch dưới 1e-9.

`k = 5` được chọn trên dữ liệu kiểm định cho bản LightGBM bàn giao. `r = 3` là giả định chi phí để chấm kết quả trong nghiên cứu. Hai giá trị có vai trò khác nhau và chủ shop không phải nhập chúng. Không suy rộng kết quả mô phỏng hai kênh, trễ 300 giây, sang tất cả shop.

## 3. Áp dụng thật như thế nào

Áp dụng không ghi thẳng vào tồn kho. Nó đi qua đúng luồng phân bổ có sẵn:

```
gợi ý ─► xem trước phân bổ (stock_mode = shared, hoặc split + trọng số là các phần luật đã tính)
      ─► kế hoạch bị chặn? → dừng, ghi lý do   │ không → chạy kế hoạch (giảm trước, tăng sau, đọc lại từng kênh)
      ─► trạng thái: Nên đổi → Đang cập nhật kênh → Đã đúng     (hoặc: Chưa đổi được + lý do)
```

- Chỉ **quản trị viên** được áp dụng (cùng quyền với thực thi phân bổ). Nhân viên xem được gợi ý và lý do.
- Khi áp dụng, backend kiểm tra lại chế độ bật/tắt, tồn khả dụng, dự báo, tỷ trọng, trạng thái và phạm vi kênh. Nếu dữ liệu đã thay đổi làm gợi ý cũ không còn hợp lệ, người bán cần bấm **Tính lại**. Dự báo đã công bố vẫn được giữ nguyên trong kỳ.
- Migration `00154` lưu `preview_source` cho kế hoạch. Hai nguồn `ai_auto` và `ai_seller` đều phải qua kiểm tra lần lấy đơn Lazada gần nhất trước khi tăng tồn. Chỉ thao tác xác nhận trong màn hình phân bổ thủ công mới được xem là `manual`.
- Chế độ tự động thử tối đa 3 lần cho mỗi sản phẩm mỗi kỳ.
- Sản phẩm đang tồn chung thì gợi ý **chuyển hàng giữa kênh trong 24 giờ** (AI-02) báo "không có phần riêng để chuyển" thay vì đưa số.
- Mỗi gợi ý lưu một dòng trong `ai_sku_mode_decisions` (migration `00153`) kèm mọi con số đã dùng, nên sau này đọc lại được vì sao hôm đó gợi ý như vậy.

### Thay đổi ở bộ đồng bộ (module `syncing`), cần người phụ trách module xem lại

Để có "tồn chung", bộ phân bổ được thêm một chế độ **tuỳ chọn**; mặc định không đổi gì với dữ liệu hiện có:

- Migration `00152` thêm `variant_allocation_state.stock_mode` (`split` mặc định, hoặc `shared`) và cho phép `policy_type` nhận thêm `shared`.
- Tồn chung: mọi listing tham gia cùng hiện toàn bộ ngân sách online. "Đã cam kết online" của tồn chung là **số lớn nhất**, không phải tổng (10 + 10 vẫn là 10 cái).
- Yêu cầu xem trước nhận `stock_mode`. Gửi `shared` kèm trọng số hoặc điều chỉnh theo kênh thì bị từ chối. Gửi trọng số từ màn hình phân bổ nghĩa là chia riêng.
- Khi tồn lõi đổi (bán, nhập, huỷ), listing tồn chung được hạ hoặc nâng cùng nhau.
- Màn hình phân bổ của sản phẩm có thêm lựa chọn **Tồn chung**, và không còn cộng nhầm số của các kênh khi sản phẩm đang tồn chung. `GET /api/v1/inventory/{sku}` trả thêm `stock_mode`.
- Phục hồi kế hoạch bị "cũ" (`PLAN_STALE`): với tồn chung, một kênh vừa bán sẽ hiện **nhiều hơn** mục tiêu mới (10 cái, A bán 2, B bán 1: A hiện 8, B hiện 9, mục tiêu của cả hai là 7). Phép kiểm trước khi thay kế hoạch chỉ còn đòi phần giảm của kênh khớp với đơn đã ghi của chính kênh đó, không đòi kênh đã ở đúng mục tiêu. Chia riêng giữ nguyên điều kiện cũ.
- Lùi migration `00152` bị từ chối khi còn biến thể đang tồn chung, hoặc còn kế hoạch tồn chung chưa xong.

Các tệp của module đã sửa: `allocation.go`, `allocation_plan.go`, `allocation_runtime.go`, `allocation_core_sync.go`, `allocation_orchestrator.go`, `handler.go` (nhận trường `stock_mode`), `posquota/repository.go`, `publicationworkflows/preview.go` và `service.go` (nhãn chính sách).

**Hai điều người phụ trách module nên biết:**

1. Khi đã xảy ra bán trùng, đơn bán trùng bị giữ lại chờ xử lý, và theo cơ chế sẵn có (`INBOUND_ORDERS_PENDING`) mọi kế hoạch của sản phẩm đó dừng cho tới khi người bán xử lý đơn. Nếu đơn được ghi nhận **trước khi** lệnh hạ số kịp tới kênh, kênh đó tiếp tục hiện số cũ và có thể bán trùng thêm. Tồn chung làm tình huống này dễ gặp hơn chia riêng. Phần này chưa đổi.
2. Phần sửa này đã qua một lượt soát độc lập và có test cho từng điểm, nhưng chưa chạy với kênh thật.

## 4. Cài đặt, API, giao diện

Cài đặt ở tab **Cài đặt AI**, mục "Chế độ tồn kho từng sản phẩm" (`stock_mode`):

| Tham số | Ý nghĩa | Khoảng | Mặc định |
|---|---|---|---|
| lựa chọn | `suggest` / `auto` / `off` | | `suggest` |
| `delay_seconds` | Đơn trên kênh mất bao lâu mới về hệ thống (giao diện nhập theo phút) | 0 đến 86400 | 300 |

Mục **Dự báo 24 giờ** mặc định chọn LightGBM. Một shop đã chọn rõ Poisson hoặc Mean7 giữ lựa chọn đã lưu. Muốn chuyển shop này sang LightGBM, chọn lại tại đây trước kỳ kế tiếp. Lịch sử đã công bố giữ nguyên nguồn, kể cả khi nâng cấp giữa kỳ.

| API | Ai gọi được | Làm gì |
|---|---|---|
| `GET /api/v1/ai/stock-mode?date=` | nhân viên, quản trị | Gợi ý đã lưu của một kỳ; không tính gì, không đổi gì |
| `POST /api/v1/ai/stock-mode/refresh` | quản trị | Tính lại kỳ đang chạy theo tồn hiện tại; chỉ ghi gợi ý |
| `POST /api/v1/ai/stock-mode/{variantId}/apply` | quản trị | Duyệt riêng một SKU khớp với mã biến thể trên đường dẫn |
| `POST /api/v1/ai/stock-mode/apply-selected` | quản trị | Duyệt từ 1 đến 200 SKU đã chọn, trả kết quả riêng cho từng SKU gặp lỗi |

### Thao tác của chủ shop

1. Vào **Trợ lý AI → Dự báo** để biết bao nhiêu SKU cần xem lại. Chọn SKU để xem dự báo 24 giờ và lịch sử bán, rồi mở gợi ý tồn kho. Khi đi qua lại giữa hai tab, hệ thống giữ đúng SKU và kỳ bán. Nếu SKU vắng ở tab đích, giao diện báo thiếu dữ liệu.
2. Trong **Tồn chung / chia riêng**, lọc theo mã, tên hoặc hướng chuyển. Mở **Vì sao?** để xem rủi ro, nguồn dự báo và lượng hàng từng kênh. Ví dụ, kho còn 2 chiếc và hai kênh cùng hiển thị 2. Khi chia riêng, mỗi kênh có thể được phân 1 chiếc.
3. Bấm **Duyệt SKU** hoặc chọn các SKU đang hiện và bấm **Duyệt**. Kiểm tra đúng kỳ, mã hàng, chế độ và số lượng trước → sau trên mỗi kênh. Bấm **Hủy** hoặc Esc sẽ đóng cửa sổ mà không gửi yêu cầu. Chỉ **Xác nhận** mới gửi danh sách đã xem. Đổi bộ lọc hoặc đổi kỳ sẽ bỏ lựa chọn.
4. Theo dõi từng SKU. **Đã gửi** nghĩa là hệ thống đã nhận yêu cầu. Chờ **Đã đúng** sau khi các kênh cập nhật và được kiểm tra lại. Nếu một phần bị lỗi, kiểm tra hướng dẫn của từng SKU. Khi mất kết nối, web tự thử đọc lại trạng thái, không tự gửi lại lệnh duyệt.

Kỳ bán bắt đầu lúc 08:00 giờ Việt Nam. Kỳ cũ chỉ dùng để tra cứu. Nhân viên xem được lý do. Chỉ quản trị viên được tính lại và duyệt vì tính lại sẽ làm hết hiệu lực các gợi ý đang chờ xác nhận. **Tính lại** cập nhật gợi ý của kỳ hiện tại theo số tồn mới, không thay đổi dự báo đã công bố hoặc số lượng trên kênh. Chế độ mặc định vẫn là **Chỉ gợi ý**. Tự động áp dụng dùng luồng riêng với các điều kiện ở mục 3.

### Dữ liệu xác nhận và triển khai

Cả hai API duyệt đều yêu cầu JSON. Web dùng `apply-selected` cho cả một và nhiều SKU. Sao chép `period_start` từ báo cáo, `decision_id` từ `item.id` và giữ nguyên chuỗi `updated_at` của từng gợi ý.

```json
{
  "period_start": "2026-12-21T08:00:00+07:00",
  "items": [
    {
      "variant_id": "10000000-0000-4000-8000-000000000001",
      "decision_id": "20000000-0000-4000-8000-000000000002",
      "updated_at": "2026-12-21T08:01:02.123456+07:00",
      "current_mode": "shared",
      "recommended_mode": "split"
    }
  ]
}
```

- Máy chủ từ chối yêu cầu rỗng, trùng SKU, sai kỳ hoặc thiếu thông tin. Máy chủ kiểm tra lại gợi ý và số lượng từng kênh trước khi chạy kế hoạch. Nếu một SKU đã thay đổi, các SKU hợp lệ khác vẫn có thể được gửi. Đọc `requested`, `submitted` và `failed` để phân biệt các trường hợp.
- Web đọc báo cáo theo từng trang tối đa 500 SKU và giữ nguyên ngày cho các trang sau. Phản hồi duyệt chỉ kèm trang đầu tiên. Web tải lại danh sách sau khi gửi để cập nhật toàn bộ kết quả.
- Cập nhật API trước, sau đó cập nhật Seller. Đường dẫn cũ `apply-all` đã được bỏ vì máy chủ cũ có thể bỏ qua danh sách xác nhận và duyệt toàn bộ. Không gọi lại đường dẫn cũ nếu máy chủ chưa hỗ trợ `apply-selected`.

## 5. Nạp và kiểm tra mô hình

Hai tệp `apps/ai/models/sku24h_lgbm_hm.txt` và `sku24h_lgbm_hm.json` đi cùng nhau. Phiên bản `hm_x22_last_walk_f0` có 240 cây và độ phân tán NB2 cố định 0,24253659839174654. SHA-256 tệp cây phải bằng `730fc26c9c1357ed34653c1a870802236ccae3e551b0830ac37f9b4507c23e10`.

- Bản Docker của dịch vụ dự báo nằm trong `compose.ai03.yaml` và dùng cùng `compose.yaml`. Dịch vụ sẵn sàng khi có thể phục vụ Mean7. Kiểm tra riêng `GET /health` để xác nhận có `lgbm_nb` trong `sku24h_methods`.
- Nếu LightGBM không nạp được hoặc phản hồi dịch vụ không hợp lệ, dự báo chuyển sang Mean7 đã làm trơn. API trả về `method`, `requested_method`, `model_version`, `model_sha256` nếu có, và `fallback_reason` nếu phải dùng dự phòng.
- Kiểm tra một kỳ mới với mô hình thật trên PostgreSQL dành riêng cho test. Cấu hình `APP_ENV=test`, các biến kết nối DB, `goose` và `AI01_TEST_FORECAST_URL` trỏ tới dịch vụ Python thử nghiệm. Tại `apps/api`, chạy `go test -tags=integration -count=1 -v ./internal/modules/ai -run '^TestStockModeReleaseWithPython$'`. Ca này yêu cầu nguồn công bố và nguồn của luật đều là `lgbm_nb`, cùng phiên bản, cùng dự báo và hệ số của luật bằng 5.
- Kiểm thử hàng giữ lại và nguồn xác nhận bằng `go test -tags=integration -count=1 ./internal/modules/syncing -run '^TestStockAdvicePreservesHeldOnlineAndIdentifiesApproval$'`.

## 6. Bơm dữ liệu giả để thử

Cơ chế gồm ba bước, mỗi bước là một lệnh. Tất cả chỉ chạy ở môi trường `development`/`test`.

**Bước 1. Lịch sử bán hàng và kênh** (xem thêm `docs/ai/RUN_LOCAL.md`):

```bash
cd apps/api
go run ./cmd/dbtool seed-hm
go run ./cmd/dbtool seed-hm-history --sales PATH/sales_daily.csv --end <hôm qua> --replace --fill-gap
go run ./cmd/dbtool seed-hm-stock --weeks 3
go run ./cmd/dbtool seed-ai-demo --variants 8 --reset-today
```

- `--fill-gap`: lịch sử H&M được dời theo **số tuần chẵn** để giữ đúng thứ trong tuần, nên có thể thiếu tới 6 ngày cuối. Thiếu các ngày đó thì mọi cách dự báo đều hiểu là "hàng vừa ngừng bán" và đoán rất thấp. Lựa chọn này chép lại đúng các thứ đó của tuần liền trước để lịch sử chạy tới hôm qua. Ví dụ đo ngày 19/12/2026 trên sản phẩm bán chạy nhất: không lấp thì LightGBM đoán 1,6 cái/ngày trong khi trung bình 7 ngày là 11; có lấp thì 19,5 so với 16,2.
- `--reset-today`: dự báo 24 giờ được chốt **một lần mỗi kỳ** (8:00 sáng) để sau này chấm điểm được, nên lịch sử bơm vào giữa ngày bình thường phải tới sáng hôm sau mới có tác dụng. Lựa chọn này xoá dự báo của kỳ đang chạy cho các sản phẩm demo, cùng các gợi ý chế độ tồn kho chưa được áp dụng, để lần tính tiếp theo dùng lịch sử mới. Gợi ý đã thành kế hoạch phân bổ được giữ nguyên. Chỉ dùng cho demo.

**Bước 2. Tạo tình huống "sắp hết hàng".** Với tồn đầu kỳ đủ 3 tuần bán, mọi sản phẩm được gợi ý tồn chung. Kịch bản dưới đây hạ tồn của vài sản phẩm bán chạy nhất. Nó đi qua **API của chính sản phẩm** (điều chỉnh tồn có ghi sổ, rồi tính lại gợi ý), không ghi thẳng vào database:

```bash
# chạy thử, chỉ in kế hoạch:
SMOKE_AUTH_EMAIL=admin@demo.test SMOKE_AUTH_PASSWORD='...' node scripts/ai01-stock-mode-demo.mjs
# thực hiện: hạ tồn 3 sản phẩm bán chạy nhất xuống còn 2 cái
SMOKE_AUTH_EMAIL=admin@demo.test SMOKE_AUTH_PASSWORD='...' node scripts/ai01-stock-mode-demo.mjs --apply --tight 3 --units 2
```

Kịch bản chỉ chạy với địa chỉ máy cục bộ (trừ khi thêm `--allow-remote`). Số tồn nó tạo ra là dữ liệu giả lập cho buổi demo; mọi thay đổi nằm trong sổ điều chỉnh tồn kho với lý do "AI-01 demo".

**Bước 3. Xem kết quả** ở Trợ lý AI → tab “Tồn chung / chia riêng”. Bảng dưới là ví dụ lưu từ ngày 19/12/2026, dùng mô hình cũ và k = 20. Bản mới có thể cho gợi ý khác.

| Sản phẩm | Còn | AI đoán 24 giờ | AI gợi ý |
|---|---|---|---|
| 3 sản phẩm bị hạ tồn | 2 cái | 7,3 / 9,4 / 19,5 cái | Chia riêng ("sắp hết, dễ bán trùng") |
| 3 sản phẩm còn nhiều | 10 / 23 / 148 cái | 2,5 / 4,9 / 3,8 cái | Tồn chung ("hàng còn nhiều") |
| 2 sản phẩm hết hàng | 0 cái | 1,9 / 2,5 cái | Giữ nguyên chế độ đang dùng |

Lưu ý: khi dự báo thấp (dưới khoảng 2 cái/ngày) thì dù chỉ còn 2 cái, luật vẫn chọn tồn chung, vì trong 5 đến 7 phút trễ gần như không thể có hai đơn cùng lúc. Muốn thấy nhiều sản phẩm cần chia riêng hơn mà không đổi tồn: tăng độ trễ trong cài đặt (ví dụ 60 phút).

## 7. Kết quả lịch sử cho phiên bản cũ dùng k = 20

Các con số sau thuộc thử nghiệm đã khóa ngày 19/12/2026 với k = 20. Không dùng bảng này để báo cáo kết quả của bản 240 cây, k = 5. Điểm thiệt hại được tính trên 1.000 chiếc nhu cầu, lấy trung bình các mức trễ, với mỗi chiếc bán vượt tính 3 điểm và mỗi chiếc mất bán tính 1 điểm.

| Cách làm | H&M | M5 CA | M5 TX | M5 WI |
|---|---|---|---|---|
| Luôn tồn chung | 0,765 | 2,056 | 1,918 | 1,866 |
| Luôn chia riêng | 1,374 | 4,012 | 4,194 | 3,119 |
| Luật này + trung bình 7 ngày | 0,232 | 0,823 | 0,784 | 0,679 |
| **Luật này + LightGBM** | **0,231** | **0,790** | **0,775** | **0,667** |

Theo độ trễ, trên H&M (luật + LightGBM so với luôn tồn chung): 30 giây 0,035 so với 0,036; 5 phút 0,239 so với 0,357; 60 phút 0,570 so với 2,554.

Những điều phải nói đúng khi báo cáo:

1. **Tồn kho, giờ đặt đơn trong ngày và độ trễ là mô phỏng.** Dữ liệu thật chỉ là số bán theo ngày của H&M và M5. Chưa có kiểm chứng trên đơn thật của shop.
2. **Phần lớn lợi ích đến từ luật, không phải từ mô hình học máy.** LightGBM chỉ hơn trung bình 7 ngày vài phần trăm trong cùng luật, và trên H&M khoảng tin cậy của chênh lệch chứa số 0.
3. **Độ trễ ngắn thì gần như không cần chia.** Ở 30 giây, luôn tồn chung đã tốt gần bằng. Với mặc định 5 phút, luật chỉ gợi ý chia riêng cho sản phẩm bán chạy còn 1 đến 2 cái; đa số sản phẩm sẽ là tồn chung. Đó là hành vi đúng của luật, không phải lỗi.
4. Quyết định một lần đầu mỗi kỳ. Trong ngày tồn giảm mạnh thì gợi ý không tự đổi, trừ khi bấm "Tính lại".
5. Mô hình huấn luyện trên dữ liệu thời trang H&M. Shop có mặt hàng khác nhiều thì nên coi dự báo là tham khảo.
6. **Sau một lần bán trùng, sản phẩm đó ngừng đồng bộ cho tới khi người bán xử lý đơn bị giữ lại** (xem mục 3). Mô phỏng nghiên cứu coi như kênh được sửa lại sau đúng độ trễ; sản phẩm thật có thể chậm hơn thế, nên thiệt hại thật của một lần bán trùng có thể lớn hơn con số mô phỏng.
7. Với kênh mô phỏng (`shop-a/b/c`), bước xem trước phân bổ báo kênh chưa sẵn sàng (chưa có liên kết sản phẩm với sàn thật), nên bấm áp dụng sẽ ra "Chưa đổi được" kèm lý do. Trên dữ liệu demo cục bộ vì vậy chỉ xem được **gợi ý**; việc đổi chế độ thật được kiểm bằng test tích hợp với kênh giả (mục 8) và cần kênh đã kết nối để chạy tay.
8. Dữ liệu demo là số bán của H&M dời ngày, chia cho ba kênh theo tỉ lệ bịa 55/30/15, và (với `--fill-gap`) vài ngày cuối là bản chép của tuần trước. Nó dùng để thử tính năng, không phải để đo chất lượng mô hình.

## 8. Kiểm thử

| Phần | Tệp | Kiểm gì |
|---|---|---|
| Luật | `ai/stock_mode_test.go` | 369 trường hợp đối chiếu với bộ mô phỏng nghiên cứu; chia phần; hệ số; chống đổi qua lại |
| Dịch vụ | `ai/stock_mode_service_test.go`, `ai/stock_mode_integration_test.go` | Chọn nguồn dự báo; lưu một lần mỗi kỳ; áp dụng thật qua xem trước + bộ điều phối với kênh giả; tự động; lỗi hiện rõ và có giới hạn; HTTP và phân quyền |
| Bộ đồng bộ | `syncing/shared_stock_mode_test.go`, `syncing/shared_stock_mode_integration_test.go` | Tồn chung hiện đủ trên mọi kênh, theo tồn lõi, từ chối yêu cầu sai, chia riêng không đổi; hai kênh cùng bán; kế hoạch cũ được thay sau khi kênh thứ hai bán giữa chừng; đường HTTP nhận `stock_mode`; lùi migration bị từ chối khi còn đang dùng |
| Dịch vụ dự báo | `apps/ai/tests/test_sku24h_lgbm.py` | Nạp mô hình, khớp dự đoán nghiên cứu, phân tán NB, thiếu mô hình thì báo rõ |
| Bơm dữ liệu | `platform/seed/history_hm_test.go`, `ai/ai_demo_integration_test.go` | Dời ngày giữ đúng thứ; lấp ngày cuối bằng tuần trước; `--reset-today` chỉ xoá kỳ đang chạy và giữ gợi ý đã áp dụng |
| Giao diện | `StockModePanel.test.tsx`, `AiSettingsPanel.test.tsx`, `allocation.presentation.test.ts` | Danh sách, lý do, phân quyền nút áp dụng, áp dụng tất cả có xác nhận, cài đặt, tổng số khi tồn chung |
