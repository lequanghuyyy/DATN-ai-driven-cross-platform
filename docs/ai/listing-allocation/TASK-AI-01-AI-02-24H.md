# OctoFlow · Giao việc AI-01 và AI-02 — Dự báo 24 giờ và đề xuất chia tồn đa kênh

**Đầu mối AI** chịu trách nhiệm về dữ liệu, dự báo, thuật toán chia tồn, thực nghiệm và khả năng truy vết từ dự báo tới quyết định. Nhóm cùng nghiệm thu luồng hoàn chỉnh. Core phụ trách quyền, sổ bán hàng, ngân sách, xử lý các lệnh đồng thời và phục hồi khi lỗi. Người phụ trách từng connector xác minh cách ghi, đọc lại và xử lý lỗi. Seller App phụ trách giao diện và điều hướng.

**Phạm vi phiên bản đầu** — một đơn vị bán hàng được máy chủ xác định, một biến thể, một nguồn tồn Core, một kỳ 24 giờ. Dự báo tổng online cho đúng tập listing. Muốn chuyển quota cần 2–4 listing tham gia trên Shopify, WooCommerce, Lazada, Tiki, tối đa một tài khoản và một listing mỗi nền tảng cho biến thể đó. Nếu có thêm tài khoản cùng nền tảng ảnh hưởng ngân sách, chặn chuyển và giải thích. Không tự bỏ bớt listing để đủ điều kiện.

**Trạng thái** — đặc tả giao việc. Các số minh họa dùng để tạo ca kiểm thử. Những điểm chặn ghi tồn là yêu cầu phải kiểm chứng, chưa phải kết luận lỗi đã xảy ra. Bàn giao tách bốn mức bằng chứng gồm dữ liệu, thực nghiệm, tích hợp mô phỏng và xác minh connector.

> **Mốc mã nguồn bàn giao** — đối chiếu với commit `5221c5a2`. Nhánh này có dự báo 7/14/30 ngày, đề xuất theo trọng số và quy trình điều chuyển của Core. Phần thử nghiệm dự báo theo listing 24 giờ, migration, demo và test tương ứng đã được tách ra. Các phần dưới mô tả những gì cần xây dựng và kiểm chứng. Người nhận có thể bắt đầu từ mã nguồn trong Git mà không cần bản thử trên máy cũ.

> Người bán cần biết ngày tới một SKU dự kiến bán bao nhiêu chiếc, kênh nào có thể thiếu quota, chuyển bao nhiêu chiếc có lợi và hệ thống đã cập nhật đúng cả hai kênh hay chưa.

## 1. Kết quả cần bàn giao

| Mã | Kết quả người dùng nhận được | Bằng chứng bắt buộc |
|---|---|---|
| AI-01 | Mở **AI → Dự báo**, xem tổng số chiếc dự kiến của SKU cho một kỳ 24 giờ, khoảng dự báo, nguồn, lịch sử và số bán ghi nhận sau kỳ | Pipeline dữ liệu, Poisson Regression đã huấn luyện, đối chứng Mean7, báo cáo kiểm tra theo thời gian và bản dự báo truy vết được |
| AI-02 | Từ SKU đang xem, mở **Chia hàng**, xem căn cứ từng kênh, giữ nguyên hoặc duyệt một lần chuyển quota | So sánh với quy tắc RW và dự báo từng listing, log trước/sau, ID dự báo → đề xuất → kế hoạch → đọc lại tồn |
| Tích hợp | Shopify, WooCommerce, Lazada và Tiki nhận đúng quota của đúng listing, có cách xử lý kết quả ghi chưa rõ | Ma trận kiểm thử từng connector ở cả vai trò nguồn và đích, ảnh/video desktop và mobile, trạng thái kiểm chứng tài khoản thật |
| Báo cáo đồ án | Trả lời khi nào ML cải thiện dự báo, khi nào việc chia tồn có lợi và khi nào nên giữ chính sách cũ | Giao thức chốt trước test, dữ liệu đầu vào có nguồn, kết quả từng phương án, độ bất định, giới hạn và lệnh tái lập |

**Quyết định đã chốt**

- Train **một họ mô hình Poisson Regression**, đối chiếu **Mean7**. H&M và M5 có lần fit, tham số và kết quả riêng. AI-02 dùng Recency Weighted (RW) và tối ưu xác suất. Không cần train mô hình thứ hai để chia tồn.
- **24 giờ là một kỳ cố định.** Với nguồn chỉ có ngày, dự báo ngày lịch kế tiếp. Với OctoFlow, chốt lúc 08:00 giờ Việt Nam, dự báo đến 08:00 hôm sau. Bấm xem giữa kỳ thì xem bản chốt gần nhất.
- Quota là quyền bán công bố trên kênh. Giữ nguyên lượng hàng vật lý khi chuyển quota. Phiên bản này cho phép **tối đa một lần chuyển AI thành công trên mỗi shop – nguồn tồn – biến thể – kỳ**, gồm một cặp nguồn → đích có admin duyệt. Kế hoạch dở dang giữ quyền xử lý cho đến khi hoàn tất hoặc đối soát xong, kể cả khi sang kỳ mới.
- Giữ các chiến lược hiện có cho đến khi có bằng chứng chọn phương án khác. Bỏ khỏi phạm vi chính Bayesian Updating, LSTM mới, boosting, dự báo theo giờ, huấn luyện riêng bốn sàn bằng H&M, tự động ghi tồn và eBay. Người bán mới không cần tự đoán tỷ trọng.
- Hoàn thành task được đánh giá bằng tính đúng, khả năng tái lập và chất lượng tích hợp. Kết quả Mean7/RW thắng vẫn được chấp nhận. Việc bật ML trên shop thật cần kết quả đánh giá riêng của shop.

**Cách đọc kết quả khi bảo vệ**

| Câu hỏi | So sánh cần trình bày | Bằng chứng không thể thay thế |
|---|---|---|
| Mô hình có dự báo tốt hơn? | T03 · Poisson so Mean7 trên cùng SKU và ngày | Dự báo đã lưu trước khi biết nhãn và sai số trên nhiều ngày |
| Dự báo tổng rồi chia có đáng làm? | T06 · F so I, E so F | Hành động trên cùng trạng thái và số chiếc thực sự phục vụ khi phát lại |
| ML có làm quyết định tốt hơn? | T06 · G so F | Cùng tỷ trọng, bộ tối ưu và ngưỡng. Chỉ thay mô hình dự báo |
| Người bán có bớt việc và vẫn đáp ứng được nhu cầu? | T06 · F so D | Tỷ lệ đáp ứng, lượt cần xem và số ngày có thể đưa gợi ý khi tồn thấp |
| Bốn kênh có đồng bộ đúng? | T08–T10 · 12 hướng chuyển | Bằng chứng theo từng bước, từng môi trường và từng ca phục hồi |

## 2. Luồng đích và thứ tự thực hiện

```mermaid
flowchart TD
    A["Chốt lịch sử đủ điều kiện trước T"] --> B["AI-01 · Dự báo tổng một SKU cho kỳ T"]
    B --> C["Lưu ID, phương pháp, khoảng dự báo và hạn"]
    C --> D{"Có lịch sử đúng từng listing và cùng phạm vi?"}
    D -->|Thiếu| E["Giữ quota và nêu lý do · SKU mới dùng luồng cấp ban đầu của Core"]
    D -->|Đủ| F["RW · Ước lượng tỷ trọng từng kênh"]
    F --> G["Phân rã tổng · Tính rủi ro từng listing"]
    H["ATS, POS còn lại, phần giữ, mapping và sức khỏe kênh"] --> I
    G --> I{"AI-02 · Có giao dịch chuyển khả thi và đủ lợi ích?"}
    I -->|Không| J["Giữ nguyên hoặc chặn kèm lý do"]
    I -->|Có| K["Tạo đề xuất · Xem trước"]
    K --> L{"Admin xác nhận và trạng thái còn khớp?"}
    L -->|Không| M["Đóng, từ chối hoặc chặn bản mất hiệu lực"]
    L -->|Có| M1["Giảm nguồn, xác minh nguyên nhân và ngân sách"]
    M1 -->|Đủ bằng chứng| N["Tăng đích rồi đọc lại hai bên"]
    M1 -->|Chưa rõ| M2["Dừng tăng đích và đối soát"]
    M2 --> O
    N --> O["Lưu kết quả hoặc dừng để đối soát"]
    C --> P["Khi nhãn đã sẵn sàng, chấm sai số của bản dự báo cũ"]
```

| Thứ tự | Task | Phụ thuộc | Điều kiện chuyển bước |
|---|---|---|---|
| 1 | T01–T02 · Khảo sát và chuẩn hóa | AI + Core xác minh nguồn và quyền đọc | Bàn giao manifest, phạm vi SKU, quy tắc thời gian, dữ liệu thiếu, tập giữ riêng và hợp đồng dự kiến |
| 2 | T03–T06 · Dự báo, tối ưu và thực nghiệm | AI khóa giao thức trước khi xem test | Bàn giao dự báo, đối chứng, báo cáo khả dụng và quyết định giữ/thử nghiệm. Kết quả chưa phân biệt được vẫn hợp lệ |
| 3 | T04, T07–T09 · Ứng dụng và simulator | Core + AI + Seller App chốt hợp đồng trước khi nối màn hình | Đi từ một forecast ID đến hành động, duyệt, đọc lại và phục hồi. Hoàn thành các ca chặn an toàn trong môi trường kiểm soát |
| 4 | T08, T10 · Connector và bàn giao | Chủ từng connector + cả nhóm | 12 hướng qua HTTP kiểm soát. Báo riêng kết quả tài khoản thật theo quyền và bằng chứng từng kênh |

**Điểm dừng.** Có thể làm song song hợp đồng, giao diện và simulator khi chờ dữ liệu. Thiếu H&M gốc thì giữ kết quả danh mục cục bộ ở mức thăm dò. Thiếu M5 thì chưa nghiệm thu so sánh chính sách trên M5. Thiếu quyền sàn thì để riêng trạng thái “chưa xác minh trên tài khoản”. Chỉ mở khả năng ghi cho luồng mới khi đã vượt qua các điều kiện an toàn T07–T08 trên đúng môi trường.

## T01 · Rà soát điểm tích hợp, tránh viết trùng

**Việc cần làm.** Vẽ lại đường đi của một SKU hiện tại từ truy vấn lịch sử tới giao diện. Ghi trong PR bảng phần giữ, phần mở rộng, phần thay đổi hành vi và tác động tới dữ liệu cũ.

| Điểm bắt đầu từ repo | Hiện có | Yêu cầu thay đổi |
|---|---|---|
| [AIPage.tsx](../../../apps/seller/src/features/ai/AIPage.tsx), [forecast/serve.py](../../../apps/ai/forecast/serve.py) | Tab dự báo tổng có các mốc 7/14/30 ngày | Mở mặc định kỳ 24 giờ, giữ khả năng xem lịch sử dài hạn và tương thích client cũ. Không đổi nhãn tuần thành ngày hoặc lấy dự báo tuần chia 7 |
| [Forecast](../../../apps/ai/forecast), [khởi tạo dịch vụ](../../../apps/api/cmd/server/main.go) | Dịch vụ dự báo dài hạn và tiến trình nền hiện có | Xây dự báo tổng SKU 24h, lịch chạy, kiểm tra định danh, phiên bản và cutoff. Tạo đối chứng theo listing ở T06, tránh cộng trùng với tổng vừa phân rã |
| [Migrations](../../../apps/api/db/migrations), [truy vấn AI](../../../apps/api/db/queries/ai.sql) | Mốc bàn giao đến `00123`, có dữ liệu đơn, tồn và cấu hình phân bổ | Thiết kế migration tiến cho lịch sử phiên bản đơn, định danh, quan sát tồn, snapshot, forecast và đề xuất. Chọn số tiếp theo còn trống khi triển khai. Bổ sung truy vấn xuất dữ liệu và đo độ phủ dùng chung logic với ứng dụng |
| [allocation.go](../../../apps/api/internal/modules/ai/allocation.go), [allocsim](../../../apps/api/internal/modules/ai/allocsim) | RW, chia số nguyên và công cụ mô phỏng | Thêm đường đi tổng SKU → tỷ trọng → phân phối theo kênh → tối ưu một cặp. Đối chiếu Python với Go |
| [allocservice.go](../../../apps/api/internal/modules/ai/allocservice.go), [allocation_plan.go](../../../apps/api/internal/modules/syncing/allocation_plan.go) | Có đề xuất trọng số và điều chuyển theo adjustment. Truy vấn `VariantAllocationInputs` đọc quota POS được cấp | Chuyển tính ngân sách đề xuất sang phần POS còn lại theo T05.1. Bổ sung liên kết forecast → proposal → plan, ghim snapshot và xác minh lại khi duyệt |
| [AllocationProposalPanel](../../../apps/seller/src/features/ai/components/AllocationProposalPanel.tsx), [InventoryDetailPage](../../../apps/seller/src/features/inventory/InventoryDetailPage.tsx) | Màn đề xuất và chi tiết kho | Bổ sung căn cứ từng listing, duyệt và theo dõi theo T09. Giữ đúng SKU, kỳ và ID khi chuyển màn hình |

Đối chiếu bản đang làm với bảng dưới trước khi sửa. Mọi dữ liệu tự sinh, kể cả artifact gắn `synthetic_fixture` có trường `source` ghi `hm`, chỉ dùng kiểm thử.

| Thành phần | Hành vi cần phân biệt |
|---|---|
| Chính sách Core | Cấp ban đầu và phân bổ phần tăng thêm theo cấu hình đã lưu. Phê duyệt chuyển một cặp không thay đổi chính sách này |
| Gợi ý theo trọng số | [Cấu hình AI](../../../apps/api/internal/modules/ai/settings.go) mặc định `fixed` trong khi [màn tạo đề xuất](../../../apps/seller/src/features/ai/components/AllocationProposalPanel.tsx) có thể chọn sẵn `recency_weighted`. Ghi lại giá trị thực tế từ server, lựa chọn UI và chiến lược đã áp dụng riêng |
| Đối chứng theo listing cần bổ sung | Nhánh I dùng Mean7 và phân phối từng listing để tối ưu một cặp. Chỉ cần cho thực nghiệm, không yêu cầu triển khai thêm hai chiến lược riêng trên giao diện |
| Tổng SKU mới | Dùng định danh mới đề xuất `sku_rw_24h_v1`. Mean7 hoặc Poisson dự báo tổng, RW ước lượng tỷ trọng, bộ tối ưu chỉ trả hành động chuyển một cặp hoặc lý do không chuyển |

**Nghiệm thu T01** — chỉ ra nơi phát sinh dự báo dài hạn, nơi áp quyền admin, nơi ghi tồn và nơi phục hồi kế hoạch. Xác định điểm bổ sung dự báo tổng 24 giờ và cách xây đối chứng theo listing. Chốt định danh chiến lược mới trong hợp đồng, đọc được đề xuất đã lưu theo đúng phiên bản.

## T02 · Chuẩn bị dữ liệu và định nghĩa nhãn

### T02.1 · H&M cho AI-01

1. Đọc `octoflow_hm_products/octoflow_hm_products/du_lieu_ban_hang/sales_daily.csv` tại thư mục gốc khi có bộ dữ liệu local. Kiểm tra `date, sku, qty, orders, unit_price, returned_qty`. Nhãn là **số chiếc bán gộp trong ngày** từ `qty`. Một đơn 3 chiếc đóng góp 3. Kiểm tra cách tạo file tại [select_hm_catalog.py](../../../scripts/catalog-hm/select_hm_catalog.py). Không dùng `orders` làm số đơn độc lập khi script đã gán bằng `qty`.
2. Kiểm tra khóa SKU × ngày, dòng trùng, ngày không hợp lệ, số âm, trường thiếu, SKU đổi mã, chuỗi thiếu ngày, khoảng hoạt động. Tổng hợp có kiểm soát và đối chiếu tổng trước/sau. Giữ mã dạng chuỗi. Ghi bảng ánh xạ mã nguồn ↔ SKU ↔ variant Core, tỷ lệ ghép được và trường hợp mơ hồ. Một mã article thiếu size chỉ dùng để chấm đúng cấp article. Không nhân bản lịch sử đó sang từng size.
3. Nếu dùng file gốc, giữ số 0 đầu của `article_id`, đếm các dòng mua theo ngày, đối chiếu dữ liệu tổng với file đã xuất. Giữ mã kênh H&M theo nguồn. Không gán mã H&M sang tên bốn sàn. Chỉ cần nguồn gốc khi tái tạo cohort, kiểm tra mapping hoặc xác minh nguồn.
4. **Kiểm soát thiên lệch chọn mẫu.** Đối chiếu manifest cục bộ (120 sản phẩm, 183 biến thể) với bộ lọc pool D, tối thiểu 60 chiếc trước và 50 chiếc trong 330 ngày cuối, hạn mức theo nhóm, tối đa bốn màu ưu tiên theo doanh số. Kết quả có thể thiên về mã còn bán tốt. `FREE` là size quy ước, `returned_qty = 0` là giá trị do script tạo. Không suy ra lịch sử size hay tỷ lệ hoàn thực tế. Cho phép train, backtest và demo với nhãn `exploratory`, kể cả khi thiếu file gốc. Không dùng 84 ngày từng xem hoặc chính danh mục chọn theo tương lai làm bằng chứng xác nhận độc lập. Muốn xác nhận, lấy lại giao dịch gốc, xác định nhóm chỉ bằng dữ liệu trước mốc chia, khóa nhóm và dành riêng phần chưa dùng để chọn mô hình.
5. Ngày trống sau khi SKU xuất hiện trong nguồn đầy đủ có thể quy ước 0 **số bán**. Ghi giả định và báo độ nhạy. Ngày trước khi có bằng chứng sản phẩm hoạt động, thiếu file hoặc thiếu dữ liệu đồng bộ là chưa biết. H&M không có lịch sử còn hàng để suy ra nhu cầu bị bỏ lỡ.
6. Ghi rõ tập tin có thể tái tạo từ nguồn nào, kỳ ngày lịch và ngày cuối dữ liệu đầy đủ. Với danh mục thăm dò, lấy 56 ngày cuối để chấm, 28 ngày liền trước để chọn cấu hình, phần trước đó để train. Dành lịch sử đầu chuỗi cho đặc trưng. Với nguồn xác nhận độc lập khóa mốc mới trước khi mở nhãn. Nhóm các màu theo `product_code` khi giữ riêng sản phẩm và ước lượng độ bất định.

### T02.2 · M5 cho kiểm chứng liên kết

- Xác nhận có dữ liệu bán hằng ngày theo item và cửa hàng đến `d_1941` (ví dụ `sales_train_evaluation.csv`) cùng `calendar.csv`. Ghi hash, phạm vi ngày và quyền sử dụng. Nếu chỉ có dữ liệu tới `d_1913` thì không tự điền các ngày tiếp theo. Ghi thiếu nguồn hoặc khóa lại toàn bộ mốc trước khi đánh giá. Dùng cùng một `item_id` ở `CA_1, CA_2, CA_3, CA_4`. Kiểm tra khóa item–store, đủ bốn chuỗi, lịch không lệch và không âm. [prepare_m5.py](../../../apps/ai/forecast/prepare/prepare_m5.py) lấy mẫu từng cặp riêng, cần thay cách lấy mẫu cho thí nghiệm này.
- Mỗi ngày lưu cả tổng và vector bốn lượng bán. Tổng phải bằng tổng bốn phần tử. Fit mô hình tổng riêng trên M5. Mọi phép đo trên M5 dùng lịch sử M5 của chính sản phẩm đó. Bốn điểm bán là đại diện cho bốn luồng yêu cầu. Kho chung, quota, giờ mua, chờ duyệt và sự cố đều do mô phỏng tạo.
- Khung tái lập dùng tới `d_1857` cho train, `d_1858–1885` cho validation, `d_1886–1941` cho 56 ngày đánh giá. Theo 56 ngày cuối **train**, chia sức bán bình quân tổng thành ba nhóm theo số chiếc/ngày m với `0 < m ≤ 0,5`, `0,5 < m ≤ 2` và `2 < m ≤ 15`. Với từng nhóm FOODS, HOBBIES, HOUSEHOLD, lấy tối đa 20 mã/mức bằng seed 20261212. Nếu thiếu, giữ toàn bộ mã đủ điều kiện của tầng đó, báo số thiếu, không lấy bù theo kết quả test. Tối đa 180 mã.
- Mẫu thử trước đây đã xem một phần kết quả. Khung trên là thăm dò nếu tái sử dụng tập đã xem. Muốn xác nhận độc lập, dành riêng item chưa xem hoặc giai đoạn mới. Nếu giữ riêng item thì không dùng chúng để fit hoặc chọn ngưỡng. Dùng dữ liệu quá khứ của chúng để dựng đặc trưng khi đánh giá, báo rõ đây là phép thử trên item chưa dùng lúc fit. Lưu danh sách nhóm phát triển, nhóm xác nhận và hash trước test. Không chọn lại mã dựa vào doanh số test. Chỉ kết luận trong phạm vi nhóm đã chọn.

### T02.3 · Dữ liệu OctoFlow

- Khóa theo shop, nguồn tồn, biến thể, listing, kênh, môi trường, phiên bản mapping và kỳ. Tại mốc T chỉ dùng bản ghi có thời gian nghiệp vụ thuộc quá khứ và hệ thống đã nhận trước hoặc đúng T. Dùng lịch sử revision để phát lại đơn sửa, hủy, webhook lặp và mapping thay đổi. Không gán lùi lịch sử chưa biết lúc nâng cấp.
- Tổng online đếm số chiếc trên các dòng bán của đúng tập listing tại T. Loại bản ghi trùng theo nguồn, tài khoản kênh, mã đơn và mã dòng đơn, chọn revision hợp lệ tại thời điểm truy vấn. Loại POS, lịch sử H&M nhập vào, đơn test và dòng không ghép được. Tách cờ thiếu dữ liệu nếu có dòng mơ hồ. Trừ lượng hủy đã biết tại mốc tương ứng, báo hoàn/trả sau bán ở cột riêng để tránh trừ lặp. Ghi rõ khác biệt với nhãn bán gộp H&M.
- Lưu thời gian listing có thể bán, lúc hết quota, các lần đọc lại, ngắt kết nối, thay mapping và thiếu quan sát. Phân biệt **bán 0 khi đủ bằng chứng**, **bán bị giới hạn bởi hết quota** và **chưa biết**. Áp dụng thời hạn quan sát tối đa 2 giờ cho phiên bản này, đo độ phủ thực tế. Kỳ thiếu bằng chứng ở một kênh không được âm thầm chuyển thành tổng hợp lệ của cả bốn.
- Đánh dấu nguồn tự nhiên, tự mua hoặc mô phỏng từ lúc thu nhận. Không suy đoán bằng số lượng hay tên khách. Không tách được thì cách ly cả phiên/shop. Bổ sung lịch sử dòng bán và định danh theo thời điểm. Lưu khóa phiên bản liên kết (`mapping_key` hoặc tương đương) cho cả quan sát tồn và dòng bán. Chỉ ghép theo listing/variant/channel/môi trường có thể trộn hai phiên bản. Lưu hoặc truy ra mapping hiệu lực tại sự kiện cho từng revision, kể cả đổi A → B → A. Thiếu bằng chứng thì đánh dấu thiếu. Phát lại trong môi trường cô lập.

**Ba mốc cho kỳ shop [T, T+24h)**

| Mốc và ví dụ | Được sử dụng |
|---|---|
| T = 08h ngày 12 | Lưu đặc trưng biết tại T, danh sách listing, phiên bản mapping, ngân sách, dấu phiên bản tồn và dự báo cho đến 08h ngày 13 |
| T+24h = 08h ngày 13 | Dự báo kỳ kế dùng số bán tạm biết tại mốc này. Kỳ trước đang chờ đối soát, chưa được dùng như nhãn chính thức |
| T+48h = 08h ngày 14 | Chốt nhãn kỳ ngày 12 đúng một lần theo revision đã nhận đến mốc này và tập listing đã ghim tại T. Sửa/hủy đến sau lưu riêng để đối soát, không âm thầm thay điểm đã công bố |

Thiết kế luồng xuất dữ liệu và worker chấm theo cùng mốc T+48h. Tách số bán tạm khỏi nhãn đóng băng. Khi tính lại đặc trưng cuốn chiếu, không ghi đè nhãn cũ. Dùng cùng quy tắc cho export, train, worker và UI. Khi khởi động lại muộn, dựng đúng trạng thái biết tại T+48h và lưu riêng thời gian xử lý thực. Nếu không dựng được thì báo thiếu.

**Đầu ra và nghiệm thu T02:** manifest có nguồn, hash, phiên bản xử lý, danh sách SKU, đơn vị, múi giờ, mốc chia, số mẫu theo trạng thái, tỷ lệ 0 và quy tắc loại. Có báo cáo đối chiếu số chiếc và ca kiểm tra thay đổi dữ liệu sau T không thay đổi đầu vào ở T. Không commit file giao dịch thô hoặc định danh khách hàng.

## T03 · Huấn luyện và chấm AI-01

**Câu hỏi nghiên cứu** — với cùng dữ liệu biết tại thời điểm chốt, Poisson Regression có dự báo tốt hơn Mean7 về số chiếc kỳ vọng và phân phối của ngày tới không? Nêu riêng mức sai lệch dễ hiểu cho người bán và hiệu quả quyết định ở T06.

1. **Tạo mẫu.** Với ngày T, tạo X từ các kỳ trước T theo phiên bản đã biết tại T. Nhãn y là tổng số chiếc trong T. Ví dụ ngày 15/08 dùng số bán đến hết ngày 14/08. 7 và 28 là độ dài lịch sử. Đầu ra luôn một kỳ. Trên shop, dùng đúng ba mốc T02.3.
2. **Đặc trưng.** Số bán trễ 1 và 7 ngày, trung bình 7/28 ngày, số ngày có bán, số kỳ đủ quan sát và thứ trong tuần dạng one-hot hoặc chu kỳ. Không đưa đồng thời tổng và trung bình của cùng 7 ngày đủ dữ liệu. Tính trung bình 28 kỳ trên các kỳ hợp lệ, mang theo số kỳ đã dùng. Giữ tuổi ngày lịch khi thiếu kỳ. Chốt quy tắc cho mã lạ. Chỉ fit chuẩn hóa, từ điển nhóm hàng và chọn đặc trưng trên train. Loại giá, đơn và tồn cuối ngày đích.
3. **Đánh giá cuốn chiếu.** Mỗi nguồn dùng mốc train/validation/test chung cho mọi SKU. Chỉ fit với nhãn hợp lệ, sẵn sàng trước hoặc đúng mốc fit. Lưu dự báo trước khi mở ngày đích. H&M/M5 giả định số bán ngày lịch có ở đầu ngày kế tiếp. Với shop, lưu riêng `as_of`, `label_available_at` và giờ thực sự có dữ liệu. Không dùng nhãn T+48h để tạo đặc trưng T+24h. Chọn cấu hình trên validation, giữ cố định trọng số trong test chính. Không chia ngẫu nhiên theo dòng.
4. **Đối chứng.** Mean7 dùng quy ước của đề tài `(sum7 + 0.5) / 7`. Yêu cầu 7 kỳ liên tiếp đủ dữ liệu, cùng tập listing. Dùng cùng điều kiện cho Poisson ở phép thử chính. H&M/M5 chỉ chứng minh đủ ghi nhận doanh số, gắn `sales_only`. Với shop hoặc mô phỏng có bằng chứng tồn, loại ngày bị giới hạn, thiếu quan sát hoặc sai mapping khỏi tập đủ điều kiện. Lưu cả các dòng bỏ qua.
5. **Huấn luyện.** Mỗi nguồn fit một hồi quy Poisson liên kết log dùng chung hệ số giữa SKU. Thử hệ số điều chuẩn 0,0001 / 0,001 / 0,01 / 0,1 / 1, chọn điểm log âm trung bình thấp nhất trên cùng mẫu validation, hòa thì lấy hệ số nhỏ hơn. Báo hội tụ và loại ứng viên không hợp lệ. Với tổng SKU, khóa phân phối Poisson cho cả ML và baseline trong phép thử chính. Không tự chọn NB2. Tách schema và artifact mới khỏi model dài hạn hiện có.
6. **Độ bất định.** Trả kỳ vọng, P10/P50/P90 và nguồn phân phối. Đối chiếu phương sai với trung bình theo nhóm mức bán, tỷ lệ ngày 0, tỷ lệ vượt các phân vị và độ rộng khoảng. Với phân vị rời rạc q ở mức p, báo cả tỷ lệ y < q và y ≤ q để đối chiếu với p. Không ép P10–P90 đạt đúng 80%. Nếu sai lệch ảnh hưởng quyết định hoặc thiếu dữ liệu thì giữ ở chế độ so sánh.
7. **So sánh.** Chấm trên giao các mẫu cùng SKU, kỳ, nhãn và điều kiện sẵn sàng. Tách số SKU, số chiếc, số dòng đủ, bỏ qua, dự phòng và lỗi theo lý do. Không ghi điểm Mean7 thay cho ML khi lỗi. Báo tổng thể và theo sức bán xác định trước kỳ đánh giá. Tính chênh lệch ghép cặp ML trừ Mean7 và khoảng 95% theo cụm như T06.3.

| Chỉ số | Cách tính | Cách đọc |
|---|---|---|
| Điểm log âm trung bình (chính) | Trung bình `−log P_Poisson(y ∣ μ)`, dùng `logpmf`, ghi chỉ số `negative_log_score`, áp cùng quy tắc sàn số học 10⁻¹² khi chấm | Thấp hơn tốt hơn. Với cùng nhãn và cùng họ Poisson, thứ hạng trùng Poisson deviance. Kiểm tra μ âm, NaN, vô hạn trước khi chấm |
| MAE | Trung bình trị tuyệt đối của dự báo trừ số bán | Số chiếc lệch/SKU/ngày. MAE hướng tới trung vị trong khi AI-02 dùng kỳ vọng, nên chỉ là chỉ số bổ trợ |
| WAPE | Tổng sai số tuyệt đối chia tổng số bán | Mẫu số 0 thì “Không xác định”. Trên cùng tập có mẫu số dương, thứ hạng trùng MAE |
| Bias | Trung bình của dự báo trừ số bán | Dương là dự báo thừa, âm là dự báo thiếu |
| Coverage, độ rộng | Tỷ lệ nhãn nằm trong [P10, P90] và trung bình P90 − P10 | Đánh giá mức phù hợp của khoảng dự báo, có xét dữ liệu đếm rời rạc |

**Nghiệm thu T03** — có lệnh tái tạo dataset → train → validation → test, dự báo từng dòng và báo cáo. Lưu model, schema, tiền xử lý, hash dữ liệu, mốc train, seed, cấu hình và phiên bản môi trường. Chạy lại cho kết quả tương đương trong dung sai đã ghi. Chỉ kết luận ML cải thiện điểm chính trên tập xác nhận nếu cận trên khoảng 95% của chênh lệch điểm log âm nhỏ hơn 0. Nêu cả độ lớn, độ phủ và bias. Việc chọn phương pháp theo nhóm phải khóa trên validation. Nếu chưa đủ bằng chứng, giữ Mean7 làm mốc dự báo. Thắng ở T03 chưa đủ để dùng ML chuyển quota.

## T04 · Phục vụ dự báo tổng 24 giờ và kiểm soát nguồn

**Luồng đầu ngày.** Worker tại 08:00 Asia/Ho_Chi_Minh hoặc lúc khởi động bù kỳ còn thiếu → chốt danh sách listing và khả năng bán → dựng lịch sử → chạy Mean7 và ứng viên đủ điều kiện → lưu kết quả trước khi cho phép đề xuất. Mỗi lần chạy lại cùng khóa phải cho cùng một bản logic. Định danh theo shop, nguồn, variant, tập listing/mapping, cutoff, phương pháp và phiên bản. Việc tính lại do sửa dữ liệu tạo revision có liên kết, không ghi đè bản đã dùng. Bản dựng lại sau khi đã biết kết quả chỉ dùng đối soát, không tính vào số dự báo thực sự phát hành trước kỳ.

| Chế độ | Đầu vào AI-01 | AI-02 được phép làm gì? |
|---|---|---|
| Phát lại H&M | Quá khứ của đúng SKU H&M tại ngày được chọn | Hiện tổng. Chỉ mở chia bốn kênh khi có phiên mô phỏng ghi rõ giả định |
| Thực nghiệm M5 | Lịch sử của cùng item và bốn cửa hàng M5 | Tính chính sách offline trên ngân sách giả định |
| OctoFlow mô phỏng | Lịch sử phiên demo có nhãn, mapping và tồn giả lập | Chạy trọn quy trình trong simulator, kể cả duyệt và đọc lại |
| OctoFlow vận hành | Lịch sử shop, đúng phạm vi online và kỳ, đủ bằng chứng | Chỉ dùng phương pháp được phép trên shop. Giữ chính sách Core đang áp dụng khi chưa có kiểm chứng, ghi ML để so sánh nếu phù hợp |

- Tách **replay** (phát lại ngày quá khứ), **shadow** (tính và lưu để so sánh) và **decision** (có thể dùng tạo đề xuất). Quyền lựa chọn nằm ở server. Không dùng trọng số ngoài miền làm căn cứ ghi sàn chỉ vì SKU khớp. Dữ liệu tổng H&M có thể gồm cả cửa hàng vật lý nên không dùng trực tiếp làm tổng online của shop.
- Shop mới thiếu lịch sử thì trả `insufficient_history` cùng số kỳ usable/censored/unknown. Mất dịch vụ ML hoặc model sai schema, sai ID, NaN, trùng item, hết hạn thì loại item lỗi. Chỉ dùng Mean7 khi chính nó đủ điều kiện, hiện lý do fallback. Lỗi một SKU không làm mất kết quả hợp lệ của SKU khác.
- Một model trên H&M/M5 thắng chỉ mở đường cho thử nghiệm. Muốn bật ML cho shop thật phải có dữ liệu mua tự nhiên, đánh giá ngoài mẫu trên shop, lợi ích phân bổ và quy trình chuyển về bản trước. Nếu chưa có dữ liệu đó, ghi “Chưa đủ bằng chứng áp dụng cho shop” và không nâng cấp mặc định.
- Tách kỳ mà dự báo mô tả `[T,T+24h)` khỏi hạn duyệt `[T,T+W)`. Chốt W trong cấu hình trước thực nghiệm, cùng giá trị khi đo và khi demo. Ví dụ phiên chuẩn chọn W = 60 phút. Đây là giả định vận hành cần đo. Bản 08h xem lúc 15h vẫn là ước tính cho cả kỳ. Cửa sổ đóng không làm mất lịch sử. Khởi động bù sau cửa sổ chỉ phục vụ đối soát.
- Khi tạo đề xuất, xem trước và bắt đầu thực thi, kiểm tra cả phiên bản đã ghim lúc T và diễn biến từ T. Nếu đã có bán hàng, thay đổi quota, POS, mapping, tồn hoặc phát sinh sự kiện làm mất căn cứ đầu kỳ, chuyển sang “Chỉ tham khảo” đến kỳ sau. So sánh lịch sử sự kiện/phiên bản dù số tồn hiện tại đã quay lại giá trị ban đầu. Khi không chứng minh được tính liên tục thì chặn. Tạo snapshot mới lúc 10h không biến dự báo 08h thành nhu cầu còn lại. Quy tắc sau khi bắt đầu thực thi nằm ở T08.
- Dành `POST /forecast/skus` nội bộ cho tổng SKU. Mỗi item có khóa ghép, cutoff, nguồn, phiên bản schema, lịch sử hoặc bộ đặc trưng đã chốt và phiên bản model yêu cầu. Trả ID tương ứng, model thực dùng, phân phối, phân vị, lỗi từng item. Khóa quy ước batch, timeout, retry có giới hạn và kiểm tra sức khỏe. Giữ API dài hạn. Đối chứng listing có thể chạy offline. Python chỉ dự báo. Go ghép kết quả theo ID, kiểm soát quyền và ngân sách.

**Nghiệm thu T04** — cùng đầu vào cho cùng feature và kết quả từ offline đến HTTP. Đảo thứ tự item vẫn ghép đúng ID. Kiểm tra lúc 08h, đúng hạn duyệt, 6/7 và 7/7, chạy bù, model lỗi và khác môi trường. Đơn nhận muộn trước mốc chốt có thể thay đổi nhãn nhưng không thay đổi đầu vào đã lưu. Hủy sau mốc chốt và restart nhiều ngày sau không được đổi nhãn chính thức.

## T05 · Kết nối AI-01 với AI-02 và chọn hành động

### T05.1 · Ngân sách và điều kiện bắt đầu

1. Lấy snapshot mới từ Core. Kiểm tra cùng shop, variant, SKU chuẩn, nguồn balance và cơ sở số lượng ATS. Listing đang tham gia, mapping duy nhất, quota đã xác minh, trạng thái kết nối và quyền connector còn hợp lệ. Không trộn simulator với sàn vận hành. Nếu eBay hoặc listing ngoài phạm vi còn quyền bán ảnh hưởng ngân sách, chặn và giải thích.
2. Lấy ATS từ Core đã trừ giữ hàng và đệm kho. Dùng [PlanningRemaining và OnlineBudget](../../../apps/api/internal/modules/posquota/model.go) cho POS. Với POS riêng ổn định, ngân sách online `B = max(0, ATS − POS_còn_lại)`. POS được cấp 5, đã dùng 2 thì bảo vệ 3. POS dùng chung xử lý theo Core, không trừ hai lần.
3. Gọi `Q = Σ q_i` là quota đang cấp, `H = held_online` và `R = B − Q − H` là phần chưa cấp ngoài H. Yêu cầu Q, H, R và từng quota không âm. Trong Core, `Unallocated = B − Q = H + R`. Tách số liệu khi hiển thị. Chỉ chuyển trong Q. Giữ nguyên B, Q, H, R nếu không có sự kiện kho khác. Ví dụ ATS 12, POS còn 2, B = 10, H = 2, Q = 6 thì Unallocated là 4 và R là 2. Không được phép phân bổ lại cả 10 chiếc.
4. Nếu chỉ có một listing, ngân sách bằng 0, POS đang chuyển trạng thái, còn plan chưa xử lý hoặc snapshot không khớp thì trả lý do tương ứng. Không cấp mới bằng đường chuyển quota. Với SKU lần đầu đăng bán, dùng quy trình cấp ban đầu hiện có, đề xuất chia đều khi chưa có ưu tiên. Ngân sách nhỏ hơn số kênh phải hiển thị rõ kênh có thể nhận 0 và quy tắc phá hòa.

### T05.2 · Tỷ trọng và kiểm tra chất lượng

**Tách ba phép tính.** [allocservice.go](../../../apps/api/internal/modules/ai/allocservice.go) gom theo ngày UTC và mã kênh. Với tổng SKU, bổ sung truy vấn theo ID listing và kỳ chốt 08h, không ghép hai loại lịch sử. Giữ phương án RW nguyên bản để đối chiếu riêng khi đầu vào khác.

1. **Tỷ trọng bán.** Trong 28 kỳ vừa qua, chọn tập ngày có thể so sánh, đủ bằng chứng trên toàn bộ listing. Ngày gần nhất có tuổi 0, ngày xa nhất 27. Không nén tuổi khi thiếu ngày. Tính `s_i = 0.5 + Σ(units_i,d × 2^(−age_d/7))` và `w_i = s_i / Σ s_j`. Dùng số thực trước làm tròn và trước điều chỉnh sức khỏe. Báo số ngày thực dùng. Mốc nghiên cứu ban đầu cần ít nhất 7 kỳ chung hợp lệ trong 28 kỳ cho RW, kiểm tra độ nhạy trên validation rồi khóa trước test. Mean7 vẫn cần 7 kỳ gần nhất liên tiếp.
2. **Điều kiện hành động.** Lưu trạng thái kết nối và căn cứ theo từng tài khoản. Đối chiếu trường hợp sức khỏe trong repo gom theo mã kênh. Nếu không quy được về đúng tài khoản, không dùng điểm gộp để quyết định. Chặn ghi khi mất quyền hoặc mất bằng chứng, không tăng cho kênh `alarm`. Với `watch`, hiển thị cảnh báo. Trong ca chuẩn giữ giới hạn chuyển chung nếu còn đủ bằng chứng và quyền. Nếu áp trần thấp hơn, ghi cấu hình và dùng nhất quán cho mọi nhánh. Khi tập dự báo không khớp tập tham gia, chặn hoặc dựng lại đúng phạm vi tại kỳ tiếp theo. Không tự dồn nhu cầu sang kênh khác.
3. **Mục tiêu quota RW để đối chứng.** Dùng lại [buildProposal và Apportion](../../../apps/api/internal/modules/ai/allocation.go) cho Q. Nhánh RW hiện hành giảm điểm `watch` một nửa, loại `alarm`, chuẩn hóa, làm tròn trọng số theo thang 1.000 (tối thiểu 1 cho kênh hợp lệ), chia phần dư lớn nhất. Trong đối chứng theo listing, dùng ID listing làm khóa ổn định khi phá hòa. Ví dụ hai kênh có số bán ngang nhau, một kênh watch. Dự báo tổng 12 vẫn phân rã 6 và 6. Mục tiêu quota RW có thể khác. Không dùng trọng số đã điều chỉnh này làm `w_i`.
4. **Ít hoặc thiếu dữ liệu.** Nếu chỉ có số 0 hoặc không có bằng chứng phân biệt ngoài hệ số làm trơn, giữ quota. Nêu số kỳ thiếu, số ngày hết hàng và chính sách Core tiếp tục áp dụng. Không yêu cầu người bán tự đoán tỷ lệ. Nếu lịch sử có giao dịch nhưng lực bán ngang nhau, vẫn có thể xét quota đang lệch. Ví dụ bốn kênh mỗi kênh chỉ có 1 chiếc. Nếu ngày nào cũng có một kênh hết sớm, điều kiện 7/7 có thể không bao giờ đạt. Đây là kết quả về khả năng sử dụng cần báo ở T06, không tự điền 0 hoặc khuyên tăng tồn chỉ để có gợi ý.
5. **Thử nghiệm bổ sung về hết hàng.** Trên cùng chuỗi yêu cầu, so ngày đủ chung với ước lượng theo thời gian thật sự còn hàng. Lấy hợp các khoảng có bằng chứng, cắt tại biên kỳ, bỏ thời gian chưa biết. Gọi `e_i,d` là phần ngày có hàng, `x_i,d` là số bán trong đúng khoảng đó, `a_d = 2^(−age_d/7)`. Thử tốc độ `r_i = (Σ a_d x_i,d + k r₀) / (Σ a_d e_i,d + k)` rồi chuẩn hóa thành tỷ trọng. Dùng tốc độ chung r₀ từ quá khứ quan sát được, k là số ngày giả định để làm trơn. Chọn k và thời lượng tối thiểu trên validation. Thiếu mẫu, tổng tốc độ bằng 0 hoặc khoảng quá ngắn thì không đưa gợi ý. Một chiếc bán sau 30 phút không đủ kết luận bán được 48 chiếc/ngày. Chấm sai lệch tỷ trọng so với luồng gốc ẩn trong simulator khi có yêu cầu. Giữ cách hiệu chỉnh ở mức nghiên cứu nếu chưa có bằng chứng.

### T05.3 · Phân rã và tối ưu

Gọi `μ` là dự báo tổng AI-01 cho đúng tập listing và kỳ. Dùng **tỷ trọng bán chưa điều chỉnh sức khỏe** ở T05.2, tính `λ_i = μ × w_i`. Kiểm tra tổng các λ bằng μ trong sai số số thực. Không nhân bản tổng cho từng sàn. Chỉ làm tròn khi ra quyết định quota nguyên.

Trong mô hình cơ sở, giả sử tổng có phân phối Poisson và mỗi lượt được gán cho kênh theo tỷ trọng cố định trong kỳ. Khi đó có thể dùng `D_i ~ Poisson(λ_i)`. Đây là giả định thực nghiệm. Kiểm tra mức phù hợp, nhất là sản phẩm bán thưa và ngày đột biến. Không cộng P90 các kênh để tạo P90 tổng. Với tỷ trọng ước lượng điểm, chưa phản ánh đầy đủ bất định của tỷ trọng.

- Rủi ro thiếu ít nhất một chiếc ở quota q là `P(D_i > q)`. Phân biệt với xác suất chạm hoặc vượt quota `P(D_i ≥ q)` khi q dương. Nếu q = 0, hiển thị “Chưa được cấp quota” và rủi ro bỏ lỡ `P(D_i > 0)`.
- Số chiếc kỳ vọng phục vụ ở kênh i là `U_i(q) = E[min(D_i,q)] = Σ từ k=1 đến q của P(D_i ≥ k)`. Tổng U là tổng các kênh. Tính trước và sau cho **đúng một lần chuyển khả thi**.
- Với mỗi nguồn a, đích b và lượng nguyên n hợp lệ, xét `gain = U_a(q_a−n) + U_b(q_b+n) − U_a(q_a) − U_b(q_b)`. Giới hạn n bởi quota nguồn, mức giữ tối thiểu, trần kênh và chính sách. Chọn gain lớn nhất. Nếu hòa, ưu tiên chuyển ít, sau đó chọn theo thứ tự ID ổn định.
- Đối chiếu bộ tối ưu bằng vét cạn độc lập. Dung sai biên lợi ích từng chiếc 10⁻¹², so hai gain trong 10⁻¹⁰ coi như hòa. Duyệt ID nguồn, đích theo thứ tự tăng. Chỉ đề xuất khi `gain > ngưỡng + 10⁻¹⁰` và không bị chặn. Báo **chiếc kỳ vọng trong cả kỳ**. Đo riêng chi phí API và lượt duyệt.
- Kết quả gồm `transfer`, `keep_current`, thiếu dữ liệu hoặc bị chặn kèm mã lý do. Mỗi đề xuất chỉ một cặp. Sau một lần chuyển thành công, chỉ cho xem kết quả đến kỳ kế. Tải lại, đổi model, đổi ID đề xuất hoặc thử lại sau timeout không tạo quyền chuyển lần hai.

**Ca số bắt buộc để chứng minh vai trò AI-01.** Trong fixture có bốn kênh theo thứ tự Shopify, WooCommerce, Lazada, Tiki, giữ quota 3/3/3/3 và tỷ trọng 50/10/30/10%. Giới hạn thử nghiệm tối đa 2 chiếc/lần, giữ ít nhất 1 chiếc tại nguồn, ngưỡng 0,25 chiếc kỳ vọng. Tỷ trọng đã đặt để kiểm tra phép tính, không phải lịch sử sàn thật.

| Tổng dự báo | Hành vi cần kiểm tra |
|---:|---|
| 4 | Lợi ích tốt nhất xấp xỉ 0,135 chiếc. Giữ nguyên vì dưới ngưỡng |
| 12 | Nhu cầu kỳ vọng 6 / 1,2 / 3,6 / 1,2. Chuyển 2 từ một trong hai kênh 10% sang Shopify theo quy tắc hòa. Gain xấp xỉ 1,106 chiếc. Tổng vẫn bằng 12 |

**Nghiệm thu T05** — đối chiếu thuật toán tối ưu với vét cạn độc lập cho 2–4 kênh, ngân sách 0–19, nguồn bị giới hạn, hai kênh hòa, ngưỡng bằng gain và trường hợp nên giữ nguyên. Xác minh thay đổi μ ở ca trên làm thay đổi hành động. Kiểm tra riêng ca cùng hành động dù μ thay đổi để tránh ép hệ thống luôn chuyển.

## T06 · Thực nghiệm đối chứng và quyết định phương án

**Khóa giao thức trước test.** Lưu phiên bản code, nguồn, cohort, ngày, seed, phép so sánh chính, cách tổng hợp, tham số, giới hạn, lịch nhập, thời gian duyệt, chi phí, ngưỡng và quy tắc kết luận. Phân tích sau khi xem test phải ghi là bổ sung. Xây phép so sánh ghép cặp theo T06.3 và kiểm tra RW với Go. Không đặt lại quota mỗi ngày hoặc cập nhật lịch sử bằng toàn bộ lượng yêu cầu trong mô phỏng khép kín.

### T06.1 · Ma trận chiến lược

| Mã | Phương án | Câu hỏi được kiểm tra |
|---|---|---|
| A | Khởi tạo đều, thêm hàng theo chính sách đều đã khóa, không điều chuyển | Kết quả khi không phát sinh lượt duyệt |
| B | Khởi tạo và nhập thêm theo tỷ lệ cố định từ 28 ngày trước kỳ thử, làm trơn +0,5 mỗi kênh, không điều chuyển | Mốc chính sách tĩnh. Nếu không có lịch sử, dùng chia đều và ghi nhận |
| C | Mục tiêu RW với bộ chọn một cặp mô tả dưới bảng | Mốc RW đã giới hạn quyền hành động |
| D | C và chỉ đề xuất khi lượng chuyển từ 2 chiếc trở lên | Đối chứng nghiệp vụ chính, không cần AI-01 |
| E | Giữ cặp và số lượng của C, chỉ chuyển nếu gain tính bằng Mean7 × RW vượt ngưỡng | C → E đo giá trị lọc bằng dự báo |
| F | Mean7 tổng × RW, tối ưu trực tiếp cặp và lượng chuyển, cùng ngưỡng E | E → F đo giá trị chọn hành động. F so D là so sánh chính |
| G | Poisson Regression tổng × RW, cùng bộ tối ưu và ngưỡng F | F → G đo đóng góp của ML |
| H | Giữ trung bình tổng 28 ngày trước kỳ thử cho từng SKU, dùng RW cập nhật, cùng bộ tối ưu và ngưỡng F | H → F/G đo giá trị cập nhật tổng mỗi ngày |
| I | Mean7 theo từng listing, phân phối Poisson, cùng bộ tối ưu, giới hạn và ngưỡng F | I → F kiểm tra giá trị dự báo tổng rồi phân rã so với dự báo từng listing |

**Quy tắc so sánh**

- C, D và E dùng cùng vector mục tiêu RW `t` của T05.2. Chỉ xét chuyển từ nơi `q_a > t_a` đến nơi `q_b < t_b`. Lượng nguyên n không vượt phần dư, phần thiếu hoặc giới hạn chung. Chọn cặp và n làm giảm nhiều nhất `Σ abs(q_i − t_i)`. Hòa thì chọn n nhỏ hơn, sau đó ID nguồn và đích tăng dần. Không có cải thiện thì giữ. D và E chỉ lọc kết quả C, không chọn lại.
- C–I khởi tạo giống A, dùng chung chính sách Core cho phần nhập thêm. Giữ nguyên tập hành động khả thi trước khi lọc, quyền duyệt, giới hạn tồn và chi phí. Lưu phiên bản đã chuẩn hóa của từng nhánh. Nhánh I dùng trực tiếp kỳ vọng Mean7 của từng listing làm tham số Poisson của listing đó. Kiểm chứng I trên fixture tính tay và giữ cùng giới hạn với F.
- I làm trơn +0,5 cho mỗi listing, F làm trơn một lần cho tổng. Với bốn listing đủ dữ liệu, chênh tổng riêng do làm trơn là `(4−1) × 0,5 / 7 ≈ 0,214` chiếc/ngày. Chạy thêm phép thử chia đều tổng phần làm trơn 0,5 cho các listing để tách ảnh hưởng này, giữ I nguyên bản làm mốc.
- **Cùng trạng thái** — đóng băng lịch sử, tồn và thông tin hợp lệ của từng ngày trên đường đi của D, chấm C–I trên cùng đầu vào. A/B là chính sách cấp hàng, đánh giá riêng trong mô phỏng khép kín. Đánh giá hành động bằng nhu cầu phát lại sau khi lưu quyết định, báo tỷ lệ đủ điều kiện chung. Khi E và F cùng mô hình, ngưỡng và tập hành động trước khi lọc, `gain_F ≥ gain_E` nếu E có cặp. E vượt ngưỡng thì F cũng vượt. Kiểm tra tính chất này kèm dung sai. So E với F bằng số chiếc phục vụ và thay đổi cặp. Giảm lượt duyệt giữa hai nhánh này chỉ có thể phát sinh qua trạng thái khác đi trong nhiều kỳ.
- **Mô phỏng khép kín** — mỗi nhánh tự cập nhật tồn và lịch sử quan sát. Chấm toàn bộ ngày, kể cả khi chỉ một nhánh đủ dữ liệu. Báo riêng hành động giữ nguyên do thiếu bằng chứng. Không lọc hậu nghiệm chỉ giữ ngày cả hai còn hàng. Thêm F/G với ngưỡng 0 để đo ảnh hưởng của ngưỡng.
- **Chọn ngưỡng** — dùng lưới chung 0 / 0,05 / 0,10 / 0,25 / 0,50 chiếc kỳ vọng. Dùng đúng kịch bản chính của T06.3 trên validation, chọn cho F ngưỡng có ít lượt cần xem nhất trong số phương án an toàn, có hành động thực hiện được và tỷ lệ đáp ứng giảm tối đa 0,5 điểm phần trăm so với D. Hòa thì ưu tiên đáp ứng cao hơn, sau đó ngưỡng nhỏ hơn. Khóa cùng ngưỡng cho E–I. Nếu không có ứng viên đủ điều kiện thì báo chưa chọn được, dùng ngưỡng 0 để chẩn đoán, không kết luận thắng. 0,25 trong T05 chỉ là fixture.

### T06.2 · Chạy mô phỏng khép kín

1. **Tạo luồng yêu cầu.** Trên M5 lấy số bán gốc của bốn cửa hàng làm lượng yêu cầu phát lại. Chính nguồn này có thể bị giới hạn tồn. Không coi đó là toàn bộ nhu cầu tiềm ẩn. Gán thời điểm mua giả lập, chỉ cho bộ phát lại và bộ chấm điểm đọc luồng đầy đủ. Giữ chuỗi gốc cho phép so sánh chính.
2. **Khởi động.** Với từng lần validation/test, dùng 28 ngày ngay trước ngày đầu làm lịch sử chung, giả định ghi nhận đầy đủ trong đoạn này. Bắt đầu kiểm soát tồn và ghi nhận hết hàng từ ngày đầu đánh giá, không nạp lại lịch sử gốc giữa chừng. Thử riêng ca shop mới không lịch sử và ca chạy đệm 28 ngày có quota để đo độ nhạy. Khi thiếu đầu vào, C/D cần điều kiện RW, E/F/G cần thêm dự báo hợp lệ, H cần tổng cố định và RW, I cần Mean7 từng listing. Giữ nguyên nếu thiếu. Gắn nhãn ngày hết quota theo chính tồn của mỗi nhánh. Cho phép mô phỏng biết liên tục khi nào còn hàng trong ca chính, thử riêng quan sát rời rạc có khoảng trống theo T02.3. Trong phép thử G không ghi kết quả dự phòng thành ML. Báo riêng chính sách có dự phòng của ứng dụng.
3. **Ngân sách và nhập hàng.** Khởi tạo Q bằng 4, 8, 16 sau khi bảo vệ POS và hàng giữ. Mỗi chuỗi chỉ khởi tạo một lần. Dùng cùng ngày và cùng lượng nhập tuyệt đối đã khóa cho mọi nhánh. Cấu hình nghiên cứu chuẩn nhập trước lúc chốt mỗi hai ngày từ ngày thứ ba, lượng mỗi đợt bằng hai lần số bán trung bình ngày của SKU trên 28 ngày trước kỳ thử, làm tròn nửa lên, ít nhất 1. Dùng [calculateCoreSyncTargets](../../../apps/api/internal/modules/syncing/allocation_core_sync.go) làm mốc cho phần tăng thêm, giữ quota còn dư, không tự chia lại toàn bộ. Báo tồn thực tế từng ngày kể cả khi vượt 19, tách nhóm theo tồn đầu kỳ. Kiểm tra `tồn cuối = tồn đầu + nhập − số chiếc phục vụ ± điều chỉnh có chứng từ`. Chuyển nội bộ không làm đổi tổng. Thử phụ nhập bù đến mức ban đầu mỗi hai ngày và công bố lượng nhập khác nhau giữa các nhánh.
4. **Quyết định.** Mỗi SKU chốt một lần/ngày. Cấu hình nghiên cứu chuẩn chuyển tối đa 2 chiếc, để lại ít nhất 1 tại nguồn. Áp dụng cùng giới hạn cho C–I, không mã hóa cứng vào sản phẩm. Thử thêm mức khởi tạo 1/3/19, ca cho phép giảm nguồn về 0, kho thấp hơn số kênh và POS đổi. Ghi ngày không có cặp khả thi do giới hạn để phân biệt với thiếu lịch sử.
5. **Phát lại theo thời gian.** Ca chính duyệt ngay trong simulator, phân bố thời điểm mua đều, mỗi yêu cầu một chiếc. Trừ đúng một lần khi bán, chuyển phần còn lại sang kỳ sau. Chỉ đưa số bán đã phục vụ và khoảng thời gian quan sát được vào lịch sử mỗi nhánh. Ẩn số bị từ chối và thời điểm tương lai. Thử riêng duyệt trễ 15/45 phút trong cửa sổ chuẩn và 2/6 giờ ngoài cửa sổ, ca đơn tới trước khi tạo đề xuất, giờ cao điểm, đơn nhiều chiếc cần giao đủ (gộp từ các chiếc cùng SKU, ngày và kênh, giữ nguyên tổng), đổi kênh mạnh và connector chậm. Với W = 60 phút, duyệt trễ 2/6 giờ đo tỷ lệ hết hạn, không mô phỏng chuyển thành công trái quy tắc. Ghi riêng nguyên nhân bị chặn. Không suy ra hành vi duyệt thật từ giả định duyệt tự động.
6. **Tái lập.** Khóa trước danh sách seed, dùng ít nhất 4 seed thời điểm cho M5 và 20 seed cho demo H&M. Sinh sự kiện độc lập với quyết định để mỗi nhánh nhận cùng chuỗi kể cả sau khi trạng thái khác nhau. Lưu hash luồng, kết quả từng SKU/kỳ/nhánh và ví dụ thắng, hòa, thua nếu có. Các seed không phải các shop độc lập.
7. **Demo H&M.** Với tổng đã quan sát cho từng SKU/ngày, dùng Multinomial chia từng chiếc cho bốn luồng giả lập, bảo toàn tổng. Dùng các ca đều, lệch, đổi kênh, bán thưa. Giữ kín tỷ lệ sinh với thuật toán, không lấy chính tỷ lệ RW làm quy luật sinh. Tách kết quả này khỏi bảng kiểm chứng M5.

### T06.3 · Chỉ số, độ tin cậy và quyết định

| Chỉ số | Quy ước báo cáo |
|---|---|
| Tỷ lệ đáp ứng | Tổng số chiếc phục vụ / tổng số chiếc yêu cầu. Mẫu số bằng 0 thì để trống. Báo chênh lệch bằng điểm phần trăm |
| Thiếu cục bộ | Số SKU–ngày và số chiếc bị từ chối khi kênh hết quota nhưng kênh khác còn quyền bán tại thời điểm yêu cầu. Tách ca đơn nhiều chiếc phải giao đủ nhưng thiếu cục bộ khỏi ca không đủ tổng lượng cấp |
| Thiếu toàn kho và phần chưa cấp | Phân biệt hết hàng vật lý, hết ngân sách online sau bảo vệ POS, và hết quota đã cấp khi vẫn còn hàng giữ hoặc chưa cấp. Gán một nguyên nhân chính cho mỗi lượng chưa phục vụ, đối chiếu tổng yêu cầu = đã phục vụ + chưa phục vụ |
| Công sức | Một lượt cần xem là một đề xuất chuyển hợp lệ đã đưa vào hàng chờ duyệt, kể cả khi sau đó bị từ chối, hết hạn hay bị chặn. Chỉ đếm một lần cho cùng quyết định, không đếm F5, retry, giữ nguyên hoặc bị chặn trước hàng chờ. Tách số thực sự mở, duyệt, từ chối, chuyển thành công, số chiếc và lượt trên 100 SKU–ngày. Chỉ kết luận tiết kiệm thời gian khi có đo |
| An toàn | Số lần vượt ngân sách, ảnh hưởng POS/hàng giữ, quota âm, ghi lặp, dùng bản cũ hoặc tăng trước khi xác minh giảm. Số đơn vị bán vượt tồn vật lý theo log mô phỏng |
| Chi phí đồng bộ | Số lần đọc/ghi, retry, lỗi, độ trễ duyệt và thời gian đến xác minh. Ghi từ adapter/simulator có log và báo rõ môi trường, nếu thiếu ghi “chưa đo” |
| Tính khả dụng | Trên toàn bộ SKU–ngày tại các mức 1/3/4/8/16/19, báo tỷ lệ đủ 7/7, có dự báo, đủ căn cứ RW, có cặp khả thi, vào hàng chờ và thực hiện được. Tách hết hàng, thiếu quan sát, lỗi, dự phòng và số ngày bị khóa liên tiếp. Báo cả theo mức ban đầu và theo tồn thực quan sát |
| Độ ổn định | Theo sức bán, nhóm sản phẩm, tồn, kịch bản, độ trễ, trước/sau đổi kênh. Kiểm tra nhịp thu thập trên nhiều listing cùng kênh có giữ được bằng chứng tối đa 2 giờ không |

**Phép thử chính và khoảng tin cậy**

- So F với D trong mô phỏng khép kín M5 gốc, giai đoạn 56 ngày đã khóa, duyệt ngay, các mức khởi tạo 4/8/16, lịch nhập cố định và seed ghép cặp như trên. Mỗi SKU có đủ cùng số mức và seed, cộng tử và mẫu trên toàn bộ lượt phát lại rồi mới tính tỷ lệ, tránh lấy trung bình các tỷ lệ ngày. Báo riêng từng mức. Các nhánh khác, độ trễ, kịch bản biến đổi và nhóm nhỏ dùng giải thích, không chọn ô đẹp nhất thay kết luận chính.
- Gọi `Δ = 100 × (fill_F − fill_D)` theo điểm phần trăm. Gọi `R_D, R_F` là lượt cần xem trên 100 SKU–ngày. Báo `R_D − R_F` và `1 − R_F/R_D` nếu mẫu số dương. Với mỗi lần bootstrap ghép cặp, lấy lại cụm item trong từng tầng ngành hàng và sức bán, giữ nguyên toàn bộ ngày, seed, mức tồn và cả hai nhánh rồi tính lại từ số đếm. Với H&M dùng cụm sản phẩm. Khóa seed tái lấy mẫu, dùng 2.000 lần, báo phân vị 2,5% và 97,5%, cỡ mẫu, số thắng/hòa/thua. Báo tỷ lệ mẫu lặp có mẫu số 0. Nếu tỷ lệ giảm không ước lượng ổn định thì không dùng nó để tuyên bố đạt.
- Khoảng này có điều kiện trên giai đoạn đã chọn. Kiểm tra độ nhạy bằng cách lần lượt bỏ một khối 7 ngày chung cho mọi SKU khi tổng hợp kết quả đã chạy, giữ trạng thái mô phỏng liên tục. Nêu ảnh hưởng của cú sốc chung theo ngày và số khối ít. Không suy rộng sang mùa khác chỉ từ 56 ngày.

**Quy tắc kết luận đã chọn cho đồ án**

1. Bắt buộc 0 vi phạm an toàn trong các ca đã chạy. Một vi phạm thì dừng đề nghị áp dụng và truy vết. Báo riêng lỗi connector, không suy ra rủi ro bằng 0 ngoài phạm vi kiểm thử.
2. Mục tiêu chính là giảm công sức trong khi giữ tỷ lệ đáp ứng. Biên −0,5 điểm phần trăm tương ứng khoảng 5 chiếc trên 1.000 chiếc yêu cầu. Mức giảm lượt cần xem kỳ vọng là 30%. Đây là đánh đổi nghiên cứu, cần ghi lý do và khóa trước test. Báo độ nhạy với biên 0 và −1 điểm phần trăm. Không đổi biên sau test.
3. Để kết luận đạt, cần cận dưới 95% của Δ ≥ −0,5 và cận dưới 95% của `0,70 × R_D − R_F` ≥ 0, với D có lượt cần xem và đủ dữ liệu. Đại lượng thứ hai kiểm tra mục tiêu giảm 30% mà không chia cho số lượt rất nhỏ. Nếu cận trên một trong hai thấp hơn mức yêu cầu thì báo không đạt mục tiêu đó. Còn lại báo **chưa đủ bằng chứng**. Kiểm tra thêm trên cùng trạng thái của D bằng cách chỉ so các lần cả hai có đủ đầu vào. Nếu F không thể hoạt động hoặc chỉ giảm lượt do thiếu dữ liệu, ghi “chưa đủ bằng chứng tiết kiệm công sức”. Báo riêng số lượt bị bỏ qua vì thiếu quan sát.
4. Báo phụ nếu phục vụ được nhiều hơn mà số lượt không tăng, kèm khoảng tin cậy cho cả hai. Đánh giá G so F riêng. Khi ML chỉ cải thiện dự báo, giữ ML ở chế độ so sánh. Nếu D đạt hiệu quả tương đương với ít công hơn thì ưu tiên quy tắc đơn giản. Giữ cấu hình Core hiện hữu khi chưa đủ căn cứ. Kết quả thăm dò hoặc M5 không tự cấp quyền ghi sàn cho bất kỳ model nào.

**Nghiệm thu T06** — tái tạo được một quyết định theo SKU và ngày, bảng A–I cho hai kiểu đánh giá, thống kê khả dụng và kết luận theo tiêu chí đã khóa. Thay dữ liệu tương lai không làm đổi quyết định cũ. Tách sai số dự báo trên lịch sử đã bị giới hạn trong mô phỏng với kết quả trên lịch sử gốc. Nộp báo cáo trước khi đề nghị thay đổi chính sách mặc định.

## T07 · Hợp đồng backend, dữ liệu và phân quyền

**Phạm vi quyền.** [Principal](../../../apps/api/internal/modules/auth/model.go) thể hiện người dùng, vai trò và phiên. Cần bổ sung kiểm tra các listing cùng shop, cùng nguồn tồn và kiểm tra riêng quyền của người dùng đối với shop đó. Phiên bản đầu dùng một shop Core đã cấu hình và xác minh phía server. Lọc, đối chiếu shop đó ở mọi truy vấn, thao tác và đối tượng liên kết, bao gồm cả khi client truyền ID trực tiếp. Sai phạm vi hoặc không xác định được thì từ chối. Nếu triển khai nhiều shop độc lập, Core phải cung cấp quan hệ người dùng–shop và cấu hình theo shop trước khi mở tính năng đổi shop.

Go chịu trách nhiệm kiểm tra quyền, dữ liệu và audit. Frontend hiển thị theo giá trị server trả. Bảng dưới là hợp đồng đích. Đối chiếu [router.go](../../../apps/api/internal/transport/router.go) trước khi bổ sung route. Giữ nguyên `GET /api/v1/ai/recommendations` cho hợp đồng cũ, không gọi dự báo tuần rồi truyền `horizon_days=1` để thay thế.

| Thao tác | Điểm tích hợp | Yêu cầu |
|---|---|---|
| Đọc tổng dự báo (mới) | `GET /api/v1/ai/sku-forecasts` và `GET /api/v1/ai/sku-forecasts/{id}` | Đọc danh sách có phân trang/lọc và chi tiết đã lưu, lịch sử theo variant/kỳ, nguồn và trạng thái dữ liệu. Không tính lại khi mở màn hình |
| Tạo đề xuất (mở rộng) | `POST /api/v1/ai/allocation/proposals` | Với chiến lược tổng mới, bắt buộc variant, chiến lược và forecast ID. Server kiểm tra quyền, nguồn, chế độ, kỳ, phiên bản, mapping và snapshot. Lưu audit kể cả khi giữ nguyên. Chưa ghi sàn |
| Lịch sử (mới) | `GET /api/v1/ai/allocation/proposals` và `GET /api/v1/ai/allocation/proposals/{id}` | Lọc theo variant/kỳ, phân trang. Trả bản đã lưu, trạng thái đề xuất, lý do, hành động được phép và plan ID nếu đã có. Bản đóng/hết hạn chỉ đọc |
| Xem trước | `POST /api/v1/inventory/allocations/preview` | Truyền variant và proposal ID. Dùng lại plan đã ghim khi có. Lần đầu đọc trạng thái thật, trả chênh lệch. Không tin quota, quyền, trọng số hoặc xác nhận từ client |
| Phê duyệt | `POST /api/v1/inventory/allocations/{planId}/execute` | Chỉ admin, kiểm tra trước khi xếp hàng. Gửi lặp trả trạng thái hiện hữu. Tiếp nhận thành công chưa có nghĩa đã hoàn tất |
| Theo dõi | `GET /api/v1/inventory/allocations/{planId}` | Trả từng bước, lần đọc lại, lỗi, khả năng phục hồi, lịch sử và trạng thái cuối |
| Từ chối (mới) | `POST /api/v1/ai/allocation/proposals/{id}/reject` | Chỉ admin, ghi người, giờ và lý do. Chỉ trước khi bắt đầu thực thi. Đóng giao diện đơn thuần chỉ rời màn hình |

**Hợp đồng chuyển và vòng đời**

- Bổ sung hợp đồng chuyển một cặp (`ListingAdvice.Transfer` hoặc tương đương) để Core tra cứu qua proposal ID rồi gọi [preview theo adjustment kiểu transfer](../../../apps/api/internal/modules/syncing/allocation_plan.go) với đủ danh sách tham gia nhưng chỉ điều chỉnh hai listing và lượng đã ghim. Core hiện tính phần giữ từ ngân sách trừ tổng đã cấp khi điều chuyển. Với đường AI, cần giữ riêng H và R như T05.1. Cấm truyền `weights` để chia lại ngân sách, sửa POS, thêm/bớt listing, cấp mới hoặc đổi chính sách Core qua đường này. Xác minh Q, H, R và các listing ngoài cặp bất biến.
- Trả riêng trạng thái đề xuất (giữ, bị chặn, chờ duyệt, đã từ chối, hết hạn, đã bắt đầu) và trạng thái plan (xem trước, thực thi, tạm dừng/đối soát, hoàn tất…). Ánh xạ vào trạng thái có thật trong Core. Tránh dùng một cờ thành công cho cả hai. Mọi thao tác ghi yêu cầu xác thực, kiểm tra vai trò và CSRF. Lấy người tạo, người duyệt/từ chối từ phiên tương ứng.
- Dùng khóa của Core theo nguồn và variant. Khi nhận lệnh bắt đầu, kiểm tra và chuyển trạng thái nguyên tử, đối chiếu snapshot, thời hạn, hạn mức mỗi kỳ, các plan chưa giải quyết và lệnh từ chối cạnh tranh. Với cùng plan trả đúng tiến độ khi gửi lại. Hai plan khác nhau cùng snapshot chỉ được một plan bắt đầu. Nếu kế hoạch trước còn dở, trả xung đột kèm liên kết đọc có kiểm quyền. Cấm để đề xuất AI mới tự thay thế kế hoạch đang chuyển dở, kể cả khi revision mới hơn. Không khóa cản trở việc ghi nhận đơn bán.

**Dữ liệu tối thiểu phải truy xuất được** (dùng trường tương đương hiện có trước khi thêm mới)

- Dự báo gồm ID, shop/variant/SKU, phạm vi tổng, nguồn dữ liệu và bằng chứng train, chế độ, cutoff, hạn, thời gian tạo, version/feature schema, mean, P10/P50/P90, phân phối, số kỳ hợp lệ/thiếu/hết hàng, lý do fallback và nhãn thực tế khi sẵn sàng.
- Đề xuất gồm ID, forecast tổng đã ghim, phiên bản cách chia, listing và mapping, tỷ trọng bán, trạng thái connector, λ, rủi ro trước/sau, ATS, POS còn lại, Q, H, R, quota từng bên, cặp chuyển, gain, ngưỡng, lý do, cửa sổ duyệt, khóa snapshot tại T và lúc tạo. Lưu riêng dấu vết nguồn từ chối hoặc chặn.
- Kế hoạch gồm ID liên kết, người tạo, người duyệt, mốc thời gian, nguồn và đích, phiên bản tồn, hành động yêu cầu, số lượng đã xác minh, trạng thái từng bước và lỗi. Lưu mã tham chiếu giao dịch cần thiết, tránh ghi token hoặc thông tin khách hàng.
- Mở rộng [OpenAPI](../../../apps/api/internal/transport/openapi.json) cả mô tả môi trường và kiểu dữ liệu, sinh lại [TypeScript](../../../apps/seller/src/api/generated/openapi.ts), rà [kiểu AI viết tay](../../../apps/seller/src/api/ai.ts), [client Kho](../../../apps/seller/src/api/allocations.ts) và trường nullable. Khi thêm strategy/version, rà validator, settings, truy vấn lọc strategy, snapshot, đọc đề xuất và kiểm lại quyền khi thực thi, worker, audit và UI. Bản cũ thiếu trường phải được đọc đúng ngữ nghĩa cũ.

**Nghiệm thu T07** — staff được đọc, tạo đề xuất và xem trước. Admin được duyệt, từ chối và đổi chính sách qua đúng chức năng. Kiểm tra API trực tiếp với staff, thiếu CSRF, sai shop, sửa payload, đổi ID variant, liên kết chéo ID, hai yêu cầu cùng plan, hai plan cạnh tranh, từ chối đồng thời với duyệt và mở lại sau F5. Đảm bảo chỉ một quyết định hợp lệ và audit phân biệt chính xác người tạo với người duyệt.

## T08 · Tích hợp Shopify, WooCommerce, Lazada và Tiki

Kiểm tra capability và cấu hình từng shop tại thời điểm chạy. Các môi trường sau là cấu hình đang được mô tả trong repo. Đọc adapter và đối chiếu hợp đồng API của phiên bản thực dùng trước khi kiểm thử trên tài khoản.

| Kênh | Kiểm tra đầu vào và ghi tồn | Xác minh và ca cần chặn |
|---|---|---|
| [Shopify](../../../apps/api/internal/modules/shopify/adapter.go) · sandbox | Đúng variant → inventory item → location, theo dõi tồn và đủ scope. So khớp giá trị trước ghi, giữ khóa idempotency cho cùng thao tác | Đọc đúng location. Thử sai location, untracked, đổi tồn giữa đọc và ghi, gửi lại cùng khóa, mất quyền |
| [WooCommerce](../../../apps/api/internal/modules/woocommerce/inventory.go) · development | Phân biệt sản phẩm đơn, variation, parent và nơi quản lý `manage_stock`. Kiểm tra mapping, baseline và đơn đang nhập | Thử phát sinh đơn giữa GET và PUT, variation dùng tồn parent, read-only và lượng không xác định. Không sửa nhầm parent. Nếu không thể bảo đảm phạm vi riêng, chặn và đối soát |
| [Lazada](../../../apps/api/internal/modules/lazada/inventory.go) · production theo cấu hình hiện có | Đúng item, SKU, seller SKU, sellable và baseline. Luồng AI yêu cầu đồng bộ đơn thành công trong giới hạn của adapter (hiện 20 phút), không lỗi và không còn đơn liên quan chờ xử lý trước khi tăng. Không dùng ngoại lệ xác nhận thủ công để bỏ qua kiểm tra độ mới | Thử timeout sau khi delta đã áp dụng, poll cũ, đơn tới muộn. Đọc lại sellable và đối soát lệnh, không cộng/trừ delta lần hai khi kết quả chưa rõ |
| [Tiki](../../../apps/api/internal/modules/tiki/inventory_delivery.go) · production theo cấu hình hiện có | Kiểm tra seller SKU, trạng thái bán, một kho được hỗ trợ, thế hệ kết nối, quyền và hàng đợi | Đọc đúng seller stock tại kho. Thử intent `sending/unknown`, xử lý bất đồng bộ, đổi generation và nhiều kho. Đợi đối soát khi chưa xác định kết quả |

**Trình tự bắt buộc cho cặp nguồn → đích**

1. Tạo đề xuất và xem trước theo T07. So lại ATS, POS, phần giữ, phần chưa cấp, listing, mapping, nguồn, quota, quyền ghi và hạn. Dùng đúng môi trường riêng của từng connector. Chặn trộn simulator với vận hành.
2. Admin duyệt đúng cặp, số lượng và thời hạn. Trước khi bắt đầu, xác minh lại tính hợp lệ kể từ cutoff như T04. Lưu quyết định, phiên bản và bước dự kiến trước khi tác động bên ngoài. Tách kiểm tra lúc bắt đầu và lúc phục hồi theo bảng dưới.
3. Ghi giảm nguồn, lưu bằng chứng thao tác, đọc xác minh đúng listing. Đối chiếu mã lệnh, kết quả adapter, phiên bản, đơn đang nhận, mốc đồng bộ và ngân sách mới. Số đọc khớp mục tiêu là điều kiện cần. Khi chưa phân biệt được giảm do khách mua với giảm do thu hồi quota, giữ trạng thái cần đối soát và **không tăng đích**.
4. Ngay trước tăng đích kiểm lại nguồn đã thu hồi an toàn, phiên bản kho, POS, quyền, đơn mới và trạng thái đích. Chỉ tăng đúng lượng đã được chứng minh và đã duyệt. Sai lượng thì dừng, không tự sửa kế hoạch. Đọc lại hai bên và kiểm tra ngân sách trước khi báo hoàn tất. Nếu lệnh đã gửi nhưng kết quả chưa rõ, đối soát trước khi thử lại. Không tự ghi bù nguồn hoặc cộng đích lần hai.
5. Lưu dấu vết mỗi bước, ID lệnh, thời điểm, kết quả đọc, số lần thử, lý do chặn và người duyệt. Sau restart, khôi phục từ bước đã lưu. Lỗi đọc trạng thái trên UI không gửi lại lệnh chuyển. Connector không cung cấp đủ bằng chứng cho ca mơ hồ phải dừng an toàn và nêu rõ giới hạn xác minh.

**Quy tắc khi có biến động** — đối chiếu [orchestrator](../../../apps/api/internal/modules/syncing/allocation_orchestrator.go) và bổ sung ca đổi phiên bản model giữa lúc kế hoạch đang chạy. Tách điều kiện bắt đầu khỏi điều kiện an toàn cần giữ trong suốt quá trình.

| Biến động | Trước khi bắt đầu | Đã bắt đầu, chưa xác minh giảm | Đã xác minh giảm |
|---|---|---|---|
| Model đổi, rollback hoặc hết cửa sổ duyệt | Chặn bản cũ. Chỉ tạo lại nếu còn hợp lệ theo T04 | Giữ phiên bản đã duyệt. Tiếp tục nếu các điều kiện an toàn còn đúng | Dùng kế hoạch đã ghim, hoàn tất an toàn hoặc đối soát. Không tính cặp mới |
| Đơn, ATS, POS hoặc quota đổi ngoài kế hoạch | Chặn và báo thay đổi | Dừng ghi mới, đối chiếu giao dịch đang chờ | Chặn tăng nếu căn cứ không còn đúng. Giữ bằng chứng phần đã giảm |
| Mapping đổi, mất quyền hoặc mất khả năng xác minh | Chặn | Tạm dừng, không ghi tiếp | Đối soát, không tự hoàn tác |
| Đề xuất khác tranh cùng nguồn và SKU | Chỉ một quyết định hợp lệ | Từ chối kế hoạch cạnh tranh | Chặn tới khi kế hoạch cũ có kết quả rõ và kiểm tra hạn mức kỳ |

**Ca bắt buộc về đơn tới muộn.** Dự kiến chuyển 2 từ WooCommerce sang Shopify, cả hai đang có 3. Sau kiểm tra đầu vào, khách mua 2 trên WooCommerce nhưng webhook chưa tới. Đọc nguồn thấy 1 khớp mục tiêu trước khi có bằng chứng ghi giảm. Nếu tăng Shopify lên 5 thì tổng quyền bán là 6 trong khi chỉ còn 4 chiếc. Phải dừng ở 1/3 và đối soát. Thử cả trường hợp đối lập khi lệnh giảm đã áp dụng nhưng phản hồi bị mất. Không giảm lần hai. Đây là tình huống cần kiểm chứng từ nhánh `before.Quantity == step.target`, chưa phải kết quả đã tái hiện trên sàn.

**Ma trận nghiệm thu T08.** Sáu cặp Shopify–WooCommerce, Shopify–Lazada, Shopify–Tiki, WooCommerce–Lazada, WooCommerce–Tiki, Lazada–Tiki. Chạy cả hai chiều qua adapter với HTTP kiểm soát. Mỗi hướng truy vết từ forecast → proposal → preview → admin → giảm → xác minh → tăng → đọc cuối, gồm ca thành công và ca dừng trước tăng khi chưa đủ bằng chứng. Ghi số lần ghi từng listing. Viết riêng kiểm thử phạm vi đề xuất và kiểm thử thực thi liên kênh. Tạo được đề xuất chưa đủ nghiệm thu 12 hướng. Thử thêm SKU có 1/2/3/4 kênh, sai shop, sai nguồn, ngắt kết nối và môi trường không phù hợp.

Báo riêng từng tầng **simulator → adapter với HTTP thử → tài khoản sàn**. Với tài khoản thật, chỉ dùng shop/SKU được nhóm cho phép, có quyền tương ứng và admin xác nhận. Lưu bằng chứng trước/sau đã che thông tin nhạy cảm, đối soát và hoàn nguyên mức thử sau demo nếu an toàn. Nếu thiếu điều kiện, ghi rõ kênh, quyền hoặc mapping còn thiếu và đánh dấu “chưa xác minh trên tài khoản”. Không suy rộng từ contract test sang live.

## T09 · UX/UI trên Seller App

Tận dụng tab **Dự báo**, **Chia hàng**, trang chi tiết SKU và màn duyệt trong Kho. Dùng hệ thống màu, chữ, nút, bảng và điều hướng hiện tại. Mỗi màn phải trả lời được đang xem SKU nào, kỳ nào, nguồn nào, đủ bao nhiêu ngày dữ liệu và thao tác kế tiếp có thay đổi tồn không. Bàn giao lượt đầu gồm bốn màn, quyền, trạng thái an toàn và đường đi trọn vẹn trên simulator. Lượt hoàn thiện thêm biểu đồ, bộ lọc, lịch sử, truy cập bằng bàn phím và bằng chứng desktop/mobile trước nghiệm thu T09.

### Màn A · AI → Dự báo

- Mặc định hiển thị **Dự báo 24 giờ** với ngày giờ bắt đầu/kết thúc, múi giờ và cập nhật lần cuối. Khi phát lại H&M, hiển thị **Dự báo ngày kế tiếp · Dữ liệu lịch sử H&M** và ngày lịch cụ thể. Giữ dự báo dài hạn trong lựa chọn riêng, không dùng nó làm đầu vào chia 24 giờ.
- Tìm theo SKU/tên, lọc nhóm, nguồn và trạng thái. Hiện số SKU có dự báo, chưa đủ dữ liệu và có nguy cơ thiếu **trên quota đang cấp**. Cảnh báo này dùng `P(D_tổng > Q)` với ngưỡng được công bố và Q tại lúc chốt. Nếu hiển thị rủi ro thiếu ngân sách online thì tính riêng `P(D_tổng > B)` với B cùng mốc. Không ghép dự báo cả kỳ với tồn còn lại giữa ngày. Không gọi thiếu cục bộ hoặc thiếu quota là hết toàn kho. Không ẩn SKU bán thưa.
- Mỗi dòng có sản phẩm/biến thể, đã bán 7 kỳ, dự kiến bán, P10–P90, tồn online khả dụng, trạng thái và **Xem chi tiết**. Giá trị kỳ vọng có thể lẻ, quota luôn là số chiếc nguyên. Dùng “Chưa đủ dữ liệu” thay vì hiển thị 0 cho giá trị thiếu.
- Hiện shop do server xác định. Không hiển thị bộ chọn nhiều shop độc lập trong phạm vi đầu. Khi đổi ngày, SKU hoặc bộ lọc, bỏ phản hồi cũ đến trễ. Giữ bộ lọc và vị trí cuộn khi quay lại.

### Màn B · Chi tiết dự báo một SKU

Hiển thị tiêu đề sản phẩm, SKU, kỳ và giá trị kỳ vọng trước. Biểu đồ 28 kỳ phân biệt số bán đã ghi nhận, ngày thiếu quan sát, ngày hết quota và phần dự báo. Có bảng số liệu tương đương. **Xem căn cứ** mở phương pháp, nguồn, ngày đủ dữ liệu, khoảng dự báo và lý do chọn dự phòng. Giải thích ngắn P10–P90, tránh gắn nhãn “AI chính xác 80%”.

- Phát lại H&M cho phép chọn ngày trong tập kiểm tra, xem quá khứ → tạo/đọc dự báo đã đóng băng → **Xem số bán đã ghi nhận** → hiện cả hai phương pháp và độ lệch. Dữ liệu ngày đích không được dùng tạo dự báo. Gắn nhãn mô phỏng khi dùng bốn luồng sinh thêm.
- Shop vận hành hiển thị dự báo ngay khi đã chốt. Phần **Kết quả thực tế** ghi “Đang chờ kết thúc kỳ”, sau đó “Đang chờ đối soát” đến khi có nhãn chính thức T+48h. Nếu có số tạm hoặc điều chỉnh sau chốt, hiển thị ở mục riêng kèm thời điểm. Khi hết quota, giải thích vì sao số bán có thể thấp hơn nhu cầu.
- **Xem đề xuất chia hàng** giữ đúng variant, kỳ và forecast ID. Khi người dùng mở sau hạn duyệt hoặc sau biến động trong kỳ, vẫn xem dự báo và lý do chỉ tham khảo. Nếu chỉ có tổng H&M và chưa có phiên mô phỏng thì giải thích vì sao chưa thể chia cho từng sàn. Không mở hành động ghi sàn từ màn phát lại hoặc dự báo shadow.

### Màn C · AI → Chia hàng

Ưu tiên hành động, lý do và hai kênh bị ảnh hưởng. Hiện phương pháp tổng, thời điểm chốt, thời hạn, số kỳ đủ bằng chứng và chính sách đang áp dụng. Bảng ngân sách tách tồn vật lý, ATS, POS còn lại, ngân sách online, hàng giữ, phần chưa cấp ngoài hàng giữ và tổng quota. Tách tỷ trọng nhu cầu khỏi cảnh báo sức khỏe từng kênh.

**Khung desktop minh họa cho ca T05, dữ liệu mô phỏng**

```text
AI / Chia hàng      HM-001 · Mô phỏng       Kỳ 08:00 ngày T → 08:00 ngày T+1

Đề xuất chuyển 2 chiếc từ WooCommerce sang Shopify
Dự kiến phục vụ thêm 1,11 chiếc trong cả kỳ. Chưa thay đổi tồn.
Tổng dự báo 12 chiếc       ATS 16    POS còn 2    Ngân sách online 14
Đã cấp 12                  Giữ online 2           Chưa cấp ngoài phần giữ 0

Kênh             Tỷ trọng    Dự kiến bán    Quota hiện tại    Sau duyệt     Δ
Shopify             50%          6,0                3              5        +2
WooCommerce         10%          1,2                3              1        −2
Lazada              30%          3,6                3              3         0
Tiki                10%          1,2                3              3         0
Tổng               100%         12,0               12             12         0

[Xem căn cứ]                                    [Xem trước điều chuyển]
```

Ví dụ chọn WooCommerce trong hai nguồn hòa. Fixture phải dùng định danh có quy tắc hòa tương ứng. **Xem căn cứ** hiển thị tỷ trọng tính từ bao nhiêu ngày, độ phủ tồn, rủi ro từng kênh trước/sau, tổng kỳ vọng phục vụ, ngưỡng và phương án đang so sánh. Phân biệt rủi ro tính theo mô hình với chênh lệch thật sau kỳ.

| Trạng thái | Nội dung và hành động |
|---|---|
| Đủ điều kiện chuyển | Nêu nguồn, đích, số chiếc, lý do và hạn. Cho **Xem trước** |
| Giữ nguyên | “Chưa có phương án đủ lợi ích để chuyển.” Hiện lợi ích tốt nhất và ngưỡng nếu có. Không tạo kế hoạch rỗng |
| Thiếu lịch sử | “Có 6/7 kỳ đủ dữ liệu.” Nêu kênh, kỳ thiếu và cách kiểm tra. Có thể xem chính sách hiện tại |
| Chưa có kênh thứ hai | Giải thích cần thêm listing chung nguồn tồn và liên kết tới quản lý listing nếu có quyền |
| Bản cũ trước khi duyệt | Hiện khác biệt, khóa xác nhận. Chỉ cho **Tạo lại đề xuất** nếu còn cửa sổ và căn cứ đầu kỳ còn nguyên |
| Đã bán trong kỳ, hết hạn hoặc đã chuyển | “Chỉ tham khảo” kèm lý do và giờ chốt kế tiếp. Không dùng dự báo cả ngày để tính lại trên quota còn lại |
| Đã từ chối | Hiện người, giờ, lý do và liên kết lịch sử. Vô hiệu hóa duyệt ở mọi tab |
| Kênh lỗi hoặc thiếu quyền | Nêu kênh, bước cần khắc phục và đường dẫn xử lý phù hợp. Không cho bỏ qua kiểm tra |
| Có kế hoạch đang xử lý | Điều hướng tới kế hoạch đó để tránh tạo lệnh trùng |

### Màn D · Kho → Xem trước, duyệt và theo dõi

- Hiện tên SKU/biến thể, cặp kênh, quota Core, lần đọc thực tế và giờ đọc, sau duyệt, POS và phần giữ. Làm nổi bật mọi chênh lệch. Ghi rõ bước xem trước chưa ghi lên kênh.
- Staff chỉ xem và chuyển đường dẫn nội bộ cho admin. Admin thấy **Xác nhận chuyển 2 chiếc** khi hợp lệ, **Từ chối** khi còn được phép. Hiện lý do từ chối trong lịch sử. Đóng hộp thoại không mang nghĩa đã từ chối.
- Khi gửi, khóa nút tránh bấm lặp. Hiện **Đang giảm nguồn → Đã xác minh nguồn → Đang tăng đích → Đã xác minh cả hai**. Khi chưa rõ kết quả ghi, hiện **Cần đối soát** kèm bước cuối đã xác minh và số lượng còn chờ làm rõ. Khi mất mạng, cho **Tải lại trạng thái**.
- Giữ plan ID trong đường dẫn sau preview. F5 hoặc mở lại plan dùng GET trạng thái. Nếu chỉ có proposal ID thì đọc chi tiết và dùng plan đã liên kết. Tạo preview khi chưa có và người dùng chủ động yêu cầu. Lấy trạng thái quyết định từ server sau xung đột hoặc khi trở lại tab. Không tạo plan mới hay gửi lại execute khi tải lại.
- Lịch sử theo SKU hiển thị kỳ, chiến lược thực dùng, người tạo/duyệt/từ chối, lượng chuyển, trạng thái từng bước, lần đọc lại và số bán đã chốt nếu có. Mở bản cũ ở chế độ chỉ đọc. Nút quay lại giữ đúng variant, kỳ và strategy của bản đang xem, tránh gắn cố định một chiến lược.

### Màn hình nhỏ và trạng thái dùng chung

```text
HM-001 · Mô phỏng
08:00 ngày T → 08:00 ngày T+1
Chuyển 2 chiếc sang Shopify
Từ WooCommerce · Chưa thay đổi tồn
Shopify         3 → 5   Tăng 2
WooCommerce     3 → 1   Giảm 2
[Xem 2 kênh còn lại]
[Xem ngân sách và căn cứ]
[Xem trước điều chuyển]
```

- Desktop kiểm tra ở 1440×900, mobile ở 390×844. Trên mobile dùng thẻ, giữ cặp thay đổi và tổng luôn đọc được. Nút hành động không che nội dung, bàn phím hoặc thanh điều hướng. Không bắt cuộn ngang để đọc nguồn và đích.
- Có loading, rỗng, lỗi từng phần, mất kết nối, timeout, retry và quyền hạn. Dùng chữ và dấu tăng/giảm bên cạnh màu. Hỗ trợ bàn phím, focus sau khi mở/đóng hộp thoại, tên đọc cho nút, thông báo tiến độ và bảng thay thế biểu đồ.
- Kiểm thử đổi SKU khi request trước chưa xong, quay lại, F5, mở cùng liên kết từ tài khoản khác vai trò và hai tab duyệt cùng lúc.

**Nghiệm thu T09** — ảnh hoặc video của bốn màn ở hai kích thước, gồm đủ ca chuyển, giữ nguyên, thiếu dữ liệu, bị chặn và khôi phục. Người dùng đọc được “tại sao”, “chuyển bao nhiêu” và “đã ghi hay chưa” mà không cần mở log.

## T10 · Kiểm thử cuối, demo và bàn giao

### Ma trận ca bắt buộc

| ID | Thiết lập và thao tác | Kết quả cần xác minh |
|---|---|---|
| QA01 | Một đơn 3 chiếc, webhook trùng, sửa/hủy đến sau cutoff | Đếm 3 một lần tại thời điểm hợp lệ, phát lại quá khứ giữ đúng revision |
| QA02 | Đơn 07:55 nhận 08:05, đơn đúng 08:00, đổi mapping sau cutoff | Không rò thông tin ở T, đúng ranh giới kỳ và mapping |
| QA03 | 7 kỳ đầy đủ bán 0, 6/7 kỳ, mất quan sát, hết quota | Phân biệt số 0 thật, thiếu, censored. Không báo độ tin cậy sai hoặc dùng mẫu thiếu làm nhãn |
| QA04 | Chọn ngày H&M, thay dữ liệu ngày đích và các ngày sau | Dự báo đã chốt bất biến, đối chiếu chỉ mở sau khi dự báo được lưu |
| QA05 | Dịch vụ ML ngừng, trả sai thứ tự, thiếu item, model lỗi | Chỉ fallback đúng SKU đủ điều kiện, nêu rõ phương pháp thực dùng |
| QA06 | Giữ tỷ trọng và quota như T05, đổi tổng 4 → 12 | Giữ nguyên → đề xuất chuyển 2, bảo toàn tổng, kiểm tra gain và rủi ro |
| QA07 | ATS 12, POS còn 2, giữ 2, A2/B6. Thử thêm A2/B4 | Q lần lượt là 8 và 6, Unallocated là 2 và 4, R là 0 và 2. Chỉ được chuyển trong Q. Thử thêm A6/B2 để kiểm tra chiều ngược lại, không ép bộ tối ưu phải chuyển |
| QA08 | Một đến bốn kênh, tồn 0/1/3/4/8/16/19, trường hợp hòa | Không quota âm/vượt ngân sách, phá hòa ổn định, giải thích khi không hành động |
| QA09 | So Python với Go cho RW, tỷ trọng, rủi ro và cặp tối ưu | Cùng đầu vào ra cùng quyết định sau làm tròn. So riêng với vét cạn cho kho nhỏ |
| QA10 | Chạy 12 hướng chuyển giữa bốn connector | Đúng định danh, chỉ hai listing được ghi, giảm và xác minh trước tăng, có đọc cuối |
| QA11 | Sai shop, khác balance, sai kho, eBay còn quota, simulator trộn sàn vận hành | Chặn trước ghi, hiển thị lý do phù hợp |
| QA12 | Staff cố execute, admin bấm hai lần, hai tab gửi song song | Từ chối truy cập trái vai trò, chỉ một chuỗi ghi hợp lệ |
| QA13 | Đơn, POS, model, tồn, quyền hoặc mapping thay đổi sau preview và trước execute | Không khởi chạy bản cũ. Chỉ cho tạo lại nếu đủ điều kiện ở T04 |
| QA14 | Timeout sau giảm nguồn hoặc sau tăng đích, worker restart, lỗi đọc trạng thái | Đọc lại trước khi quyết định tiếp, không ghi hai lần, giữ bước đã thành công |
| QA15 | Kênh hết hàng sớm và kênh khác có thời gian mở bán dài | Đo sai lệch tỷ trọng, không coi thời gian hết quota là bán chậm, nêu giới hạn |
| QA16 | Thay đổi seed, hoán đổi luồng mạnh, thay lượng nhập, trễ duyệt | Có kết quả ghép cặp, độ biến động, số lượt thực thi/chặn và phân tích tình huống thua |
| QA17 | Staff/admin trên desktop/mobile, đổi SKU nhanh, F5, xem lại lịch sử | Không hiển thị sai SKU, không gửi lại lệnh, truy vết đến kết quả đọc lại |
| QA18 | Bật/tắt chiến lược thử nghiệm, đọc dự báo dài hạn và kế hoạch điều chuyển hiện có | Hợp đồng cũ còn dùng được, proposal không hợp lệ bị chặn, plan đang chạy được đối soát |
| QA19 | Đơn đặt ở T+23h, hệ thống nhận ở T+25h, sửa/hủy sau T+48h, restart muộn | Đầu vào T+24h không chứa đơn đến muộn. Nhãn T+48h phản ánh thông tin biết tại mốc đó, giống khi export. Sửa muộn nằm riêng |
| QA20 | Đổi external variant, location, A → B → A, đơn tự mua và hai tài khoản cùng mã kênh | Không trộn lịch sử hoặc quyền. Ca không chứng minh được nguồn bị chặn hoặc gắn nhãn thử nghiệm theo T02 |
| QA21 | Một kênh hết quota sớm mỗi ngày, một kênh watch, phiên khác mất quan sát | Đo chuỗi ngày thiếu 7/7, hiển thị lý do không đề xuất. Watch không tự đổi λ. Một đơn sớm không bị ngoại suy vô hạn |
| QA22 | Đo trên cùng trạng thái C/D/E/F và I, sau đó cho mỗi nhánh tự cập nhật | D/E chỉ lọc cặp C. E vượt ngưỡng thì F cũng vượt khi cùng dữ kiện. Chênh lệch do làm trơn I/F được tách riêng. Không rò phần yêu cầu mất |
| QA23 | Có đơn giữa 08h và lúc tạo proposal, duyệt đúng hạn cuối, tạo ID khác sau lần chuyển đầu | Kể cả khi số tồn quay về giá trị cũ, phát hiện sự kiện. Khóa bản hết hạn và lần chuyển thứ hai trong kỳ |
| QA24 | Khách mua đúng lượng dự định thu hồi, webhook trễ. Ca khác ghi thành công rồi timeout | Tách được bằng chứng hoặc dừng đối soát, không tăng khi chưa rõ và không giảm hai lần |
| QA25 | Hai plan cùng snapshot, cạnh tranh sau khi đã giảm nguồn, admin từ chối đồng thời với execute | Một quyết định có hiệu lực. Không thay thế plan đang dở, không chuyển tiếp sau từ chối. Tab staff tải lại đúng trạng thái |
| QA26 | Đổi model hoặc hết hạn sau khi bắt đầu. Lặp lại với thay quyền, mapping, POS | Áp dụng đúng từng cột T08. Giữ phiên bản đã ghim, chặn khi điều kiện an toàn mất, bảo toàn bằng chứng và truy vết người duyệt |
| QA27 | Các lỗi đặc thù tại bảng T08, có cả Lazada poll cũ dù admin đã duyệt | Có kết quả cho từng connector và từng vai trò. Không ghi đạt nếu mới kiểm tra phạm vi đề xuất |
| QA28 | Đối chứng không phát sinh lượt duyệt, mẫu số nhu cầu bằng 0, mọi ngày bị khóa | Không chia cho 0, không tuyên bố giảm 100% do luồng không chạy, trả kết luận theo T06.3 |

### Bộ kiểm tra nền cần kế thừa

Các lệnh nền dưới đây dùng các thành phần hiện có trong repo. Người nhận bổ sung test cho tổng SKU, mô phỏng, migration, bốn connector và lệnh chạy lại trong tài liệu bàn giao. Dùng database kiểm thử cô lập với `APP_ENV=test` cho integration, stack demo và SKU phiên mới cho E2E.

| Thư mục | Lệnh hoặc phạm vi chạy |
|---|---|
| `apps/ai` | `py -m pytest tests/test_forecast.py -q` cho dự báo hiện có. Bổ sung test chuẩn bị dữ liệu, mô hình, tổng SKU, kỳ, đối chứng phân bổ và đối chiếu offline/HTTP |
| `apps/api` | `go test ./internal/modules/ai ./internal/modules/ai/allocsim ./internal/modules/syncing` |
| `apps/api` | `go test -p 1 -tags=integration ./internal/modules/ai ./cmd/dbtool ./internal/modules/syncing ./internal/modules/shopify ./internal/modules/woocommerce ./internal/modules/lazada ./internal/modules/tiki -count=1` trong môi trường test đã cấu hình |
| `apps/seller` | `npm run api:generate`, `npm run validate:contracts`, `npm run typecheck`, `npm test`, `npm run build` |
| `apps/seller` | Viết mới bộ Playwright cho dự báo tổng, chia hàng bốn kênh, thiếu lịch sử, quyền và phục hồi. Ghi rõ tên spec và lệnh chạy sau khi tạo |

### Kịch bản bảo vệ trong 5–7 phút

1. **Dự báo.** Chọn một SKU H&M và ngày chưa mở nhãn. Cho xem lịch sử, kết quả hai phương pháp rồi mở số chiếc thực tế của ngày đó. Giải thích vì sao chọn phương pháp mặc định bằng kết quả nhiều ngày.
2. **Chia hàng.** Sang phiên bốn kênh có nhãn mô phỏng. Giữ tỷ trọng và quota, thay tổng dự báo trong hai fixture T05 độc lập. Giải thích một ca giữ nguyên và một ca chuyển. Ca này chứng minh quyết định phụ thuộc tổng dự báo. Dùng T03 và T06 để trả lời liệu ML hay cách chia mới có tốt hơn.
3. **Phê duyệt.** Staff xem trước, admin xác nhận, theo dõi từng bước và kết quả đọc lại. Mở lịch sử tổng quota, phần POS và phần giữ sau chuyển.
4. **Ngoại lệ.** Ở phiên khác, phát sinh một đơn hoặc làm tồn nguồn thay đổi trước khi duyệt. Chỉ ra vì sao kế hoạch cũ bị chặn. Minh họa trường hợp thiếu lịch sử thì người bán nhìn thấy gì.
5. **Kết luận.** Trình bày bảng M5 gồm F so D, F so I, F so E và G so F. Nêu mức đáp ứng, lượt cần xem, độ bất định và tỷ lệ SKU–ngày có thể hoạt động khi tồn dưới 20. Tách kết quả H&M, M5, mô phỏng, HTTP và từng tài khoản đã kiểm chứng. Đơn tự mua chỉ xác nhận luồng nghiệp vụ.

### Checklist bàn giao cho người review

- [ ] Sơ đồ từ nguồn dữ liệu → cutoff → forecast → proposal → plan → readback. Danh sách mã nguồn thay đổi, migration và cách quay lại chiến lược cũ.
- [ ] Hướng dẫn chuẩn bị H&M, M5 và dữ liệu mô phỏng từ môi trường sạch. Có phiên bản phụ thuộc, cấu hình mẫu không chứa bí mật, seed, hash và lệnh chạy đầy đủ.
- [ ] Manifest và báo cáo chất lượng dữ liệu. Có danh sách SKU, phân chia thời gian, quy tắc xử lý thiếu và nguồn bằng chứng cho từng tập.
- [ ] Artifact Poisson của từng nguồn, báo cáo train/validation/test, dự báo từng mẫu, thiết lập Mean7 và kiểm tra đồng nhất giữa train và phục vụ.
- [ ] Giao thức khóa trước test, bảng A–I cùng trạng thái và khép kín, độ phủ khi tồn thấp, đối chứng listing, khoảng 95% cho mức đáp ứng và công sức, số vi phạm, giới hạn và phân tích nguyên nhân.
- [ ] Hợp đồng API, kiểu dữ liệu sinh lại, hướng dẫn chạy dịch vụ và simulator, log kiểm thử từ UI đến xác minh tồn. Không đưa dữ liệu nguồn riêng tư lên repo.
- [ ] Bảng QA01–QA28 và ma trận 12 hướng với trạng thái đạt / lỗi / bị chặn / chưa chạy, môi trường, mã phiên, người phụ trách, bằng chứng và hạng mục còn thiếu.
- [ ] Ảnh/video desktop và mobile, bộ demo tái lập được, một ví dụ truy vết bằng các ID thật trong phiên test, hướng dẫn reset bằng phiên mới.
- [ ] Kết luận riêng về chất lượng dự báo, khả năng đưa ra quyết định, lợi ích phân bổ và mức an toàn đã kiểm chứng. Ghi phương án giữ, chỉ chạy so sánh hoặc chưa bật. Không nâng kết quả H&M đã chọn mẫu thành xác nhận độc lập, không coi bốn cửa hàng M5 là bốn sàn thật và không đánh dấu nghiệm thu tài khoản chỉ từ simulator.

## Tài liệu để thành viên tra cứu

- [H&M Personalized Fashion Recommendations](https://www.kaggle.com/competitions/h-and-m-personalized-fashion-recommendations/data) — trường dữ liệu và ý nghĩa các dòng mua.
- [M5, dữ liệu và phương pháp của ban tổ chức](https://github.com/Mcompetitions/M5-methods) và [bài nghiên cứu M5 Accuracy](https://www.sciencedirect.com/science/article/pii/S0169207021001874) — chuỗi bán theo sản phẩm và điểm bán.
- [Time series cross-validation](https://otexts.com/fpp3/tscv.html) và [Top-down approaches](https://otexts.com/fpp2/top-down.html) — đánh giá cuốn chiếu, dự báo tổng và tỷ trọng.
- [PoissonRegressor](https://scikit-learn.org/stable/modules/generated/sklearn.linear_model.PoissonRegressor.html) và [lựa chọn chỉ số theo đại lượng dự báo](https://scikit-learn.org/stable/modules/model_evaluation.html) — liên kết log, điều chuẩn, dự báo trung bình và trung vị. Xem thêm [đánh giá sai số dự báo theo thời gian](https://otexts.com/fpp3/toolbox.html) cho vai trò của MAE.
- [Forecast accuracy and inventory performance](https://www.sciencedirect.com/science/article/pii/S0377221724009755) — đánh giá riêng chất lượng dự báo và kết quả tồn kho.
- [Demand Estimation and Ordering Under Censoring](https://www.insead.edu/faculty-research/publications/journal-articles/demand-estimation-and-ordering-under-censoring-stock) — hệ quả của hết hàng và giá trị của thời điểm cạn tồn.
- [ChannelEngine – Stock allocations](https://support.channelengine.com/hc/en-us/articles/34273533336093-ChannelEngine-stock-allocations) — ví dụ thực tế về phân bổ theo lượng hoặc tỷ lệ.
