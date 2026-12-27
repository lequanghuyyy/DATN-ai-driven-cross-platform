# PA3 · Kiểm thử AI theo SKU

PA3 dùng chung dự án Compose `datt` với OctoFlow. **Chạy thử** chỉ tính toán. **Tạo kế hoạch phân bổ thực tế** đọc tồn từ các kênh và lưu kế hoạch. **Duyệt và đẩy tồn lên 4 kênh** có thể thay đổi số lượng bán được trên sàn, kể cả Lazada và Tiki production.

## Demo nhập hàng giả lập

1. Mở [Kiểm thử AI](http://localhost:5173/ai/scenarios), chọn **Kênh đang liên kết**, tìm `HM-634426-WHITE`. Xem tồn online và hạn mức đang hiển thị ở từng kênh.
2. Chọn **Nhu cầu cao · 40/ngày**, **28 ngày**, **Bán đều**. Trong **Cài đặt nâng cao**, mã mẫu mặc định là 42.
3. Nhấn **Thử +100** rồi **Chạy thử**. Với 12 chiếc ban đầu, ví dụ kiểm thử cho kết quả như sau.

| Mốc | Tồn online | Dự báo AI-01 cho 24 giờ | Đề xuất |
|---|---:|---:|---|
| Trước nhập | 12 | 39,823 | Chia riêng |
| Sau nhập giả lập | 112 | 39,823 | Tồn chung |

AI-01 chạy một lần. Hệ thống so sánh chi phí bán vượt và mất bán tại hai mức tồn với cùng lịch sử, tỷ trọng và độ trễ. Lần tính thứ hai giả định đã làm theo đề xuất đầu. Khi nhập thêm hàng, AI xét lại toàn bộ tồn khả dụng theo dự báo. Nếu hai chi phí gần bằng nhau, AI chọn tồn chung như trong luồng nhập kho thật. Thử nhập thêm 1 chiếc thay cho 100 để xem trường hợp vẫn chia riêng. Kết quả tùy dữ liệu và mô hình.

Cột **Hiện tại** lấy từ OctoFlow. **Nếu chung** và **Nếu chia** tính trên tồn sau nhập giả lập. Bốn kênh cùng thấy 112 chiếc trong phương án chung vẫn chỉ có một quỹ 112 chiếc. AI-02 tính hạn mức nếu chia riêng để so sánh.

**Nhập thêm** nhận số nguyên từ 0 đến 10.000 chiếc. Số dương chỉ cộng vào tồn online trong phép tính. Không có phiếu nhập, đơn hàng, thay đổi kho hay yêu cầu ghi lên kênh. API trả `before_receipt`, không cấp `review_key` và chặn lập kế hoạch kể cả `restore_shared`. **Đặt lại** đưa số nhập giả lập về 0 và xóa kết quả. Nếu hàng đã về thật, ghi nhận theo quy trình kho rồi tải lại tồn và chạy thử với mức 0 trước khi cân nhắc duyệt.

## Duyệt phân bổ thực tế

1. Chọn **Kênh đang liên kết**, tìm `HM-634426-WHITE` hoặc `HM-634426-DARK-GREEN`. Kiểm tra SKU và tồn online. Lịch sử bán chỉ dùng cho kịch bản, không tạo đơn, doanh thu, dự báo hay quyết định AI vận hành.
2. Đặt **Nhập thêm** về 0, chọn **Nhu cầu cao · 40/ngày** rồi **Chạy thử**. AI-01 nhận tổng ngày, AI-02 dùng lịch sử thử theo từng kênh. Kết quả `SIMULATED` luôn có `can_apply=false`. Cột **Nếu chia** chỉ là phương án so sánh. Không duyệt cột này khi AI đề xuất giữ tồn chung.
3. Khi có thay đổi được đề xuất, bấm **Tạo kế hoạch phân bổ thực tế**. Máy chủ tính lại bằng mô hình đã phát hành, kiểm tra phiên bản và đọc lại đúng bốn kênh. So sánh tồn hiện tại, hạn mức mới và mức thay đổi của từng kênh. Khi chuyển sang chia riêng, tổng các phần phải bằng tồn online. Khi về tồn chung, mỗi kênh hiển thị cùng một quỹ hàng.
4. Chỉ khi muốn ghi thật, đánh dấu xác nhận và bấm **Duyệt và đẩy tồn lên 4 kênh** trong 5 phút. Chính quản trị viên đã tạo kế hoạch phải duyệt. Có thể dừng ở bước xem trước mà không thay đổi tồn trên kênh. Không có duyệt tự động từ kịch bản PA3.
5. Theo dõi mã kế hoạch. OctoFlow kiểm tra lại tồn, xử lý các mức giảm và xác minh trước các mức tăng. Chỉ báo thành công khi kế hoạch hoàn tất và đã đọc lại đủ bốn hạn mức. Nếu kênh bị ngắt, tồn lệch hoặc phát sinh đơn, kiểm tra từng kênh trong phần phân bổ. Có thể đã ghi một phần. Không gửi lại lệnh khi chưa biết kết quả.
6. Sau khi chia thành công, chọn **Tải lại kho và liên kết**, sau đó **Lập kế hoạch về tồn chung**. Kiểm tra và duyệt lại. Bước này tính theo tồn mới nhất, không khôi phục đè số tồn cũ. Nút khôi phục riêng chỉ hiện khi phiên bản phân bổ hiện tại là một kế hoạch chia PA3 đã hoàn tất.

### Cấu hình

Chạy migration `00159_pa3_allocation_review.sql` trước khi nâng cấp API. Trong môi trường development ngoài HM_DEMO, đặt `AI_SCENARIO_PREVIEW_ENABLED=true` và `AI_OPERATIONAL_SCOPE_ENABLED=true`. Để cho phép chuẩn bị và duyệt riêng Samantha, cấu hình trong `.env` của dự án Compose

```dotenv
AI_SCENARIO_EXECUTION_SKUS=HM-634426-WHITE,HM-634426-DARK-GREEN
```

Mặc định danh sách trống. Xóa giá trị và cập nhật container API để ngừng nhận kế hoạch và phê duyệt mới, giữ chức năng mô phỏng. Việc này không hủy kế hoạch đã chạy. Cần bật tính năng chế độ tồn, có quyền ghi từng kênh, bản ghi đăng bán đã xác minh và đúng bốn liên kết. Chỉ cấu hình danh sách SKU không cấp thêm quyền ghi. Mọi biến thể giả lập đều bị chặn.

`POST /api/v1/ai/scenarios/plan` tạo kế hoạch từ kịch bản đã tính lại hoặc yêu cầu về tồn chung. `POST /api/v1/ai/scenarios/approve` kiểm tra người tạo, quyền cửa hàng, xác nhận production, SKU, chế độ, thời hạn và phiên bản. Nhật ký `allocation_plans.scenario_review` lưu nguồn, người tạo, chế độ và mã đối chiếu. Đường dẫn thực thi thông thường từ chối kế hoạch PA3. Xem tiến trình qua `GET /api/v1/inventory/allocations/{planId}`.

### Khi Lazada hết hạn truy cập

1. Trong **Kênh bán → Lazada → Cài đặt**, kết nối lại đúng gian hàng. Nếu dùng token nhập tay, cần cấp token còn hiệu lực cho đúng người bán. Không cần gỡ liên kết hay đăng lại sản phẩm.
2. Chờ lần lấy đơn tự động thành công hoặc dùng **Đơn hàng → Kiểm tra đơn mới**. Quay lại **Kiểm thử AI** và bấm **Tải lại kho và liên kết**. Chạy lại kịch bản nếu phiên bản liên kết đã thay đổi.
3. Nếu vẫn bị chặn, kiểm tra lỗi lấy đơn, trạng thái từng SKU, hạn mức của kênh và các kế hoạch đang dở. Không đẩy lại số lượng hoặc sửa phiên bản thủ công để bỏ qua cảnh báo.

Khi phiên bản kết nối thay đổi, OctoFlow xác minh lại các sản phẩm đã đăng qua quy trình tạo mới của hệ thống. Toàn bộ biến thể của sản phẩm phải thuộc danh sách `AI_SCENARIO_EXECUTION_SKUS` và đủ điều kiện. Sau khi lấy đơn thành công, máy chủ đọc người bán và sản phẩm từ Lazada. Từng ID, SKU và số có thể bán phải khớp với hạn mức hiện tại của Lazada, kể cả khi đang chia riêng. Hệ thống kiểm tra lại phiên bản trước khi cập nhật bằng chứng xác minh và thêm bản ghi ánh xạ mới cho mọi biến thể trong cùng giao dịch. Lịch sử cũ được giữ nguyên. Bước này không tạo kế hoạch hay gửi yêu cầu thay đổi tồn lên sàn.

### Kiểm chứng riêng cho luồng duyệt

Kiểm thử trên bản sao PostgreSQL cô lập với dịch vụ dự báo nội bộ, API lập kế hoạch, kiểm tra quyền, CSRF và bộ điều phối của OctoFlow. Bốn máy chủ HTTP cục bộ thay cho các API sàn. Thứ tự hạn mức là Shopify, WooCommerce, Lazada, Tiki.

- **Áo thể thao TT-2** được bổ sung dữ liệu xác minh đăng bán và ánh xạ kênh riêng trên bản sao. Luồng kiểm thử đi từ chia 5/5/5/5 về tồn chung 20, chia lại và trở về tồn chung. Trên màn hình 390 px, với 40 chiếc/ngày và xác suất 35/25/22/18%, AI đề xuất 7/5/4/4. Cả 8 lượt PA3 hoàn tất, 32/32 kết quả đọc lại đúng hạn mức. Một kế hoạch phân bổ thông thường cũng hoàn tất.
- **Samantha** dùng liên kết gốc trong bản sao. Sau khi xác minh lại kết nối Lazada, thử mẫu 40 chiếc/ngày với xác suất đều. Trắng chia 3/3/3/3 rồi về tồn chung 12. Xanh đậm chia 1/1/1/2 rồi về tồn chung 5. Cả 16 lần đọc lại từ kênh thử khớp hạn mức. Trên hệ đang dùng, chỉ xác minh lại liên kết và chạy dự báo, không duyệt kế hoạch.
- **Kết nối lại Lazada** được kiểm tra trong `TestReverifyNativeAfterReconnect` bằng tài khoản giả lập và PostgreSQL cô lập. Các ca bao gồm token nhập tay, OAuth, lỗi lấy đơn, sai người bán, lệch một SKU, thiếu quyền cho một màu, token thay đổi giữa lúc đọc và gọi lại khi hồ sơ đã khớp.
- **Tình huống bị chặn** gồm thiếu xác nhận, sai SKU, tài khoản nhân viên, CSRF sai, hạn mức tự gửi từ trình duyệt, lệnh trùng, kế hoạch quá hạn, phiên bản liên kết thay đổi và lỗi đọc kênh.
- Kiểm thử tích hợp này chưa xác minh khả năng ghi trực tiếp lên tài khoản sàn của người dùng.

## Chọn sản phẩm

Trong [Kiểm thử AI](http://localhost:5173/ai/scenarios), gõ tên, SKU, màu hoặc kích cỡ rồi chọn biến thể. Có thể tìm không dấu. Đổi SKU sẽ đặt lại lịch sử thử và kết quả. Hãy tải báo cáo trước nếu muốn giữ số liệu.

- **Kênh đang liên kết** dùng các kênh tham gia phân bổ của SKU trong OctoFlow. Ví dụ, tìm `TT-2` rồi chọn **Nhu cầu cao · 40/ngày** và **Chạy thử**. Một kênh chỉ thử dự báo. Từ hai đến bốn kênh có thể so sánh hai chế độ khi còn tồn và có số bán. Các SKU chưa đồng bộ bị khóa kèm lý do.
- **Kênh giả lập** cho SKU chưa có kênh tham gia phân bổ. Ví dụ, chọn Disa (`HM-839496-BLACK`), nạp tệp đúng SKU, chọn **Một kênh mạnh** và **Chạy thử**. Bốn kênh mô phỏng dùng mã riêng, không có hạn mức hiện tại hoặc độ trễ đo được. Số tồn online vẫn đọc từ OctoFlow. Không đăng sản phẩm hoặc ghi kết quả sang hai tab vận hành.
- Hai nhóm đều dùng lịch sử thử. Có thể nhập tay, dùng mẫu giả lập hoặc nạp tệp xuất theo đúng SKU H&M. Không dùng tệp Samantha cho SKU khác. Tổng tỷ lệ mỗi giai đoạn phải bằng 100%.

### Điều chỉnh lịch sử

- **Ngày dự báo** mặc định là hôm nay theo giờ Việt Nam. Lịch sử kết thúc vào hôm trước. Tệp H&M giữ nguyên ngày gốc và số ngày trong tệp.
- **Số ngày lịch sử** mặc định 28, có thể chọn 7, 14, 21 hoặc 28. Rút ngắn sẽ bỏ các ngày cũ nhất. Khi kéo dài, mẫu bán đều tiếp tục dùng số bán đã chọn. Lịch sử nhập tay hoặc có tổng ngày thay đổi được thêm các ngày đầu kỳ với số bán bằng 0. Từ 14 ngày trở xuống chỉ dùng tỷ lệ giai đoạn đầu.
- **Tạo lại lịch sử** đổi mã mẫu và chạy thử lại với cùng tổng bán từng ngày, ngày dự báo và xác suất theo kênh. Có thể nhập lại mã cũ trong **Cài đặt nâng cao** rồi **Chạy thử** để tái hiện kết quả. Chế độ nhập tay dùng trực tiếp số bán từng kênh.

Xuất thêm tệp từ dữ liệu H&M tại máy, có thể lặp lại `--sku` cho nhiều mã.

```powershell
py -3 scripts/catalog-hm/export_pa3.py --sku HM-839496-BLACK --sku HM-629758-LIGHT-BLUE --target 2020-08-19 --days 28
```

## Cách demo Samantha

1. Đăng nhập bằng quản trị viên có quyền tại cửa hàng. Mở [Kiểm thử AI](http://localhost:5173/ai/scenarios) hoặc đi từ **Dự báo 24 giờ** hay **Tồn chung / chia riêng** trong Trợ lý AI.
2. Trong **Kênh đang liên kết**, tìm Samantha rồi chọn SKU Trắng hoặc Xanh đậm. Kiểm tra bốn dòng Shopify, WooCommerce, Lazada và Tiki. Khi có cảnh báo về kho hay liên kết, kiểm tra nguồn rồi nhấn **Tải lại kho và liên kết**. Không sửa tồn để ép kịch bản chạy.
3. Nạp tệp tương ứng trong `.hm-demo/pa3/` tại thư mục dự án. Tệp White là `HM-634426-WHITE-2020-08-19.json` và tệp Dark Green là `HM-634426-DARK-GREEN-2020-08-19.json`. Chọn **Một kênh mạnh**, giữ mã mẫu 42 và nhấn **Chạy thử**.
4. Mở bảng bán từng ngày để kiểm tra tổng từng hàng. Thử đổi mã mẫu hoặc kênh mạnh. Với cùng chuỗi tổng và ngày đích, dự báo tổng giữ nguyên. Tỷ trọng gần đây và phương án nếu chia có thể thay đổi.
5. Chọn **Nhu cầu cao · 40/ngày** để thử chuỗi giả lập hoàn toàn. Khi rời tệp H&M, giao diện trở lại ngày hiện tại, 28 ngày và bốn xác suất bằng nhau. Đổi giữa hai mức bán giả lập giữ lại tỷ lệ đã chọn. Có thể chọn **Nhập từng kênh** để sửa từng ô thay cho lấy mẫu. Tải JSON trước khi đổi cấu hình nếu muốn giữ kết quả.
6. Đối chiếu số tồn thực tế bằng [truy vấn chỉ đọc](verify-samantha.sql) theo [kế hoạch](KE_HOACH_PA3_SAMANTHA.md). Bốn dòng cùng hiển thị 12 chiếc khi tồn chung vẫn là một quỹ 12 chiếc.

Tạo lại tệp trên máy có dữ liệu H&M bằng lệnh sau từ thư mục gốc.

```powershell
py -3 scripts/catalog-hm/export_pa3.py --target 2020-08-19 --days 28
```

Công cụ kiểm SHA-256 của CSV với `selection.json`, đối chiếu SKU với `catalog.json` và xuất `qty` theo ngày gốc. Máy chủ nhận dữ liệu người dùng cung cấp và không chứng thực nguồn tệp. Ngày H&M không đại diện cho kỳ vận hành 08h–08h hôm nay. Đặc biệt, tệp H&M không cung cấp sức bán tự nhiên của bốn kênh.

## Kết quả kiểm thử

Model `hm_x22_last_walk_f0`, LightGBM + NB2, k = 5. Kỳ nguồn 19/08/2020 dùng 28 ngày 22/07–18/08. Các hạn mức dưới đây theo thứ tự Shopify, WooCommerce, Lazada, Tiki. Kịch bản H&M sử dụng xác suất 70%, 10%, 10%, 10% với mã mẫu 42.

| Dữ liệu | Tổng bán đầu vào | Dự báo 24 giờ | P10 / P50 / P90 | Gợi ý | Nếu chia |
|---|---:|---:|---|---|---|
| Trắng H&M | 18 | 0,649 | 0 / 0 / 2 | Tồn chung | 6 / 2 / 2 / 2 |
| Xanh đậm H&M | 4 | 0,179 | 0 / 0 / 1 | Tồn chung | 2 / 1 / 1 / 1 |
| Trắng giả lập 40/ngày | 1.120 | 39,82 | — | Chia riêng | 3 / 3 / 3 / 3 |
| Xanh đậm giả lập 40/ngày | 1.120 | 39,82 | — | Chia riêng | 1 / 1 / 1 / 2 |

AI-01 nhận tổng ngày. Xác suất do người thử đặt chỉ để lấy mẫu theo kênh. AI-02 tính tỷ trọng từ lịch sử đó, so sánh chi phí bán vượt và mất bán, sau đó tính phương án hạn mức bằng `ForecastSplit`. Kết quả có thể thay đổi theo độ trễ đo được, tồn, mã mẫu và mô hình. Các ca này kiểm tra hành vi theo giả định. Cần đánh giá độ chính xác bằng dữ liệu ngoài mẫu độc lập.

## Phạm vi vận hành

- `AI_SCENARIO_PREVIEW_ENABLED=true` đăng ký các API kịch bản trong development ngoài HM_DEMO. Cần tài khoản ADMIN và quyền tại cửa hàng. POST cần CSRF cho phiên web. Mỗi lần chạy kiểm tra phiên bản trước và sau suy luận trong hai giao dịch chỉ đọc ngắn.
- `AI_OPERATIONAL_SCOPE_ENABLED=true` tách nguồn mô phỏng khỏi hai tab vận hành. Dự báo cần từ một liên kết và chia tồn cần hai đến bốn. Kênh thử, thiếu liên kết, lịch sử khác phạm vi hoặc nguồn đơn chưa xác minh sẽ chặn sử dụng các kết quả cũ. Giữ lịch sử cũ trong DB. Bộ lọc không áp dụng cho trang kho và báo cáo kinh doanh thông thường.
- Trên bản sao, từ 53 bản ghi cũ ở mỗi tab, màn 24 giờ hiển thị 30 SKU có liên kết và màn chia tồn hiển thị 25 SKU có hai đến bốn liên kết. Chỉ hai SKU H&M của Samantha xuất hiện. Cả hai được đánh dấu có kênh thử. Không có khoảng quan sát doanh số đã xác minh trong `sales_observation_windows`. Kỳ 7/14/30 ngày báo thiếu bằng chứng. Danh sách chọn SKU phân bổ được cấp số kho riêng.
- Shopify là sandbox, WooCommerce là development, Lazada và Tiki là production theo dữ liệu đang lưu. Không bật lại hai liên kết A/B cũ. Giữ nguyên `HM_LEGACY_HISTORY`, các cờ kết nối kênh, quyền người dùng, cấu hình tự động và volume. Migration 159 bổ sung cột `scenario_review` cho kế hoạch phân bổ. Kế hoạch cũ giữ giá trị `NULL`.

## Bằng chứng và giới hạn của lần kiểm thử chỉ đọc ban đầu

- Khôi phục thử bản sao PostgreSQL trong mạng Docker nội bộ. So sánh 13 dòng trước và sau trên hệ đang chạy, gồm cả ảnh, giá, liên kết, tồn, phiên bản và sự kiện. Không có chênh lệch. Chỉ hai container web và API đổi ID.
- Chạy kiểm thử Go toàn module API, TypeScript, kiểm tra OpenAPI và 354 kiểm thử giao diện AI/định tuyến. Dùng trình duyệt với phản hồi từ bản sao trên màn 1.340 px và 390 px để kiểm thử nạp tệp, chuyển màu, tải báo cáo và đường dẫn POST.
- Trên bản sao, thử admin, staff, thiếu đăng nhập, CSRF sai, tắt cờ, chạy đồng thời, dữ liệu sai, mất đồng bộ, đổi phiên bản và gửi kết quả vào API duyệt. Đối soát giá trị 25 bảng nghiệp vụ trước và sau các lượt chạy thử. Hai ca cố ý làm lệch trên bản sao đều trả 409. Khôi phục trường thử và kiểm tra lại 25 bảng. Đã dọn môi trường thử.
- Dịch vụ dự báo đang chạy cho hai giá trị H&M khớp với kiểm thử. Web và API trả readiness thành công. Phiên Chrome vận hành đang ở trang đăng nhập. Chưa xác minh qua tài khoản vận hành, chưa đọc trực tiếp bốn sàn và chưa quan sát kỳ 08h kế tiếp.
- Trong lúc dựng giao diện, Docker Desktop thiếu bộ nhớ tạm thời. Đã dừng tác vụ dựng đó, chạy kiểm tra kiểu và Vite trên Windows rồi đóng gói bằng cùng tầng Nginx và cấu hình web. Tránh dựng giao diện đồng thời với bản sao PostgreSQL trong RAM trên máy này.

Để ngừng riêng PA3, đặt `AI_SCENARIO_PREVIEW_ENABLED=false` trong `.env`, giữ cờ phạm vi vận hành và cập nhật API cùng web bằng Compose. Kiểm tra lại readiness và chạy đối soát. Không cần khôi phục đè dữ liệu hoặc chạy seed.
