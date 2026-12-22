# PA3 · Kiểm thử dự báo và chia tồn cho Samantha

**Quyết định đề xuất ngày 22/12/2026** — Dùng một Docker Compose project `datt` đang chạy tại `localhost:5173`. PA3 là màn hình tính thử, đọc trạng thái hiện tại của Samantha và gọi dịch vụ dự báo sẵn có. Kết quả chỉ hiện trong phiên xem. Không cần thêm database, huấn luyện lại mô hình hoặc chuyển Samantha sang môi trường khác.

Đây là kế hoạch ban đầu cho Samantha, đối chiếu với commit `8ac04259`. PA3 đã được triển khai và mở rộng cho nhiều SKU. Xem [hướng dẫn sử dụng hiện tại](PA3_SAMANTHA.md) để chọn sản phẩm và kênh. Tệp [verify-samantha.sql](verify-samantha.sql) đi kèm chỉ đọc PostgreSQL.

| Nhu cầu | Cách làm | Được phép thay đổi gì |
|---|---|---|
| Trình diễn cùng lúc hai màu Samantha, bốn kênh và AI | PA3 trong `datt`, một lần chạy cho một SKU | Chỉ thay đổi kịch bản và kết quả trên màn hình |
| Chứng minh có thể ghi tồn và đọc lại qua API kênh | Kiểm thử tích hợp riêng với SKU thử độc lập trên Shopify sandbox và WooCommerce development | Chỉ đổi hạn mức của SKU thử sau khi duyệt |
| Chạy đơn mô phỏng, thay tồn, reset hoặc diễn tập đầy đủ với dữ liệu giả | Dùng `hm-unified` khi cần, theo [hướng dẫn H&M](../../data/catalog-hm/README.md) | Chỉ trên DB `hm_demo` và hai kênh A/B mô phỏng |

Chạy đồng thời hai project là tùy chọn. Hai tệp [compose.yaml](../../../compose.yaml) và [compose.ai03.yaml](../../../compose.ai03.yaml) hiện hợp thành **một** project `datt`. [compose.hm.yaml](../../../compose.hm.yaml) tạo project riêng. Hệ thống hiện không chạy project này. Volume `hm-unified_hm_pg` đã tồn tại nhưng thiếu `.hm-demo/runtime.env`. Không khởi tạo lại volume cũ bằng mật khẩu mới. Nếu cần dùng về sau, khôi phục cấu hình tương ứng hoặc dùng volume mới và giữ nguyên volume cũ.

## 1. Những gì cần bảo toàn

Kiểm tra chỉ đọc lúc 22:21 ngày 22/12/2026, giờ Việt Nam. DB `datt`, migration 158, volume `datt_postgres_data`. Sản phẩm `HM-634426` đang hoạt động, ID `09071cc8-b56f-58d6-8b8d-5ec411df79c3`, có hai ảnh và hai bản ghi `verified_stock_publications`.

| Biến thể | ID | Giá (đ) | Tồn kho / khả dụng online | Chế độ | Phiên bản tồn / phân bổ |
|---|---|---:|---:|---|---|
| `HM-634426-WHITE` | `ff9e65da-5d22-5e58-aca4-81af4a8fed34` | 563.000 | 12 / 12 | `shared` | 2 / 3 |
| `HM-634426-DARK-GREEN` | `6e7f183c-af86-54a9-aa73-2c6deb635fdd` | 615.000 | 5 / 5 | `shared` | 2 / 4 |

| Kênh | Môi trường ghi trong OctoFlow | White | Dark Green |
|---|---|---:|---:|
| Shopify | `sandbox` | 12 | 5 |
| WooCommerce | `development` | 12 | 5 |
| Lazada | `production` | 12 | 5 |
| Tiki | `production` | 12 | 5 |

- Tám liên kết đều `listed=true`, `participating`, `connected`, có xác minh ngoài kênh. Ba số mục tiêu, đã đẩy và báo về trong DB trùng nhau. Đây là dữ liệu lưu gần nhất, chưa đọc trực tiếp từ bốn sàn. Tồn chung của White là 12 chiếc, Dark Green là 5 chiếc. Không cộng bốn lần.
- Bảo toàn ID sản phẩm, ID biến thể, ảnh, giá, mã và tài khoản kênh, ID listing, mã hàng ngoài sàn, vị trí kho, hạn mức, phiên bản, phần POS và trạng thái đăng bán. Bảo toàn cả hai liên kết H&M Demo A/B cũ của White đang `listed=false` và `excluded`. Không kích hoạt lại hoặc xóa chúng.
- Có 7 kế hoạch đã hoàn tất và 8 sự kiện đồng bộ đã giao cho hai SKU. Không có dòng đơn chưa hủy trên bốn kênh đó. Hai màu vẫn có lịch sử H&M cũ. Kỳ 22/12 của White lưu Mean7 theo A/B, Dark Green thiếu lịch sử theo Shopify và WooCommerce. Cả hai kết quả đều khác phạm vi bốn kênh hiện tại.
- Các số này là mốc kiểm tra. Trước triển khai lấy mốc mới. Nếu có giao dịch hợp lệ, giữ số mới và đối soát sự kiện. Không ghi ngược các số 12 và 5 vào kho.

## 2. Ranh giới kỹ thuật đã kiểm tra

| Mã nguồn hiện tại | Hệ quả cho PA3 |
|---|---|
| [Kiểm tra môi trường](../../../apps/api/internal/platform/seed/hm_scope.go#L28) và [khởi tạo adapter](../../../apps/api/cmd/server/main.go#L600) | Giữ `APP_ENV=development`, `HM_LEGACY_HISTORY=true`, `INVENTORY_SYNC_MODE=eda`, `ORDER_LOAD_ENABLED=false`. DB đang có 1.710 dòng đơn tổng hợp `hmhist:` cùng A/B. Tắt cờ legacy ngay có thể khiến API từ chối khởi động. Cờ này còn tham gia bật chốt xác minh đăng bán. Giữ nguyên quyền connector và chốt `RequireVerifiedPublication`. |
| [H&M Demo](../../../apps/api/internal/modules/ai/hm_demo.go#L121) | Chỉ phục vụ kho riêng A/B. Có thể điều chỉnh tồn, tạo liên kết, thay bản dự báo và gợi ý. Tuyệt đối không bật `HM_DEMO` hoặc mở endpoint `hm-demo` trong `datt`. |
| [Truy vấn AI](../../../apps/api/db/queries/ai.sql#L228) và [dịch vụ SKU](../../../apps/api/internal/modules/ai/sku_service.go#L145) | Truy vấn có thể lấy cả `joining` và kênh mô phỏng. DB hiện có 183 SKU H&M nhưng `hm_catalog_items` trống. Dùng `product_variants.id` và xác minh mã SKU chính xác. Không nhập lại danh mục để lấp bảng này. |
| [Dự báo theo kỳ](../../../apps/api/internal/modules/ai/sku_service.go#L265) và [worker](../../../apps/api/internal/modules/ai/sku_worker.go#L28) | `ensureSKUForecast` đọc lại hoặc ghi dự báo chính thức theo SKU và kỳ. `ensureStockModeAdvice` ghi quyết định. Không gọi hai hàm này từ PA3. |
| [Xem trước phân bổ](../../../apps/api/internal/modules/syncing/allocation_plan.go#L692) và [áp dụng](../../../apps/api/cmd/server/main.go#L663) | `PreviewAllocation` có thể lưu kế hoạch. Màn hình PA3 chỉ hiển thị phép tính, không gọi cả xem trước nghiệp vụ lẫn `StartAllocation`. |
| [Trang AI](../../../apps/seller/src/features/ai/AIPage.tsx#L321) và [lưu kết quả dài ngày](../../../apps/api/internal/modules/ai/repository.go#L294) | Trang hiện tải dự báo nhiều ngày ngay cả khi đang xem 24 giờ. Dùng trang PA3 độc lập để không phát sinh lượt dự báo nền khi mở trực tiếp và không đưa dữ liệu thử vào bộ đếm. |

## 3. Thiết kế bản đầu tiên

```text
Tệp tổng bán 28 ngày + kịch bản + seed     PostgreSQL đọc hai SKU, lấy đúng bốn liên kết
                  │                                          │
                  v                                          v
         Sinh lượng bán từng ngày                  Tồn online, hạn mức, phiên bản
             theo bốn kênh                                   │
                  ├─ Tổng theo ngày → AI-01 → μ, α           │
                  └─ Theo kênh → skuSalesShares → tỷ trọng   │
                                     └─────────┬─────────────┘
                                  AdviseStockMode + ForecastSplit
                                              │
                                   Kết quả tạm trên giao diện
```

### 3.1. Nguồn dữ liệu và kịch bản

1. Tạo công cụ ngoại tuyến `scripts/catalog-hm/export_pa3.py`, kiểm SHA-256 của `sales_daily.csv` với [selection.json](../../data/catalog-hm/selection.json) và đối chiếu đúng SKU theo [catalog.json](../../data/catalog-hm/catalog.json). File cục bộ đã khớp SHA khi lập kế hoạch. Dùng `qty`, không dùng số đơn hay sao chép mã màu. Đọc dữ liệu trực tiếp từ bộ xuất đã chọn, không lấy lịch sử `hmhist:` đã dịch hoặc lặp ngày trong DB. [Bộ xuất hiện tại](../../../scripts/catalog-hm/select_hm_catalog.py#L55) đã gộp theo ngày và mã hàng. Lượng bán bốn kênh sinh ở bước 5 là giả định, không phải lịch sử quan sát của từng sàn.
2. Xuất tệp JSON chỉ có SKU, ngày nguồn, số chiếc, nguồn và phiên bản dữ liệu. Giữ ở thư mục riêng ngoài Git. Có thể nạp qua tệp cục bộ từ màn hình PA3. Backend chỉ nhận mảng giá trị đã giới hạn, không nhận đường dẫn, URL, file SQL hay thông tin khách hàng. Kiểm tra mã băm tệp trên máy xuất. Khi API không xác minh được tệp gốc, ghi rõ đây là dữ liệu người dùng cung cấp.
3. Ví dụ tái lập được cho hai màu là kỳ nguồn **19/08/2020**. Dùng 28 ngày từ 22/07 đến hết 18/08. CSV cho White 18 chiếc trong 13 ngày có bán và Dark Green 4 chiếc trong 4 ngày có bán. Đây là ca minh họa bán thưa. Chỉ điền 0 cho ngày có phạm vi quan sát đầy đủ sau lần bán đầu tiên. Không lặp tuần, không đổi ngày đơn, không dùng số bán ngày 19/08 làm đầu vào. Phân biệt ngày lịch H&M với kỳ 08h–08h của shop.
4. Sắp xếp bốn kênh theo thứ tự cố định Shopify, WooCommerce, Lazada, Tiki và gắn từng vị trí với đúng `channel_id`, `listing_id` của biến thể. Kịch bản gồm bán đều, một kênh chiếm ưu thế, hai kênh mạnh, đổi kênh mạnh ở ngày 15 và tùy chỉnh. Tỷ lệ là xác suất sinh dữ liệu giả định, tổng 100%. Có thể nhập số bán từng kênh trực tiếp nếu cả bốn cột có đủ cùng số ngày.
5. Với mỗi ngày có `Q` chiếc, dùng lấy mẫu đa thức với seed cố định và thuật toán có phiên bản để phân đúng `Q` chiếc cho bốn kênh. Mỗi chiếc chỉ thuộc một kênh. Lưu seed trong kết quả. Cho phép đổi seed để kiểm tra độ nhạy. Nếu một màu bán quá thưa, hiển thị cảnh báo. Không ép SKU phải bán trên cả bốn kênh hoặc ép kết quả thành chia riêng.
6. Cho phép thêm ca giả lập hoàn toàn với chuỗi tổng khác để thử nhu cầu cao, ghi nhãn riêng. Tồn và hạn mức của Samantha vẫn lấy từ DB. Không gán doanh số M5 cho Samantha. Kết quả PA3 chỉ chứng minh hành vi theo giả định. Đánh giá mô hình và chính sách bằng [giao thức AI-02](../../../ml-forecasting/ai02/PROTOCOL.md) trên từng bộ dữ liệu độc lập.

### 3.2. Đọc bốn liên kết và tính thử

- Trong [ai.sql](../../../apps/api/db/queries/ai.sql) thêm truy vấn đọc riêng theo shop và biến thể. Dùng giao dịch `REPEATABLE READ READ ONLY` ngắn, lấy tất cả liên kết trước khi lọc. Dùng lại `VariantAllocationInputs` cho ngân sách và kiểm tra trạng thái tương đương `VariantSKUTransferListings`. Loại A/B mô phỏng đã ngừng bán. Với Samantha phải thấy đúng 4 kênh phân biệt, đúng tài khoản đã kết nối và đúng 4 ID listing. Không ghép bằng tên sản phẩm hay chỉ bằng mã kênh.
- Chặn nếu SKU bị tắt, có liên kết đang tham gia/rút dở, trùng kênh, thiếu ID ngoài sàn, chưa xác minh, mất kết nối, có kế hoạch chuyển dở, thay đổi POS đang chờ, bất nhất số lượng hoặc phiên bản. Quy tắc này kiểm tra riêng cả khi `hm_catalog_items` rỗng. Không tự loại kênh lỗi rồi chia lại cho ba kênh còn lại.
- Ngân sách online là tồn sau khi trừ giữ chỗ, dự phòng, phần quầy dự kiến và `held_online`, tối thiểu 0. Chốt phiên bản kho, phiên bản phân bổ, thành viên, POS, hạn mức và tập ID. Kết thúc giao dịch trước khi gọi Python. Đọc lại sau khi tính. Trả `409` nếu dữ liệu thay đổi. Không nhận ngân sách hoặc trạng thái liên kết từ trình duyệt.
- Gọi [ForecastSKUs](../../../apps/api/internal/modules/ai/sku_local.go) với tổng ngày từ cũ đến mới, ngày đích và đúng thứ của kỳ nguồn. Yêu cầu `lgbm_nb` cho PA3, độc lập lựa chọn shop. Dịch vụ hiện công bố `lgbm_nb`, `mean7`, `poisson`. Tệp LightGBM trong repo có SHA-256 khớp hằng số phát hành. Kiểm `validSKUAnswer` và `isStockModeRelease` trên kết quả thật. Chỉ chọn k = 5 cho đúng bản `hm_x22_last_walk_f0`. Báo rõ nếu dùng Mean7, nguồn và hệ số thực tế. Lỗi dịch vụ phải hiện lỗi, không tự dựng số AI.
- Tách phần tính thuần từ [buildStockModeAdvice](../../../apps/api/internal/modules/ai/stock_mode_service.go#L230) để nhận trực tiếp kết quả dự báo, dữ liệu kênh và tham số. Giữ nguyên đường gọi cũ và test hồi quy. Không gọi `gatherSKUInputs` nguyên khối vì hàm này nạp cả lịch sử vận hành. Không đọc quyết định A/B làm chế độ hôm trước. Nếu không có kỳ trước của cùng kịch bản, dùng `previousSplit=false` và ghi giả định.
- [skuSalesShares](../../../apps/api/internal/modules/ai/sku_transfer.go#L124) tính tỷ trọng từ số bán giả lập theo kênh, cộng 0,5 và giảm một nửa trọng số sau mỗi 7 ngày. Dùng 7–28 kỳ hợp lệ, gắn độ tin cậy thấp khi dưới 28 kỳ. Dưới 7 kỳ trả thiếu lịch sử. Khi tổng bán bằng 0 giữ nguyên, không dùng riêng hệ số làm trơn để đề xuất. Phân biệt thiếu dữ liệu và ngày quan sát đủ có 0 giao dịch.
- [AdviseStockMode](../../../apps/api/internal/modules/ai/stock_mode.go#L189) so sánh rủi ro bán vượt với mất bán, dùng thời gian đơn về và độ trễ đẩy đã đo. Ghi nguồn đo, phần thiếu và giả định. [ForecastSplit](../../../apps/api/internal/modules/ai/stock_split.go#L25) tính số chiếc mỗi kênh nếu chia. Hiển thị riêng **chế độ được gợi ý** và **phương án nếu chia**. Không đổi đầu ra chỉ để minh họa. Không gọi điều chuyển giữa hai kênh trong ngày.
- Kết quả tồn chung hiển thị cùng ngân sách trên từng kênh. Kết quả chia riêng có hạn mức nguyên, không âm, cộng đúng ngân sách khi đủ điều kiện. Trả lại đúng thứ tự theo ID. Đổi thứ tự dòng đầu vào không được chuyển nhầm quota giữa Lazada và Tiki.

### 3.3. Hợp đồng API và giao diện dự kiến

| Thành phần | Thay đổi |
|---|---|
| [Cấu hình API](../../../apps/api/internal/config/config.go), [main.go](../../../apps/api/cmd/server/main.go) và `compose.ai03.yaml` | Thêm cờ đề xuất `AI_SCENARIO_PREVIEW_ENABLED` mặc định tắt, chỉ bật ở development ngoài `HM_DEMO`. Khởi tạo bộ xử lý riêng chỉ nhận nguồn đọc DB và client dự báo. Không truyền adapter, dịch vụ điều chỉnh tồn hay bộ thực thi phân bổ. Không sửa quyền ghi toàn hệ thống. |
| [Router](../../../apps/api/internal/transport/router.go#L545) và [OpenAPI](../../../apps/api/internal/transport/openapi.json) | `GET /api/v1/ai/scenarios/variants` trả danh sách hai SKU hợp lệ và mã phiên bản trạng thái. `POST /api/v1/ai/scenarios/preview` chỉ tính. Cả hai cần admin đăng nhập và kiểm tra phạm vi shop, POST cần CSRF. Khi cờ tắt không đăng ký route. `Cache-Control: no-store`. |
| `apps/api/internal/modules/ai/scenario*.go` | POST nhận `variant_id`, `snapshot_version`, `target_date`, `source`, chuỗi tổng kèm ngày, kịch bản theo ID kênh, seed. Nếu nhập trực tiếp bốn chuỗi thì không nhận xác suất sinh. Giới hạn payload, số ngày và số lượng hữu hạn, nguyên không âm. Trả `400` khi sai đầu vào, `403` khi sai quyền, `409` khi trạng thái đã đổi. |
| Kết quả | `source=SIMULATED`, `can_apply=false`, ngày nguồn, thời gian đọc DB, phiên bản, seed, mô hình, lý do dự phòng, μ, α, P10/P50/P90, giả định đầu vào, tỷ trọng hệ thống tính, tồn từng kênh trước và nếu chia, chế độ gợi ý, lý do, cảnh báo. Không trả `decision_id` hay `plan_id`. |
| [routes.ts](../../../apps/seller/src/app/routes.ts) và [App.tsx](../../../apps/seller/src/app/App.tsx) | Thêm `/ai/scenarios` trước nhánh `/ai/:id`. Từ hai tab hiện có mở **Kiểm thử AI** bằng liên kết dành cho admin khi tính năng khả dụng. Chỉ truyền ID biến thể khi điều hướng. Mở trực tiếp vẫn kiểm quyền tại API. |
| `apps/seller/src/features/ai/scenarios/` | Màn hình riêng có nhãn **Mô phỏng · Không cập nhật kênh**. Chọn màu, ngày và dữ liệu, hiển thị bảng 28 ngày, bốn kênh và nút **Chạy thử**. So sánh hiện tại với dự kiến, nêu lý do giữ nguyên. Xóa kết quả khi đổi màu, cấu hình hoặc rời trang. Hủy yêu cầu cũ, không dùng chung cache với `usePeriodReport`. |

Không ghi vào `orders`, `order_items`, kho, doanh thu, bảng dự báo, quyết định, kế hoạch, hàng đợi hoặc lịch sử cài đặt. Không đưa kết quả mô phỏng vào duyệt lẻ, duyệt hàng loạt hay chạy tự động. Có thể tải báo cáo JSON cục bộ chứa tham số tái lập và nhãn mô phỏng, không gồm thông tin xác thực hoặc mã ngoài sàn.

## 4. Làm sạch phạm vi hiển thị vận hành mà không xóa lịch sử

Đây là phần riêng để giải quyết nguyên nhân danh sách cũ còn lẫn demo. Chỉ thêm màn hình PA3 sẽ không làm mất các dòng đã công bố.

1. Xây dựng điều kiện dùng chung ở backend theo shop, tài khoản, môi trường, mã biến thể và listing. Tách `simulated` khỏi nguồn vận hành, kể cả `ai-demo-*` và `shop-*`. Shopify sandbox và WooCommerce development giữ nguyên liên kết, hiện rõ môi trường thử. Không coi đơn tự mua, đơn thử và đơn không rõ nguồn là doanh số tự nhiên. Đối chiếu [quy tắc T02.3](../listing-allocation/TASK-AI-01-AI-02-24H.md#L115) và [sales_feed.go](../../../apps/api/internal/modules/onboarding/sales_feed.go#L218). Sổ đơn hiện có chưa đủ bằng chứng cho mọi dòng. Nếu không xác minh được, trả trạng thái thiếu bằng chứng kèm lý do.
2. Kỳ 24 giờ dùng SKU đã đăng hợp lệ, từ một kênh cho dự báo, từ hai đến bốn kênh cho quyết định chuyển. Phân biệt trạng thái **đang liên kết** với **đủ điều kiện AI**. Nếu bốn liên kết gồm cả kênh thử, không tự lấy doanh số của hai kênh production rồi phân bổ cho cả bốn. Đối chiếu tập ID của kết quả cũ với trạng thái mới. White và Dark Green phải hiện thiếu dữ liệu hoặc phạm vi đã đổi. Không dùng kết quả cũ để tính tổng, phê duyệt hay tự động áp dụng.
3. Áp dụng lọc trước khi phân trang, đồng nhất danh sách, tổng, biểu đồ, lịch sử, tác vụ tạo dự báo, nhãn bán thực, gợi ý và duyệt. Giữ nguyên bản ghi cũ cho phép xem lịch sử nguồn gốc. Nếu kỳ hiện tại đã có bản cũ thì chờ kỳ kế, không xóa rồi tính lại. Tách kỳ vọng này khỏi kiểm thử PA3. Kiểm tra riêng `ReportDemandHistory` và `ReportDailyUnits` cho 7/14/30 ngày cùng danh sách chọn SKU phân bổ dùng chung để không làm mất sản phẩm trong kho.
4. Đưa thay đổi lọc thành đợt kiểm thử riêng. Đối chiếu chênh lệch số SKU, tổng dự báo, danh sách đề xuất và trạng thái đơn trước khi bật. Không xóa 1.710 đơn cũ, 183 SKU hoặc liên kết lịch sử. Việc tách vật lý DB hay gỡ `HM_LEGACY_HISTORY` là dự án chuyển dữ liệu khác, nằm ngoài PA3.

## 5. Thứ tự triển khai, điều kiện nghiệm thu và quay lui

| Đợt | Việc cần hoàn thành | Điều kiện để chuyển bước |
|---|---|---|
| 0 · Chốt mốc | Chụp trạng thái theo mục 6, kiểm tra không có giao dịch dở. Sao lưu DB bằng `pg_dump -Fc` và giữ cấu hình, mã phiên bản image ở nơi riêng ngoài Git. Thử khôi phục trong DB biệt lập không có connector. | Xác nhận đúng DB, volume, hai màu, tám liên kết và khả năng phục hồi. Chưa đổi cờ hoặc khởi động lại dịch vụ. |
| 1 · Tính toán | Viết bộ trích xuất dữ liệu, sinh lịch sử và hàm tính thuần. Kiểm thử với dữ liệu cố định và mô hình giả lập trước, sau đó với model nội bộ. | Tái lập cùng seed, không mất đơn vị, đúng ID kênh. Các test AI-01, AI-02 cũ vẫn đạt. |
| 2 · API | Thêm truy vấn, kiểm tra phiên bản, quyền, route và hợp đồng. Không cần migration cho PA3 vì chưa lưu kịch bản ở server. | Kiểm thử PostgreSQL biệt lập xác nhận không ghi nghiệp vụ, không gọi connector kể cả khi lỗi hoặc nhấn liên tiếp. |
| 3 · Giao diện | Thêm trang và liên kết ở hai tab AI. Kiểm thử mở trực tiếp, đổi SKU, hết quyền, tải lại và thoát. | Không có nút duyệt hay gửi lên sàn. Kết quả không xuất hiện trong danh sách vận hành. |
| 4 · Phân biệt dữ liệu cũ | Thực hiện mục 4 và kiểm tra hồi quy từng API trên bản phục hồi đã cô lập. | Chỉ thay đổi phạm vi đọc và dữ liệu đủ điều kiện cho các kỳ tương lai. Không sửa dữ liệu lịch sử hoặc sửa liên kết. |
| 5 · Phát hành | Đưa bản đã kiểm thử lên `datt` với cờ tắt, chụp lại mốc rồi bật thử bằng cấu hình API. Chỉ cập nhật web/API cần thiết, giữ nguyên project, DB, connector, volume và thông tin đăng nhập. | Kiểm tra readiness, chạy ca chỉ đọc, so lại mục 6. Quan sát thêm qua kỳ 08h00 kế tiếp để kiểm tra worker. |
| 6 · Tùy chọn kiểm chứng đồng bộ | Dùng SKU thử riêng đã đăng và xác minh, chỉ liên kết cửa hàng thử. So sánh kế hoạch phân bổ qua luồng chuẩn với kết quả thử. | SKU thử đồng bộ đúng. Samantha vẫn khớp ảnh chụp. Ghi nhận riêng phần mô phỏng và phần thực thi. |

### Ma trận bắt buộc cho bản đầu

| Ca | Kết quả mong đợi |
|---|---|
| White 12, Dark Green 5, bốn kênh | Dùng đúng ngân sách từng màu, không cộng 48 hoặc 20. Mỗi kênh đúng biến thể, hai listing A/B bị loại. |
| 6, 7, 27, 28 ngày, chuỗi trống, chỉ số 0, số âm, trùng ngày | Thiếu dữ liệu hoặc từ chối đúng lý do. Các kỳ 7–27 có cảnh báo. Không tạo khuyến nghị hợp lệ từ chuỗi không bán. |
| Cùng tổng ngày, đổi xác suất kênh, giữ ngày và model | Dự báo tổng giống nhau. Tỷ trọng và hạn mức có thể thay đổi. Không đòi chế độ bắt buộc đổi. Cùng seed và cùng đầu vào cho cùng chuỗi. |
| So sánh phương pháp | So sánh chia đều, chia theo trọng số thủ công, `SplitQuota` và `ForecastSplit`. Phân biệt cách chia thủ công bằng phần dư lớn nhất với đối chứng cấp trước một chiếc. Ví dụ test với tồn 10, tỷ trọng 80/20, μ = 6, α = 0,3 cho `SplitQuota` 7/3 và `ForecastSplit` 8/2. |
| Tồn 0, tồn ít hơn số kênh, POS giữ riêng, hàng đang giữ | Không chia vượt ngân sách, cho phép hạn mức 0, giải thích nguyên nhân giữ nguyên. |
| Mất một kênh, ID hoặc tài khoản sai, đơn mới, thay đổi phiên bản, kênh chưa đồng bộ | Dừng và tải lại. Không bỏ qua kênh lỗi, không tự sửa tồn. |
| Mô hình lỗi, mất kết nối, bấm hai lần, hết phiên, cờ tắt, staff, CSRF sai | Trả lỗi rõ ràng hoặc nguồn dự phòng có nhãn. Không có đường ghi kho. |
| Tách biệt | Chạy lại cùng SKU nhiều lần trong cùng kỳ. Trong DB kiểm thử, so sánh trước/sau cả bảng đơn, tồn, AI, kế hoạch và sự kiện. Dùng adapter giả đếm số lần gọi, kỳ vọng 0. Kiểm thử việc đưa kết quả thử vào API duyệt luôn thất bại. |
| Hồi quy | Tác vụ tự động không đọc kết quả thử. Đơn hợp lệ vẫn được xử lý, không bỏ webhook. Các tab lịch sử, 7/14/30 ngày và phân bổ thủ công vẫn hoạt động theo phạm vi đã công bố. |

Kiểm tra mã sau khi triển khai bằng `sqlc generate` tại `apps/api` nếu sửa truy vấn, `go test ./internal/modules/ai ./internal/modules/syncing ./internal/transport` và test tích hợp trên **DB thử riêng**. Tại `apps/seller` chạy `npm run api:generate`, `npm run validate:contracts`, `npm run typecheck` và `npm test -- src/features/ai`. Thêm bài kiểm thử trình duyệt cho hai màu và các lỗi nêu trên. Không chạy test ghi dữ liệu lên `datt`.

### Quay lui

- Tắt cờ PA3, đóng quyền gọi route và khôi phục image web/API trước triển khai nếu có lỗi. Giữ nguyên DB và các volume. Kiểm tra `/health/ready` và chụp lại trạng thái.
- Nếu có thay đổi ngoài dự kiến, ngừng thử ngay, xác định nguồn từ log, ID kế hoạch, phiên bản kho, webhook và số báo về từng kênh. Phân biệt đơn mới hợp lệ với lỗi triển khai. Đối soát trước khi xử lý chênh lệch. Không phục hồi đè DB đang nhận đơn hay tự ghi lại số tồn cũ.
- Không chạy `down -v`, seed lại sản phẩm, reset kho, xóa đơn, sửa trực tiếp ID/kho, tháo hoặc đăng lại Samantha. Chỉ chuyển trạng thái AI hoặc thử áp dụng qua nghiệp vụ được duyệt riêng.

## 6. Đối soát Samantha bằng PowerShell

Chạy từ gốc repository. Giữ `$before` trong cùng cửa sổ PowerShell. Khối đầu đọc dữ liệu, khối sau so sánh kết quả. Có thể lưu kết quả ngoài Git trong thư mục riêng nếu triển khai qua nhiều phiên.

```powershell
function Get-SamanthaSnapshot {
    $rows = Get-Content -Raw -Encoding utf8 -LiteralPath 'docs/ai/stock-mode/verify-samantha.sql' |
        docker exec -i datt-db-1 psql -X -qAt -v ON_ERROR_STOP=1 -U datt -d datt
    if ($LASTEXITCODE -ne 0 -or -not $rows) { throw 'Samantha snapshot failed' }
    $catalog = ($rows[0] -split '\|', 3)[2] | ConvertFrom-Json -ErrorAction Stop
    if ($catalog.database -ne 'datt' -or $catalog.products -ne 1 -or
        $catalog.variants -ne 2 -or $catalog.published -ne 2 -or
        $catalog.participating -ne 8 -or $rows.Count -ne 13) {
        throw 'Kiểm tra lại danh mục và liên kết trước khi thử PA3.'
    }
    $rows
}
$before = Get-SamanthaSnapshot
$before
```

Chờ hoàn tất bước đang kiểm tra, sau đó chạy trong cùng phiên.

```powershell
$after = Get-SamanthaSnapshot
$changes = Compare-Object -ReferenceObject $before -DifferenceObject $after
if ($changes) {
    $changes
    throw 'Dữ liệu Samantha thay đổi. Dừng thử và đối soát.'
}
'Không thấy thay đổi trong các trường đã kiểm tra.'
```

Mốc hiện tại có **13 dòng** gồm một dòng danh mục, hai dòng tồn và mười dòng liên kết, trong đó hai dòng mô phỏng đã loại. Kiểm cả số lượng lẫn danh tính. Truy vấn băm thông tin nhận dạng liên kết, ảnh, thông tin đăng bán và hoạt động liên quan, không in mã ngoài sàn. Trình đọc chỉ phản ánh DB tại thời điểm chạy. Hai lần đọc giống nhau không thay thế kiểm tra API trực tiếp từng kênh, cũng không tự chứng minh không có ghi tạm thời. Vì thế cần cả kiểm thử adapter và theo dõi sự kiện ở mục 5.

## 7. Nếu sau này muốn đẩy kết quả PA3 lên kênh

Đây là phạm vi có tác động thật. Chuyển từ tồn chung 12 mỗi kênh sang chia riêng sẽ **thay đổi lượng hiển thị** dù tổng hàng vật lý không đổi. Để giữ nguyên Samantha, bản đầu chỉ trình diễn trên đúng dữ liệu bốn kênh và so sánh các phương án.

- Dùng một SKU khác cho diễn tập ghi. Xác nhận SKU đó không chia sẻ ID listing, kho hoặc liên kết production với Samantha. Xác minh có `verified_stock_publications` qua quy trình đăng chuẩn, không tự thêm dòng xác nhận. Không thử bằng cách bỏ qua Lazada và Tiki trên cùng SKU bốn kênh.
- Muốn kiểm chứng ghi ở bốn nơi mà không ảnh hưởng người mua, dùng adapter giả trên môi trường kiểm thử cho bốn đích. Hai kênh A/B trong `hm-unified` chỉ kiểm chứng hai đích. Ghi nhận giới hạn này trong biên bản.
- Nếu phát triển tính năng chuyển kết quả thử thành kế hoạch, thiết kế riêng một thao tác admin tắt mặc định, chỉ cho SKU và tài khoản thử được phép. Tính lại trên server, khóa theo phiên bản, ràng buộc đúng danh sách liên kết, chống gửi lặp, có thời hạn và xác nhận lại. Đi qua bộ phân bổ chuẩn, giảm trước, đọc xác nhận rồi mới tăng. Dừng khi có đơn hoặc chênh lệch. Đối soát từng kênh sau khi hoàn tất. Không dùng nút duyệt AI hiện hành để vượt qua kiểm tra quyết định đã lưu.
- Nếu yêu cầu sau này chuyển sang đổi hạn mức thật của chính Samantha, cần thống nhất riêng sự thay đổi hiển thị ở bốn nơi, đặc biệt Lazada và Tiki production. Lập một kế hoạch vận hành mới trong **Phân bổ** với số lượng vừa kiểm chứng, so sánh từng dòng với đề xuất trước khi duyệt. Nếu có đơn, đổi thành viên, đổi phần POS hoặc số báo về khác đi thì hủy bản xem trước và tính lại theo ngân sách mới. Chờ `completed` và xác minh độc lập cả bốn kênh. Muốn trở về tồn chung thì lập kế hoạch mới theo tồn khả dụng lúc đó. Ghi rõ đây là thực thi có quản trị viên duyệt, không phải tự động áp dụng AI. Bước này không thuộc nghiệm thu giữ nguyên trạng thái Samantha.
- Kết quả chỉ được mô tả là **đã tính thử**, **đã xác minh bằng adapter giả** hoặc **đã đọc lại trên kênh cụ thể** tùy bằng chứng. Không dùng kết quả PA3 để tuyên bố đã biết sức bán tự nhiên trên bốn kênh.
