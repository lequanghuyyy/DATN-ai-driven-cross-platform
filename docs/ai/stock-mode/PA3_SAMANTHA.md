# PA3 · Kiểm thử AI theo SKU

Bản triển khai ngày 22/12/2026 dùng một dự án Compose `datt`. PA3 chỉ đọc số kho và tình trạng liên kết đã ghi trong OctoFlow. Trình duyệt giữ kịch bản và có thể tải báo cáo JSON. Không tạo đơn, dự báo vận hành, quyết định, kế hoạch hay sự kiện đồng bộ.

## PA3 có tác động lên kênh bán không?

**Tải lại kho và liên kết** đọc số liệu đã đồng bộ về OctoFlow. **Chạy thử** kiểm tra lại dữ liệu trước và sau khi tính. Cả hai thao tác đều không gọi API của Shopify, WooCommerce, Lazada hay Tiki. Nếu kho hoặc liên kết thay đổi trong lúc tính, hãy tải lại để chạy với dữ liệu mới.

AI-01 gọi dịch vụ dự báo nội bộ với tổng số bán từng ngày của kịch bản. AI-02 dùng dự báo và lịch sử thử theo kênh để so sánh hai chế độ tồn. Kết quả mang nhãn `SIMULATED` và `can_apply=false`. Cột **Nếu chia** chỉ cho biết hạn mức dự kiến. Các tác vụ đồng bộ đơn và tồn của hệ thống vận hành vẫn chạy độc lập.

## Chọn sản phẩm

Trong [Kiểm thử AI](http://localhost:5173/ai/scenarios), gõ tên, SKU, màu hoặc kích cỡ rồi chọn biến thể. Có thể tìm không dấu. Đổi SKU sẽ đặt lại lịch sử thử và kết quả. Hãy tải báo cáo trước nếu muốn giữ số liệu.

- **Kênh đang liên kết** dùng các kênh tham gia phân bổ của SKU trong OctoFlow. Ví dụ, tìm `TT-2` rồi chọn **Nhu cầu cao · 40/ngày** và **Chạy thử**. Một kênh chỉ thử dự báo. Từ hai đến bốn kênh có thể so sánh hai chế độ khi còn tồn và có số bán. Các SKU chưa đồng bộ bị khóa kèm lý do.
- **Kênh giả lập** cho SKU chưa có kênh tham gia phân bổ. Ví dụ, chọn Disa (`HM-839496-BLACK`), nạp tệp đúng SKU, chọn **Một kênh mạnh** và **Chạy thử**. Bốn kênh mô phỏng dùng mã riêng, không có hạn mức hiện tại hoặc độ trễ đo được. Số tồn online vẫn đọc từ OctoFlow. Không đăng sản phẩm hoặc ghi kết quả sang hai tab vận hành.
- Hai nhóm đều dùng lịch sử thử. Có thể nhập tay, dùng mẫu 28 ngày, hoặc nạp tệp xuất theo đúng SKU H&M. Không dùng tệp Samantha cho SKU khác. Tổng tỷ lệ mỗi giai đoạn phải bằng 100%.

Xuất thêm tệp từ dữ liệu H&M tại máy, có thể lặp lại `--sku` cho nhiều mã.

```powershell
py -3 scripts/catalog-hm/export_pa3.py --sku HM-839496-BLACK --sku HM-629758-LIGHT-BLUE --target 2020-08-19 --days 28
```

## Cách demo Samantha

1. Đăng nhập bằng quản trị viên có quyền tại cửa hàng. Mở [Kiểm thử AI](http://localhost:5173/ai/scenarios) hoặc đi từ **Dự báo 24 giờ** hay **Tồn chung / chia riêng** trong Trợ lý AI.
2. Trong **Kênh đang liên kết**, tìm Samantha rồi chọn SKU Trắng hoặc Xanh đậm. Kiểm tra bốn dòng Shopify, WooCommerce, Lazada và Tiki. Khi có cảnh báo về kho hay liên kết, kiểm tra nguồn rồi nhấn **Tải lại kho và liên kết**. Không sửa tồn để ép kịch bản chạy.
3. Nạp tệp tương ứng trong `.hm-demo/pa3/` tại thư mục dự án. Tệp White là `HM-634426-WHITE-2020-08-19.json` và tệp Dark Green là `HM-634426-DARK-GREEN-2020-08-19.json`. Chọn **Một kênh mạnh**, giữ mã mẫu 42 và nhấn **Chạy thử**.
4. Mở bảng bán từng ngày để kiểm tra tổng từng hàng. Thử đổi mã mẫu hoặc kênh mạnh. Với cùng chuỗi tổng và ngày đích, dự báo tổng giữ nguyên. Tỷ trọng gần đây và phương án nếu chia có thể thay đổi.
5. Chọn **Nhu cầu cao · 40/ngày** để thử chuỗi giả lập hoàn toàn. Lựa chọn này đặt lại bốn xác suất bằng nhau. Có thể chọn **Nhập từng kênh** để sửa từng ô thay cho lấy mẫu. Tải JSON trước khi đổi cấu hình nếu muốn giữ kết quả.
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

- `AI_SCENARIO_PREVIEW_ENABLED=true` chỉ đăng ký hai route trong development ngoài HM_DEMO. Cần tài khoản ADMIN và quyền tại cửa hàng. POST cần CSRF cho phiên web. Mỗi lần chạy kiểm tra phiên bản trước và sau suy luận trong hai giao dịch chỉ đọc ngắn.
- `AI_OPERATIONAL_SCOPE_ENABLED=true` tách nguồn mô phỏng khỏi hai tab vận hành. Dự báo cần từ một liên kết và chia tồn cần hai đến bốn. Kênh thử, thiếu liên kết, lịch sử khác phạm vi hoặc nguồn đơn chưa xác minh sẽ chặn sử dụng các kết quả cũ. Giữ lịch sử cũ trong DB. Bộ lọc không áp dụng cho trang kho và báo cáo kinh doanh thông thường.
- Trên bản sao, từ 53 bản ghi cũ ở mỗi tab, màn 24 giờ hiển thị 30 SKU có liên kết và màn chia tồn hiển thị 25 SKU có hai đến bốn liên kết. Chỉ hai SKU H&M của Samantha xuất hiện. Cả hai được đánh dấu có kênh thử. Không có khoảng quan sát doanh số đã xác minh trong `sales_observation_windows`. Kỳ 7/14/30 ngày báo thiếu bằng chứng. Danh sách chọn SKU phân bổ được cấp số kho riêng.
- Shopify là sandbox, WooCommerce là development, Lazada và Tiki là production theo dữ liệu đang lưu. Không bật lại hai liên kết A/B cũ. Không thay đổi `HM_LEGACY_HISTORY`, các cờ connector, quyền người dùng, cấu hình tự động, volume hoặc schema.

## Bằng chứng và giới hạn

- Khôi phục thử bản sao PostgreSQL trong mạng Docker nội bộ. So sánh 13 dòng trước và sau trên hệ đang chạy, gồm cả ảnh, giá, liên kết, tồn, phiên bản và sự kiện. Không có chênh lệch. Chỉ hai container web và API đổi ID.
- Chạy kiểm thử Go toàn module API, TypeScript, kiểm tra OpenAPI và 354 kiểm thử giao diện AI/định tuyến. Dùng trình duyệt với phản hồi từ bản sao trên màn 1.340 px và 390 px để kiểm thử nạp tệp, chuyển màu, tải báo cáo và đường dẫn POST.
- Trên bản sao, thử admin, staff, thiếu đăng nhập, CSRF sai, tắt cờ, chạy đồng thời, dữ liệu sai, mất đồng bộ, đổi phiên bản và gửi kết quả vào API duyệt. Đối soát giá trị 25 bảng nghiệp vụ trước và sau các lượt chạy thử. Hai ca cố ý làm lệch trên bản sao đều trả 409. Khôi phục trường thử và kiểm tra lại 25 bảng. Đã dọn môi trường thử.
- Dịch vụ dự báo đang chạy cho hai giá trị H&M khớp với kiểm thử. Web và API trả readiness thành công. Phiên Chrome vận hành đang ở trang đăng nhập. Chưa xác minh qua tài khoản vận hành, chưa đọc trực tiếp bốn sàn và chưa quan sát kỳ 08h kế tiếp.
- Trong lúc dựng giao diện, Docker Desktop thiếu bộ nhớ tạm thời. Đã dừng tác vụ dựng đó, chạy kiểm tra kiểu và Vite trên Windows rồi đóng gói bằng cùng tầng Nginx và cấu hình web. Tránh dựng giao diện đồng thời với bản sao PostgreSQL trong RAM trên máy này.

Để ngừng riêng PA3, đặt `AI_SCENARIO_PREVIEW_ENABLED=false` trong `.env`, giữ cờ phạm vi vận hành và cập nhật API cùng web bằng Compose. Kiểm tra lại readiness và chạy đối soát. Không cần khôi phục đè dữ liệu hoặc chạy seed.
