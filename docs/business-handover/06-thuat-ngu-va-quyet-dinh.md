# 06 — Thuật ngữ và các quyết định còn mở

## 1. Từ điển nghiệp vụ

| Từ | Nghĩa trong OctoFlow |
|---|---|
| Cửa hàng | Đơn vị kinh doanh đang được quản lý; phạm vi cơ sở chỉ một cửa hàng. |
| Kho logic | Một tập số tồn chung cho cửa hàng; chưa phải mạng nhiều kho/chi nhánh. |
| Sản phẩm | Mặt hàng cha, mang tên, mô tả, nhóm, thương hiệu và thông tin chung. |
| Biến thể | Phiên bản bán cụ thể của sản phẩm, chẳng hạn một màu/cỡ. |
| SKU nội bộ | Mã kinh doanh nhận diện biến thể trong cửa hàng. |
| SKU ngoài | Mã mà một kênh sử dụng; không tự mặc định trùng SKU nội bộ. |
| Listing | Bản sản phẩm/biến thể được kênh bán quản lý hoặc hiển thị. |
| Ghép SKU / mapping | Xác nhận listing ngoài tương ứng biến thể nội bộ nào. |
| Nháp | Có thông tin sản phẩm nhưng chưa đồng nghĩa khách có thể mua trên kênh. |
| Đang bán trên kênh | Kênh đã xác nhận sản phẩm ở trạng thái bán theo quy tắc của kênh đó. |
| Tồn vật lý (on-hand) | Số hàng cửa hàng đang ghi nhận trong kho. |
| Đang giữ (reserved) | Hàng dành cho một giao dịch/đơn chưa xác nhận bán. |
| Tồn đệm an toàn | Phần hàng chủ động không đưa ra bán để giảm rủi ro. |
| Số có thể bán (ATS) | Tồn vật lý trừ đang giữ trừ tồn đệm an toàn. |
| Giữ hàng | Quyền dùng một số lượng của SKU trong thời gian hữu hạn; có thể xác nhận, giải phóng, hủy hoặc hết hạn. |
| Phiếu nhập | Chứng từ dự kiến và ghi nhận hàng từ nhà cung cấp. |
| Hàng bị từ chối khi nhận | Hàng nhận thấy không đạt; không tăng tồn bán được, cần xử lý với nhà cung cấp. |
| Điều chỉnh tồn | Sửa số tồn sau kiểm kê/sai lệch với lý do và lịch sử. |
| Phân bổ tồn | Quyết định số lượng mỗi listing/kênh được hiển thị, theo chế độ tồn chung hoặc chia riêng. |
| Tồn chung | Các kênh cùng hiển thị toàn bộ số có thể bán online của SKU. Không kênh nào hết hàng sớm, nhưng có thể bán trùng khi đơn về chậm. |
| Chia riêng | Mỗi kênh giữ một hạn mức riêng. Tránh bán trùng, nhưng một kênh có thể hết phần khi kênh khác còn hàng. |
| Kỳ bán | Từ 08:00 hôm nay đến 08:00 hôm sau theo giờ Việt Nam. |
| Mục tiêu kênh | Số lượng dự định kênh sẽ thể hiện sau khi hoàn tất đồng bộ. |
| Đã gửi | Số lượng/yêu cầu đã chuyển tới kênh; chưa chứng minh kênh đang thể hiện đúng. |
| Kênh báo lại | Số quan sát được từ kênh sau khi đọc lại. |
| Đã xác minh | Kết quả được kiểm tra lại và khớp với mục tiêu trong phạm vi quan sát. |
| Sai lệch (drift) | Chênh lệch giữa số/trạng thái mong đợi với số/trạng thái kênh báo lại. |
| Đơn nội bộ | Đơn hình thành từ bán tại quầy hoặc thao tác trực tiếp trong cửa hàng. |
| Đơn kênh | Đơn phát sinh trên kênh ngoài, được nhận và đối chiếu với SKU nội bộ. |
| Sự kiện đơn đến | Thông tin kênh gửi hoặc hệ thống đọc được về việc tạo/hủy/cập nhật đơn. |
| Chờ xử lý (quarantine) | Sự kiện đơn chưa đủ điều kiện ghi thành đơn nội bộ; giữ lại để sửa nguyên nhân và xử lý lại. |
| Chống lặp | Một thao tác/sự kiện gửi lại cùng nội dung không tạo tác động kinh doanh lần hai. |
| Xác nhận thanh toán thủ công | Nhân viên ghi nhận đã kiểm chứng tiền bằng cách khác; không phải chứng từ quyết toán của cổng thanh toán. |
| Giao hàng | Tiến trình chuẩn bị, gửi và giao hàng; độc lập với trạng thái đã trả tiền. |
| Trả hàng | Tiến trình khách yêu cầu và cửa hàng nhận/kiểm tra hàng sau bán. |
| Hoàn tiền | Dòng tiền trả cho khách; không tự xảy ra chỉ vì đã nhận hàng trả. |
| Nhu cầu đã ghi nhận | Lượng bán trong lịch sử có trong cửa hàng. |
| Dự báo nhu cầu | Ước lượng lượng có thể bán trong một kỳ tương lai, kèm khoảng bất định. |
| Dữ liệu mẫu | Số liệu dựng để minh họa giao diện, không phải dữ liệu vận hành. |
| Giả lập | Công cụ tái tạo tình huống đơn/kênh để thử nghiệm; không phải tài khoản marketplace thật. |

## 2. Các quyết định

### Đã rõ theo báo cáo và mã nguồn hiện tại

| ID | Nội dung | Kết quả |
|---|---|---|
| D-01 | Số kênh cần có | Bốn kênh Shopify, WooCommerce, Lazada, Tiki, cùng bán tại quầy. eBay Sandbox ngoài phạm vi đánh giá. |
| D-02 | Tổng quan và Cài đặt | Tổng quan dùng dữ liệu thật. Cài đặt còn phần dữ liệu mẫu và được ghi rõ là minh họa. |
| D-03 | Mức AI | Dự báo 24 giờ theo SKU và gợi ý tồn chung/chia riêng. Admin chọn một trong bốn chế độ: tắt, chỉ gợi ý, tự áp dụng khi nhập hàng, tự áp dụng cả khi nhập hàng và mỗi sáng. Khi chưa chọn, hệ thống tự áp dụng lúc nhập hàng nếu đã bật đồng bộ tự động và có dịch vụ dự báo. Admin chọn được phương án cho từng tính năng. Chất lượng đo trên H&M và M5. |
| D-04 | Android và iOS | Có đường đóng gói. Triển khai trên thiết bị nằm ngoài phạm vi đánh giá. |

### Còn mở

Không tự biến câu hỏi ở bảng thành yêu cầu đã được phê duyệt. Người tiếp nhận có thể tiếp tục các phần độc lập, nhưng cần câu trả lời của chủ dự án trước khi đóng phạm vi nghiệm thu liên quan.

| ID | Câu hỏi cần quyết định | Vì sao ảnh hưởng bàn giao | Người xác nhận phù hợp |
|---|---|---|---|
| D-05 | Xuất/hẹn gửi báo cáo, mời/đổi vai trò, thông báo và cấu hình cửa hàng/kho có nằm trong kết quả cuối không? | Hiện các điều khiển đó còn khóa hoặc minh họa; cần quyết định làm thật hoặc bỏ khỏi cam kết. | Chủ dự án/PM. |
| D-06 | Khi dùng tại cửa hàng thật, đo thành công bằng gì: bán vượt, đơn hủy vì hết hàng, sai lệch tồn, lãi? Ngưỡng bao nhiêu? | Đồ án đã đo sai số dự báo và điểm thiệt hại tồn kho trên dữ liệu nghiên cứu. Chưa có ngưỡng cho vận hành thật. | Chủ dự án/người hướng dẫn. |

## 3. Nguyên tắc cho người nhận việc tiếp theo

1. Bắt đầu từ [phạm vi và đích](01-san-pham-va-pham-vi.md), sau đó đối chiếu [trạng thái](04-danh-muc-chuc-nang.md); đừng lấy một màn hình có nút làm bằng chứng chức năng đã chạy thật.
2. Mỗi yêu cầu mới cần ghi: vai trò, điều kiện bắt đầu, thao tác, kết quả mong đợi, ngoại lệ, ảnh hưởng tới tồn/đơn/tiền/kênh và bằng chứng hoàn tất.
3. Với việc liên quan kênh, tách **khả năng của sản phẩm**, **quyền/môi trường đang có**, **kết quả kênh đã xác nhận**. Tên Shopee/TikTok trong mẫu hoặc đề xuất cũ không làm chúng thành connector hiện tại.
4. Với việc liên quan AI, chỉ dùng chữ **dự báo** cho kết quả tương lai có nguồn; số bán 28 ngày là lịch sử. AI không tự đổi tồn vật lý, giá hoặc đơn. Thay đổi hạn mức kênh luôn đi qua kế hoạch phân bổ.
5. Khi dự án có thay đổi mới, cập nhật ngày chốt, ma trận chức năng, bộ nghiệm thu và câu hỏi còn mở cùng lúc. Tài liệu này mô tả nhánh `main` ngày 24/12/2026, không tự cập nhật theo nhánh làm việc.
