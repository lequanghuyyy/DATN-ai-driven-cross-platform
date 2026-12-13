# AI-03 · Bộ prompt triển khai OctoFlow

26 task từ thiết kế đến demo · 22 ca nghiệm thu · 13/12/2026 · Mốc đối chiếu `4a7b2fe`

## Cách dùng

Mở đúng workspace OctoFlow, bắt đầu bằng **AI03-01**. Sao chép nguyên khối `text` của một task vào Codex. Đưa tài liệu này và hai file tham chiếu bên dưới vào cùng checkout nếu đổi máy hoặc nhánh. Mỗi prompt đã có đường dẫn và yêu cầu bàn giao. Chạy lần lượt 01–26 là cách đơn giản nhất. Khi tiếp tục ở chat mới, đối chiếu đầu ra của các task phụ thuộc trong working tree trước khi bắt đầu.

- [Phạm vi đã thống nhất](TASK-AI-03-MULTICHANNEL-ONBOARDING.md) và [biên bản API](AI03-API-EVIDENCE-2026-12-13.md) là nguồn ngữ cảnh. [AI-01/02](TASK-AI-01-AI-02-24H.md) quy định ngữ nghĩa dữ liệu bán. Các mã task sau đây thuộc riêng AI-03.
- Sau 01 có thể bắt đầu nhánh nghiên cứu 02–07 hoặc nhánh backend 08–14. Sau 10, bốn adapter 11–14 dùng cùng hợp đồng. Chỉ ghép các phần ở 15 sau khi kiểm chứng giao diện tích hợp. Không cần mua dịch vụ AI hoặc có bộ H&M gốc mới bắt đầu được.
- Nếu thiếu model hoặc chưa có dữ liệu được cấp quyền, hoàn thiện phần có thể kiểm thử bằng fixture hợp lệ, ghi rõ phần còn thiếu. Không dùng kết quả giả để mở khóa đề xuất mức cao. Thử nghiệm với người thật và kết nối thật được báo cáo riêng.
- Tài liệu giao việc, chưa có task nào được coi là đã nghiệm thu chỉ vì đã có bằng chứng API. Mỗi task cần chứng minh phần của mình trong các AT liên quan. AI03-26 kiểm tra lại toàn bộ.

## Quy ước chung

**Phạm vi.** Một shop, một nguồn tồn vật lý, nghiệp vụ VND, một đơn vị listing tương ứng một đơn vị SKU. Chọn đúng tài khoản kết nối. Không mở rộng đa tenant. Hỗ trợ shop trống, shop đã bán đa sàn và shop đang chạy thêm kênh. Người bán tự bấm quét trong Trợ lý AI. Tách quét thủ công khỏi việc poll đơn sau chuyển giao. Giữ chức năng đăng sản phẩm cũ.

**Quyền quyết định.** Tự động hóa thu thập, gợi ý và chuẩn bị lô duyệt. Liên kết mới và trường hợp tạo mới đều cần xác nhận. Kích hoạt đồng bộ cần một bước duyệt khác. Không tự sửa giá, ảnh, tên, SKU sàn, đăng lại, thay bản nháp, reset kho, cộng tồn các sàn hoặc chạy AI-01/02. Không hỗ trợ combo. Trường hợp không đủ điều kiện vẫn xem được lý do.

**An toàn chạy thử.** Dùng fixture, DB test riêng và transport giả mặc định. Không dùng dữ liệu thật làm fixture chưa ẩn danh. Không tự ý gửi request ghi, ACK queue thật, tạo đơn thử trên production, đổi credential, gỡ kiểm tra quyền, mở bán hoặc chạy migration trên DB đang vận hành. Không công bố ảnh H&M, raw data, token, PII hoặc tệp môi trường. Không tự commit/push. Tôn trọng thay đổi sẵn có, không xóa hoặc reset dữ liệu để test pass.

**Kiến trúc.** Go sở hữu quyền, kiểm tra xung đột, transaction, audit và lệnh nghiệp vụ. Python chỉ xếp hạng ID do Go cung cấp. Seller dùng API typed. Tên endpoint dưới đây là hợp đồng đề xuất, đối chiếu convention hiện hữu trước khi triển khai. Ghi thay đổi tương ứng trong OpenAPI, generated client, test và tài liệu. Giữ ID ngoài ở kiểu string kể cả trên UI. Phân biệt request ID, draft ID, product ID và variant ID. Không giữ transaction qua lời gọi mạng. Đổi generation làm mất hiệu lực preview cũ, không tạo order identity mới khi vẫn là cùng seller.

**Giới hạn thực nghiệm.** Shopify và WooCommerce trả nháp trong danh mục. Tiki có nháp qua API yêu cầu. Lazada chưa đọc được nháp qua GetProducts. Đã thấy đơn trước kết nối ở WooCommerce và một seller Lazada. Truy vấn trống ở kênh khác không chứng minh thiếu quyền. Tiki đọc API thành công trong thử nghiệm riêng nhưng repository gặp lỗi hai shop. Đối chiếu lại hiện trạng và tài liệu API chính thức theo version trước thay đổi adapter.

## Kiểm tra và bàn giao

Chọn lệnh theo phần đã sửa. Kiểm tra toolchain và phiên bản tại HEAD. Chỉ chạy integration khi DB và biến môi trường đã cô lập, kiểm tra test thực tế có chạy hay bị skip.

| Thư mục | Kiểm tra theo phạm vi |
|---|---|
| `apps/ai` | `python -m pytest -q tests` và lệnh CLI khớp README của pipeline. Ghi phiên bản môi trường, seed, hash đầu vào và model. |
| `apps/api` | `go test ./...` và `go test -p 1 -tags=integration -count=1 ./...` trên DB test. Chạy test package liên quan trước. Rà định dạng Go, migration và sqlc khi thay schema. |
| `apps/seller` | Node 24 theo package hiện tại. Khi API đổi chạy `npm run api:generate`, so diff, `npm run validate:contracts`, `npm run typecheck`, `npm test`, `npm run build`. Chạy `npm run test:e2e` trên môi trường test đã cấu hình. |
| Repo | Xem `git status --short`, `git diff --check` và kiểm tra cả file mới. Không sửa generated code bằng tay. |

Mỗi task ghi vào `docs/ai/listing-allocation/ai03/progress/AI03-NN.md` với NN là số task. Ghi phiên bản nguồn, file thay đổi, quyết định, lệnh tái hiện, test đã chạy cùng kết quả và môi trường, AT liên quan, phần chưa đạt và đầu vào cho task tiếp theo. Dùng PASS, FAIL, BLOCKED hoặc NOT_RUN theo bằng chứng. Mỗi AT nhiều lớp cần cả kết quả từng lớp và kết quả đầu cuối. Khi làm lại, kiểm tra mã hiện tại, giữ bằng chứng cũ và cập nhật phần thay đổi.

## Danh sách task

| Mã | Nhóm | Kết quả | Cần trước |
|---|---|---|---|
| [AI03-01](#ai03-01) | Thiết kế | Rà soát Core và chốt hợp đồng dữ liệu | Không có |
| [AI03-02](#ai03-02) | Dữ liệu và mô hình | Xây dựng dataset và chia tập chống rò rỉ | 01 |
| [AI03-03](#ai03-03) | Dữ liệu và mô hình | Chuẩn hóa và kiểm tra xung đột biến thể | 01 |
| [AI03-04](#ai03-04) | Dữ liệu và mô hình | Tìm ứng viên và dựng các mốc đối chứng B0–M1 | 02, 03 |
| [AI03-05](#ai03-05) | Dữ liệu và mô hình | Huấn luyện Logistic Regression và LightGBM | 04 |
| [AI03-06](#ai03-06) | Dữ liệu và mô hình | Thử nghiệm ảnh, notebook Colab và báo cáo mô hình | 05 |
| [AI03-07](#ai03-07) | Dữ liệu và mô hình | Đóng gói dịch vụ suy luận nội bộ | 05, 06 |
| [AI03-08](#ai03-08) | Nền tảng Core | Phiên onboarding, phân quyền và tiến độ công việc | 01 |
| [AI03-09](#ai03-09) | Nền tảng Core | Định danh đơn và lưu sự kiện đến giữa phiên | 08 |
| [AI03-10](#ai03-10) | Nền tảng Core | Chặn ghi ngoài ý muốn và dựng bộ đọc chung | 08, 09 |
| [AI03-11](#ai03-11) | Bốn kênh | Adapter Shopify cho biến thể, nháp và đơn | 10 |
| [AI03-12](#ai03-12) | Bốn kênh | Adapter WooCommerce cho sản phẩm đơn và variation | 10 |
| [AI03-13](#ai03-13) | Bốn kênh | Adapter Lazada theo từng seller và trạng thái dòng đơn | 10 |
| [AI03-14](#ai03-14) | Bốn kênh | Adapter Tiki và xử lý phạm vi shop an toàn | 10 |
| [AI03-15](#ai03-15) | Duyệt danh mục | Go gọi matcher, xếp nhóm và lưu quyết định | 03, 07, 11, 12, 13, 14 |
| [AI03-16](#ai03-16) | Duyệt danh mục | Giao diện quét và đối chiếu trong Trợ lý AI | 15 |
| [AI03-17](#ai03-17) | Duyệt danh mục | Duyệt và ghi danh mục, chưa kích hoạt đồng bộ | 10, 15, 16 |
| [AI03-18](#ai03-18) | Duyệt danh mục | Cho phép SKU ngoài khác SKU Core trên toàn luồng | 17 |
| [AI03-19](#ai03-19) | Đơn hàng | Nhập lịch sử đơn tách khỏi luồng bán hàng | 09, 11, 12, 13, 14, 17, 18 |
| [AI03-20](#ai03-20) | Đơn hàng | Hợp nhất màn Orders, tìm kiếm, export và báo cáo | 19 |
| [AI03-21](#ai03-21) | Đơn hàng | Cấp dữ liệu bán hàng đúng định nghĩa AI-01/02 | 19, 20 |
| [AI03-22](#ai03-22) | Chuyển giao | Đối soát kiểm kê và xem trước chuyển giao | 10, 18, 19 |
| [AI03-23](#ai03-23) | Chuyển giao | Xác nhận chuyển giao, tiếp nhận đơn mở và đơn live | 22 |
| [AI03-24](#ai03-24) | Chuyển giao | Hoàn thiện wizard từ nhập đơn đến theo dõi vận hành | 16, 17, 20, 21, 23 |
| [AI03-25](#ai03-25) | Đánh giá và demo | Đo thời gian đối chiếu và chất lượng ghép | 06, 16, 24 |
| [AI03-26](#ai03-26) | Đánh giá và demo | Nghiệm thu toàn hệ thống và chuẩn bị demo bảo vệ | 01 đến 25 |

[Ma trận nghiệm thu](#nghiem-thu)

<a id="ai03-01"></a>

## AI03-01 · Rà soát Core và chốt hợp đồng dữ liệu

```text
Thực hiện AI03-01 · Rà soát Core và chốt hợp đồng dữ liệu trong repo OctoFlow.
Đọc docs/ai/listing-allocation/AI03-PROMPTS.md phần Quy ước chung, Kiểm tra và bàn giao, task này cùng các ca nghiệm thu liên quan. Trong cùng thư mục đọc TASK-AI-03-MULTICHANNEL-ONBOARDING.md và AI03-API-EVIDENCE-2026-12-13.md.
Phụ thuộc — Không có. Kiểm tra đầu ra thực tế tại HEAD và thay đổi chưa commit. Nếu thiếu, ghi cụ thể và tiếp tục phần độc lập. Chỉ làm task này, thực hiện và kiểm thử trực tiếp, không dừng ở kế hoạch. Không ghi lên gian hàng hoặc DB vận hành.

Bàn giao tài liệu thiết kế đủ để các task sau cùng dùng một hợp đồng, kèm fixture JSON tối thiểu có thể kiểm tra bằng máy. Chưa thay đổi hành vi runtime.
1. Đối chiếu HEAD với kết quả thử API, trace từ transport/router.go và cmd/server/main.go qua products, channels, orders, syncing, inventory, pricing, publications, publicationworkflows, posquota và bốn adapter. Lập bảng đường gọi, file, hàm, điều kiện, tác động, thay đổi dự kiến, test chống hồi quy. Tìm cả SQL, worker, retry và lệnh thủ công.
2. Xác minh ràng buộc channel_listings, order_items.reservation_id, snapshot thương mại, membership/outbox, phiên bản tồn, nghĩa vụ đơn mở. Chỉ ra mọi chỗ giả định external_sku bằng sku Core. Kiểm tra dữ liệu mẫu hai tài khoản Lazada và tình huống TIKI_SINGLE_SHOP_REQUIRED. Không chọn shop đầu tiên, xóa shop hoặc gỡ guard.
3. Định nghĩa JSON và phiên bản cho ExternalVariantSnapshot, Candidate, Decision, OrderObservation, Coverage, OpeningPreview. Tách product family, variant, listing, connection và revision. Chốt trạng thái phiên, quyền từng lệnh, khóa chống trùng, điều kiện từ chối và thứ tự khóa. Vẽ hai luồng gồm quét lại và đơn đến giữa phiên.
4. Ghi quyết định lưu lịch sử riêng, liên kết cùng danh tính với đơn Core. Liệt kê API sàn đã kiểm chứng, giới hạn chưa rõ và thông tin cần đọc thêm. Bàn giao trong docs/ai/listing-allocation/ai03/ cùng mẫu hợp lệ, thiếu trường và sai phạm vi.

Nghiệm thu — Parse được mọi fixture. Truy vết một biến thể qua 4 tài khoản kênh, một đơn nhiều dòng và một đơn replay. Có bảng đối chiếu AT01–AT22 với component và lệnh kiểm thử dự kiến. Đánh dấu giả định chưa xác minh.
Đối chiếu AT01, AT07, AT08, AT13, AT15, AT18, AT22. Chạy test đúng phạm vi, ghi biên bản ai03/progress/AI03-01.md theo hướng dẫn. Trả lời tiếng Việt, nêu file đã làm, bằng chứng, phần chưa kiểm chứng và điều kiện để tiếp tục.
```

<a id="ai03-02"></a>

## AI03-02 · Xây dựng dataset và chia tập chống rò rỉ

```text
Thực hiện AI03-02 · Xây dựng dataset và chia tập chống rò rỉ trong repo OctoFlow.
Đọc docs/ai/listing-allocation/AI03-PROMPTS.md phần Quy ước chung, Kiểm tra và bàn giao, task này cùng các ca nghiệm thu liên quan. Trong cùng thư mục đọc TASK-AI-03-MULTICHANNEL-ONBOARDING.md và AI03-API-EVIDENCE-2026-12-13.md.
Phụ thuộc — AI03-01. Kiểm tra đầu ra thực tế tại HEAD và thay đổi chưa commit. Nếu thiếu, ghi cụ thể và tiếp tục phần độc lập. Chỉ làm task này, thực hiện và kiểm thử trực tiếp, không dừng ở kế hoạch. Không ghi lên gian hàng hoặc DB vận hành.

Tạo pipeline Python tái lập được dưới apps/ai/sku_matching với CLI prepare, manifest, từ điển dữ liệu, fixture nhỏ tự tạo và test. Dùng đường dẫn đầu vào qua tham số.
1. Đọc docs/data/catalog-hm/README.md và scripts/catalog-hm. Kiểm tra octoflow_hm_products/octoflow_hm_products/san_pham.csv, catalog.json, ảnh, encoding, ID, màu, thiếu dữ liệu và trùng. Đếm thực tế so với 120 mẫu, 183 biến thể, 175 ảnh. Không thay đổi FREE, file doanh số, seed hoặc dữ liệu AI-01.
2. Chia họ hàng hóa trước khi sinh cặp, mặc định 70/15/15, seed cố định. Kiểm tra chéo ảnh trùng, nguồn, cả hai đầu cặp. Tạo 4 cách đăng Việt/Anh cho mỗi biến thể (732 nếu đủ 183), SKU khác hoặc trống, mô tả nhiễu, thứ tự từ, ảnh chung. Tạo nhánh size S/M/L/XL riêng cho quần áo phù hợp. Lập tập khó bổ sung có sản phẩm chỉ một kênh và không có đáp án.
3. Xuất listings, pairs, group truth và split manifest riêng. Nhãn same/different/uncertain dựa trên danh tính vật lý, loại uncertain khỏi fit. Lấy cả negative dễ và khó, cùng mẫu khác size/màu, cùng SKU khác hàng, khác model/gói. Không coi mọi cặp không gán nhãn là negative. Không lộ ID gốc qua text, path, SKU sinh hoặc embedding.
4. Chuẩn bị quy trình gán nhãn độc lập cho mẫu viết tay và 2 người kiểm tra ca khó. Thêm đường nhập H&M gốc mở rộng nếu có và WDC Products theo split gốc, báo riêng. Không tải trái phép, không bắt buộc có articles.csv mới chạy được.

Nghiệm thu — Chạy hai lần cùng seed cho cùng hash logic. Test thất bại nếu trùng family/ảnh giữa các tập, nhãn nghịch hoặc feature chứa đáp án. Báo số lượng theo nguồn, split, nhãn, hard negative, trường thiếu và tỷ lệ no-match. Không đưa dữ liệu hạn chế vào Git.
Đối chiếu AT02, AT03, AT04, AT05, AT06. Chạy test đúng phạm vi, ghi biên bản ai03/progress/AI03-02.md theo hướng dẫn. Trả lời tiếng Việt, nêu file đã làm, bằng chứng, phần chưa kiểm chứng và điều kiện để tiếp tục.
```

<a id="ai03-03"></a>

## AI03-03 · Chuẩn hóa và kiểm tra xung đột biến thể

```text
Thực hiện AI03-03 · Chuẩn hóa và kiểm tra xung đột biến thể trong repo OctoFlow.
Đọc docs/ai/listing-allocation/AI03-PROMPTS.md phần Quy ước chung, Kiểm tra và bàn giao, task này cùng các ca nghiệm thu liên quan. Trong cùng thư mục đọc TASK-AI-03-MULTICHANNEL-ONBOARDING.md và AI03-API-EVIDENCE-2026-12-13.md.
Phụ thuộc — AI03-01. Kiểm tra đầu ra thực tế tại HEAD và thay đổi chưa commit. Nếu thiếu, ghi cụ thể và tiếp tục phần độc lập. Chỉ làm task này, thực hiện và kiểm thử trực tiếp, không dừng ở kế hoạch. Không ghi lên gian hàng hoặc DB vận hành.

Cài normalizer trong apps/ai/sku_matching và bộ quy tắc kiểm tra độc lập phía Go trong module onboarding. Dùng chung fixture chuẩn có phiên bản để hai bên cho kết luận tương thích.
1. Lưu raw và normalized kèm nguồn thuộc tính. Chuẩn hóa Unicode, khoảng trắng, dấu câu, alias tên thuộc tính Việt/Anh, brand/model, màu, hệ size, đơn vị gói và GTIN có check digit. Không gộp kem, trắng, beige. Không quy đổi hệ EU/US/UK/CM khi thiếu bảng phù hợp. Tách FREE quy ước khỏi size đã xác minh.
2. Từng trường có match/conflict/missing/ambiguous. Ưu tiên bằng chứng có nguồn, cảnh báo mâu thuẫn giữa tiêu đề và option. Khác size, màu, model, quy cách hoặc GTIN đáng tin cậy chặn ghép. Ảnh/SKU trùng không vượt qua chặn. Thiếu thuộc tính bắt buộc yêu cầu xác minh. Giá và tồn tách khỏi danh tính.
3. Chuẩn hóa đặc trưng so khớp không thay đổi mã dùng gọi API. Trả reason codes ổn định và ánh xạ lời giải thích tiếng Việt. Kiểm tra mọi cặp trong nhóm, một listing mỗi kênh cho mỗi variant, loại combo khỏi vận hành.

Nghiệm thu — Test song song Python/Go gồm white/trắng, EU39/EU40, EU40/US40, cùng mã khác màu, GTIN sai check digit, ảnh cha dùng chung, size trống, A gần B và B gần C nhưng A xung đột C. Không có hard conflict được thông qua.
Đối chiếu AT02, AT03, AT04, AT06, AT19. Chạy test đúng phạm vi, ghi biên bản ai03/progress/AI03-03.md theo hướng dẫn. Trả lời tiếng Việt, nêu file đã làm, bằng chứng, phần chưa kiểm chứng và điều kiện để tiếp tục.
```

<a id="ai03-04"></a>

## AI03-04 · Tìm ứng viên và dựng các mốc đối chứng B0–M1

```text
Thực hiện AI03-04 · Tìm ứng viên và dựng các mốc đối chứng B0–M1 trong repo OctoFlow.
Đọc docs/ai/listing-allocation/AI03-PROMPTS.md phần Quy ước chung, Kiểm tra và bàn giao, task này cùng các ca nghiệm thu liên quan. Trong cùng thư mục đọc TASK-AI-03-MULTICHANNEL-ONBOARDING.md và AI03-API-EVIDENCE-2026-12-13.md.
Phụ thuộc — AI03-02, AI03-03. Kiểm tra đầu ra thực tế tại HEAD và thay đổi chưa commit. Nếu thiếu, ghi cụ thể và tiếp tục phần độc lập. Chỉ làm task này, thực hiện và kiểm thử trực tiếp, không dừng ở kế hoạch. Không ghi lên gian hàng hoặc DB vận hành.

Xây dựng CLI retrieve và evaluate cho đối chiếu listing với Core và giữa các sàn khi Core trống. Đầu vào chỉ có sản phẩm cùng shop và phạm vi phiên. Loại self-match, nhóm đã xác minh và ID ngoài tập được phép khỏi đánh giá tìm mới.
1. B0 so khớp SKU nguyên bản. B1 ưu tiên SKU/GTIN duy nhất có kiểm tra thuộc tính. B2 dùng character n-gram TF-IDF và tương đồng chuỗi. M1 dùng embedding đa ngôn ngữ, thử paraphrase-multilingual-MiniLM-L12-v2 sau khi kiểm tra license và cố định revision.
2. Hợp nhất kết quả token/model/category, lexical và cosine tìm top K, bắt đầu K=20. Fit từ vựng và IDF trên train. Batch trên CPU, cache gắn với nội dung và version. Không yêu cầu vector DB. Hỗ trợ thiếu model bằng exact/manual có cờ lý do.
3. Ghi score từng phương pháp, evidence, xung đột và thứ hạng ổn định khi bằng điểm. Đánh giá riêng retrieval end-to-end và ranking với cùng tập ứng viên. Không chèn đáp án vào pool thực nghiệm.

Nghiệm thu — Báo Recall@1/5/20, MRR, top-1 trên nhóm có đáp án, tỷ lệ gợi ý sai trên nhóm no-match, p95 và RAM. Kiểm tra listing lẻ, alias hai ngôn ngữ, kênh trống, thiếu mã. Lưu lệnh, seed, version và báo cáo validation. Chưa dùng test để chỉnh tham số.
Đối chiếu AT01, AT02, AT03, AT04, AT05, AT19. Chạy test đúng phạm vi, ghi biên bản ai03/progress/AI03-04.md theo hướng dẫn. Trả lời tiếng Việt, nêu file đã làm, bằng chứng, phần chưa kiểm chứng và điều kiện để tiếp tục.
```

<a id="ai03-05"></a>

## AI03-05 · Huấn luyện Logistic Regression và LightGBM

```text
Thực hiện AI03-05 · Huấn luyện Logistic Regression và LightGBM trong repo OctoFlow.
Đọc docs/ai/listing-allocation/AI03-PROMPTS.md phần Quy ước chung, Kiểm tra và bàn giao, task này cùng các ca nghiệm thu liên quan. Trong cùng thư mục đọc TASK-AI-03-MULTICHANNEL-ONBOARDING.md và AI03-API-EVIDENCE-2026-12-13.md.
Phụ thuộc — AI03-04. Kiểm tra đầu ra thực tế tại HEAD và thay đổi chưa commit. Nếu thiếu, ghi cụ thể và tiếp tục phần độc lập. Chỉ làm task này, thực hiện và kiểm thử trực tiếp, không dừng ở kế hoạch. Không ghi lên gian hàng hoặc DB vận hành.

Cài CLI train, calibrate và evaluate cho M2. Tạo pipeline có thể chạy CPU với phụ thuộc được ghim, tái sử dụng scikit-learn, LightGBM trong apps/ai.
1. Mỗi hàng là một cặp. Tính cosine văn bản, TF-IDF, tương đồng SKU/model, match/missing/conflict cho brand, màu, hệ size, GTIN và pack. Lưu schema gồm tên, thứ tự, dtype và cách xử lý null. Cấm dùng ID, đường ảnh, nhãn hay doanh số làm feature.
2. Huấn luyện M2a Logistic Regression với regularization, M2b LightGBM binary log loss. Xử lý mất cân bằng ở train, giữ tỷ lệ thực tế khi đánh giá. Ghi công thức, trọng số lớp, seed, tham số, feature importance và thời gian chạy. So với B0/B1/B2/M1 cùng split.
3. Chọn cách hiệu chuẩn, ngưỡng high/review và chênh lệch top-1/top-2 trên validation, tách dữ liệu fit calibration khỏi dữ liệu chọn ngưỡng khi đủ mẫu. Báo reliability, precision/coverage, số đề xuất mức cao, CI và lỗi theo nhóm. Chưa đủ mẫu thì tắt mức high. Đóng băng cấu hình trước test.
4. Lưu artifact, version, hash, manifest, feature schema, calibration và smoke test load lại. Chỉ load artifact tin cậy, không cho client truyền đường dẫn.

Nghiệm thu — Chạy ít nhất fixture nhỏ qua fit → save → reload → predict và so điểm trong sai số công bố. Test sai schema, một lớp, thiếu feature, điểm NaN. Báo rõ kết quả thực nghiệm nào đã chạy với dữ liệu thật hay chỉ smoke. Không gán điểm cosine thành xác suất.
Đối chiếu AT02, AT03, AT04, AT05, AT19. Chạy test đúng phạm vi, ghi biên bản ai03/progress/AI03-05.md theo hướng dẫn. Trả lời tiếng Việt, nêu file đã làm, bằng chứng, phần chưa kiểm chứng và điều kiện để tiếp tục.
```

<a id="ai03-06"></a>

## AI03-06 · Thử nghiệm ảnh, notebook Colab và báo cáo mô hình

```text
Thực hiện AI03-06 · Thử nghiệm ảnh, notebook Colab và báo cáo mô hình trong repo OctoFlow.
Đọc docs/ai/listing-allocation/AI03-PROMPTS.md phần Quy ước chung, Kiểm tra và bàn giao, task này cùng các ca nghiệm thu liên quan. Trong cùng thư mục đọc TASK-AI-03-MULTICHANNEL-ONBOARDING.md và AI03-API-EVIDENCE-2026-12-13.md.
Phụ thuộc — AI03-05. Kiểm tra đầu ra thực tế tại HEAD và thay đổi chưa commit. Nếu thiếu, ghi cụ thể và tiếp tục phần độc lập. Chỉ làm task này, thực hiện và kiểm thử trực tiếp, không dừng ở kế hoạch. Không ghi lên gian hàng hoặc DB vận hành.

Triển khai M3 để đo riêng lợi ích của ảnh so với M2. Bàn giao notebook .ipynb trong apps/ai/notebooks dùng lại CLI, chạy local CPU hoặc Colab, không sao chép logic train vào từng cell.
1. Chọn CLIP hoặc encoder ảnh phù hợp, ghi license và revision. Tách ảnh cha/biến thể, cờ ảnh thiếu, lỗi, trùng và độ tương đồng cosine. Dùng ảnh có quyền, không lấy ảnh khách hàng. Cache bằng hash nội dung và model version. Không dùng đường dẫn file làm feature.
2. So sánh cùng mô hình, pool, nhãn, quy tắc và split, chỉ thêm feature ảnh. Thử ảnh khác góc, ảnh cha chung, cùng ảnh khác size, ảnh thiếu, tên Việt/Anh khác nhau. Loại trừ rò rỉ từ bản sao ảnh khi chấm khả năng tổng quát. Thiếu ảnh dùng đường xử lý đã đánh giá, không coi thiếu là trùng.
3. Notebook kiểm tra thiết bị, nguồn, quyền, mount do người dùng chọn, chuẩn bị dữ liệu, train, đánh giá, biểu đồ, lưu artifact và chạy thử inference. Không tự upload H&M hoặc bí mật. Chạy smoke bằng fixture được phép từ kernel sạch. Ghi rõ bước Colab chưa kiểm chứng nếu chỉ chạy local.
4. Khóa cấu hình và tiêu chí trước khi chạy held-out. Báo B0–M3, ΔF1, chênh lệch precision/coverage, lỗi biến thể, purity, pairwise cluster precision/recall, độ trễ p95, throughput, RAM và chi phí. Có đối chứng bỏ luật chặn chỉ trong nghiên cứu. Tách kết quả H&M, WDC và mẫu tự gán nhãn.

Nghiệm thu — Bàn giao model card, bảng số liệu kèm tử/mẫu, CI, dữ liệu loại và giới hạn. Mục tiêu Recall@20 ≥95%, precision nhóm cao ≥98% trên tập đủ mẫu. Nếu chưa đạt, hạ mức tự động hóa và báo trung thực. Ưu tiên phương án đơn giản khi ảnh không giúp. Không đổi ngưỡng sau khi xem test.
Đối chiếu AT02, AT03, AT19. Chạy test đúng phạm vi, ghi biên bản ai03/progress/AI03-06.md theo hướng dẫn. Trả lời tiếng Việt, nêu file đã làm, bằng chứng, phần chưa kiểm chứng và điều kiện để tiếp tục.
```

<a id="ai03-07"></a>

## AI03-07 · Đóng gói dịch vụ suy luận nội bộ

```text
Thực hiện AI03-07 · Đóng gói dịch vụ suy luận nội bộ trong repo OctoFlow.
Đọc docs/ai/listing-allocation/AI03-PROMPTS.md phần Quy ước chung, Kiểm tra và bàn giao, task này cùng các ca nghiệm thu liên quan. Trong cùng thư mục đọc TASK-AI-03-MULTICHANNEL-ONBOARDING.md và AI03-API-EVIDENCE-2026-12-13.md.
Phụ thuộc — AI03-05, AI03-06. Kiểm tra đầu ra thực tế tại HEAD và thay đổi chưa commit. Nếu thiếu, ghi cụ thể và tiếp tục phần độc lập. Chỉ làm task này, thực hiện và kiểm thử trực tiếp, không dừng ở kế hoạch. Không ghi lên gian hàng hoặc DB vận hành.

Tích hợp sku_matching vào cách chạy dịch vụ Python hiện có. Tách matcher khỏi forecast và các cấu hình LLM. Chỉ cung cấp API nội bộ, có thể chạy ở chế độ suy giảm khi thiếu artifact.
1. Định nghĩa request phiên bản hóa cho batch listing, ID tạm, candidate scope và metadata đã lọc. Không nhận PII, đơn hàng, token sàn, quyền truy cập kho, đường dẫn tùy ý hoặc URL cho Python tự tải. Ảnh đưa qua tham chiếu nội bộ được kiểm soát hoặc dữ liệu đã xử lý.
2. Trả source_snapshot_id, candidate_id, thứ hạng, method, score, score_kind, reason_codes, blocked_candidates, model_version, snapshot digest và trạng thái cần review. Top 3–5, có thể không có ứng viên. Giữ phân biệt không tìm thấy và AI lỗi.
3. Giới hạn batch, kích thước, thời gian, bộ nhớ, kiểm tra schema và phiên bản. Nạp mô hình một lần, kiểm tra hash, readiness, log số lượng/timing đã ẩn dữ liệu. Docker và config mẫu không công khai cổng hoặc yêu cầu tài khoản AI trả phí.

Nghiệm thu — Chạy contract test request/response, kết quả ổn định, lỗi model/hash, payload quá lớn, batch trống, timeout, ảnh lỗi. Chứng minh matcher không gọi sàn hay ghi kho, dịch vụ AI hiện có vẫn chạy. Giao fixture phản hồi tốt và lỗi cho task tích hợp Go.
Đối chiếu AT03, AT19. Chạy test đúng phạm vi, ghi biên bản ai03/progress/AI03-07.md theo hướng dẫn. Trả lời tiếng Việt, nêu file đã làm, bằng chứng, phần chưa kiểm chứng và điều kiện để tiếp tục.
```

<a id="ai03-08"></a>

## AI03-08 · Phiên onboarding, phân quyền và tiến độ công việc

```text
Thực hiện AI03-08 · Phiên onboarding, phân quyền và tiến độ công việc trong repo OctoFlow.
Đọc docs/ai/listing-allocation/AI03-PROMPTS.md phần Quy ước chung, Kiểm tra và bàn giao, task này cùng các ca nghiệm thu liên quan. Trong cùng thư mục đọc TASK-AI-03-MULTICHANNEL-ONBOARDING.md và AI03-API-EVIDENCE-2026-12-13.md.
Phụ thuộc — AI03-01. Kiểm tra đầu ra thực tế tại HEAD và thay đổi chưa commit. Nếu thiếu, ghi cụ thể và tiếp tục phần độc lập. Chỉ làm task này, thực hiện và kiểm thử trực tiếp, không dừng ở kế hoạch. Không ghi lên gian hàng hoặc DB vận hành.

Tạo module Go apps/api/internal/modules/onboarding, migration kế tiếp theo HEAD, query và API phiên theo convention repo. Xem db/README.md, sqlc.yaml, internal/transport/router.go, cmd/server/main.go. Tách API điều phối khỏi thực thi dài. Đặt sau cờ cấu hình mặc định tắt cho đến khi đủ chốt an toàn.
1. Lưu session, phạm vi shop và từng connection, người tạo, thời gian đơn, phase, version, checkpoint từng nguồn, attempt, lease, heartbeat, số lượng, lỗi đã che, audit và lịch sử. Dữ liệu tạm có retention, index và uniqueness. Dùng migration tiến, không sửa migration đã áp dụng.
2. POST /api/v1/onboarding/sessions, GET danh sách và chi tiết, resume/retry/cancel có kiểm tra quyền. Kiểm tra scope theo người đăng nhập cho mọi lần đọc/ghi và lúc worker chạy. Chống lặp bằng khóa + hash payload. Cùng khóa khác payload phải báo xung đột.
3. Có thể chọn một hoặc nhiều kênh, đúng gian hàng, ghi generation, shop identity và cursor. Worker khôi phục lease hết hạn, giới hạn retry, ghi lỗi từng kênh. Hủy không đảo ngược dữ liệu đã commit. Không giữ transaction khi đợi HTTP. Chưa cho chạy job ghi tồn hoặc gọi adapter chưa sẵn sàng.

Nghiệm thu — Test migration trên DB sạch và DB nâng cấp, hai worker cạnh tranh, restart giữa trang, mất quyền, sai shop, session không tồn tại, khóa trùng khác payload, yêu cầu cũ và cancel. Chứng minh phiên chỉ ghi staging/audit. Cập nhật OpenAPI và kiểu TS.
Đối chiếu AT07, AT18, AT22. Chạy test đúng phạm vi, ghi biên bản ai03/progress/AI03-08.md theo hướng dẫn. Trả lời tiếng Việt, nêu file đã làm, bằng chứng, phần chưa kiểm chứng và điều kiện để tiếp tục.
```

<a id="ai03-09"></a>

## AI03-09 · Định danh đơn và lưu sự kiện đến giữa phiên

```text
Thực hiện AI03-09 · Định danh đơn và lưu sự kiện đến giữa phiên trong repo OctoFlow.
Đọc docs/ai/listing-allocation/AI03-PROMPTS.md phần Quy ước chung, Kiểm tra và bàn giao, task này cùng các ca nghiệm thu liên quan. Trong cùng thư mục đọc TASK-AI-03-MULTICHANNEL-ONBOARDING.md và AI03-API-EVIDENCE-2026-12-13.md.
Phụ thuộc — AI03-08. Kiểm tra đầu ra thực tế tại HEAD và thay đổi chưa commit. Nếu thiếu, ghi cụ thể và tiếp tục phần độc lập. Chỉ làm task này, thực hiện và kiểm thử trực tiếp, không dừng ở kế hoạch. Không ghi lên gian hàng hoặc DB vận hành.

Xây dựng registry định danh đơn dùng chung cho lịch sử, đơn mở được tiếp nhận và đơn live. Tích hợp trước khi cho quét thực tế. Xem orders/inbound.go, service.go, migration orders, commercial snapshots và ingress của từng kênh.
1. Khóa bền vững theo shop, tài khoản kênh, môi trường và order ID ngoài. Phân biệt đổi credential cùng tài khoản với đổi người bán. Line key chứa ID dòng, lưu revision/fingerprint, thời gian nguồn và thời gian nhận. Unique + khóa giao dịch ngăn race. Liên kết đơn Core đã có, không đổi ID hoặc tạo lần hai.
2. Ghi durable inbox trước khi xác nhận webhook, poller, queue hoặc tiến cursor theo giao thức từng kênh. Bật thu nhận trước snapshot, có mốc thấp/cao, đọc bù chồng lấn và lấy trạng thái mới nhất. Xử lý event đến muộn, trùng, mất thứ tự, hai nguồn cùng gửi. Nếu không đảm bảo đủ quan sát, chặn tiếp quản.
3. Cô lập phần chưa tiếp quản. Đơn toàn bộ thuộc scope cũ tiếp tục bình thường. Đơn trộn phạm vi hoặc chưa rõ line phải giữ nguyên đơn và chuyển đối soát có cảnh báo, tránh bán một phần hoặc làm mất nghĩa vụ đang hoạt động. Chưa kích hoạt kênh mới thì không gọi Hold/Sell.

Nghiệm thu — Test cạnh tranh backfill/webhook/poller, token đổi, ID số lớn, hai seller cùng order ID, retry sau crash trước/sau ACK, đơn nhiều dòng và cập nhật cũ. Một danh tính xuyên tuyến, không mất event. Xác minh đường live không liên quan vẫn hoạt động.
Đối chiếu AT08, AT09, AT11, AT12, AT13, AT17, AT18, AT22. Chạy test đúng phạm vi, ghi biên bản ai03/progress/AI03-09.md theo hướng dẫn. Trả lời tiếng Việt, nêu file đã làm, bằng chứng, phần chưa kiểm chứng và điều kiện để tiếp tục.
```

<a id="ai03-10"></a>

## AI03-10 · Chặn ghi ngoài ý muốn và dựng bộ đọc chung

```text
Thực hiện AI03-10 · Chặn ghi ngoài ý muốn và dựng bộ đọc chung trong repo OctoFlow.
Đọc docs/ai/listing-allocation/AI03-PROMPTS.md phần Quy ước chung, Kiểm tra và bàn giao, task này cùng các ca nghiệm thu liên quan. Trong cùng thư mục đọc TASK-AI-03-MULTICHANNEL-ONBOARDING.md và AI03-API-EVIDENCE-2026-12-13.md.
Phụ thuộc — AI03-08, AI03-09. Kiểm tra đầu ra thực tế tại HEAD và thay đổi chưa commit. Nếu thiếu, ghi cụ thể và tiếp tục phần độc lập. Chỉ làm task này, thực hiện và kiểm thử trực tiếp, không dừng ở kế hoạch. Không ghi lên gian hàng hoặc DB vận hành.

Triển khai lớp điều phối scan và cổng quyền theo variant, connection, trạng thái chuyển giao. Sử dụng lại client, store credential và hạ tầng job.
1. Lưu snapshot staging có raw được phép, normalized, external IDs dạng chuỗi, mã gốc, trạng thái, ảnh, giá, stock observation, scope, nguồn, UTC, fingerprint, last seen, generation. Danh mục có marker hoàn thành từng kênh, phát hiện ID lặp, cursor lặp, thiếu trang, tổng thay đổi và token đổi. Không xóa mapping cũ khi lỗi. Có backoff, jitter, Retry-After, giới hạn concurrency và dừng lỗi quyền.
2. Phân biệt read-only, đã duyệt danh tính nhưng chưa activate, IMPORT_ONLY, BLOCKED, PARTIAL và ACTIVE. Không dựa riêng vào allocation_state=excluded. Chặn từ lúc enqueue và kiểm lại ngay trước side effect kể cả job cũ, manual resync, price, publish, inventory, activation, membership, allocation_core_sync, reconciliation và retry. Tách hành động chuyển giao có phê duyệt khỏi worker tự động. Mặc định giữ nguyên hành vi các kênh đã hoạt động.
3. Dựng interface đọc catalog và order theo khoảng, phân trang, detail và capabilities. Cho xử lý từng kênh độc lập. Không gọi trực tiếp import mapping cũ nếu có side effect. Giới hạn nguồn ảnh HTTPS cho phép, xác minh DNS/IP mỗi lần kết nối và redirect, chặn mạng riêng, giới hạn byte, pixel, MIME, timeout. Ảnh lỗi có lý do và fallback.

Nghiệm thu — Dùng fake transport ghi nhận mọi request. Với một listing mới tồn 0 và tồn trên sàn dương, test tất cả đường ghi đều không phát lệnh. Giữ kênh active vẫn ghi hợp lệ. Thử 429, 5xx, 403, mất trang, URL ảnh nội bộ/redirect và job cũ. Test DB xác minh không đổi số dư hoặc outbox tồn.
Đối chiếu AT06, AT07, AT13, AT14, AT16, AT18, AT21, AT22. Chạy test đúng phạm vi, ghi biên bản ai03/progress/AI03-10.md theo hướng dẫn. Trả lời tiếng Việt, nêu file đã làm, bằng chứng, phần chưa kiểm chứng và điều kiện để tiếp tục.
```

<a id="ai03-11"></a>

## AI03-11 · Adapter Shopify cho biến thể, nháp và đơn

```text
Thực hiện AI03-11 · Adapter Shopify cho biến thể, nháp và đơn trong repo OctoFlow.
Đọc docs/ai/listing-allocation/AI03-PROMPTS.md phần Quy ước chung, Kiểm tra và bàn giao, task này cùng các ca nghiệm thu liên quan. Trong cùng thư mục đọc TASK-AI-03-MULTICHANNEL-ONBOARDING.md và AI03-API-EVIDENCE-2026-12-13.md.
Phụ thuộc — AI03-10. Kiểm tra đầu ra thực tế tại HEAD và thay đổi chưa commit. Nếu thiếu, ghi cụ thể và tiếp tục phần độc lập. Chỉ làm task này, thực hiện và kiểm thử trực tiếp, không dừng ở kế hoạch. Không ghi lên gian hàng hoặc DB vận hành.

Tích hợp adapter đọc vào worker onboarding của task 10, gồm danh mục và đơn theo khoảng thời gian. Chỉ dùng credential phía server, kiểm tra API version và quyền thực tế. Không gọi luồng tạo đơn, backfill cũ có hạch toán, import mapping hay ghi sàn. Ánh xạ về hợp đồng task 01, lưu checkpoint, raw tối thiểu và khoảng dữ liệu thực đọc được. Viết contract test với HTTP fixture đã che thông tin và kiểm thử worker → staging. Phân biệt trang trống hợp lệ, không có quyền và dữ liệu chưa đầy đủ.
1. Tái sử dụng shopify/products.go, mapping.go, orders.go. GraphQL productVariants theo cursor, lấy Shop/Product/Variant/InventoryItem/Location GID, SKU, options, vendor, barcode, mô tả, ảnh cha và ảnh biến thể khi có, giá, currency, trạng thái và tồn từng location. Không gộp kho ngoài phạm vi. DRAFT và SKU trống vẫn hiển thị để so sánh, chưa được ghi tồn.
2. Đọc orders theo ngày tạo do seller chọn, bù theo updated_at, đọc detail và phân trang lineItems tới hết. Ghi scope thực tế, giới hạn lịch sử mặc định thường là 60 ngày và quyền mở rộng khi có, không khẳng định có lịch sử chỉ vì HTTP thành công. Ghi test flag và redaction. Không bỏ các giới hạn development/sandbox, location, quyền đọc/ghi hiện có.
3. Phân biệt lỗi GraphQL từng trường dù HTTP 200, cost throttle và cursor thiếu.

Nghiệm thu — Fixture ACTIVE, DRAFT thiếu SKU, nhiều location, order test, scope thiếu, hai trang dòng đơn, trang cuối lỗi. Đối chiếu ví dụ 44 biến thể trong biên bản như mốc lịch sử, không hard-code tổng. Đơn thiếu dòng không được hoàn tất.
Đối chiếu AT07, AT09, AT13, AT18, AT20. Chạy test đúng phạm vi, ghi biên bản ai03/progress/AI03-11.md theo hướng dẫn. Trả lời tiếng Việt, nêu file đã làm, bằng chứng, phần chưa kiểm chứng và điều kiện để tiếp tục.
```

<a id="ai03-12"></a>

## AI03-12 · Adapter WooCommerce cho sản phẩm đơn và variation

```text
Thực hiện AI03-12 · Adapter WooCommerce cho sản phẩm đơn và variation trong repo OctoFlow.
Đọc docs/ai/listing-allocation/AI03-PROMPTS.md phần Quy ước chung, Kiểm tra và bàn giao, task này cùng các ca nghiệm thu liên quan. Trong cùng thư mục đọc TASK-AI-03-MULTICHANNEL-ONBOARDING.md và AI03-API-EVIDENCE-2026-12-13.md.
Phụ thuộc — AI03-10. Kiểm tra đầu ra thực tế tại HEAD và thay đổi chưa commit. Nếu thiếu, ghi cụ thể và tiếp tục phần độc lập. Chỉ làm task này, thực hiện và kiểm thử trực tiếp, không dừng ở kế hoạch. Không ghi lên gian hàng hoặc DB vận hành.

Tích hợp adapter đọc vào worker onboarding của task 10, gồm danh mục và đơn theo khoảng thời gian. Chỉ dùng credential phía server, kiểm tra API version và quyền thực tế. Không gọi luồng tạo đơn, backfill cũ có hạch toán, import mapping hay ghi sàn. Ánh xạ về hợp đồng task 01, lưu checkpoint, raw tối thiểu và khoảng dữ liệu thực đọc được. Viết contract test với HTTP fixture đã che thông tin và kiểm thử worker → staging. Phân biệt trang trống hợp lệ, không có quyền và dữ liệu chưa đầy đủ.
1. Xem woocommerce/catalog.go, products.go, client.go và các reader đơn hiện tại. Đọc products với status=any và products/{id}/variations. Kiểm tra X-WP-TotalPages, thiếu header, trang lặp, parent/variation ID và site identity. Giữ wc:p:{id} hoặc wc:v:{parent}:{variation}. Lấy mô tả, ảnh, attributes Việt/Anh, global_unique_id nếu có, price, VND và stock mode.
2. DRAFT, SKU rỗng, khác giá, parent quản lý chung tồn, backorders và thiếu quyền phải có lý do riêng cho nhận diện và điều kiện vận hành. Không tự sửa SKU hay giá. Giữ cơ chế OAuth ký request HTTP nội bộ dev, không hạ chuẩn kiểm tra host.
3. GET orders với after/before, lọc modified nếu phiên bản hỗ trợ, kiểm tra GMT và múi giờ shop, order detail, line items, refund, thuế, phí, giá cũ. Không suy trạng thái giao hàng chỉ từ thanh toán.

Nghiệm thu — Test sản phẩm đơn, variation, nháp, parent stock, backorder, header sai, đơn on-hold và đơn có giá khác hiện tại. Truy vấn ở biên thời gian không bỏ sót hoặc nhân đôi. Không để dữ liệu đơn lộ trong log.
Đối chiếu AT06, AT07, AT09, AT10, AT13, AT16, AT18. Chạy test đúng phạm vi, ghi biên bản ai03/progress/AI03-12.md theo hướng dẫn. Trả lời tiếng Việt, nêu file đã làm, bằng chứng, phần chưa kiểm chứng và điều kiện để tiếp tục.
```

<a id="ai03-13"></a>

## AI03-13 · Adapter Lazada theo từng seller và trạng thái dòng đơn

```text
Thực hiện AI03-13 · Adapter Lazada theo từng seller và trạng thái dòng đơn trong repo OctoFlow.
Đọc docs/ai/listing-allocation/AI03-PROMPTS.md phần Quy ước chung, Kiểm tra và bàn giao, task này cùng các ca nghiệm thu liên quan. Trong cùng thư mục đọc TASK-AI-03-MULTICHANNEL-ONBOARDING.md và AI03-API-EVIDENCE-2026-12-13.md.
Phụ thuộc — AI03-10. Kiểm tra đầu ra thực tế tại HEAD và thay đổi chưa commit. Nếu thiếu, ghi cụ thể và tiếp tục phần độc lập. Chỉ làm task này, thực hiện và kiểm thử trực tiếp, không dừng ở kế hoạch. Không ghi lên gian hàng hoặc DB vận hành.

Tích hợp adapter đọc vào worker onboarding của task 10, gồm danh mục và đơn theo khoảng thời gian. Chỉ dùng credential phía server, kiểm tra API version và quyền thực tế. Không gọi luồng tạo đơn, backfill cũ có hạch toán, import mapping hay ghi sàn. Ánh xạ về hợp đồng task 01, lưu checkpoint, raw tối thiểu và khoảng dữ liệu thực đọc được. Viết contract test với HTTP fixture đã che thông tin và kiểm thử worker → staging. Phân biệt trang trống hợp lệ, không có quyền và dữ liệu chưa đầy đủ.
1. Tái sử dụng lazada/client.go, repository.go, mapping.go và orders.go. Chọn connection cụ thể, không suy từ tên Lazada. Dùng /products/get filter=all với offset/limit và /product/item/get khi cần. Giữ ItemId, SkuId, SellerSku, tình trạng, thuộc tính, ảnh, kho, sellable, withhold, occupy và FBL. Không xem draftId là ItemId. Đánh dấu đọc nháp chưa được xác minh, tránh lặp filter=draft trả lỗi 36.
2. Dùng /orders/get theo cửa sổ phù hợp, /order/get và /order/items/get. Nếu gom request phải xác minh giới hạn hiện hành. Giữ trạng thái theo order item ID, số lượng, giá, discount, payment, hủy/hoàn, partial shipped và warehouse. Không áp trạng thái header cho mọi dòng.
3. Phân biệt hai seller cùng mã. Bảo toàn chữ ký, country, token refresh hợp lệ, kê khai thiếu quyền. Test ordinal ID lớn dưới dạng chuỗi.

Nghiệm thu — Fixture gồm 9 trang 403 sản phẩm, seller khác chỉ 6, ID bị lặp, tổng thay đổi, FBL, seller SKU khác Core, đơn trước ngày kết nối có 3 dòng, đơn mixed status và dòng bị thiếu. Hai tài khoản không lẫn dữ liệu. Không giả lập đọc được nháp Lazada.
Đối chiếu AT06, AT07, AT09, AT10, AT13, AT15, AT16, AT18. Chạy test đúng phạm vi, ghi biên bản ai03/progress/AI03-13.md theo hướng dẫn. Trả lời tiếng Việt, nêu file đã làm, bằng chứng, phần chưa kiểm chứng và điều kiện để tiếp tục.
```

<a id="ai03-14"></a>

## AI03-14 · Adapter Tiki và xử lý phạm vi shop an toàn

```text
Thực hiện AI03-14 · Adapter Tiki và xử lý phạm vi shop an toàn trong repo OctoFlow.
Đọc docs/ai/listing-allocation/AI03-PROMPTS.md phần Quy ước chung, Kiểm tra và bàn giao, task này cùng các ca nghiệm thu liên quan. Trong cùng thư mục đọc TASK-AI-03-MULTICHANNEL-ONBOARDING.md và AI03-API-EVIDENCE-2026-12-13.md.
Phụ thuộc — AI03-10. Kiểm tra đầu ra thực tế tại HEAD và thay đổi chưa commit. Nếu thiếu, ghi cụ thể và tiếp tục phần độc lập. Chỉ làm task này, thực hiện và kiểm thử trực tiếp, không dừng ở kế hoạch. Không ghi lên gian hàng hoặc DB vận hành.

Tích hợp adapter đọc vào worker onboarding của task 10, gồm danh mục và đơn theo khoảng thời gian. Chỉ dùng credential phía server, kiểm tra API version và quyền thực tế. Không gọi luồng tạo đơn, backfill cũ có hạch toán, import mapping hay ghi sàn. Ánh xạ về hợp đồng task 01, lưu checkpoint, raw tối thiểu và khoảng dữ liệu thực đọc được. Viết contract test với HTTP fixture đã che thông tin và kiểm thử worker → staging. Phân biệt trang trống hợp lệ, không có quyền và dữ liệu chưa đầy đủ.
1. Xem tiki/repository.go, catalog.go, mapping.go, inventory_scope.go, create_retry.go và order_worker.go. Tái hiện TIKI_SINGLE_SHOP_REQUIRED bằng DB test hai shop. Xác minh cách liên kết người dùng, channel, shop, seller, SID, fingerprint và generation. Giữ MVP một shop. Dùng môi trường test cô lập một shop để hoàn thiện luồng hợp lệ. Nếu không chứng minh duy nhất phạm vi, trả lỗi có hướng xử lý, không gỡ guard hoặc tự xóa shop. Tách rõ kết quả gọi API và kết quả qua repository.
2. Đọc /integration/v2.1/products?include=inventory, detail và paging. Lưu product_id, SKU Tiki, original_sku, parent, attributes, ảnh, inventory_type và kho. Đọc riêng /integration/v2/requests?include=products và detail cho create_product trạng thái drafted. Khóa bằng request ID dạng chuỗi, không coi product_id dự kiến đã có hiệu lực. Chống trùng khi yêu cầu được duyệt và xuất hiện trong catalog. Không cấp quyền ghi theo permission đọc tồn.
3. Đọc /integration/v2/orders theo khoảng và chi tiết theo code, kiểm tra items, status history, loại fulfillment và timezone. Tách queue live khỏi đọc lịch sử, không ACK trước khi lưu bền.

Nghiệm thu — Test 7 biến thể, nháp có request ID 19 chữ số, detail sản phẩm 404 nhưng request có tên, draft chuyển approved, warehouse ngoài Core, lỗi seller/generation, hai shop bị chặn, một shop thành công, danh sách đơn rỗng hợp lệ và một đơn có detail.
Đối chiếu AT06, AT07, AT09, AT13, AT15, AT16, AT18, AT22. Chạy test đúng phạm vi, ghi biên bản ai03/progress/AI03-14.md theo hướng dẫn. Trả lời tiếng Việt, nêu file đã làm, bằng chứng, phần chưa kiểm chứng và điều kiện để tiếp tục.
```

<a id="ai03-15"></a>

## AI03-15 · Go gọi matcher, xếp nhóm và lưu quyết định

```text
Thực hiện AI03-15 · Go gọi matcher, xếp nhóm và lưu quyết định trong repo OctoFlow.
Đọc docs/ai/listing-allocation/AI03-PROMPTS.md phần Quy ước chung, Kiểm tra và bàn giao, task này cùng các ca nghiệm thu liên quan. Trong cùng thư mục đọc TASK-AI-03-MULTICHANNEL-ONBOARDING.md và AI03-API-EVIDENCE-2026-12-13.md.
Phụ thuộc — AI03-03, AI03-07, AI03-11, AI03-12, AI03-13, AI03-14. Kiểm tra đầu ra thực tế tại HEAD và thay đổi chưa commit. Nếu thiếu, ghi cụ thể và tiếp tục phần độc lập. Chỉ làm task này, thực hiện và kiểm thử trực tiếp, không dừng ở kế hoạch. Không ghi lên gian hàng hoặc DB vận hành.

Nối snapshots vào dịch vụ Python nội bộ. Dựng use case cho kho trống, kho đã có hàng và thêm một kênh.
1. Kiểm tra lại liên kết đã duyệt theo định danh ngoài, thu gọn nếu còn đúng. Nếu thay đổi chứng cứ, đánh dấu cần xác minh. Tìm Core trước, sau đó liên kết chéo giữa các listing staging. Không tự hợp nhất SKU Core có lịch sử. Tách cha và biến thể, cho chọn nguồn metadata ưu tiên theo nhóm.
2. Go giới hạn tập ứng viên, xác minh scope, phiên bản model, digest, ID, số lượng, score hữu hạn và loại score. Kiểm tra luật cứng lại khi xếp nhóm và khi duyệt. Không ghép bắc cầu. Timeout, ID lạ, payload lỗi hoặc model chưa có thì từ chối output và giữ exact/manual. Không dùng score thấp để tự tạo.
3. GET candidates có phân trang/lọc, POST decisions với match/create/skip/split/chọn lại, xem trước thay đổi và duyệt lô danh sách ID cụ thể. Kiểm tra RBAC, revision, chống ghi đè từ tab cũ. Lưu actor, evidence, model, old/new IDs và phản hồi. Skip không phải nhãn âm. Chỉ xuất bộ phản hồi đã kiểm duyệt để huấn luyện lại theo đợt.

Nghiệm thu — Test hai người cùng duyệt, nhầm tài khoản, AI trả UUID có thật ngoài pool, score NaN, timeout, no-match, xung đột trong nhóm, ảnh giống khác size. Kiểm tra thao tác review không ghi Core hoặc ghi sàn. Bàn giao API và test schema cho Seller.
Đối chiếu AT01, AT02, AT03, AT04, AT05, AT06, AT18, AT19, AT22. Chạy test đúng phạm vi, ghi biên bản ai03/progress/AI03-15.md theo hướng dẫn. Trả lời tiếng Việt, nêu file đã làm, bằng chứng, phần chưa kiểm chứng và điều kiện để tiếp tục.
```

<a id="ai03-16"></a>

## AI03-16 · Giao diện quét và đối chiếu trong Trợ lý AI

```text
Thực hiện AI03-16 · Giao diện quét và đối chiếu trong Trợ lý AI trong repo OctoFlow.
Đọc docs/ai/listing-allocation/AI03-PROMPTS.md phần Quy ước chung, Kiểm tra và bàn giao, task này cùng các ca nghiệm thu liên quan. Trong cùng thư mục đọc TASK-AI-03-MULTICHANNEL-ONBOARDING.md và AI03-API-EVIDENCE-2026-12-13.md.
Phụ thuộc — AI03-15. Kiểm tra đầu ra thực tế tại HEAD và thay đổi chưa commit. Nếu thiếu, ghi cụ thể và tiếp tục phần độc lập. Chỉ làm task này, thực hiện và kiểm thử trực tiếp, không dừng ở kế hoạch. Không ghi lên gian hàng hoặc DB vận hành.

Tích hợp vào apps/seller/src/features/ai/AIPage.tsx và AISectionTabs, theo app/routes.ts, sidebar Trợ lý AI hiện có và design system. Tách component nghiệp vụ theo convention. Không đổi luồng đăng sản phẩm hiện tại. Dùng API typed có dữ liệu thật.
1. Thẻ Đối chiếu sản phẩm, Quét các kênh, lịch sử, tiếp tục phiên, chọn đúng gian hàng và khoảng ngày theo giờ Việt Nam. Hiển thị quyền, tiến độ từng kênh, số trang, dữ liệu thiếu, retry/cancel. Cả hai bên trống thì dẫn tới tạo sản phẩm. Không khởi động scan khi mở trang.
2. Bảng tổng quan có bộ lọc, tìm kiếm, phân trang, phân biệt tổng listing và nhóm biến thể. Gộp các cột theo kênh, xem chi tiết cạnh nhau gồm ảnh, mã, tên, màu, size, giá và tồn quan sát. Hiển thị top 3–5, lý do, nguồn dữ liệu, nháp, xung đột, AI không sẵn sàng và trạng thái không đủ bằng chứng. Không hiển thị cosine dưới dạng % tin cậy.
3. Cho tìm SKU thủ công, đổi nhóm, tạo SKU, chỉnh metadata nội bộ, chọn nguồn, bỏ qua, tách, sửa quyết định. Chọn sẵn chỉ khi đạt tiêu chí, duyệt lô hiện rõ phạm vi và tổng. Mọi mapping mới phải xác nhận. Không cho lách luật chặn. Màn xác nhận cuối nối task 17.

Nghiệm thu — Vitest cho loading/empty/error/partial/stale/permission, điều hướng bàn phím, màn hình nhỏ, reload không mất phiên. Kiểm tra trực quan trên desktop/mobile. Dùng dữ liệu giả chỉ trong test. Đo thời gian thao tác và số lần sửa theo phiên có kiểm soát, không log PII.
Đối chiếu AT01, AT02, AT03, AT04, AT05, AT06, AT07, AT18, AT19, AT22. Chạy test đúng phạm vi, ghi biên bản ai03/progress/AI03-16.md theo hướng dẫn. Trả lời tiếng Việt, nêu file đã làm, bằng chứng, phần chưa kiểm chứng và điều kiện để tiếp tục.
```

<a id="ai03-17"></a>

## AI03-17 · Duyệt và ghi danh mục, chưa kích hoạt đồng bộ

```text
Thực hiện AI03-17 · Duyệt và ghi danh mục, chưa kích hoạt đồng bộ trong repo OctoFlow.
Đọc docs/ai/listing-allocation/AI03-PROMPTS.md phần Quy ước chung, Kiểm tra và bàn giao, task này cùng các ca nghiệm thu liên quan. Trong cùng thư mục đọc TASK-AI-03-MULTICHANNEL-ONBOARDING.md và AI03-API-EVIDENCE-2026-12-13.md.
Phụ thuộc — AI03-10, AI03-15, AI03-16. Kiểm tra đầu ra thực tế tại HEAD và thay đổi chưa commit. Nếu thiếu, ghi cụ thể và tiếp tục phần độc lập. Chỉ làm task này, thực hiện và kiểm thử trực tiếp, không dừng ở kế hoạch. Không ghi lên gian hàng hoặc DB vận hành.

Hoàn thiện POST catalog/commit và nút duyệt trong Seller. Tái sử dụng logic products/create.go và import.go để tạo sản phẩm, biến thể, tồn ban đầu 0 qua service. Không ép thành CSV, không tạo hệ thống kho thứ hai.
1. Hiện bản xem trước chính xác từng sản phẩm cha, biến thể, metadata được chọn, SKU Core đề xuất, mapping ngoài và dòng không thể kích hoạt. Khóa danh sách đã xem bằng digest. Xác nhận một lần cho lô hợp lệ. Refetch và kiểm tra scope, generation và fingerprint trước transaction, kiểm lại revision trong transaction. Từ chối phần lỗi thời và báo phần cần duyệt lại.
2. Kiểm tra SKU unique và trùng thực thể khi hai phiên cùng tạo. Giữ nguyên biến thể Core được chọn. Tạo variant mới hoặc liên kết tới variant cũ, lưu external identity đầy đủ chưa active và lịch sử revision. Tôn trọng UNIQUE(channel_id,variant_id) và UNIQUE(channel_id,external_sku), độ dài, mã trống, duplicate cùng kênh. Lưu ca chưa biểu diễn được ở staging kèm lý do, không bịa mã.
3. Chỉ ghi qua Core transaction với audit và khóa chống lặp. Không gọi sàn trong transaction, không phát event khiến worker tự đăng, sửa giá, phân bổ hoặc đẩy zero. Ghi checkpoint cho từng lô và hiển thị kết quả tiếp tục được.

Nghiệm thu — AT01 phải tạo đúng 1 variant và 4 liên kết giữ mã gốc. Thử hai tab tạo trùng, lỗi giữa transaction, retry cùng key, đổi token sau preview, dữ liệu nguồn đổi, SKU quá dài. Xác minh không có ghi sàn, tồn hoặc quota cũ không đổi. Quét lại không tạo thêm variant.
Đối chiếu AT01, AT04, AT05, AT06, AT07, AT18, AT22. Chạy test đúng phạm vi, ghi biên bản ai03/progress/AI03-17.md theo hướng dẫn. Trả lời tiếng Việt, nêu file đã làm, bằng chứng, phần chưa kiểm chứng và điều kiện để tiếp tục.
```

<a id="ai03-18"></a>

## AI03-18 · Cho phép SKU ngoài khác SKU Core trên toàn luồng

```text
Thực hiện AI03-18 · Cho phép SKU ngoài khác SKU Core trên toàn luồng trong repo OctoFlow.
Đọc docs/ai/listing-allocation/AI03-PROMPTS.md phần Quy ước chung, Kiểm tra và bàn giao, task này cùng các ca nghiệm thu liên quan. Trong cùng thư mục đọc TASK-AI-03-MULTICHANNEL-ONBOARDING.md và AI03-API-EVIDENCE-2026-12-13.md.
Phụ thuộc — AI03-17. Kiểm tra đầu ra thực tế tại HEAD và thay đổi chưa commit. Nếu thiếu, ghi cụ thể và tiếp tục phần độc lập. Chỉ làm task này, thực hiện và kiểm thử trực tiếp, không dừng ở kế hoạch. Không ghi lên gian hàng hoặc DB vận hành.

Thay giả định bằng nhau của hai chuỗi SKU bằng kiểm tra quan hệ định danh đã duyệt trong toàn bộ đường vận hành. Bắt đầu từ lazada/inventory.go, tiki/inventory_scope.go, orders/inbound.go, shopify/adapter.go, woocommerce/catalog.go và bảng audit task 01.
1. Tạo resolver dùng chung với kiểm tra riêng từng adapter. Khóa theo shop, channel account, remote product và variant, mã quan sát lại, phiên bản mapping, generation, inventory item, location/warehouse và policy. Ưu tiên ID ngoài. SKU khác Core được phép chỉ khi quan hệ đã xác minh. ID đổi, SKU tái sử dụng, location sai hoặc thiếu bằng chứng phải dừng, không fallback mù theo SKU.
2. Audit mapping reader, poller, webhook, inbound, fulfillment, cancellation, sync tồn, publisher, pricing, reconciliation, allocation và retry. Giữ luồng exact cũ, bán POS, các guard quyền ghi, sandbox và zero baseline. Mapping chưa activate vẫn chặn tác động.
3. Ghi bảng trước/sau từng điều kiện, đường gọi và test chứng minh. Không mở rộng quyền đăng/chỉnh sửa trên sàn.

Nghiệm thu — Contract test 4 kênh với fake API xác nhận đúng ID đích và payload ngoài khi SKU khác. Thêm ca trùng seller SKU giữa tài khoản, sai seller/generation/location, bản nháp, FBL, parent stock, ID đổi, alias chưa duyệt, legacy exact. Mọi ca sai bị từ chối trước side effect.
Đối chiếu AT06, AT15, AT16, AT18, AT22. Chạy test đúng phạm vi, ghi biên bản ai03/progress/AI03-18.md theo hướng dẫn. Trả lời tiếng Việt, nêu file đã làm, bằng chứng, phần chưa kiểm chứng và điều kiện để tiếp tục.
```

<a id="ai03-19"></a>

## AI03-19 · Nhập lịch sử đơn tách khỏi luồng bán hàng

```text
Thực hiện AI03-19 · Nhập lịch sử đơn tách khỏi luồng bán hàng trong repo OctoFlow.
Đọc docs/ai/listing-allocation/AI03-PROMPTS.md phần Quy ước chung, Kiểm tra và bàn giao, task này cùng các ca nghiệm thu liên quan. Trong cùng thư mục đọc TASK-AI-03-MULTICHANNEL-ONBOARDING.md và AI03-API-EVIDENCE-2026-12-13.md.
Phụ thuộc — AI03-09, AI03-11, AI03-12, AI03-13, AI03-14, AI03-17, AI03-18. Kiểm tra đầu ra thực tế tại HEAD và thay đổi chưa commit. Nếu thiếu, ghi cụ thể và tiếp tục phần độc lập. Chỉ làm task này, thực hiện và kiểm thử trực tiếp, không dừng ở kế hoạch. Không ghi lên gian hàng hoặc DB vận hành.

Xây HistoricalOrderImportService cùng POST orders/backfill có quyền, khoảng ngày, tiến độ, resume và báo cáo. Dùng registry task 09 và adapter từng kênh. Đối chiếu 00005_orders.sql, 00065_order_commercial_snapshots.sql, orders/service.go, inbound.go và returns.go.
1. Lưu header và lines lịch sử riêng, liên kết registry với đơn đã có hoặc sẽ tiếp quản. Không tạo reservation giả hoặc gọi luồng sale. Một dòng thuộc phạm vi thì giữ toàn bộ đơn, cả listing đã xóa và unresolved. Nếu thiếu trang dòng thì quarantine, không ghi nhận hoàn tất. Lưu giá, tiền tệ, tổng tiền, thuế, giảm giá, phí, thanh toán, fulfillment, hủy, hoàn, timestamp nguồn, line ID và revision. Không tính lại theo giá Core.
2. Chọn revision hợp lệ mới nhất, giữ dấu vết cũ và chống trùng xuyên live. Phân loại theo nghĩa vụ thực tế từng dòng, không chỉ theo ngày. Đã đóng chỉ quan sát. Đang mở chờ đối soát. Mixed, chứng cứ thiếu hoặc kho khác thì khóa phần liên quan. Refund/cancel đến muộn chỉ cập nhật quan sát. Hàng hoàn nhận thật cần command hợp lệ có nguồn gốc, quyền và idempotency.
3. Ghi coverage từng cửa sổ, quyền bị giới hạn, dòng không map và nguồn test. Cung cấp cách nối SKU lịch sử đã xác minh có audit, không suy diễn nghĩa vụ tồn từ AI.

Nghiệm thu — So sánh trước/sau balance, version, reservations, stock movements và outbox tồn khi import lần 1, lần 2, retry và nhận event cũ. Phải không đổi. Test một đơn hai dòng cùng SKU khác giá, một dòng chưa map, đơn đã có trong Core, order ID trùng khác seller, hoàn tiền và nhận hàng hoàn hợp lệ đúng một lần.
Đối chiếu AT08, AT09, AT10, AT11, AT12, AT13, AT17, AT20. Chạy test đúng phạm vi, ghi biên bản ai03/progress/AI03-19.md theo hướng dẫn. Trả lời tiếng Việt, nêu file đã làm, bằng chứng, phần chưa kiểm chứng và điều kiện để tiếp tục.
```

<a id="ai03-20"></a>

## AI03-20 · Hợp nhất màn Orders, tìm kiếm, export và báo cáo

```text
Thực hiện AI03-20 · Hợp nhất màn Orders, tìm kiếm, export và báo cáo trong repo OctoFlow.
Đọc docs/ai/listing-allocation/AI03-PROMPTS.md phần Quy ước chung, Kiểm tra và bàn giao, task này cùng các ca nghiệm thu liên quan. Trong cùng thư mục đọc TASK-AI-03-MULTICHANNEL-ONBOARDING.md và AI03-API-EVIDENCE-2026-12-13.md.
Phụ thuộc — AI03-19. Kiểm tra đầu ra thực tế tại HEAD và thay đổi chưa commit. Nếu thiếu, ghi cụ thể và tiếp tục phần độc lập. Chỉ làm task này, thực hiện và kiểm thử trực tiếp, không dừng ở kế hoạch. Không ghi lên gian hàng hoặc DB vận hành.

Tạo read model thống nhất giữa lịch sử, đơn mở được tiếp quản và live trong API Orders, apps/seller/src/features/orders và reports. Dùng registry trả một đơn logic, một đường dẫn ổn định. Khi chuyển từ lịch sử sang Core, giữ liên kết giá và dòng gốc.
1. Danh sách có phân trang ổn định, tổng đúng, lọc shop/kênh, trạng thái, ngày nguồn, SKU Core hoặc ngoài và mã đơn. Chi tiết đủ dòng và trạng thái unresolved, giá tại lúc mua, trạng thái thanh toán/giao/hủy/hoàn, mốc thời gian và nguồn nhập. Cho nối SKU lịch sử qua quyết định có audit.
2. Phân biệt đơn chỉ xem và đơn có thể vận hành. Kiểm tra quyền ở backend cho mọi command, không chỉ ẩn nút. Không replay bán/hủy/hoàn khi xem. Export và báo cáo dùng chung logic dedup, tiền tệ, phạm vi và ngày. Không cộng số tiền nhiều tiền tệ, không làm lệch POS.
3. Trình bày rõ tổng đọc được, số lịch sử, đơn mở, lỗi, khoảng trống và giới hạn API. Điều hướng từ phiên onboarding tới đúng bộ lọc và quay lại.

Nghiệm thu — Test API, DB và UI cho đơn vừa xuất hiện ở hai nguồn, phân trang cùng timestamp, SKU cũ đã đổi, giá khác hiện tại, dòng chưa map và chống đọc chéo shop. So sánh số lượng và tổng tiền UI, export, báo cáo. Replay không tạo dòng báo cáo thứ hai.
Đối chiếu AT08, AT09, AT10, AT11, AT17, AT18, AT20. Chạy test đúng phạm vi, ghi biên bản ai03/progress/AI03-20.md theo hướng dẫn. Trả lời tiếng Việt, nêu file đã làm, bằng chứng, phần chưa kiểm chứng và điều kiện để tiếp tục.
```

<a id="ai03-21"></a>

## AI03-21 · Cấp dữ liệu bán hàng đúng định nghĩa AI-01/02

```text
Thực hiện AI03-21 · Cấp dữ liệu bán hàng đúng định nghĩa AI-01/02 trong repo OctoFlow.
Đọc docs/ai/listing-allocation/AI03-PROMPTS.md phần Quy ước chung, Kiểm tra và bàn giao, task này cùng các ca nghiệm thu liên quan. Trong cùng thư mục đọc TASK-AI-03-MULTICHANNEL-ONBOARDING.md và AI03-API-EVIDENCE-2026-12-13.md.
Phụ thuộc — AI03-19, AI03-20. Kiểm tra đầu ra thực tế tại HEAD và thay đổi chưa commit. Nếu thiếu, ghi cụ thể và tiếp tục phần độc lập. Chỉ làm task này, thực hiện và kiểm thử trực tiếp, không dừng ở kế hoạch. Không ghi lên gian hàng hoặc DB vận hành.

Đọc TASK-AI-01-AI-02-24H.md mục T02.3 trước khi code. Tích hợp nguồn lịch sử và live bằng read model hoặc export có phiên bản. Không đổi target của AI-01/02 hoặc khởi chạy phân bổ sau onboarding.
1. Đầu vào có shop, tài khoản, môi trường, variant, listing, mapping revision, khoảng UTC, as-of và provenance. Dùng cả event time và thời điểm hệ thống biết. Chống trùng theo order, line, revision. Không backdate mapping vừa duyệt. Xử lý mapping A → B → A, đổi seller, hủy muộn và replay.
2. Đếm số chiếc hợp lệ, trừ phần hủy biết tại mốc, tách trả hàng. Loại POS, H&M seed, test, tự mua, mô phỏng và dòng chưa đủ bằng chứng khỏi doanh số thật. Chỉ dùng dòng mapped có trạng thái hợp lệ, báo riêng phần loại. Phân biệt 0 thật, hết quota và thiếu thông tin. Không điền 0 khi có khoảng thiếu.
3. Xuất coverage theo kênh, trạng thái khi dữ liệu không đủ và fallback hiện có. Tôn trọng mốc T, T+24h, T+48h và giới hạn độ mới quan sát theo đặc tả hiện hành. Không tạo dữ liệu shop giả khi thiếu quyền.

Nghiệm thu — Golden test bán 3 chiếc trên 1 dòng, hủy một phần, hoàn sau bán, đơn test, 1 dòng chưa ghép, mapping đổi, nhập trễ, ngày thiếu Shopify và truy vấn as-of. Đối chiếu dữ liệu Orders và sales feed, giải thích số bị loại. Giữ test hồi quy AI-01/02.
Đối chiếu AT09, AT11, AT13, AT20, AT22. Chạy test đúng phạm vi, ghi biên bản ai03/progress/AI03-21.md theo hướng dẫn. Trả lời tiếng Việt, nêu file đã làm, bằng chứng, phần chưa kiểm chứng và điều kiện để tiếp tục.
```

<a id="ai03-22"></a>

## AI03-22 · Đối soát kiểm kê và xem trước chuyển giao

```text
Thực hiện AI03-22 · Đối soát kiểm kê và xem trước chuyển giao trong repo OctoFlow.
Đọc docs/ai/listing-allocation/AI03-PROMPTS.md phần Quy ước chung, Kiểm tra và bàn giao, task này cùng các ca nghiệm thu liên quan. Trong cùng thư mục đọc TASK-AI-03-MULTICHANNEL-ONBOARDING.md và AI03-API-EVIDENCE-2026-12-13.md.
Phụ thuộc — AI03-10, AI03-18, AI03-19. Kiểm tra đầu ra thực tế tại HEAD và thay đổi chưa commit. Nếu thiếu, ghi cụ thể và tiếp tục phần độc lập. Chỉ làm task này, thực hiện và kiểm thử trực tiếp, không dừng ở kế hoạch. Không ghi lên gian hàng hoặc DB vận hành.

Cài POST cutover/preview và mô hình lưu phiên bản kế hoạch. Người bán kiểm đếm hàng còn ở kho gồm hàng dành cho đơn chưa giao. Chấp nhận nhập theo từng SKU, phân biệt 0 đã đếm và chưa nhập.
1. Đối chiếu đơn mở theo từng dòng với tồn đã hạch toán, movement, reservation, hàng đã xuất, hàng giữ riêng, POS, hỏng và kho ngoài Core. Chỉ tính nghĩa vụ chưa phản ánh, không trừ lặp một khoản. Không cộng tồn các sàn. Với Core đã vận hành, trình bày sai lệch và bảo toàn số dư hiện có.
2. Hiển thị số kiểm, nghĩa vụ đã/chưa phản ánh, số dư dự kiến, lượng thực bán được theo Core, hạn mức cũ và đề xuất, phần chưa phân bổ, lỗi scope và chênh lệch. Không phục hồi thuật toán buffer/Reservation Lock đã loại. Thiếu bằng chứng, âm, giao một phần, thiếu dòng hoặc snapshot chưa đầy đủ thì chặn đúng phạm vi.
3. Tạo digest có hạn dùng gồm actor, shop, SKU, mapping, generation, version tồn, sự kiện cuối, tình trạng kho và lượng mở bán từng kênh. Đánh dấu cần kiểm soát checkout hoặc xác minh giảm trước khi tăng. Tiki cần xác nhận riêng nếu phải về 0.

Nghiệm thu — Kiểm thử đếm 50, còn 3 chưa hạch toán, 10 đã giao trong lịch sử → 47. Nếu 47 đã trừ 3 thì vẫn 47. Bốn sàn hiển thị 18+15+20+12 không được nhập thành 65. Preview không thay đổi tồn hoặc gọi API ghi. Event mới làm kế hoạch cũ hết hiệu lực.
Đối chiếu AT12, AT13, AT14, AT16, AT21, AT22. Chạy test đúng phạm vi, ghi biên bản ai03/progress/AI03-22.md theo hướng dẫn. Trả lời tiếng Việt, nêu file đã làm, bằng chứng, phần chưa kiểm chứng và điều kiện để tiếp tục.
```

<a id="ai03-23"></a>

## AI03-23 · Xác nhận chuyển giao, tiếp nhận đơn mở và đơn live

```text
Thực hiện AI03-23 · Xác nhận chuyển giao, tiếp nhận đơn mở và đơn live trong repo OctoFlow.
Đọc docs/ai/listing-allocation/AI03-PROMPTS.md phần Quy ước chung, Kiểm tra và bàn giao, task này cùng các ca nghiệm thu liên quan. Trong cùng thư mục đọc TASK-AI-03-MULTICHANNEL-ONBOARDING.md và AI03-API-EVIDENCE-2026-12-13.md.
Phụ thuộc — AI03-22. Kiểm tra đầu ra thực tế tại HEAD và thay đổi chưa commit. Nếu thiếu, ghi cụ thể và tiếp tục phần độc lập. Chỉ làm task này, thực hiện và kiểm thử trực tiếp, không dừng ở kế hoạch. Không ghi lên gian hàng hoặc DB vận hành.

Thực hiện POST cutover/confirm có quyền và idempotency qua worker, command Core và outbox. Dùng fake/sandbox có kiểm soát để thử tác động. Không thay đổi gian hàng thật trong task này.
1. Kiểm tra lại phiên đã duyệt, ledger, watermark, scope, quyền, token generation, mapping, fingerprint và version. Thu nhận sự kiện xuyên suốt, bù cửa sổ có overlap và refetch mới nhất. Người bán chọn cửa sổ chuyển giao và xác minh kiểm soát lượng đang bán. Không chứng minh được an toàn thì chỉ nhập hoặc chặn.
2. Áp dụng baseline qua lệnh Core hợp lệ có audit. Nhận quản lý đơn mở đủ bằng chứng với cùng registry và nghĩa vụ chưa ghi đúng một lần. Dùng receipt bền, khóa theo SKU/đơn và các bước phục hồi. Đơn đã phản ánh không Sell lại. Đơn mới đủ điều kiện qua CanonicalOrderEvent. Không tự restock vì refund.
3. Kiểm soát giảm lượng đang bán và đọc lại xác nhận trước khi tăng nơi khác, giữ zero baseline Tiki có duyệt riêng. Chỉ chuyển mapping đủ điều kiện sang active và membership phù hợp. Kiểm tra lại sau ghi. Không giữ SQL transaction qua mạng. Không giả định bốn sàn commit cùng lúc.
4. Khi timeout sau ghi, mất quyền, đọc lại lệch hoặc worker crash, lưu partial và checkpoint, quan sát trạng thái đích trước retry. Không tăng khi chưa xác minh nguồn, không rollback bằng ghi đè số cũ.

Nghiệm thu — Test crash tại từng bước, hai lần xác nhận cùng lúc, event trùng/muộn, confirm cũ, pending refund, đơn lẫn scope, mất quyền giữa chừng. Chứng minh 1 order identity, đúng số movement, không vượt lượng Core bán được, không reset kênh cũ. Chạy lại sau partial đến trạng thái xác minh được.
Đối chiếu AT11, AT12, AT13, AT14, AT15, AT16, AT17, AT18, AT21, AT22. Chạy test đúng phạm vi, ghi biên bản ai03/progress/AI03-23.md theo hướng dẫn. Trả lời tiếng Việt, nêu file đã làm, bằng chứng, phần chưa kiểm chứng và điều kiện để tiếp tục.
```

<a id="ai03-24"></a>

## AI03-24 · Hoàn thiện wizard từ nhập đơn đến theo dõi vận hành

```text
Thực hiện AI03-24 · Hoàn thiện wizard từ nhập đơn đến theo dõi vận hành trong repo OctoFlow.
Đọc docs/ai/listing-allocation/AI03-PROMPTS.md phần Quy ước chung, Kiểm tra và bàn giao, task này cùng các ca nghiệm thu liên quan. Trong cùng thư mục đọc TASK-AI-03-MULTICHANNEL-ONBOARDING.md và AI03-API-EVIDENCE-2026-12-13.md.
Phụ thuộc — AI03-16, AI03-17, AI03-20, AI03-21, AI03-23. Kiểm tra đầu ra thực tế tại HEAD và thay đổi chưa commit. Nếu thiếu, ghi cụ thể và tiếp tục phần độc lập. Chỉ làm task này, thực hiện và kiểm thử trực tiếp, không dừng ở kế hoạch. Không ghi lên gian hàng hoặc DB vận hành.

Hoàn thiện UI Seller kết nối mọi API đã triển khai. Dùng luồng chọn kênh → quét → đối chiếu → duyệt danh mục → nhập đơn → kiểm kê → xác nhận tiếp quản. Tôn trọng trạng thái do server trả về, không dùng local state làm bằng chứng hoàn thành.
1. Cho chọn lại khoảng ngày trong giới hạn quyền, hiển thị coverage, số đơn theo loại, lỗi từng kênh, link tới Orders, dòng chờ đối chiếu và luồng xử lý lại an toàn. Thông báo rõ nhập lịch sử không tự trừ tồn.
2. Form kiểm đếm giải thích chuẩn đếm hàng chờ giao. Bảng trước/sau theo SKU và sàn, nghĩa vụ, quota, cảnh báo và bằng chứng đọc lại. Tách nút duyệt danh mục, xác nhận chuyển giao và thao tác về zero nếu cần. Hiển thị người có quyền, thời điểm và phạm vi ngay trước thao tác. Không cho xác nhận kế hoạch cũ.
3. Hiển thị IMPORT_ONLY, BLOCKED, PARTIAL, ACTIVE theo phạm vi. Có retry an toàn, lịch sử, khôi phục phiên khi reload và quét lại. Tránh hiển thị đã đồng bộ khi mới nhập. Sau chuyển giao dẫn tới Orders và Kho. Không bật tự quét, tự dự báo hay tự phân bổ.

Nghiệm thu — Test Vitest và Playwright cho ba loại shop, quyền chỉ xem, quét trống, AI timeout, mất mạng giữa phiên, bản nháp, kiểm kê 50→47, stale preview, partial và resume. Kiểm tra desktop lẫn mobile, keyboard, thông báo và thao tác nhấn hai lần. Có ảnh minh chứng đã che thông tin.
Đối chiếu AT07, AT08, AT09, AT12, AT13, AT14, AT16, AT18, AT20, AT21, AT22. Chạy test đúng phạm vi, ghi biên bản ai03/progress/AI03-24.md theo hướng dẫn. Trả lời tiếng Việt, nêu file đã làm, bằng chứng, phần chưa kiểm chứng và điều kiện để tiếp tục.
```

<a id="ai03-25"></a>

## AI03-25 · Đo thời gian đối chiếu và chất lượng ghép

```text
Thực hiện AI03-25 · Đo thời gian đối chiếu và chất lượng ghép trong repo OctoFlow.
Đọc docs/ai/listing-allocation/AI03-PROMPTS.md phần Quy ước chung, Kiểm tra và bàn giao, task này cùng các ca nghiệm thu liên quan. Trong cùng thư mục đọc TASK-AI-03-MULTICHANNEL-ONBOARDING.md và AI03-API-EVIDENCE-2026-12-13.md.
Phụ thuộc — AI03-06, AI03-16, AI03-24. Kiểm tra đầu ra thực tế tại HEAD và thay đổi chưa commit. Nếu thiếu, ghi cụ thể và tiếp tục phần độc lập. Chỉ làm task này, thực hiện và kiểm thử trực tiếp, không dừng ở kế hoạch. Không ghi lên gian hàng hoặc DB vận hành.

Thiết kế và chạy phần thực nghiệm có thể tự động, bàn giao bộ bài cho người thử và mẫu thu thập để đo RQ1, RQ2. Không thay số đo người thật bằng thời gian automation.
1. RQ1 so quy trình mapping cũ/thủ công với AI-03. Tạo hai bộ việc khác mẫu nhưng tương đương độ khó, số dòng, ca xung đột, kênh và tỷ lệ thiếu mã. Đảo thứ tự AB/BA giữa người thử. Định nghĩa trước thời điểm bắt đầu và kết thúc khi đạt đáp án đúng. Tách chờ mạng khỏi thời gian tương tác, đếm click, ứng viên đã xem, sửa sai và lỗi còn lại.
2. Xuất tệp mẫu ẩn danh và script thống kê theo cặp, số người, tỷ lệ hoàn tất, trung vị và độ phân tán. Tỷ lệ tiết kiệm = 100 × (T_thủ_công − T_AI) / T_thủ_công, xử lý mẫu thiếu và mẫu số 0. Báo giới hạn nếu chỉ có thành viên nhóm.
3. RQ2 lấy dự đoán đã khóa ở task 06, kiểm tra cùng split và pool. Báo ΔF1 = F1_có_ảnh − F1_không_ảnh, chênh lệch precision tại cùng coverage, lỗi size/màu, tốc độ và nhóm ảnh thiếu. Đánh giá theo family khi lấy khoảng tin cậy. Không điều chỉnh theo test.

Nghiệm thu — Có script, dữ liệu minh họa đánh dấu synthetic, mẫu bảng kết quả và báo cáo tách phần chưa đo. Nếu chưa có người thử, ghi NOT_RUN cho nghiên cứu người dùng. Không kết luận tiết kiệm thời gian hoặc ảnh giúp nếu chưa có bằng chứng.
Đối chiếu AT01, AT02, AT03, AT04, AT05, AT06, AT19. Chạy test đúng phạm vi, ghi biên bản ai03/progress/AI03-25.md theo hướng dẫn. Trả lời tiếng Việt, nêu file đã làm, bằng chứng, phần chưa kiểm chứng và điều kiện để tiếp tục.
```

<a id="ai03-26"></a>

## AI03-26 · Nghiệm thu toàn hệ thống và chuẩn bị demo bảo vệ

```text
Thực hiện AI03-26 · Nghiệm thu toàn hệ thống và chuẩn bị demo bảo vệ trong repo OctoFlow.
Đọc docs/ai/listing-allocation/AI03-PROMPTS.md phần Quy ước chung, Kiểm tra và bàn giao, task này cùng các ca nghiệm thu liên quan. Trong cùng thư mục đọc TASK-AI-03-MULTICHANNEL-ONBOARDING.md và AI03-API-EVIDENCE-2026-12-13.md.
Phụ thuộc — AI03-01 đến AI03-25. Kiểm tra đầu ra thực tế tại HEAD và thay đổi chưa commit. Nếu thiếu, ghi cụ thể và tiếp tục phần độc lập. Chỉ làm task này, thực hiện và kiểm thử trực tiếp, không dừng ở kế hoạch. Không ghi lên gian hàng hoặc DB vận hành.

Thực hiện vòng kiểm tra cuối với bản build hiện tại. Đọc toàn bộ ma trận cuối tài liệu. Đối chiếu từng yêu cầu với code và hành vi quan sát được. Bổ sung test còn thiếu, sửa lỗi trong phạm vi AI-03 và chạy lại. Không gán PASS theo tên test hoặc theo biên bản cũ.
1. Chạy unit, contract, DB integration, OpenAPI, frontend build, E2E và benchmark đã khóa. Lập bảng AT01–AT22 gồm precondition, hành động, expected, actual, test path, lệnh, môi trường, hash build, evidence và trạng thái. Báo riêng mỗi sàn và từng seller. Tách fixture, development, sandbox và production chỉ đọc. Không tự tạo giao dịch/đơn giả trên production.
2. Demo hai chiều. Nhóm A có liên kết do OctoFlow đăng, quét lại giữ nguyên. Nhóm B tồn tại độc lập, dùng 4 SKU khác nhau, thêm mẫu cùng ảnh khác size, trường hợp thiếu chứng cứ, no-match, đơn nhiều dòng và đơn mở. Dùng fixture hợp lệ khi nháp một kênh không đọc được, ghi rõ phần mô phỏng. Không xóa mapping để dựng demo.
3. Xác nhận → nhập đơn lịch sử → so tồn trước/sau → kiểm 50 và trừ nghĩa vụ 3 một lần → chuyển giao → nhận đơn mới trong môi trường test → đọc lại quota → quét lại. Không có SKU mới, đơn trùng hoặc movement do lần quét lại. Kiểm tra hồi quy xuất bản, POS và AI-01/02.
4. Bàn giao hướng dẫn chạy từ đầu, biến môi trường mẫu, migration, phục hồi partial, giới hạn từng sàn, kịch bản 5–7 phút, model card, báo cáo hai câu hỏi nghiên cứu và danh sách nợ. Không ghi token/PII hoặc dữ liệu hạn chế vào ảnh, log, repository.

Nghiệm thu — Báo kết luận riêng cho chức năng, mô hình và kiểm chứng runtime. Nêu rõ ca fail, blocked, skipped, chưa chạy và cách tái hiện. Không tuyên bố hoàn tất đủ 4 kênh nếu chưa có bằng chứng phù hợp. Chỉ coi đủ điều kiện vận hành khi các bất biến an toàn đã được kiểm chứng.
Đối chiếu AT01–AT22. Chạy test đúng phạm vi, ghi biên bản ai03/progress/AI03-26.md theo hướng dẫn. Trả lời tiếng Việt, nêu file đã làm, bằng chứng, phần chưa kiểm chứng và điều kiện để tiếp tục.
```

<a id="nghiem-thu"></a>

## Ma trận nghiệm thu

Giữ mã và nội dung 22 tình huống từ đặc tả ban đầu. Cột cuối là các task chuẩn bị bằng chứng. AI03-26 phải chạy lại cả 22 ca.

| ID | Kịch bản | Kỳ vọng | Task |
|---|---|---|---|
| AT01 | Shop mới, 4 kênh cùng variant khác SKU | Một Core variant sau xác nhận, 4 mapping giữ IDs/mã gốc; không push trong staging | 01, 04, 15, 16, 17, 25 |
| AT02 | Cùng ảnh/mẫu, size 39 và 40 | Không gộp; hard conflict hiển thị | 02, 03, 04, 05, 06, 15, 16, 25 |
| AT03 | Thiếu size, tên gần giống | Review/abstain; không tự match | 02, 03, 04, 05, 06, 07, 15, 16, 25 |
| AT04 | SKU exact nhưng khác màu | Block conflict; exact không override | 02, 03, 04, 05, 15, 16, 17, 25 |
| AT05 | Listing mới không có candidate | Seller xác nhận tạo; không tạo duplicate | 02, 04, 05, 15, 16, 17, 25 |
| AT06 | Hai listing một kênh cùng variant, mã ngoài thiếu/trùng | Stage và báo giới hạn schema; không bypass uniqueness | 02, 03, 10, 12, 13, 14, 15, 16, 17, 18, 25 |
| AT07 | Catalog page thiếu, API timeout/rate limit, token đổi | Resume/retry hoặc blocked; không xóa mapping cũ; stale commit bị từ chối | 01, 08, 10, 11, 12, 13, 14, 16, 17, 24 |
| AT08 | Import đơn hoàn tất đã bán, chạy lại nhiều lần | 1 order identity, đầy đủ dòng, tồn/version/movement/outbox tồn không đổi | 01, 09, 19, 20, 24 |
| AT09 | Đơn có một dòng map, một dòng chưa map | Giữ cả đơn, unresolved line rõ ràng; không cắt đơn hoặc hạch toán một phần tùy tiện | 09, 11, 12, 13, 14, 19, 20, 21, 24 |
| AT10 | Giá lịch sử khác giá Core | Hiển thị đúng snapshot nguồn; không tính lại giá cũ | 12, 13, 19, 20 |
| AT11 | Đơn đã tồn tại Core và xuất hiện trong backfill | Dedup, chỉ cập nhật snapshot hợp lệ, không bán lại | 09, 19, 20, 21, 23 |
| AT12 | Đơn mở trước cutover còn hàng trong kho | Adopt nghĩa vụ một lần hoặc khóa activation nếu không đủ evidence | 09, 19, 22, 23, 24 |
| AT13 | Đơn mới trong lúc onboarding, webhook trùng hoặc đến muộn | Durable staging, dedup, latest observation và xử lý đúng boundary | 01, 09, 10, 11, 12, 13, 14, 19, 21, 22, 23, 24 |
| AT14 | Bốn kênh tồn đang dương, tổng remote > tồn Core | Không cộng remote; kiểm soát exposure, giảm/xác minh trước tăng; không activate khi thiếu evidence | 10, 22, 23, 24 |
| AT15 | Mapping khác SKU Lazada/Tiki đã xác nhận | Adapter đọc/ghi đúng external identity trong điều kiện quyền/scope phù hợp; guard version và identity vẫn hoạt động | 01, 13, 14, 18, 23 |
| AT16 | Woo parent stock, Lazada FBL, Tiki kho ngoài Core | Import-only/blocked; không ghi tồn kho không thuộc Core | 10, 12, 13, 14, 18, 22, 23, 24 |
| AT17 | Import lịch sử xong rồi có hoàn hàng thật | Không restock do replay; nghiệp vụ nhận hàng hoàn hợp lệ ghi tồn đúng một lần | 09, 19, 20, 23 |
| AT18 | User không có quyền hoặc shop/channel sai | Không đọc/commit ngoài scope; không leak PII | 01, 08, 09, 10, 11, 12, 13, 14, 15, 16, 17, 18, 20, 23, 24 |
| AT19 | AI trả ID không trong candidate set hoặc timeout | Go từ chối kết quả, fallback manual | 03, 04, 05, 06, 07, 15, 16, 25 |
| AT20 | Import lịch sử có gap do Shopify 60 ngày hoặc API giới hạn | Coverage hiển thị, sales feed không biến missing thành zero | 11, 19, 20, 21, 24 |
| AT21 | Kênh mất quyền ghi trong cutover | Trạng thái partial/blocked, không tăng đích chưa an toàn; resume có checkpoint | 10, 22, 23, 24 |
| AT22 | Onboarding kênh mới khi Core đã vận hành | Không reset balances, giữ mapping/đơn/quota đang chạy; chỉ chuyển giao phạm vi mới | 01, 08, 09, 10, 14, 15, 16, 17, 18, 21, 22, 23, 24 |

Bổ sung hồi quy cho nháp từng kênh, hai seller Lazada, hai shop với Tiki, quét rỗng, quét lại, bản ghi gốc AI-01 và ca mất quyền giữa phiên. Lưu kết quả có thời điểm chạy, không dùng số lượng quan sát ngày 13/12/2026 làm hằng số trong code vận hành.
