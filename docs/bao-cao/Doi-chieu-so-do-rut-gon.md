# Đối chiếu sơ đồ OctoFlow với mã nguồn

> **Cập nhật 27/12/2026.** Bản đối chiếu này ghi theo mã tại `99955b10`. Hôm nay chỉ sửa số liệu Hình 5.1 theo [phép so sánh 224 ngày](../ai/stock-mode/rolling224/README.md) và ghi chú về [tệp Mermaid](So-do-Mermaid.md). Các nhận xét khác giữ nguyên, chưa đối chiếu lại với bản Word mới.

Đối tượng là các ảnh nhúng trong [báo cáo rút gọn](Bao-cao-tot-nghiep-rut-gon.docx), đối chiếu với mã nguồn tại `99955b10`. Các số hình theo chú thích trong Word. Phạm vi tích hợp của báo cáo gồm Shopify, WooCommerce, Lazada, Tiki và môi trường giả lập.

**Ưu tiên sửa Hình 4.8 và 4.6** vì người đọc có thể suy ra sai điều kiện chuyển giao hoặc hiểu rằng mọi đơn ngoài đều được kiểm hạn mức như đơn POS. Hình 4.5 và 4.9 cần làm rõ thứ tự và điều kiện của các bước. Các hình khác có thể giữ với những lưu ý dưới đây.

| Hình | Kết luận | Chỉnh sửa đề xuất |
|---|---|---|
| 1.1 | Đúng ở mức ví dụ | Chú thích 5 là số chiếc được phép bán trực tuyến. Hai kênh có thể nhận quá 5 chiếc trước khi Core xử lý. |
| 4.1 | Đúng các quyền chính | Thêm nhánh tra cứu của nhân viên ở UC07 và phân biệt quyền xem với quyền áp dụng gợi ý AI ở UC08 nếu muốn bao quát cả chức năng AI. |
| 4.2 | Đúng kiến trúc lõi | Vẽ thêm kết nối từ nền tảng đến khối nhận đơn và nhánh Go gọi Python khi bật dự báo. |
| 4.3 | Đúng cấu hình cơ sở | Làm rõ ý nghĩa “Khi bật” và địa chỉ HTTPS cho ứng dụng di động. |
| 4.4 | Khớp các bảng và quan hệ được vẽ | Có thể giữ nguyên ERD rút gọn. |
| 4.5 | Đúng luồng chính, cần chỉnh trình tự | Tách các nhánh loại trừ nhau, thể hiện đúng thời điểm ghi đơn, sự kiện và cập nhật hạn mức. |
| 4.6 | Cần sửa luồng | Phân biệt kiểm tra nguồn với kiểm tra tồn, bổ sung nhánh thiếu tồn, sửa chiều nhận sự kiện và đích của SSE. |
| 4.7 | Đúng ví dụ điều chuyển B sang A | Phân biệt quan sát chưa đổi, sai lệch bất thường và lỗi chặn. |
| 4.8 | Cần tách hai loại phiên | Phiên chỉ quét danh mục không đủ điều kiện nhập lịch sử hay chuyển giao. |
| 4.9 | Đúng đường dự báo chính, cần ghi điều kiện | Nêu nguồn dự báo dự phòng, cách duyệt và trường hợp chỉ tăng hoặc chỉ giảm. |
| 4.10 | Khớp cả 12 đợt | Giữ nguyên các mốc thời gian và số yêu cầu. |

## Hình 4.8 · Phiên danh mục và chuyển giao

Ảnh nối “Đối chiếu đơn liên quan” thẳng sang “Nhập lịch sử theo phạm vi”. Trong Seller, [màn hình duyệt liên kết](../../apps/seller/src/features/ai/listing-review/listing-review.http.ts#L321) gửi cửa hàng và kênh, không gửi khoảng ngày đơn. [Dịch vụ tạo phiên](../../apps/api/internal/modules/onboarding/session_service.go#L249) chọn `CATALOG_ONLY` khi thiếu cả hai mốc. [Tra cứu đơn liên quan](../../apps/api/internal/modules/onboarding/related_orders.go#L42) chỉ thu thập bằng chứng theo ảnh chụp dữ liệu, không cấp quyền vận hành hay tạo mốc nhập lịch sử.

[Nhập lịch sử](../../apps/api/internal/modules/onboarding/history_service.go#L63) và [xem trước chuyển giao](../../apps/api/internal/modules/onboarding/cutover_service.go#L58) từ chối phiên này với `ErrOrderWorkflowRequired`. [Màn hình thiết lập sản phẩm](../../apps/seller/src/features/products/components/ProductSetupPanel.tsx#L205) có đường tạo phiên kèm khoảng ngày. Có thể giữ phần trên hình và thay phần dưới bằng hai nhánh sau.

```mermaid
flowchart TD
    A["Tạo phiên, quét và đối chiếu danh mục"] --> B["Lưu quyết định, xem trước và phê duyệt liên kết"]
    A -.-> X["Tra cứu đơn liên quan khi cần, chỉ đọc"]
    B --> C["Xem trước, kiểm tra nguồn và ghi danh mục"]
    C --> D{"Phiên có phạm vi đơn hàng?"}
    D -->|CATALOG_ONLY| E["Dừng ở danh mục, giữ quyền hiện tại"]
    D -->|CATALOG_AND_ORDERS| F["Nhập và kiểm tra lịch sử theo phạm vi"]
    F --> G["Xem trước chuyển giao"]
    G --> H{"Đủ điều kiện và được xác nhận?"}
    H -->|Không| E
    H -->|Có| I["Thực hiện, xác minh và ghi kết quả"]
```

Nếu cần chuyển giao sau phiên chỉ quét danh mục, chọn hoặc tạo phiên có phạm vi đơn hàng. Không dùng kết quả tra cứu đơn liên quan để thay thế bước nhập lịch sử. [Xác nhận chuyển giao](../../apps/api/internal/modules/onboarding/handoff_service.go#L311) là một thao tác riêng.

## Hình 4.6 · Nhận đơn ngoài và đồng bộ

- **Định danh và phát lại.** Cùng mã sự kiện nhưng khác dấu vân tay nội dung gây xung đột. Chỉ trả kết quả đã xử lý khi nội dung khớp và nguồn còn hợp lệ. Sự kiện đang cách ly có thể được xử lý lại. Xem [inbound.go, dòng 396–445](../../apps/api/internal/modules/orders/inbound.go#L396).
- **Quyền bán.** Kiểm tra kênh, tài khoản, định danh và ánh xạ trước khi bán. [Đơn ngoài](../../apps/api/internal/modules/orders/inbound.go#L1024) dùng `SourceOrders`. [CheckSale và Consume](../../apps/api/internal/modules/orders/service.go#L256) chỉ chạy khi nguồn là POS và mã kênh là `pos`. Đổi “Khóa số dư và kiểm tra quyền bán” thành “Khóa số dư, kiểm tra tồn khả dụng khi giữ hàng”. Không suy ra Core luôn từ chối đơn ngoài vì vượt phần hạn mức từng kênh.
- **Thiếu tồn.** [Dịch vụ nhận đơn](../../apps/api/internal/modules/orders/inbound.go#L537) hoàn tác phần bán, giữ biên nhận ở trạng thái `quarantined` và lưu lý do. Đơn chưa làm giảm tồn. Khi bổ sung hàng, có thể xử lý lại. Câu “kho phải từ chối hai đơn” ở Chương 1 nên ghi rõ Core chưa thể ghi nhận bán, việc hủy đơn trên sàn là bước riêng.
- **Đồng bộ.** Tách giao dịch tạo đơn khỏi công việc nền. [Dispatcher](../../apps/api/internal/modules/syncing/dispatcher.go#L305) chủ động gọi [ClaimSyncEvents](../../apps/api/db/queries/sync.sql#L80), cơ sở dữ liệu trả nhóm sự kiện có thời hạn xử lý. Các bản đăng cũ hoặc không đủ quyền có thể bị bỏ qua hay chặn trước khi gửi. [Bằng chứng đọc lại](../../apps/api/internal/modules/syncing/dispatcher.go#L944) được kiểm tra theo từng bộ kết nối.
- **SSE.** Dòng cuối đang là mũi tên tự gọi ở cột “Đồng bộ”. [Change Feed](../../apps/api/cmd/server/main.go#L270) đọc thay đổi đã commit độc lập với việc giao tồn. [Dispatcher](../../apps/api/internal/modules/syncing/dispatcher.go#L873) cũng có thể báo khi giao xong. Vẽ Hub gửi tới Seller qua [luồng SSE](../../apps/api/internal/transport/router.go#L513), tránh ngụ ý giao diện phải chờ tất cả kênh thành công.

Đề xuất vẽ đoạn sau cho một sự kiện tạo đơn mới đã qua kiểm tra nguồn, trùng lặp và ánh xạ.

```mermaid
sequenceDiagram
    participant O as Nhận đơn
    participant D as PostgreSQL
    participant W as Dispatcher
    participant K as Bộ kết nối đích
    participant H as Change Feed và Hub
    participant U as Seller
    O->>D: Mở giao dịch con, tạo bản ghi đơn, khóa số dư và giữ hàng
    alt Không đủ tồn
        O->>D: Hoàn tác phần bán, lưu biên nhận cách ly và lý do
    else Đủ tồn
        O->>D: Ghi bán, hoàn tất đơn và sự kiện kho, commit
        par Thông báo thay đổi đã ghi nhận
            H->>D: Đọc thay đổi đơn và kho
            H-->>U: SSE báo dữ liệu mới
        and Phân phối tồn khi bật chế độ sự kiện
            W->>D: ClaimSyncEvents
            D-->>W: Nhóm sự kiện đến hạn
            loop Từng bản đăng liên quan
                W->>D: Kiểm tra phiên bản, mục tiêu và quyền
                opt Đủ điều kiện ghi
                    W->>K: Gửi tồn mục tiêu
                    K-->>W: Kết quả và bằng chứng đọc lại hoặc lỗi
                end
                W->>D: Ghi kết quả, lý do hoặc lịch thử lại nếu được phép
            end
            opt Giao thành công và đã gắn Hub
                W-->>H: Thông báo giao xong
                H-->>U: SSE
            end
        end
    end
```

## Hình 4.5 · Tạo đơn và phát lại POS

Khóa yêu cầu, phản hồi 409 khi nội dung thay đổi, khóa số dư theo thứ tự định danh biến thể và kiểm tra toàn giỏ đều đúng. Phần văn bản đã nêu việc phục hồi khi thất lạc phản hồi. Nên điều chỉnh hình theo thứ tự dưới đây.

1. [Seller lưu yêu cầu và khóa](../../apps/seller/src/features/pos/useSaleAttempt.ts#L568) trước khi gửi. [Core kiểm tra khóa](../../apps/api/internal/modules/orders/service.go#L84) trong giao dịch. Vẽ các nhánh **cùng khóa và cùng nội dung**, **cùng khóa nhưng khác nội dung** và **khóa mới** loại trừ nhau. Trả kết quả cũ hoặc lỗi thì kết thúc nhánh.
2. Với khóa mới, sau kiểm tra biến thể và giá, [Core chèn bản ghi đơn](../../apps/api/internal/modules/orders/service.go#L210) trong giao dịch, rồi [khóa số dư, kiểm tồn và hạn mức POS](../../apps/api/internal/modules/orders/service.go#L263). Nếu thất bại, hoàn tác cả bản ghi đơn chưa commit.
3. Trong vòng lặp từng dòng, [Hold ghi sự kiện giữ](../../apps/api/internal/modules/reservations/engine.go#L192), [Sell ghi sự kiện bán](../../apps/api/internal/modules/reservations/engine.go#L288), sau đó [ghi dòng đơn](../../apps/api/internal/modules/orders/service.go#L315). Không gom cả hai sự kiện thành một lần ghi cuối dòng. Đặt bước trừ hạn mức POS theo biến thể và hoàn tất đơn **sau vòng lặp**.
4. [Lưu phản hồi trước commit](../../apps/api/internal/modules/orders/service.go#L131). [HTTP 201 trả đối tượng đơn](../../apps/api/internal/modules/orders/handler.go#L389), kể cả phát lại thành công. Đổi “Trả mã đơn vừa tạo” thành “Trả thông tin đơn, HTTP 201”. Nối mũi tên kết quả từ xử lý qua API tới Web. Khi cần, [xác nhận thanh toán bằng khóa riêng](../../apps/seller/src/features/pos/useSaleAttempt.ts#L715).

## Hình 4.7 và 4.9 · Phân bổ và dự báo

**4.7.** Ví dụ B từ 2 xuống 1, A từ 0 lên 1 đúng với bảng ngay trước hình. [Bộ điều phối](../../apps/api/internal/modules/syncing/allocation_orchestrator.go#L543) thực hiện các bước giảm, xác minh giảm, tăng, xác minh tăng, kiểm tra cuối. [Điều kiện của kế hoạch](../../apps/api/internal/modules/syncing/allocation_orchestrator.go#L840) gồm phiên bản tồn, phiên bản phân bổ, ngân sách, tình trạng kênh và đơn đang chờ xử lý.

Cụm “Sai lệch → Tạm dừng” đang gộp nhiều kết quả. [Xử lý sau ghi](../../apps/api/internal/modules/syncing/allocation_orchestrator.go#L1159) phân biệt các trường hợp sau.

| Quan sát tại B sau lệnh giảm | Xử lý |
|---|---|
| Đọc được 1 | Lưu bằng chứng, kiểm tra lại trước khi tăng A. |
| Chưa đọc được | Chờ xác minh, hẹn lần kiểm tra tiếp theo. |
| Vẫn là 2 | Có thể thử lại tùy loại lỗi và giới hạn số lần, chưa tăng A. |
| Giá trị khác cả 1 và 2 | Tạm dừng để đối soát. Sai định danh hoặc bị từ chối ghi có thể chặn kế hoạch. |

**4.9.** [Python](../../apps/ai/forecast/sku24h/serve24.py#L88) dùng [7–28 ngày và 22 đặc trưng](../../apps/ai/forecast/sku24h/features.py#L11) cho đường LightGBM + NB2. [Go tính chênh lệch tổn thất](../../apps/api/internal/modules/ai/stock_mode.go#L192) và [tính phần từng kênh](../../apps/api/internal/modules/ai/stock_mode_service.go#L265). Thuyết minh mục 4.5 đã nêu ngưỡng đổi chế độ và chế độ tự động. Nên thêm ba chú thích ngắn vào hình.

- “Đường mặc định LightGBM + NB2. Dưới 7 ngày thì chưa dự báo. Khi gọi dịch vụ thất bại hoặc kết quả không hợp lệ, có thể dùng Mean7.” [Dịch vụ SKU](../../apps/api/internal/modules/ai/sku_service.go#L280) phân biệt các trường hợp này. [Hệ số k = 5](../../apps/api/internal/modules/ai/stock_mode_service.go#L209) gắn với bản mô hình đã xác minh, không áp mặc định cho mọi nguồn.
- “Quản trị viên duyệt hoặc tác vụ tự động khi được bật và còn đủ điều kiện.” [Tác vụ sáng](../../apps/api/internal/modules/ai/sku_worker.go#L78) có [giới hạn thời gian, dự báo muộn và đơn phát sinh](../../apps/api/internal/modules/ai/stock_mode_service.go#L680). Việc gửi kế hoạch và việc hoàn thành đồng bộ là hai thời điểm khác nhau.
- “Nếu có bước giảm, phải xác minh xong trước mọi bước tăng. Đối chiếu cuối trên các bản đăng tham gia.” Hình A.4 giảm cả hai kênh từ 2 xuống 1. Hình A.6 chỉ tăng từ 15 và 14 lên 29 mỗi kênh. Cả hai ví dụ đều dùng [cùng bộ điều phối](../../apps/api/cmd/server/main.go#L679) với Hình 4.7.

## Các hình kiến trúc, dữ liệu và quyền

- **1.1.** Ví dụ 5 chiếc đúng nếu toàn bộ 5 chiếc được phép bán trực tuyến. [Chính sách tồn chung](../../apps/api/internal/modules/syncing/shared_stock_mode_test.go#L16) cho mỗi kênh hiển thị trọn ngân sách và [chỉ tính cam kết một lần](../../apps/api/internal/modules/syncing/shared_stock_mode_test.go#L86). Chia 3 và 2 là ví dụ, kết quả thực tế phụ thuộc tham số.
- **4.1.** [Router](../../apps/api/internal/transport/router.go#L271) cho cả hai vai trò giữ và xác nhận bán, còn chỉnh tồn và sửa sản phẩm thuộc quản trị viên. Nhân viên [xem giá và thông tin niêm yết](../../apps/api/internal/transport/router.go#L317), [xem trước phân bổ](../../apps/api/internal/transport/router.go#L493), [xử lý đơn và hàng trả](../../apps/api/internal/transport/router.go#L601) khi đủ quyền theo phạm vi. Thực thi phân bổ, điều khiển mô phỏng và [áp dụng gợi ý tồn](../../apps/api/internal/transport/router.go#L575) cần quản trị viên. Ghi “Cấu hình và ghi niêm yết” trên cạnh Admin–UC07 để tách khỏi quyền đọc. Với UC04, tác vụ nền giải phóng giữ hết hạn. Với UC08, tác vụ nền thực thi kế hoạch đã đủ điều kiện.
- **4.2.** [Cấu hình Go](../../apps/api/cmd/server/main.go#L270) xác nhận Change Feed, Hub và [chế độ Dispatcher hoặc Poller](../../apps/api/cmd/server/main.go#L735). Nên nối các kênh vào khối “Webhook hoặc truy vấn đơn” đang đứng rời. Thêm cạnh nét đứt Core → Python `POST /forecast/skus` để hình tự giải thích được đoạn ngay dưới nó. [eBay Sandbox](../../apps/api/cmd/server/main.go#L601) có trong mã nguồn nhưng nằm ngoài bốn kênh khảo sát của mục 1. Không cần bổ sung vào kết quả thử nghiệm.
- **4.3.** [Compose cơ sở](../../compose.yaml#L150) khởi động API sau khi PostgreSQL sẵn sàng và migration thành công. [Nginx](../../apps/seller/nginx.conf#L14) chuyển tiếp API và tắt đệm SSE. WordPress và MariaDB được khai báo trực tiếp trong Compose. `wordpress-cli` dùng profile `woocommerce-tools`, `dbtools` dùng `tools`. Nhãn “Khi bật” nên ghi “Khi bật kết nối WooCommerce”. [Bản native](../../apps/seller/src/config/env.ts#L12) yêu cầu địa chỉ HTTPS ngoài loopback. Cổng HTTP localhost trong Compose không dùng trực tiếp làm địa chỉ native. [Cấu hình AI bổ sung](../../compose.ai03.yaml#L64) có `forecast` và `sync-health`, phù hợp với giới hạn đã nêu dưới hình.
- **4.4.** Các khóa và quan hệ trình bày trong 12 bảng khớp migration. [Số dư](../../apps/api/db/migrations/00001_inventory.sql#L26) đã chuyển ba cột số lượng sang [bigint](../../apps/api/db/migrations/00013_balance_bigint.sql#L55). [reservations.variant_id](../../apps/api/db/migrations/00002_reservations.sql#L6) tham chiếu số dư. [order_items.reservation_id](../../apps/api/db/migrations/00005_orders.sql#L35) là khóa duy nhất, không có ràng buộc FK tới reservations. [Bản đăng](../../apps/api/db/migrations/00016_channels_and_listings.sql#L48) tham chiếu kênh và biến thể. [sync_jobs.event_id](../../apps/api/db/migrations/00017_sync_outbox.sql#L77) có thể rỗng và tham chiếu `sync_events.event_id`, còn [sync_job_attempts.job_id](../../apps/api/db/migrations/00032_sync_manual_retry.sql#L32) bắt buộc tham chiếu job. Nếu mở rộng ERD, ưu tiên bảng kế hoạch phân bổ và các bước thực thi để giải thích Hình 4.7.

## Hình 4.10 và các biểu đồ kết quả

**Hình 4.10.** Kiểm tra [12 đợt trong models.json](../ai/forecast/hm_full/model22_significance/models.json) cho thấy mỗi đợt thử có 56 ngày, nối tiếp nhau sau 62 ngày khởi động. Mỗi giai đoạn hiệu chỉnh có 28 ngày, nằm ngay trước đợt thử. Đợt cuối học đến 30/06/2020, hiệu chỉnh từ 01/07 đến 28/07 và thử từ 29/07 đến 22/09. [Số yêu cầu đủ lịch sử](../ai/forecast/hm_full/model22_k_search/comparison.csv) là 18.802.846 ở tám đợt đầu và 8.976.149 ở bốn đợt cuối.

**Hình 5.1 (sửa ngày 27/12/2026).** Hình trong báo cáo hiện dùng [WAPE gộp](../ai/forecast/hm_full/model22_significance/forecast_periods.json) và điểm thiệt hại trên 1.000 yêu cầu của [phép so sánh có kiểm soát 224 ngày](../ai/stock-mode/rolling224/README.md). Bốn mô hình dùng chung NB2, k = 5 và r = 3.

| Phương pháp | WAPE | Điểm trên 1.000 yêu cầu |
|---|---:|---:|
| Mean7 | 79,57% | 0,31642 |
| Poisson | 63,47% | 0,31036 |
| NB2 | 65,28% | 0,31771 |
| LightGBM | 60,77% | 0,29665 |

Bản trước của hình dùng tổng điểm 3.139, 3.226, 3.880 và 3.410 từ [phép thử chọn k riêng](../ai/forecast/hm_full/final/README.md#3-bằng-chứng-chọn-mô-hình). Đó là một phép thử khác, không ghép hai bộ số.

**Hình B.1 và B.2.** Chín điểm trên [tập chọn k](../ai/forecast/hm_full/model22_k_search/validation.csv) khớp, thấp nhất 10.483 tại k = 5 cho LightGBM. Bốn mốc 6,51 và 21,55 trên 224 ngày, 4,09 và 25,28 trên 734 ngày khớp [dải đồng thời với khối 14 ngày](../ai/forecast/hm_full/model22_r_k_bands/bands.csv) sau làm tròn. Đây là ngưỡng kết luận theo dải tin cậy. Ví dụ, chênh lệch điểm quan sát khi chọn lại k trên 224 ngày đổi dấu ở khoảng 7,22, sớm hơn mốc 21,55.

**Phụ lục A.** A.1–A.9 là ảnh giao diện. Các trạng thái dự báo, đổi chế độ, thiếu lịch sử và chưa có kênh phù hợp với [màn hình dự báo](../../apps/seller/src/features/ai/components/SkuForecast24h.tsx#L219), [hộp duyệt](../../apps/seller/src/features/ai/components/StockModeReview.tsx#L69) và điều kiện phía Go. Ảnh không tự chứng minh số tồn hiện tại trên kênh ngoài.

## Phạm vi kiểm chứng

Đọc ảnh gốc trong DOCX và phần văn bản liên quan. [Tệp Mermaid](So-do-Mermaid.md) đã có Hình 4.9 và 4.10 từ ngày 27/12/2026. Hình 4.1–4.8 trong tệp vẫn theo mốc `7c6c3a75`, cần đối chiếu lại nếu dùng để dựng hình.

Đã chạy thành công 202 kiểm thử Go (không tính các ca con) ở các gói AI, đồng bộ, tiếp nhận danh mục và HTTP. Các gói đơn hàng và giữ hàng không có kiểm thử mặc định trong lượt này. Phần POS được đối chiếu qua mã giao diện, bộ xử lý HTTP, dịch vụ và giao dịch kho.

Cả 10 kiểm thử tích hợp được chọn đều đạt khi chạy tuần tự trên PostgreSQL 17 tạm, tách khỏi dữ liệu ứng dụng. Lượt chạy song song ban đầu gặp lỗi tạo đồng thời tiện ích pg_trgm và dọn lược đồ thử nghiệm. Trường hợp [đơn ngoài thiếu hàng](../../apps/api/internal/modules/onboarding/order_integration_test.go#L677) xác nhận kho bằng 0 chỉ lưu biên nhận. Sau khi bổ sung 3 chiếc và gửi lại hai lần đơn mua 2 chiếc, chỉ có một đơn và còn 1 chiếc. Các kiểm thử khác bao gồm [phiên chỉ quét danh mục](../../apps/api/internal/modules/onboarding/split_integration_test.go#L41), [áp dụng qua bộ điều phối phân bổ](../../apps/api/internal/modules/ai/stock_mode_integration_test.go#L343), [duyệt trên số lượng đã thay đổi](../../apps/api/internal/modules/ai/stock_mode_integration_test.go#L740) và [Mean7 dự phòng](../../apps/api/internal/modules/ai/stock_mode_integration_test.go#L1045).

Không ghi dữ liệu lên sàn thật, không chạy lại quá trình huấn luyện H&M. Đối chiếu biểu đồ bằng dữ liệu kết quả lưu trong repo. Không thay đổi báo cáo Word hay mã nguồn.
