# Phạm vi và hồ sơ sandbox — công việc Hoàng 22/09/2026

Thực hiện ngày **24/09/2026**. Trạng thái: **phần hồ sơ đã chuẩn bị; đăng ký/quyền tài khoản và xác nhận phạm vi còn bị chặn**, theo [Issue #2](https://github.com/lequanghuyyy/DATT-ai-driven-cross-platform/issues/2), người phụ trách `hoangcoderr`, hạn kiểm API 04/10/2026.

## Phạm vi cơ sở để phát triển

Seller App Web + Android/iOS WebView; một shop, một kho; một marketplace thật qua môi trường thử của nền tảng + POS online. Quản lý Product/Variant/canonical SKU, đơn, tồn và đồng bộ; có mô hình tự triển khai/API và UI chọn theo tính năng ở giai đoạn sau. Không Buyer App, không mở rộng cổng thanh toán hoặc POS bán offline trong giai đoạn này.

Đây là cơ sở kỹ thuật đề xuất, **chưa nhận là GVHD đã chấp nhận số lượng kênh**. Báo cáo 19/09 mục 10.1 vẫn hỏi một marketplace + POS có đủ không. Bình luận thầy ngày 21/09 được đọc trong lượt chuẩn bị Plan chấp nhận sandbox của nền tảng; simulator tự viết không thay bằng chứng API thật.

## Lựa chọn nền tảng dự kiến

**TikTok Shop Development Shop thị trường Việt Nam** là ứng viên ưu tiên vì phù hợp bối cảnh livestream và có tài liệu chính thức về development shops cho SEA. Shopee giữ là ứng viên dự phòng, không tuyên bố đã đăng ký hoặc có quyền ở cả hai.

Tài liệu chính thức đối chiếu 24/09/2026:
- https://partner.tiktokshop.com/docv2/page/test-your-app
- https://partner.tiktokshop.com/docv2/page/for-sea-markets-introducing-development-shops
- https://partner.tiktokshop.com/docv2/page/development-shops-supports-creating-accounts-for-cross-border-shops

Tài liệu mô tả development/testing không đồng nghĩa tài khoản cụ thể của nhóm được cấp đầy đủ quyền. Khả năng phụ thuộc thị trường/loại tài khoản, xác minh danh tính hoặc doanh nghiệp và quyền ứng dụng. Chỉ dùng danh tính thật; không tạo KYC/doanh nghiệp giả. Không thực hiện đơn có thanh toán/giao hàng thật để thử API; ưu tiên công cụ test không phát sinh tiền/hàng, ghi lại giới hạn nếu không có.

## Hồ sơ cần điền sau khi chủ tài khoản đăng nhập

| Mục | Giá trị / tình trạng hiện tại |
|---|---|
| Chủ hồ sơ | Hoàng (`hoangcoderr`), nhóm Hoàng/Huy |
| Tên ứng dụng dự kiến | DATT AI-driven Seller / Inventory Management |
| Mục đích | Đồ án, quản lý tồn kho SKU; chỉ development/test |
| Thị trường | VN, phải kiểm lại đúng loại shop được hỗ trợ |
| Phạm vi quyền tối thiểu | Đọc product/variant, đọc/ghi tồn, đọc đơn và webhook hoặc polling được cấp |
| Redirect/webhook URL | Chưa đăng ký; phải dùng HTTPS endpoint do nhóm kiểm soát khi có môi trường |
| Developer/App/Shop ID | Chưa có bằng chứng được cấp |
| Token / app secret | Không điền vào repo/Plan; lưu ngoài Git theo môi trường |
| Ngày gửi / mã hồ sơ | Chưa gửi đăng ký qua phiên làm việc này |
| Kiểm quyền API thành công | Chưa có request mẫu được xác thực |
| Hạn xác minh | 04/10/2026 |

## Quy trình đóng công việc

1. Hoàng gửi [nội dung xin xác nhận phạm vi](message-to-supervisor.md) qua kênh đang trao đổi với thầy. Lưu phản hồi hoặc trạng thái chờ; không suy phản hồi từ nội dung draft.
2. Đăng nhập/đăng ký Partner Center bằng tài khoản thật, kiểm điều kiện VN, tạo app/shop thử nếu được phép. Lưu mã hồ sơ và ảnh trạng thái đã che dữ liệu cá nhân.
3. Liệt kê quyền API thực tế được cấp. App tạo được nhưng chưa authorize shop chưa được tính API đã hoạt động.
4. Gọi một API **đọc** bằng công cụ chính thức với tài khoản đã cấp; lưu timestamp/request ID/HTTP status và payload đã che dữ liệu nhạy cảm. Không commit token.
5. Trước 04/10, thiếu quyền thì cập nhật Issue #2 và phương án dự phòng được nhóm/thầy đồng ý; không tự thay sàn thật bằng simulator.

## Giới hạn đã xác minh trong phiên này

Không có connector đăng nhập/đăng ký TikTok Shop hoặc Shopee phù hợp khi tìm plugin. Gmail tìm các cụm liên quan thầy/sandbox trong tháng 9 không trả về thư phù hợp; điều đó **không chứng minh chưa có trao đổi ở kênh khác**. Không có người nhận được xác minh nên không gửi email đoán địa chỉ. Vì vậy công việc toàn phần vẫn **Bị chặn**, dù code và tài liệu độc lập ngày 23–24 tiếp tục được làm.
