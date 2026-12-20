# AI-01: tồn chung hay chia riêng cho từng sản phẩm

Cập nhật 2026-12-19. Tài liệu này mô tả phần đã gắn vào sản phẩm. Phần nghiên cứu (chọn dữ liệu, huấn luyện, kết quả test) nằm ngoài repo, trong thư mục `ml-forecasting/ai01` và hai tệp `AI01_NGHIEN_CUU_KET_QUA.md`, `AI01_KET_QUA_TEST_DAY_DU.md`.

## 1. Tính năng làm gì

Một sản phẩm bán trên nhiều kênh có hai cách hiện số tồn:

| Chế độ | Ví dụ còn 10 cái, bán trên Shopify và Lazada | Được | Mất |
|---|---|---|---|
| **Tồn chung** (`shared`) | Shopify hiện 10, Lazada hiện 10 | Không kênh nào hết hàng sớm | Hai kênh có thể cùng bán cái cuối (bán trùng) |
| **Chia riêng** (`split`) | Shopify giữ 7, Lazada giữ 3 | Không bán trùng | Kênh hết phần phải ngừng bán dù kênh kia còn hàng |

Mỗi sáng lúc 8:00 (giờ Việt Nam), với từng sản phẩm đang bán trên **2 đến 4 kênh**, hệ thống dùng dự báo 24 giờ của sản phẩm đó để chọn chế độ ít thiệt hơn cho ngày hôm đó, rồi:

- **Chỉ gợi ý** (mặc định): hiện gợi ý kèm lý do ở tab **Tồn chung / chia riêng**; quản trị viên bấm áp dụng.
- **Tự áp dụng mỗi sáng**: hệ thống tự tạo và chạy kế hoạch phân bổ theo gợi ý.
- **Tắt**: không tính.

Đây là đúng hướng đề tài đã chốt: *dùng dự báo nhu cầu từng SKU để quyết định khi nào đẩy toàn bộ tồn, khi nào chia riêng, nhằm giảm bán trùng mà gần như không làm giảm số lượng bán ra.* Không có ngưỡng tồn cố định do người đặt; ngưỡng thay đổi theo sức bán dự báo của từng sản phẩm.

## 2. Luật quyết định

```
chênh = hệ_số × (số cái dự kiến bán trùng nếu TỒN CHUNG) − (số cái dự kiến mất bán nếu CHIA RIÊNG)
chênh > 0  → chia riêng        chênh ≤ 0 → tồn chung
```

Đầu vào của một sản phẩm:

| Đầu vào | Lấy từ đâu |
|---|---|
| Tồn bán online `S` | Ngân sách online của bộ phân bổ (tồn bán được trừ phần giữ cho quầy) |
| Dự báo 24 giờ `μ` và độ phân tán `α` | Bản dự báo đã chốt của kỳ: `lgbm_nb` nếu đã cài mô hình, nếu không thì `mean7_nb` (trung bình 7 ngày + phân tán NB), cuối cùng là `mean7` với phân tán mặc định |
| Tỉ lệ bán của từng kênh | Số bán 28 ngày, ưu tiên ngày gần (chu kỳ bán rã 7 ngày) |
| Độ trễ | Thời gian đơn về hệ thống (cài đặt, mặc định 300 giây) + p95 thời gian đẩy tồn của kênh chậm nhất trong 7 ngày (đo được, cần ít nhất 20 lần đẩy) |
| Hệ số | Cài đặt, mặc định 20 |

- "Bán trùng dự kiến" tính trên lượng bán trong khoảng độ trễ quanh thời điểm hết hàng (hệ số giờ cao điểm 2,0); "mất bán dự kiến" tính trên phần chia cho từng kênh so với nhu cầu của kênh đó. Phân phối nhu cầu là nhị thức âm (NB2), hoặc Poisson khi `α = 0`.
- Luật ước lượng "mất bán" với phần chia theo tỉ lệ: mỗi kênh ít nhất 1 cái khi đủ hàng, phần còn lại theo tỉ lệ bán. Ví dụ 10 cái, tỉ lệ 0,8/0,2 → 7 và 3. Đây đúng là cách nghiên cứu đã làm.
- Phần **thật sự đẩy lên kênh** thì chia theo dự báo (nghiên cứu AI-02, cấu hình `toiuu`): mỗi kênh 1 cái trước khi đủ hàng, rồi từng cái còn lại về kênh có xác suất bán được nó cao nhất, tức kênh có P(nhu cầu ≥ phần + 1) lớn nhất. Ví dụ 10 cái, dự báo 6 cái/ngày, tỉ lệ 0,8/0,2 → **8 và 2**: kênh bán chậm (khoảng 1,2 cái/ngày) hiếm khi bán tới cái thứ 3, còn kênh nhanh dễ bán cái thứ 8 hơn. Dự báo thấp thì kết quả trùng với chia theo tỉ lệ.
- **Sản phẩm đang chia riêng và vẫn được khuyên chia riêng thì mỗi sáng được chia lại phần** nếu phần đang giữ khác phần hôm nay (cờ `resplit`). Không chia lại thì kênh đã bán hết phần đứng ở 0 tới lần nhập sau, trong khi hàng còn nằm ở kênh bán chậm. Hai trường hợp **không** tự chia lại: sản phẩm có hàng người bán đang giữ lại ("Thu hồi từ kênh", `held_online > 0`), vì kế hoạch có trọng số sẽ bày lại số đó lên kênh; và sản phẩm có hai listing cùng loại kênh (ví dụ hai shop Lazada), vì trọng số của kế hoạch tính theo loại kênh nên không đặt được phần riêng cho từng listing.
- Tồn bán online `S` của AI giờ tính đúng như bộ phân bổ (`posquota.OnlineBudget`): trừ phần quầy **còn lại** (`remaining_quota`), không trừ phần quầy được cấp. Trước ngày 20/12 AI trừ phần được cấp, nên khi quầy đã bán vài cái thì số AI tính nhỏ hơn số bộ phân bổ đẩy lên kênh.
- Chống đổi qua đổi lại: nếu hôm trước luật đã gợi ý chia riêng thì khi hai bên gần bằng nhau vẫn giữ chia riêng.
- Không có dự báo (sản phẩm chưa đủ 7 ngày dữ liệu) hoặc chưa kênh nào có đơn → **tồn chung**, không đoán bừa. Hết hàng, hoặc danh sách kênh vừa đổi sau khi dự báo → **giữ nguyên** chế độ đang dùng.
- Bản Go (`apps/api/internal/modules/ai/stock_mode.go`) được kiểm với 369 trường hợp sinh từ bộ mô phỏng nghiên cứu (`testdata/stock_mode_golden.json`), sai lệch dưới 1e-9.
- Phép chia theo dự báo (`stock_split.go`, `ForecastSplit`) chép từng bước hàm `alloc_opt` của máy mô phỏng AI-02 và ra **đúng từng cái** trên 600 trường hợp (`testdata/stock_split_golden.json`, sinh bằng `ml-forecasting/ai02/xuat_golden_chia.py`). Với tồn nhỏ, test còn thử hết mọi cách chia: không cách nào bán được nhiều hơn.

Mặc định hệ số 20 là giá trị được chọn trên tập validation cho dạng luật **không tự chuyển hàng trong ngày**, vì sản phẩm hiện không có bước tự chuyển đó.

## 3. Áp dụng thật như thế nào

Áp dụng không ghi thẳng vào tồn kho. Nó đi qua đúng luồng phân bổ có sẵn:

```
gợi ý ─► xem trước phân bổ (stock_mode = shared, hoặc split + trọng số là phần chia hôm nay)
      ─► kế hoạch bị chặn? → dừng, ghi lý do   │ không → chạy kế hoạch (giảm trước, tăng sau, đọc lại từng kênh)
      ─► trạng thái: Nên đổi → Đang cập nhật kênh → Đã đúng     (hoặc: Chưa đổi được + lý do)
         chia lại:  Nên chia lại → Đang chia lại phần → Đã đúng (hoặc: Chưa chia lại được + lý do)
```

Chia lại dùng đúng đường trên, không thêm gì vào bộ đồng bộ: một kế hoạch `split` có trọng số luôn đặt lại mục tiêu từng kênh bằng `Allocate(ngân sách, trọng số)`, kể cả khi sản phẩm đã chia riêng sẵn. Kế hoạch lưu trọng số đó, nên hàng nhập thêm trong ngày cũng được chia theo phần hôm nay.

- Chỉ **quản trị viên** được áp dụng (cùng quyền với thực thi phân bổ). Nhân viên xem được gợi ý và lý do.
- Chế độ tự động thử tối đa 3 lần cho mỗi sản phẩm mỗi kỳ; lần hỏng hiện rõ trên màn hình, không âm thầm thử mãi. Ở chế độ tự động, lượt 8:00 vừa đổi chế độ vừa chia lại phần; ở chế độ chỉ gợi ý, người bán bấm "Chia lại phần" hoặc "Áp dụng tất cả".
- Sản phẩm đang tồn chung thì gợi ý **chuyển hàng giữa kênh trong 24 giờ** (AI-02) báo "không có phần riêng để chuyển" thay vì đưa số.
- Mỗi gợi ý lưu một dòng trong `ai_sku_mode_decisions` (migration `00128`) kèm mọi con số đã dùng, nên sau này đọc lại được vì sao hôm đó gợi ý như vậy.

### Thay đổi ở bộ đồng bộ (module `syncing`), cần người phụ trách module xem lại

Để có "tồn chung", bộ phân bổ được thêm một chế độ **tuỳ chọn**; mặc định không đổi gì với dữ liệu hiện có:

- Migration `00127`: `variant_allocation_state.stock_mode` (`split` mặc định, hoặc `shared`); `policy_type` nhận thêm `shared`.
- Tồn chung: mọi listing tham gia cùng hiện toàn bộ ngân sách online. "Đã cam kết online" của tồn chung là **số lớn nhất**, không phải tổng (10 + 10 vẫn là 10 cái).
- Yêu cầu xem trước nhận `stock_mode`. Gửi `shared` kèm trọng số hoặc điều chỉnh theo kênh thì bị từ chối. Gửi trọng số từ màn hình phân bổ nghĩa là chia riêng.
- Khi tồn lõi đổi (bán, nhập, huỷ), listing tồn chung được hạ hoặc nâng cùng nhau.
- Màn hình phân bổ của sản phẩm có thêm lựa chọn **Tồn chung**, và không còn cộng nhầm số của các kênh khi sản phẩm đang tồn chung. `GET /api/v1/inventory/{sku}` trả thêm `stock_mode`.
- Phục hồi kế hoạch bị "cũ" (`PLAN_STALE`): với tồn chung, một kênh vừa bán sẽ hiện **nhiều hơn** mục tiêu mới (10 cái, A bán 2, B bán 1: A hiện 8, B hiện 9, mục tiêu của cả hai là 7). Phép kiểm trước khi thay kế hoạch chỉ còn đòi phần giảm của kênh khớp với đơn đã ghi của chính kênh đó, không đòi kênh đã ở đúng mục tiêu. Chia riêng giữ nguyên điều kiện cũ.
- Lùi migration `00127` bị từ chối khi còn biến thể đang tồn chung, hoặc còn kế hoạch tồn chung chưa xong.

Các tệp của module đã sửa: `allocation.go`, `allocation_plan.go`, `allocation_runtime.go`, `allocation_core_sync.go`, `allocation_orchestrator.go`, `handler.go` (nhận trường `stock_mode`), `posquota/repository.go`, `publicationworkflows/preview.go` và `service.go` (nhãn chính sách).

**Hai điều người phụ trách module nên biết:**

1. Khi đã xảy ra bán trùng, đơn bán trùng bị giữ lại chờ xử lý, và theo cơ chế sẵn có (`INBOUND_ORDERS_PENDING`) mọi kế hoạch của sản phẩm đó dừng cho tới khi người bán xử lý đơn. Nếu đơn được ghi nhận **trước khi** lệnh hạ số kịp tới kênh, kênh đó tiếp tục hiện số cũ và có thể bán trùng thêm. Tồn chung làm tình huống này dễ gặp hơn chia riêng. Phần này chưa đổi.
2. Phần sửa này đã qua một lượt soát độc lập và có test cho từng điểm, nhưng chưa chạy với kênh thật.

## 4. Cài đặt, API, giao diện

Cài đặt ở tab **Cài đặt AI**, mục "Chế độ tồn kho từng sản phẩm" (`stock_mode`):

| Tham số | Ý nghĩa | Khoảng | Mặc định |
|---|---|---|---|
| lựa chọn | `suggest` / `auto` / `off` | | `suggest` |
| `coefficient` | Một cái bán trùng nặng bằng mấy cái mất bán | 1 đến 1000 | 20 |
| `delay_seconds` | Đơn trên kênh mất bao lâu mới về hệ thống (giao diện nhập theo phút) | 0 đến 86400 | 300 |

Mục "Dự báo 24 giờ" có thêm lựa chọn **LightGBM** (`lgbm_nb`), chỉ chọn được khi dịch vụ dự báo đã nạp mô hình.

| API | Ai gọi được | Làm gì |
|---|---|---|
| `GET /api/v1/ai/stock-mode?date=` | nhân viên, quản trị | Gợi ý đã lưu của một kỳ; không tính gì, không đổi gì |
| `POST /api/v1/ai/stock-mode/refresh` | nhân viên, quản trị | Tính lại kỳ đang chạy theo tồn hiện tại; chỉ ghi gợi ý |
| `POST /api/v1/ai/stock-mode/{variantId}/apply` | quản trị | Đưa một sản phẩm về chế độ được gợi ý |
| `POST /api/v1/ai/stock-mode/apply-all` | quản trị | Làm vậy cho mọi sản phẩm có gợi ý khác chế độ đang dùng, hoặc đang chia riêng mà cần chia lại phần |

Giao diện: trang **Trợ lý AI**, tab **Tồn chung / chia riêng** (`apps/seller/src/features/ai/components/StockModePanel.tsx`). Mỗi dòng là một sản phẩm: còn bao nhiêu, AI đoán bán bao nhiêu, đang dùng chế độ nào, AI gợi ý chế độ nào, trạng thái. Bấm "Vì sao?" để xem lý do bằng câu thường, hai mức thiệt hại đã so và số lượng từng kênh. Sản phẩm cần chia lại hiện "Nên chia lại" với nút "Chia lại phần", và câu lý do ghi phần cũ → mới của từng kênh (ví dụ "Shopify 0 → 7, Lazada 8 → 1"). API trả thêm `resplit` cho từng sản phẩm và `summary.resplit`.

## 5. Cài mô hình LightGBM

Mô hình đã nằm sẵn trong git: `apps/ai/models/sku24h_lgbm_hm.txt` (khoảng 7 MB) và `sku24h_lgbm_hm.json` (cột, sha256, độ phân tán), cạnh mô hình Poisson 24 giờ `sku24h_hm.json`. Pull về rồi chạy dịch vụ dự báo là có; `GET /health` phải liệt kê `"lgbm_nb"` trong `sku24h_methods`. Các tệp khác trong `apps/ai/models/` không được commit.

Chỉ cần lệnh cài khi thay bằng một mô hình huấn luyện lại (nguồn: `ml-forecasting/ai01/out/hm_models/lgbm.txt` và `phan_tan.json`):

```bash
cd apps/ai
python -m forecast.sku24h.install_lgbm --booster <đường dẫn>/lgbm.txt --dispersion <đường dẫn>/phan_tan.json
# rồi khởi động lại dịch vụ dự báo
```

Lệnh cài từ chối mô hình sai cột hoặc sai mục tiêu.

**Không cài thì vẫn chạy được:** luật dùng trung bình 7 ngày với độ phân tán NB (`dispersion_hm.json`, có trong git), và lựa chọn LightGBM trong cài đặt bị khoá kèm lý do. Theo kết quả test (mục 7), hai cách cho kết quả gần như nhau.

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

**Bước 3. Xem kết quả** ở Trợ lý AI → tab "Tồn chung / chia riêng". Kết quả đã chạy thật trên máy ngày 19/12/2026 (8 sản phẩm, 3 kênh mô phỏng, cài đặt mặc định, dự báo bằng LightGBM):

| Sản phẩm | Còn | AI đoán 24 giờ | AI gợi ý |
|---|---|---|---|
| 3 sản phẩm bị hạ tồn | 2 cái | 7,3 / 9,4 / 19,5 cái | Chia riêng ("sắp hết, dễ bán trùng") |
| 3 sản phẩm còn nhiều | 10 / 23 / 148 cái | 2,5 / 4,9 / 3,8 cái | Tồn chung ("hàng còn nhiều") |
| 2 sản phẩm hết hàng | 0 cái | 1,9 / 2,5 cái | Giữ nguyên chế độ đang dùng |

Lưu ý: khi dự báo thấp (dưới khoảng 2 cái/ngày) thì dù chỉ còn 2 cái, luật vẫn chọn tồn chung, vì trong 5 đến 7 phút trễ gần như không thể có hai đơn cùng lúc. Muốn thấy nhiều sản phẩm cần chia riêng hơn mà không đổi tồn: tăng độ trễ trong cài đặt (ví dụ 60 phút).

## 7. Căn cứ nghiên cứu, và những điều phải nói đúng

Kết quả trên **tập test** (đã khoá 2026-12-19, mỗi tập test chỉ dùng một lần), cho đúng dạng luật sản phẩm đang dùng (không tự chuyển hàng trong ngày, hệ số 20). Đơn vị: điểm thiệt hại trên 1.000 cái nhu cầu, trung bình các kịch bản độ trễ, một cái bán trùng tính 3 điểm, một cái mất bán tính 1 điểm. Thấp hơn là tốt hơn.

| Cách làm | H&M | M5 CA | M5 TX | M5 WI |
|---|---|---|---|---|
| Luôn tồn chung | 0,765 | 2,056 | 1,918 | 1,866 |
| Luôn chia riêng | 1,374 | 4,012 | 4,194 | 3,119 |
| Luật này + trung bình 7 ngày | 0,232 | 0,823 | 0,784 | 0,679 |
| **Luật này + LightGBM** | **0,231** | **0,790** | **0,775** | **0,667** |

Theo độ trễ, trên H&M (luật + LightGBM so với luôn tồn chung): 30 giây 0,035 so với 0,036; 5 phút 0,239 so với 0,357; 60 phút 0,570 so với 2,554.

> **Sửa ngày 20/12/2026 (nghiên cứu AI-02, `docs/ai/listing-allocation/AI-02-NGHIEN-CUU.md`):** các con số trên giả định rằng SKU đang chia riêng được **chia lại phần mỗi sáng**. Bản trước ngày 20/12 không làm việc này: SKU ở lại chế độ chia riêng giữ mãi phần cũ, kênh nào bán hết phần thì đứng ở 0 tới lần nhập sau. Mô phỏng đúng cách đó cho điểm 5,93 (H&M) và 7,1–9,8 (M5, 28 ngày test mới), **cao hơn cả luôn tồn chung**.
>
> **Đã sửa cùng ngày:** sản phẩm giờ chia lại phần mỗi sáng theo dự báo (mục 2, 3). Đây là cấu hình `Q|toiuu|khong|lgbm_nb@20` của nghiên cứu AI-02, điểm trên test là 0,222 (H&M), 0,770 / 0,781 / 0,710 (M5 CA / TX / WI, 28 ngày test mới). Điều kiện: để chế độ **tự áp dụng mỗi sáng**; ở chế độ chỉ gợi ý thì người bán phải bấm. **Chưa làm:** tự chuyển hàng trong ngày khi một kênh còn ≤ 2 chiếc. Có bước này thì điểm còn 0,137 (H&M) và 0,49–0,58 (M5).

Những điều phải nói đúng khi báo cáo:

1. **Tồn kho, giờ đặt đơn trong ngày và độ trễ là mô phỏng.** Dữ liệu thật chỉ là số bán theo ngày của H&M và M5. Chưa có kiểm chứng trên đơn thật của shop.
2. **Phần lớn lợi ích đến từ luật, không phải từ mô hình học máy.** LightGBM chỉ hơn trung bình 7 ngày vài phần trăm trong cùng luật, và trên H&M khoảng tin cậy của chênh lệch chứa số 0.
3. **Độ trễ ngắn thì gần như không cần chia.** Ở 30 giây, luôn tồn chung đã tốt gần bằng. Với mặc định 5 phút, luật chỉ gợi ý chia riêng cho sản phẩm bán chạy còn 1 đến 2 cái; đa số sản phẩm sẽ là tồn chung. Đó là hành vi đúng của luật, không phải lỗi.
4. Quyết định và chia phần một lần đầu mỗi kỳ. Trong ngày tồn giảm mạnh thì gợi ý không tự đổi, trừ khi bấm "Tính lại"; kênh nào bán hết phần trong ngày thì phải chờ lần chia lại sáng hôm sau. Tự chuyển hàng trong ngày (đoạn sửa ngày 20/12 ở trên) chưa có: đây là thiếu sót lớn nhất còn lại. Bấm áp dụng giữa ngày thì phần được chia theo dự báo của cả 24 giờ, nên hơi nghiêng về kênh bán chạy hơn mức cần.
5. Mô hình huấn luyện trên dữ liệu thời trang H&M. Shop có mặt hàng khác nhiều thì nên coi dự báo là tham khảo.
6. **Sau một lần bán trùng, sản phẩm đó ngừng đồng bộ cho tới khi người bán xử lý đơn bị giữ lại** (xem mục 3). Mô phỏng nghiên cứu coi như kênh được sửa lại sau đúng độ trễ; sản phẩm thật có thể chậm hơn thế, nên thiệt hại thật của một lần bán trùng có thể lớn hơn con số mô phỏng.
7. Với kênh mô phỏng (`shop-a/b/c`), bước xem trước phân bổ báo kênh chưa sẵn sàng (chưa có liên kết sản phẩm với sàn thật), nên bấm áp dụng sẽ ra "Chưa đổi được" kèm lý do. Trên dữ liệu demo cục bộ vì vậy chỉ xem được **gợi ý**; việc đổi chế độ thật được kiểm bằng test tích hợp với kênh giả (mục 8) và cần kênh đã kết nối để chạy tay.
8. Dữ liệu demo là số bán của H&M dời ngày, chia cho ba kênh theo tỉ lệ bịa 55/30/15, và (với `--fill-gap`) vài ngày cuối là bản chép của tuần trước. Nó dùng để thử tính năng, không phải để đo chất lượng mô hình.

## 8. Kiểm thử

| Phần | Tệp | Kiểm gì |
|---|---|---|
| Luật | `ai/stock_mode_test.go` | 369 trường hợp đối chiếu với bộ mô phỏng nghiên cứu; chia phần; hệ số; chống đổi qua lại |
| Chia theo dự báo | `ai/stock_split_test.go` | 600 trường hợp khớp từng cái với máy mô phỏng AI-02; thử hết mọi cách chia khi tồn nhỏ; không mất, không thừa cái nào kể cả với đầu vào hỏng |
| Dịch vụ | `ai/stock_mode_service_test.go`, `ai/stock_mode_integration_test.go` | Chọn nguồn dự báo; lưu một lần mỗi kỳ; áp dụng thật qua xem trước + bộ điều phối với kênh giả; tự động; lỗi hiện rõ và có giới hạn; HTTP và phân quyền; **chia lại mỗi sáng** qua hai ngày với đơn bán thật (`sold` + `order_items`): 8 cái đang giữ 3/3 → chia lại 7/1; Shopify bán hết 7 → còn 0/1; sáng sau, chế độ tự động đưa cái cuối về Shopify (1/0) |
| Bộ đồng bộ | `syncing/shared_stock_mode_test.go`, `syncing/shared_stock_mode_integration_test.go` | Tồn chung hiện đủ trên mọi kênh, theo tồn lõi, từ chối yêu cầu sai, chia riêng không đổi; hai kênh cùng bán; kế hoạch cũ được thay sau khi kênh thứ hai bán giữa chừng; đường HTTP nhận `stock_mode`; lùi migration bị từ chối khi còn đang dùng |
| Dịch vụ dự báo | `apps/ai/tests/test_sku24h_lgbm.py` | Nạp mô hình, khớp dự đoán nghiên cứu, phân tán NB, thiếu mô hình thì báo rõ |
| Bơm dữ liệu | `platform/seed/history_hm_test.go`, `ai/ai_demo_integration_test.go` | Dời ngày giữ đúng thứ; lấp ngày cuối bằng tuần trước; `--reset-today` chỉ xoá kỳ đang chạy và giữ gợi ý đã áp dụng |
| Giao diện | `StockModePanel.test.tsx`, `AiSettingsPanel.test.tsx`, `allocation.presentation.test.ts` | Danh sách, lý do, phân quyền nút áp dụng, áp dụng tất cả có xác nhận, cài đặt, tổng số khi tồn chung |
