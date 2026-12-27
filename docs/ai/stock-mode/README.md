# AI-02 chọn tồn chung hoặc chia riêng cho từng sản phẩm

**Kết quả dùng trong báo cáo và poster.** [So sánh có kiểm soát 224 ngày](rolling224/README.md) giữ cùng quy tắc phân bổ cho Mean7, hồi quy Poisson, hồi quy NB2 và LightGBM. Với k = 5 và r = 3, LightGBM đạt 0,29665 điểm trên 1.000 yêu cầu, giảm 6,25% so với Mean7. Phép thử 56 ngày dưới đây đi sâu vào độ trễ và chuyển hạn mức ở đợt cuối của cùng giai đoạn.

**Kiểm chứng bổ sung ngày 24/12/2026.** Xem [bốn câu trả lời và giới hạn](evaluation/results.md) cùng [kiểm thử và hướng dẫn tái lập](evaluation/replay.md). Bản thử dùng cùng hạn mức khi tính chi phí và lập kế hoạch được bật riêng bằng `AI_STOCK_MODE_FORECAST_QUOTA=1`. Cờ này điều khiển gợi ý buổi sáng. Khi nhập thêm hàng, AI luôn tính chi phí theo đúng hạn mức dự kiến đẩy lên kênh.

**Tính cả quầy từ ngày 27/12/2026.** Quầy (POS) là một nơi bán như các kênh online: số bán tại quầy nằm trong dự báo và quầy được chia phần từ cùng một tổng tồn. Xem [kết quả đánh giá riêng cho quầy](counter/README.md), gồm cả điều kiện mà cách mới kém hơn cách cũ.

Bản tích hợp ngày 21/12/2026 dùng [LightGBM 22 đặc trưng](../forecast/hm_full/final/HANDOFF.md) của nhánh `ai01-hm-lightgbm-walk-forward` tại commit `e10b47a1`. Xem [kết quả cuốn chiếu và phân tích độ nhạy](../forecast/hm_full/README.md) để đối chiếu số liệu.

## 1. Tính năng làm gì

Một sản phẩm bán trên nhiều kênh có hai cách hiện số tồn:

| Chế độ | Ví dụ còn 10 cái, bán trên Shopify và Lazada | Được | Mất |
|---|---|---|---|
| **Tồn chung** (`shared`) | Shopify hiện 10, Lazada hiện 10 | Không kênh nào hết hàng sớm | Hai kênh có thể cùng bán cái cuối (bán trùng) |
| **Chia riêng** (`split`) | Shopify giữ 7, Lazada giữ 3 | Không bán trùng | Kênh hết phần phải ngừng bán dù kênh kia còn hàng |

AI-02 dùng dự báo 24 giờ của AI-01 cho từng SKU có **ít nhất hai nơi bán**. Hệ thống hỗ trợ tối đa bốn kênh online và tính thêm quầy nếu quầy có bán SKU đó. Kỳ bán bắt đầu lúc 08:00 giờ Việt Nam.

- **Tự áp dụng khi nhập hàng** (`restock`) là mặc định khi đồng bộ tồn tự động hoạt động, có dịch vụ dự báo cục bộ và shop chưa lưu lựa chọn. Gợi ý buổi sáng vẫn cần duyệt.
- **Tự áp dụng khi nhập hàng và mỗi sáng** (`auto`) còn xét gợi ý buổi sáng từ 08:00 đến trước 09:00 nếu chưa phát sinh giao dịch và gợi ý được tính đúng giờ.
- **Chỉ gợi ý** (`suggest`) để quản trị viên duyệt từng thay đổi. Đây là mặc định khi không có bộ phân bổ tự động lúc nhập hàng.
- **Tắt** (`off`) ngừng cả gợi ý và phân bổ bằng AI. Đồng bộ kho thông thường vẫn chạy theo cấu hình của shop.

Mục tiêu là giảm bán vượt tồn đồng thời hạn chế mất đơn do hàng nằm sai kênh. Dự báo cho biết nhu cầu 24 giờ. Luật quyết định tính rủi ro bán vượt tồn trong khoảng trễ đồng bộ. Không dùng số liệu ngày để khẳng định khả năng dự báo chính xác giờ cao điểm hoặc flash sale.

## 2. Luật quyết định

```
chênh = hệ_số × (số cái dự kiến bán trùng nếu TỒN CHUNG) − (số cái dự kiến mất bán nếu CHIA RIÊNG)
chênh > 0  → chia riêng        chênh ≤ 0 → tồn chung
```

Đầu vào của một sản phẩm:

| Đầu vào | Lấy từ đâu |
|---|---|
| Tồn đem chia `S` | Tồn thực trừ hàng đã giữ chỗ, tồn an toàn và hàng online giữ lại (`held_online`), tối thiểu bằng 0. Phần quầy do gợi ý trước đó chia được tính lại vào `S`. Phần quầy do người bán tự đặt thì trừ ra |
| Dự báo 24 giờ `μ` và độ phân tán `α` | Cùng kết quả đã công bố ở màn hình dự báo. Mặc định là `lgbm_nb`. Các nguồn trong `shadow` phục vụ so sánh |
| Tỉ lệ bán của từng nơi bán, gồm cả quầy | Số bán 28 ngày, ưu tiên ngày gần (chu kỳ bán rã 7 ngày) |
| Độ trễ | Thời gian đơn về hệ thống (cài đặt, mặc định 300 giây) + p95 thời gian đẩy tồn của kênh chậm nhất trong 7 ngày (đo được, cần ít nhất 20 lần đẩy) |
| Hệ số `k` | Backend dùng 5 cho bản LightGBM đã xác minh. Nguồn khác dùng hệ số trước đây của shop hoặc 20 khi chưa có cấu hình |

- "Bán trùng dự kiến" tính trên lượng bán trong khoảng độ trễ quanh thời điểm hết hàng (hệ số giờ cao điểm 2,0); "mất bán dự kiến" tính trên phần chia cho từng kênh so với nhu cầu của kênh đó. Phân phối nhu cầu là nhị thức âm (NB2), hoặc Poisson khi `α = 0`.
- Ở lượt buổi sáng với cấu hình mặc định, luật ước lượng "mất bán" với phần chia theo tỉ lệ: mỗi kênh ít nhất 1 cái khi đủ hàng, phần còn lại theo tỉ lệ bán. Ví dụ 10 cái, tỉ lệ 0,8/0,2 → 7 và 3. Đây đúng là cách nghiên cứu đã làm.
- Phần **thật sự đẩy lên kênh** thì chia theo dự báo (nghiên cứu AI-02, cấu hình `toiuu`): nếu đủ hàng, mỗi kênh nhận trước 1 cái, rồi từng cái còn lại về kênh có xác suất bán được nó cao nhất, tức kênh có P(nhu cầu ≥ phần + 1) lớn nhất. Ví dụ 10 cái, dự báo 6 cái/ngày, tỉ lệ 0,8/0,2 → **8 và 2**: kênh bán chậm (khoảng 1,2 cái/ngày) hiếm khi bán tới cái thứ 3, còn kênh nhanh dễ bán cái thứ 8 hơn. Dự báo thấp thì kết quả trùng với chia theo tỉ lệ.
- **Chia lại phần** áp dụng khi SKU đang chia riêng, luật vẫn chọn chia riêng và số lượng từng kênh khác với dự báo. API đánh dấu `resplit` trên gợi ý và đếm riêng số SKU đang chờ chia lại ở `summary.resplit`. Hệ thống bỏ qua SKU có nhiều gian hàng cùng mã kênh. Gợi ý buổi sáng cũng bỏ qua việc chia lại nếu có hàng rút khỏi kênh. Lúc nhập thêm, AI chia phần còn lại sau khi trừ hàng đã rút. Khi kế hoạch đã hoàn tất, SKU hiển thị **Đã đúng**.
- **Quầy là một nơi bán.** Dự báo LightGBM được huấn luyện trên tổng số bán của cả hai mã kênh H&M, nên tổng số bán của SKU gồm cả quầy là đúng đại lượng mô hình đã học. Quầy có tỉ lệ bán riêng và nhận phần từ cùng tổng tồn. Ví dụ còn 12 cái: Shopify 7, WooCommerce 1, quầy 4, tổng vẫn là 12.
- Khi chia riêng, phần của quầy trở thành hạn mức dành riêng của POS trong cùng kế hoạch phân bổ. Khi tồn chung, quầy bán từ tồn chung như trước.
- Khi có quầy, độ trễ dùng trong luật ngắn hơn (`CounterDelay`). Quầy bán trên chính số tồn của hệ thống, nên một đơn tại quầy không mất thời gian đơn về và một đơn online không cần đẩy tồn sang quầy. Hệ thống lấy trung bình theo tỉ lệ bán của từng cặp nơi bán.
- **Hạn mức quầy do người bán tự đặt được giữ nguyên.** Hệ thống trừ phần còn lại của hạn mức đó, chỉ chia phần còn lại cho các kênh online và chỉ dùng phần dự báo ứng với các kênh online. Nếu hạn mức quầy đang chờ xác minh trên các kênh, SKU giữ nguyên chế độ cho tới khi xong.
- Chống đổi qua đổi lại: nếu hôm trước luật đã gợi ý chia riêng thì khi hai bên gần bằng nhau vẫn giữ chia riêng.
- Giữ nguyên chế độ khi chưa đủ 7 ngày, chưa có đơn trên các kênh đang xét, thiếu dự báo hợp lệ, hết hàng, trùng mã kênh hoặc danh sách kênh đã đổi. Chỉ gợi ý có lý do `cost_rule` mới đủ điều kiện đổi.
- Bản Go (`apps/api/internal/modules/ai/stock_mode.go`) được kiểm với 369 trường hợp sinh từ bộ mô phỏng nghiên cứu (`testdata/stock_mode_golden.json`), sai lệch dưới 1e-9.
- Phép chia theo dự báo (`stock_split.go`, `ForecastSplit`) chép từng bước hàm `alloc_opt` của máy mô phỏng AI-02 và ra **đúng từng cái** trên 600 trường hợp (`testdata/stock_split_golden.json`, sinh bằng `ml-forecasting/ai02/xuat_golden_chia.py`). Với tồn nhỏ, test còn thử hết mọi cách chia: không cách nào bán được nhiều hơn.

`k = 5` được chọn trên dữ liệu kiểm định cho bản LightGBM bàn giao. `r = 3` là giả định chi phí để chấm kết quả trong nghiên cứu. Hai giá trị có vai trò khác nhau và chủ shop không phải nhập chúng. Không suy rộng kết quả mô phỏng hai kênh, trễ 300 giây, sang tất cả shop.

Với quầy, mô phỏng 56 ngày trên 8.505 SKU cho điểm thiệt hại giảm 20,5% khi có hai kênh online và 51,7% khi có một kênh online, so với cách cũ không tính quầy. Phần lớn mức giảm đến từ trễ một giờ. Với hai kênh online và trễ 300 giây, cách mới kém hơn 2,8%. Bảng đầy đủ nằm trong [kết quả đánh giá](counter/README.md).

## 3. Áp dụng thật như thế nào

Áp dụng không ghi thẳng vào tồn kho. Nó đi qua đúng luồng phân bổ có sẵn:

```
gợi ý ─► xem trước phân bổ (stock_mode = shared, hoặc split + trọng số là phần chia hôm nay)
      ─► kế hoạch bị chặn? → dừng, ghi lý do   │ không → chạy kế hoạch (giảm trước, tăng sau, đọc lại từng kênh)
      ─► trạng thái: Nên đổi → Đang cập nhật kênh → Đã đúng     (hoặc: Chưa đổi được + lý do)
         chia lại:  Nên chia lại → Đang chia lại phần → Đã đúng (hoặc: Chưa chia lại được + lý do)
```

### Khi nhập thêm hàng

Phiếu nhận hàng đã cộng tồn hoặc điều chỉnh tăng (kể cả hàng loạt) kích hoạt tính lại trong lần đồng bộ kế tiếp của SKU. Hủy đơn, nhả giữ chỗ, bán hàng và điều chỉnh giảm không kích hoạt việc này. Nếu nhiều thay đổi đang chờ, hệ thống lấy số dư mới nhất và tính cả đơn đã ghi nhận.

1. Kiểm tra dự báo đang có hiệu lực cho đúng các nơi bán. Nếu chưa có dự báo, hệ thống thử chạy AI-01 khi đủ lịch sử. Trong môi trường phát triển, quản trị viên có thể chọn một dự báo giả lập cho riêng SKU như hướng dẫn bên dưới.
2. So sánh hai mức rủi ro trên toàn bộ tồn khả dụng. Nếu chênh lệch không vượt 0,001 thì chọn tồn chung, kể cả khi kỳ trước chia riêng. Nếu vẫn cần tồn riêng, dùng `ForecastSplit` để chia lại toàn bộ. Trong ca thử Shopify và WooCommerce giữ 3 chiếc mỗi kênh, nhập thêm 1 chiếc cho kết quả 6 và 1. Nhập tiếp 100 chiếc cho kết quả tồn chung 107.
3. Hệ thống lập một kế hoạch đồng bộ, kiểm tra lại kỳ bán, cài đặt, phiên bản kho, danh sách kênh và hạn mức quầy trước khi chạy. Xem kết quả mới nhất trong **Tồn chung / chia riêng** với nhãn **Tính lại sau nhập hàng**. Các kế hoạch trước vẫn nằm trong lịch sử phân bổ.
4. Khi thiếu lịch sử, kênh chưa đủ điều kiện hoặc không có dự báo phù hợp, đồng bộ kho giữ chính sách hiện hành. Với `AI_OPERATIONAL_SCOPE_ENABLED=true`, các kênh thử và doanh số chưa xác minh không được dùng để dự báo từ đơn thật.

### Dùng dự báo giả lập H&M khi nhập hàng

1. Trong môi trường phát triển có đồng bộ tồn tự động, chọn **Tự áp dụng khi nhập hàng** hoặc chế độ tự động cả buổi sáng. Tính năng này dùng dịch vụ dự báo cục bộ và yêu cầu migration `00161`.
2. Quản trị viên có quyền quản lý cửa hàng mở **Trợ lý AI → Dự báo → 24 giờ**, chạy **Giả lập SKU** hoặc **Giả lập tất cả SKU**. Chọn một SKU rồi bấm **Dùng cho AI-02 khi nhập hàng**. Chỉ chạy dự báo sẽ không bật hay thay thế lựa chọn đã có.
3. AI-02 dùng đúng kết quả AI-01 đã chọn cho các lần nhập mới trong 24 giờ tính từ lúc giả lập. Tồn dành cho quầy và hàng đã giữ được loại khỏi phần chia. Mở **Xem phân bổ** để kiểm tra kết quả có nhãn **Dự báo giả lập H&M** trong kỳ nhập kho.
4. **Tắt giả lập** dừng áp dụng cho những lần nhập sau. Nút **Về dữ liệu thật** chỉ đổi chế độ xem. Tắt hay hết hạn không hoàn tác kế hoạch đã thực hiện.

Bản dữ liệu H&M theo ngày trong ứng dụng chỉ có tổng bán của từng SKU. Hệ thống giữ nguyên tổng từng ngày và giả định tỷ lệ 60/40 cho hai kênh, 50/30/20 cho ba kênh, 40/30/20/10 cho bốn kênh theo thứ tự hiển thị. AI-02 ưu tiên số bán gần đây nên tỷ lệ chia tồn có thể khác. Lịch sử giả lập không tạo đơn, không ghi đè dự báo và gợi ý buổi sáng.

Danh sách giả lập chỉ hiện SKU thuộc bộ dữ liệu H&M đang bán trên 2–4 kênh đã xác minh, cùng tham gia phân bổ và đã đồng bộ tồn. Kênh mô phỏng, sandbox và development đều được tính. Số kênh nằm cạnh mã SKU. Sau khi thêm kênh, bấm **Tải lại SKU**. Cả hai nút giả lập đều kiểm tra lại các kênh trước khi gọi AI-01. Nếu một kênh đang tham gia hoặc rời nhóm phân bổ, hãy đợi đồng bộ xong.

Nếu SKU có kênh thật, hệ thống chỉ cho phép Tiki và Lazada với SKU trong `AI_SCENARIO_EXECUTION_SKUS`, mô hình LightGBM đã xác minh và xác nhận riêng của quản trị viên. Khi đó nhập kho **sẽ cập nhật tồn bán thật**. Hệ thống kiểm tra lại quyền, danh sách kênh và liên kết sản phẩm trước khi thực hiện kế hoạch.

### Khi duyệt gợi ý buổi sáng

- Chỉ **quản trị viên** được áp dụng (cùng quyền với thực thi phân bổ). Nhân viên xem được gợi ý và lý do.
- Khi áp dụng, backend kiểm tra lại chế độ bật/tắt, tồn khả dụng, dự báo, tỷ trọng, trạng thái và phạm vi kênh. Nếu số lượng trước hoặc sau khi chia thay đổi, hoặc gợi ý cũ không còn hợp lệ, người bán cần bấm **Tính lại**. Dự báo đã công bố vẫn được giữ nguyên trong kỳ.
- Migration `00154` lưu `preview_source` cho kế hoạch. Hai nguồn `ai_auto` và `ai_seller` đều phải qua kiểm tra lần lấy đơn Lazada gần nhất trước khi tăng tồn. Chỉ thao tác xác nhận trong màn hình phân bổ thủ công mới được xem là `manual`.
- Lượt tự động buổi sáng thử tối đa 3 lần cho mỗi SKU trong một kỳ, kể cả khi chỉ chia lại phần. Ở chế độ gợi ý, quản trị viên duyệt từng SKU hoặc một nhóm đã chọn.
- Sản phẩm đang tồn chung thì gợi ý **chuyển hàng giữa kênh trong 24 giờ** (AI-02) báo "không có phần riêng để chuyển" thay vì đưa số.
- Bảng `ai_sku_mode_decisions` lưu quyết định gần nhất cho mỗi SKU và kỳ bán. Trường `restock` trong phần chi tiết cho biết quyết định đến từ lần nhập thêm hàng.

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
2. Phần sửa này đã qua một lượt soát độc lập và có test cho từng điểm. Ngày 23/12/2026, một kế hoạch chuyển từ tồn chung sang chia riêng đã chạy và đọc lại khớp trên Shopify, WooCommerce, Lazada và Tiki. Chưa thử với đơn thật của khách.

## 4. Cài đặt, API, giao diện

Cài đặt ở tab **Cài đặt AI**, mục "Chế độ tồn kho từng sản phẩm" (`stock_mode`):

| Tham số | Ý nghĩa | Khoảng | Mặc định |
|---|---|---|---|
| lựa chọn | `restock` / `auto` / `suggest` / `off` | | `restock` khi khả dụng, còn lại `suggest` |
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
2. Trong **Tồn chung / chia riêng**, lọc theo mã, tên hoặc hướng chuyển. Mở **Vì sao?** để xem rủi ro, nguồn dự báo và lượng hàng từng kênh. Với SKU có nhãn **Nên chia lại**, chế độ vẫn là chia riêng. Ví dụ, Shopify từ 0 lên 7 chiếc và Lazada từ 8 xuống 1 chiếc.
3. Bấm **Duyệt SKU** hoặc chọn các SKU đang hiện và bấm **Duyệt**. Kiểm tra đúng kỳ, mã hàng, chế độ và số lượng trước → sau trên mỗi kênh. Bấm **Hủy** hoặc Esc sẽ đóng cửa sổ mà không gửi yêu cầu. Chỉ **Xác nhận** mới gửi danh sách đã xem. Đổi bộ lọc hoặc đổi kỳ sẽ bỏ lựa chọn.
4. Theo dõi từng SKU. **Đã gửi** nghĩa là hệ thống đã nhận yêu cầu. Chờ **Đã đúng** sau khi các kênh cập nhật và được kiểm tra lại. Nếu một phần bị lỗi, kiểm tra hướng dẫn của từng SKU. Khi mất kết nối, web tự thử đọc lại trạng thái, không tự gửi lại lệnh duyệt.

Kỳ bán bắt đầu lúc 08:00 giờ Việt Nam. Kỳ cũ chỉ dùng để tra cứu. Nhân viên xem được lý do. Chỉ quản trị viên được tính lại và duyệt vì tính lại sẽ làm hết hiệu lực các gợi ý đang chờ xác nhận. **Tính lại** cập nhật gợi ý của kỳ hiện tại theo số tồn mới, không thay đổi dự báo đã công bố hoặc số lượng trên kênh. Khi nhập thêm hàng, AI kiểm tra điều kiện theo mục 3.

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

- Khi chia lại phần, `current_mode` và `recommended_mode` đều là `split`. Máy chủ chỉ chấp nhận khi gợi ý đã lưu có `resplit = true` và số lượng từng kênh vẫn khớp. Không gửi trọng số từ giao diện.
- Máy chủ từ chối yêu cầu rỗng, trùng SKU, sai kỳ hoặc thiếu thông tin. Máy chủ kiểm tra lại gợi ý và số lượng từng kênh trước khi chạy kế hoạch. Nếu một SKU đã thay đổi, các SKU hợp lệ khác vẫn có thể được gửi. Đọc `requested`, `submitted` và `failed` để phân biệt các trường hợp.
- Web đọc báo cáo theo từng trang tối đa 500 SKU và giữ nguyên ngày cho các trang sau. Phản hồi duyệt chỉ kèm trang đầu tiên. Web tải lại danh sách sau khi gửi để cập nhật toàn bộ kết quả.
- Cập nhật API trước, sau đó cập nhật Seller. Đường dẫn cũ `apply-all` đã được bỏ vì máy chủ cũ có thể bỏ qua danh sách xác nhận và duyệt toàn bộ. Không gọi lại đường dẫn cũ nếu máy chủ chưa hỗ trợ `apply-selected`.

## 5. Nạp và kiểm tra mô hình

Hai tệp `apps/ai/models/sku24h_lgbm_hm.txt` và `sku24h_lgbm_hm.json` đi cùng nhau. Phiên bản `hm_x22_last_walk_f0` có 240 cây và độ phân tán NB2 cố định 0,24253659839174654. SHA-256 tệp cây phải bằng `730fc26c9c1357ed34653c1a870802236ccae3e551b0830ac37f9b4507c23e10`.

- Bản Docker của dịch vụ dự báo nằm trong `compose.ai03.yaml` và dùng cùng `compose.yaml`. Dịch vụ sẵn sàng khi có thể phục vụ Mean7. Kiểm tra riêng `GET /health` để xác nhận có `lgbm_nb` trong `sku24h_methods`.
- Nếu LightGBM không nạp được hoặc phản hồi dịch vụ không hợp lệ, dự báo chuyển sang Mean7 đã làm trơn. API trả về `method`, `requested_method`, `model_version`, `model_sha256` nếu có, và `fallback_reason` nếu phải dùng dự phòng.
- Kiểm tra một kỳ mới với mô hình thật trên PostgreSQL dành riêng cho test. Cấu hình `APP_ENV=test`, các biến kết nối DB, `goose` và `AI01_TEST_FORECAST_URL` trỏ tới dịch vụ Python thử nghiệm. Tại `apps/api`, chạy `go test -tags=integration -count=1 -v ./internal/modules/ai -run '^TestStockModeReleaseWithPython$'`. Ca này yêu cầu nguồn công bố và nguồn của luật đều là `lgbm_nb`, cùng phiên bản, cùng dự báo và hệ số của luật bằng 5.
- Kiểm thử hàng giữ lại và nguồn xác nhận bằng `go test -tags=integration -count=1 ./internal/modules/syncing -run '^TestStockAdvicePreservesHeldOnlineAndIdentifiesApproval$'`.

## 6. Demo H&M với hai kênh mô phỏng

Dùng cửa hàng demo H&M riêng trong database `hm_demo`. Cách dựng nhanh nhất là theo [hướng dẫn chạy phần AI](../RUN_LOCAL.md). Khi đã có dữ liệu demo, vào **Trợ lý AI → Dự báo**, tìm `HM-` rồi chọn mã để xem lịch sử, số dự báo và đề xuất tồn kho. Xem mô hình thực tế ở cột **Cách tính** trong dạng bảng. Số thập phân biểu thị nhu cầu kỳ vọng. Chẳng hạn, dự báo 0,35 chiếc trong một ngày vẫn có thể đi kèm nhiều ngày không bán được chiếc nào.

### Nạp dữ liệu từng bước

Lệnh `init-hm-demo` trong hướng dẫn trên đã gọi sẵn các bước này. Chỉ chạy tay khi cần đổi tham số. Các lệnh từ chối chạy ngoài database `hm_demo` đã khởi tạo với `HM_DEMO=true`.

Chạy từ `apps/api`. Thay đường dẫn và ngày kết thúc trước khi chạy. Chọn ngày liền trước ngày bắt đầu kỳ hiện tại theo mốc 08:00 giờ Việt Nam.

```bash
go run ./cmd/dbtool seed-hm
go run ./cmd/dbtool seed-hm-history --sales PATH/sales_daily.csv --end 2026-12-20 --recent-days 60 --fill-gap
go run ./cmd/dbtool seed-hm-stock --weeks 3
go run ./cmd/dbtool seed-ai-demo --hm-simulated --variants 20
```

- `--recent-days 60` chọn 60 ngày cuối của tệp trước khi dịch ngày. Cửa sổ dự báo chỉ dùng tối đa 28 ngày. Việc nhập gọn tránh vượt giới hạn khóa PostgreSQL khi mỗi đơn có một khóa riêng đến cuối giao dịch. Không truyền tùy chọn này thì lệnh đọc toàn bộ lịch sử.
- Lịch sử được dịch theo tuần để giữ đúng thứ. `--fill-gap` chép từ tuần trước nếu còn trống tối đa 6 ngày cuối. `--replace` xóa lịch sử H&M đã nhập trước đó. Chỉ dùng khi chủ đích cần thay lịch sử trong môi trường demo. `seed-hm-stock` cấp tồn đầu kỳ cho các SKU H&M có số tồn bằng 0, chỉ chạy lúc khởi tạo.
- `--hm-simulated` chỉ xét các đơn có tiền tố `hmhist:` của SKU `HM-`. Lệnh chọn SKU theo số bán 28 ngày gần nhất, tạo hai kênh mô phỏng riêng `hm-demo-a` và `hm-demo-b` và phân các đơn nhập gần đây theo tỷ trọng mục tiêu 60/40. Tỷ lệ thực tế phụ thuộc số lượng từng đơn. Độ trễ và kênh bán là dữ liệu giả lập.
- Nửa đầu danh sách khởi tạo tồn chung, số còn lại chia riêng. Mỗi kênh lưu số tồn độc lập trong `simulated_channel_inventory`. Lệnh từ chối SKU có liên kết kênh bên ngoài và giữ nguyên số tồn cũng như dự báo đã công bố nếu chạy lại. Không kết hợp tùy chọn này với `--channels`, `--reset-today`, `--degrade` hoặc `--retire-simulated`.
- Chờ tác vụ định kỳ hoặc bấm **Tính lại** tại **Tồn chung / chia riêng**. Dự báo cũ của kỳ đã công bố vẫn giữ nguyên. Nếu nâng cấp trong ngày, các SKU cũ có thể còn hiện Poisson đến kỳ kế tiếp. Dự báo mới dùng lựa chọn của shop, mặc định là LightGBM.

### Tạo tình huống và xác minh

Từ thư mục gốc, cung cấp `SMOKE_AUTH_EMAIL` và `SMOKE_AUTH_PASSWORD` của tài khoản quản trị thử nghiệm qua môi trường. Lệnh đầu chỉ xem trước. Lệnh sau điều chỉnh tồn qua API, ghi sổ và tính lại gợi ý cho kỳ hiện tại.

```bash
node scripts/ai01-stock-mode-demo.mjs --hm-simulated --tight 3 --units 2
node scripts/ai01-stock-mode-demo.mjs --hm-simulated --tight 3 --units 2 --apply
```

Chờ đồng bộ điều chỉnh tồn hoàn tất rồi bấm **Tính lại** nếu số tồn từng kênh ở bản xem trước còn cũ. Xem lý do và lượng trước/sau. Duyệt một SKU hoặc một nhóm cụ thể, theo dõi **Đang cập nhật kênh → Đã đúng**. Mở màn hình kho để đối chiếu tồn thực tế. Khi chia riêng, tổng số trên hai kênh bằng lượng có thể bán trực tuyến. Khi để chung, mỗi kênh cùng hiển thị lượng đó. SKU hết hàng giữ nguyên chế độ. Chỉ số tồn thấp chưa đủ để kết luận phải chia riêng.

### Lần chạy ngày 21/12/2026

- Đã nhập 120 sản phẩm, 183 biến thể, 1.710 đơn tổng hợp theo SKU và ngày với 4.806 đơn vị hàng. Có 134 SKU có lịch sử trong cửa sổ nhập. Dữ liệu từ ngày 17/10 đến 20/12, gồm 5 ngày lấp từ tuần trước.
- Đối chiếu 20 SKU trên hai kênh mô phỏng. Cả 20 dùng `hm_x22_last_walk_f0`, hệ số 5. Chạy lại từ lịch sử đơn cho kết quả khớp cả giá trị trung bình lẫn P10, P50 và P90.
- Chủ động tạo tình huống bằng cách điều chỉnh tồn. Đã xác nhận chuyển đổi qua web, chờ kế hoạch hoàn thành và đọc lại từng kênh.

| SKU | Tồn bán online | Dự báo 24 giờ | Trước | Kết quả |
|---|---:|---:|---|---|
| HM-768931-BLACK | 2 | 15,0051 | Tồn chung 2 và 2 | Chia riêng 1 và 1 |
| HM-543548-BLACK | 14 | 0,3479 | Chia riêng 7 và 7 | Tồn chung 14 và 14 |
| HM-543548-DARK-GREY | 15 | 0,5161 | Chia riêng 8 và 7 | Tồn chung 15 và 15 |
| HM-768931-GREY | 0 | 1,1236 | Tồn chung 0 và 0 | Giữ nguyên, không có nút duyệt |

Đây là kiểm thử chức năng trên kênh mô phỏng. Độ chính xác dự báo và hiệu quả kinh doanh cần được đánh giá riêng. Kiểm thử tích hợp có thể chạy lại tại `apps/api` trên PostgreSQL thử nghiệm bằng `go test -tags=integration -count=1 ./internal/modules/syncing -run '^TestHMStockModeSimulatorRoundTrip$'`.

## 7. Kết quả lịch sử cho phiên bản cũ dùng k = 20

Các con số sau thuộc thử nghiệm đã khóa ngày 19/12/2026 với k = 20. Không dùng bảng này để báo cáo kết quả của bản 240 cây, k = 5. Điểm thiệt hại được tính trên 1.000 chiếc nhu cầu, lấy trung bình các mức trễ, với mỗi chiếc bán vượt tính 3 điểm và mỗi chiếc mất bán tính 1 điểm.

| Cách làm | H&M | M5 CA | M5 TX | M5 WI |
|---|---|---|---|---|
| Luôn tồn chung | 0,765 | 2,056 | 1,918 | 1,866 |
| Luôn chia riêng | 1,374 | 4,012 | 4,194 | 3,119 |
| Luật này + trung bình 7 ngày | 0,232 | 0,823 | 0,784 | 0,679 |
| **Luật này + LightGBM** | **0,231** | **0,790** | **0,775** | **0,667** |

Theo độ trễ, trên H&M (luật + LightGBM so với luôn tồn chung): 30 giây 0,035 so với 0,036; 5 phút 0,239 so với 0,357; 60 phút 0,570 so với 2,554.

> **Sửa ngày 20/12/2026 (nghiên cứu AI-02, `docs/ai/listing-allocation/AI-02-NGHIEN-CUU.md`):** các con số trên giả định rằng SKU đang chia riêng được **chia lại phần mỗi sáng**. Bản trước ngày 20/12 không làm việc này: SKU ở lại chế độ chia riêng giữ mãi phần cũ, kênh nào bán hết phần thì đứng ở 0 tới lần nhập sau. Mô phỏng đúng cách đó cho điểm 5,93 (H&M) và 7,1–9,8 (M5, 28 ngày test mới), **cao hơn cả luôn tồn chung**.
>
> **Đối chiếu với AI-02.** Bản tích hợp dùng cách chia lại mỗi sáng theo dự báo (mục 2, 3) với hệ số của từng nguồn dự báo. Các số liệu sau thuộc cấu hình nghiên cứu `Q|toiuu|khong|lgbm_nb@20` của nghiên cứu AI-02, điểm trên test là 0,222 (H&M), 0,770 / 0,781 / 0,710 (M5 CA / TX / WI, 28 ngày test mới). Điều kiện: để chế độ **tự áp dụng mỗi sáng**; ở chế độ chỉ gợi ý thì người bán phải bấm. **Chưa làm:** tự chuyển hàng trong ngày khi một kênh còn ≤ 2 chiếc. Có bước này thì điểm còn 0,137 (H&M) và 0,49–0,58 (M5).

Những điều phải nói đúng khi báo cáo:

1. **Tồn kho, giờ đặt đơn trong ngày và độ trễ là mô phỏng.** Dữ liệu thật chỉ là số bán theo ngày của H&M và M5. Chưa có kiểm chứng trên đơn thật của shop.
2. **Phần lớn lợi ích đến từ luật, không phải từ mô hình học máy.** LightGBM chỉ hơn trung bình 7 ngày vài phần trăm trong cùng luật. Trên H&M, kết luận thống kê tùy phép thử (chênh lệch điểm LightGBM trừ trung bình 7 ngày, cùng NB2, khoảng tin cậy 95%):
   - Bảng trên, k = 20, không tự chuyển trong ngày: −0,001, từ −0,006 đến +0,006, chứa số 0. Xem [kết quả AI-01](../../../ml-forecasting/ai01/out/KET_QUA_TEST.md).
   - Chọn chế độ có tự chuyển, k chỉnh riêng (Bảng 5.11 của báo cáo): −0,009, từ −0,014 đến −0,005, không chứa số 0. Cùng tệp kết quả AI-01.
   - Chia lại hạn mức mỗi sáng và tự chuyển trong ngày, k = 20: −0,001, từ −0,004 đến +0,002, chứa số 0. Xem [kết quả AI-02](../../../ml-forecasting/ai02/out/KET_QUA_TEST.md).
3. **Độ trễ ngắn thì gần như không cần chia.** Ở 30 giây, luôn tồn chung đã tốt gần bằng. Với mặc định 5 phút, luật chỉ gợi ý chia riêng cho sản phẩm bán chạy còn 1 đến 2 cái; đa số sản phẩm sẽ là tồn chung. Đó là hành vi đúng của luật, không phải lỗi.
4. Hệ thống tính lại đầu kỳ và khi nhập thêm hàng theo cấu hình ở mục 1. Tồn giảm do bán hàng không tự kích hoạt chia lại trong ngày. Tự chuyển hàng trong ngày (đoạn sửa ngày 20/12 ở trên) chưa có: đây là thiếu sót lớn nhất còn lại. Bấm áp dụng giữa ngày thì phần được chia theo dự báo của cả 24 giờ, nên hơi nghiêng về kênh bán chạy hơn mức cần.
5. Mô hình huấn luyện trên dữ liệu thời trang H&M. Shop có mặt hàng khác nhiều thì nên coi dự báo là tham khảo.
6. **Sau một lần bán trùng, sản phẩm đó ngừng đồng bộ cho tới khi người bán xử lý đơn bị giữ lại** (xem mục 3). Mô phỏng nghiên cứu coi như kênh được sửa lại sau đúng độ trễ; sản phẩm thật có thể chậm hơn thế, nên thiệt hại thật của một lần bán trùng có thể lớn hơn con số mô phỏng.
7. Với kênh mô phỏng (`shop-a/b/c`), bước xem trước phân bổ báo kênh chưa sẵn sàng (chưa có liên kết sản phẩm với sàn thật), nên bấm áp dụng sẽ ra "Chưa đổi được" kèm lý do. Trên dữ liệu demo cục bộ vì vậy chỉ xem được **gợi ý**; việc đổi chế độ thật được kiểm bằng test tích hợp với kênh giả (mục 8) và cần kênh đã kết nối để chạy tay.
8. Dữ liệu demo là số bán của H&M dời ngày, chia cho ba kênh theo tỉ lệ bịa 55/30/15, và (với `--fill-gap`) vài ngày cuối là bản chép của tuần trước. Nó dùng để thử tính năng, không phải để đo chất lượng mô hình.

## 8. Kiểm thử

| Phần | Tệp | Kiểm gì |
|---|---|---|
| Luật | `ai/stock_mode_test.go` | 369 trường hợp đối chiếu với bộ mô phỏng nghiên cứu; chia phần; hệ số; chống đổi qua lại |
| Chia theo dự báo | `ai/stock_split_test.go` | 600 trường hợp khớp từng cái với máy mô phỏng AI-02; thử hết mọi cách chia khi tồn nhỏ; không mất, không thừa cái nào kể cả với đầu vào hỏng |
| Dịch vụ | `ai/stock_mode_service_test.go`, `ai/stock_mode_integration_test.go` | Chọn nguồn dự báo; lưu một lần mỗi kỳ; áp dụng thật qua xem trước + bộ điều phối với kênh giả; tự động; lỗi hiện rõ và có giới hạn; HTTP và phân quyền; **chia lại mỗi sáng** qua hai ngày với độ trễ giả lập 4 giờ và đơn thử nghiệm (`sold` + `order_items`): 8 cái đang giữ 3/3 → chia lại 7/1; Shopify bán hết 7 → còn 0/1; sáng sau, chế độ tự động đưa cái cuối về Shopify (1/0) |
| Bộ đồng bộ | `syncing/shared_stock_mode_test.go`, `syncing/shared_stock_mode_integration_test.go` | Tồn chung hiện đủ trên mọi kênh, theo tồn lõi, từ chối yêu cầu sai, chia riêng không đổi; hai kênh cùng bán; kế hoạch cũ được thay sau khi kênh thứ hai bán giữa chừng; đường HTTP nhận `stock_mode`; lùi migration bị từ chối khi còn đang dùng |
| Dịch vụ dự báo | `apps/ai/tests/test_sku24h_lgbm.py` | Nạp mô hình, khớp dự đoán nghiên cứu, phân tán NB, thiếu mô hình thì báo rõ |
| Bơm dữ liệu | `platform/seed/history_hm_test.go`, `ai/ai_demo_integration_test.go` | Dời ngày giữ đúng thứ; lấp ngày cuối bằng tuần trước; `--reset-today` chỉ xoá kỳ đang chạy và giữ gợi ý đã áp dụng |
| Giao diện | `StockModePanel.test.tsx`, `AiSettingsPanel.test.tsx`, `allocation.presentation.test.ts` | Danh sách, lý do, phân quyền nút áp dụng, xác nhận đúng các SKU đã chọn và lượng chia lại từng kênh, cài đặt, tổng số khi tồn chung |
