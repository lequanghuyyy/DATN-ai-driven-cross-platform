# 04 — Danh mục chức năng và trạng thái bàn giao

**Mốc trạng thái:** 27/12/2026, theo mã trên nhánh `main`. Lần này soát lại các dòng về công bố sản phẩm, bốn kênh và tồn chung/chia riêng. Các dòng khác theo lần soát ngày 24/12/2026. Đây là ma trận chức năng ở góc nhìn người bán. “Đã có” không đồng nghĩa đã triển khai tại cửa hàng production hoặc đã nghiệm thu thao tác thật với mọi kênh.

## 1. Truy cập và danh mục

| Năng lực | Người bán làm/nhìn thấy gì | Hiện tại | Điều kiện hoặc giới hạn |
|---|---|---|---|
| Đăng nhập/đăng xuất, vai trò | Admin/Staff vào khu vực phù hợp; việc vượt quyền bị chặn | **Đã có** | Chưa có luồng tự đăng ký, mời thành viên, đổi vai trò hay quên mật khẩu trong màn người bán. |
| Danh sách sản phẩm | Tìm, lọc, xem chi tiết, biến thể, SKU, trạng thái, tồn; xuất danh mục | **Đã có** | Màn có chế độ minh họa riêng; phải nhận biết nguồn dữ liệu. |
| Tạo/sửa sản phẩm và biến thể | Admin quản lý tên, nhóm, mô tả, thuộc tính, màu/cỡ, SKU, giá, ảnh và vòng đời sản phẩm | **Đã có** | Sản phẩm mới là nháp và tồn 0; không tự đăng bán lên kênh. |
| Nhập danh mục từ tệp | Kiểm tra trước, xem lỗi rồi mới ghi toàn tệp | **Đã có** | Lỗi một dòng ngăn ghi một phần. |
| Giá/hiện diện riêng theo kênh | Admin xem và thao tác giá, trạng thái công bố theo kênh | **Có điều kiện** | Phụ thuộc kết nối, quyền và khả năng của kênh; kết quả phải được xác minh trên kênh. |

## 2. Kho và bán hàng

| Năng lực | Người bán làm/nhìn thấy gì | Hiện tại | Điều kiện hoặc giới hạn |
|---|---|---|---|
| Xem tồn theo SKU | Tồn vật lý, đang giữ, tồn đệm, số có thể bán, biến động và bằng chứng theo kênh | **Đã có** | Số từ kênh là quan sát riêng, không thay số tồn trung tâm. |
| Điều chỉnh kiểm kê | Admin điều chỉnh có lý do, xem trước thay đổi hàng loạt, xuất danh sách tồn | **Đã có** | Không chấp nhận trạng thái âm/vượt ngân sách tồn. |
| Phiếu nhập | Tạo/sửa nháp, nhận nhiều đợt, từ chối một phần, xử lý hàng bù, kết thúc sớm/hủy, xem lịch sử, đính kèm, in và xuất chứng từ | **Đã có** | Chỉ số lượng chấp nhận được nhập kho. |
| Giữ hàng và hết hạn | Hệ thống giữ cho giao dịch, xác nhận, giải phóng/hủy/hết hạn đúng trạng thái | **Một phần** | Quy tắc xử lý đã có, nhưng màn người bán chưa có luồng đầy đủ để tự tạo và quản lý giữ chỗ thủ công. Giữ hàng không phải khóa cả phiên livestream. |
| POS online | Tìm hàng, giỏ, kiểm lại giá/tồn, ghi tiền mặt hoặc xác nhận thanh toán ngoài, tạo đơn | **Đã có** | Chỉ bán khi dữ liệu hiện hành; không có bán offline hay cổng thanh toán tự động. |
| Đơn hàng nội bộ | Tìm/lọc, xem nhanh/chi tiết, lịch sử, ghi chú nội bộ, đính kèm/in chứng từ, chuyển trạng thái, xuất danh sách, bàn giao hàng loạt đủ điều kiện | **Đã có** | Bàn giao hàng loạt chỉ cho đơn đã đóng gói và ghi trạng thái nội bộ, chưa phải kênh đã xác nhận; xóa chứng từ cần Admin. |
| Trả hàng | Yêu cầu theo dòng hàng, nhận, kiểm tra, nhập lại hàng còn bán được | **Đã có** | Hoàn tiền tự động **chưa có**. |

## 3. Kênh bán và đồng bộ

| Năng lực | Người bán làm/nhìn thấy gì | Hiện tại | Điều kiện hoặc giới hạn |
|---|---|---|---|
| Danh sách và tình trạng kênh | Xem kênh, kết nối, quyền, mapping, lịch sử và việc cần xử lý | **Đã có** | Một kênh xuất hiện trong danh sách không có nghĩa đã kết nối thật. |
| Ghép listing với SKU | Đối chiếu biến thể kênh với biến thể nội bộ; thấy mục không khớp | **Đã có / có điều kiện khi đọc kênh thật** | Không đoán ghép khi thiếu/trùng SKU; phải xác minh từng kênh. |
| Công bố sản phẩm | Xem trước; tạo/sửa bản nháp; đăng/ngừng bán hoặc đồng bộ giá khi kênh cho phép. Lần đăng bán đầu trên Shopify, WooCommerce và Tiki chỉ cần xác nhận một lần: hệ thống tạo sản phẩm, xác minh SKU, mở bán rồi gửi tồn. Với Tiki, bước mở bán chờ sàn duyệt | **Có điều kiện** | Các thao tác đã có theo phạm vi từng kênh nhưng ghi lên kênh mặc định tắt, cần kết nối/quyền và bằng chứng đọc lại. |
| Phân bổ tồn đa kênh | Admin chọn tồn chung hoặc chia riêng, xem trước số lượng từng kênh, xác nhận và theo dõi kế hoạch | **Đã có / có điều kiện khi ghi kênh thật** | Làm ở trang chi tiết sản phẩm hoặc Trợ lý AI. Kế hoạch bị chặn khi kênh chưa sẵn sàng hoặc còn đơn chưa xử lý; khi điều chuyển, giảm kênh cũ trước khi tăng kênh mới. |
| Theo dõi đồng bộ | Xem sự kiện, việc đang chạy, kết quả, thử lại và sai lệch; đối soát định kỳ | **Đã có** | Mức độ xác minh thực tế phụ thuộc từng connector. |
| Nhận đơn kênh | Nhận sự kiện/đọc lại đơn, chống lặp, giữ sự kiện lỗi mapping và xử lý lại | **Có điều kiện** | Cần kênh, quyền nhận đơn và xác minh môi trường. Giả lập chỉ là thử nghiệm. |
| Công cụ giả lập | Tạo tải/sự kiện đơn và tình huống đồng bộ để kiểm chứng | **Đã có cho thử nghiệm** | Không phải bằng chứng tích hợp với sàn thật. |

### Trạng thái từng kênh

| Kênh | Năng lực hiện diện trong sản phẩm | Bằng chứng môi trường hiện có | Kết luận nghiệp vụ |
|---|---|---|---|
| **Shopify** (Development Store) | Đọc/ghép SKU; tạo nháp và đồng bộ danh mục; đăng bán lần đầu bằng một lần xác nhận, đăng lại/ngừng bán, kích hoạt theo dõi tồn, gửi tồn, nhận đơn và cập nhật giao hàng | 06/11: bán một chiếc DGC-1 tại quầy, Shopify đổi từ 5 xuống 4 và đọc lại khớp. 23/12: HM-634426-WHITE đổi từ 12 xuống 7, hai lần đọc lại đều khớp. | **Đã ghi và đọc lại tồn trên cửa hàng thử.** Nhận đơn cần quyền dữ liệu khách hàng của Shopify. |
| **WooCommerce** (cửa hàng phát triển) | Đọc sản phẩm/biến thể, ghép SKU; nháp/đăng bán/đồng bộ sản phẩm và tồn, lần đăng đầu xác nhận một lần; nhận đơn, thử lại và đối soát | 23/12: cùng SKU đổi từ 12 xuống 3, đọc lại khớp. | **Đã ghi và đọc lại tồn trên cửa hàng thử.** |
| **Lazada** (API Việt Nam) | OAuth, ghép SKU, tạo/cập nhật sản phẩm, ghi giá từng SKU rồi đọc lại để xác minh, ghi tồn tại một kho, nhận đơn, đóng gói và báo sẵn sàng giao | 23/12: cùng SKU đổi từ 12 xuống 1, đọc lại khớp. | **Đã ghi và đọc lại tồn trên môi trường vận hành của Lazada.** Ghi giá có trong mã từ 27/12/2026, hồ sơ này chưa có lần chạy trên gian hàng thật. Chưa hỗ trợ hàng do Lazada giữ (FBL) và nhiều kho. |
| **Tiki** (API Tiki) | Kết nối, ghép SKU, tạo sản phẩm và tự mở bán sau khi Tiki duyệt, đồng bộ giá, ghi tồn tại một kho của người bán, nhận đơn qua hàng đợi sự kiện | 23/12: cùng SKU đổi từ 12 xuống 1, đọc lại khớp. | **Đã ghi và đọc lại tồn trên môi trường vận hành của Tiki.** Chưa ghi trạng thái đơn lên Tiki. |
| **eBay Sandbox** | Luồng nháp/đồng bộ/đăng/rút sản phẩm và giá, đọc tồn/đơn; luồng bàn giao hàng có yêu cầu xác nhận và thông tin vận chuyển | Có đường xử lý trong sản phẩm; chưa có bằng chứng kết nối và ghi trên tài khoản Sandbox thật trong hồ sơ hiện có. | **Ngoài phạm vi đánh giá của đồ án.** |

Lần thử ngày 23/12/2026 dùng dữ liệu bán giả lập và do quản trị viên duyệt, chi tiết ở Bảng 5.15 trong [báo cáo](../bao-cao/Bao-cao-tot-nghiep-rut-gon.docx). Lần thử này chứng minh luồng ghi và đọc lại tồn chạy trên bốn kênh. Nó chưa đo doanh thu, chưa có đơn của khách thật và chưa thử nhiều kho.

## 4. Báo cáo, AI và các màn hỗ trợ

| Năng lực | Người bán làm/nhìn thấy gì | Hiện tại | Điều kiện hoặc giới hạn |
|---|---|---|---|
| Báo cáo vận hành | Xem kỳ 7/30/90 ngày, lọc kênh/nhóm, bán theo ngày, SKU, tồn, kênh, đồng bộ và lệch | **Đã có** | Giá trị đơn không phải tiền đã thu; các nút xuất/hẹn gửi báo cáo trên màn này chưa hoạt động. |
| Tổng quan | Chỉ số bán hàng, tồn, kênh và hoạt động đồng bộ gần đây | **Đã có** | Số liệu bảy ngày gần nhất, cùng nguồn với Báo cáo. Khi API lỗi, màn báo lỗi và cho thử lại. |
| Trợ lý AI — nhu cầu đã ghi nhận | Xem lượng bán 28 ngày gần đây theo SKU, nhóm, tồn và số có thể bán | **Đã có** | Đây là lịch sử, không phải dự báo. |
| Trợ lý AI — dự báo | Chọn 24 giờ hoặc 7/14/30 ngày; xem dự báo, khoảng ước lượng, phương pháp, SKU thiếu dữ liệu/bị từ chối | **Có điều kiện** | Cần chạy [dịch vụ AI](../ai/RUN_LOCAL.md). Dự báo 24 giờ dùng LightGBM + NB2, dự phòng là trung bình 7 ngày. Nếu API lỗi, màn có thể chuyển sang thẻ minh họa; đó không phải dự báo thật. |
| Trợ lý AI — tồn chung / chia riêng | Xem gợi ý từng SKU kèm lý do, số lượng trước/sau; duyệt một hoặc nhiều SKU; theo dõi đến khi các kênh đúng số | **Có điều kiện** | SKU có từ 2 nơi bán trở lên, tính cả quầy và tối đa 4 kênh online, và đủ 7 ngày lịch sử. Gợi ý buổi sáng mặc định cần Admin duyệt. Khi nhập hàng, hệ thống mặc định tự áp dụng nếu đủ điều kiện ở [BR-31](03-quy-tac-nghiep-vu.md). |
| Trợ lý AI — chia hàng giữa kênh | Đề xuất hạn mức từng kênh, xem trước và thực hiện kế hoạch | **Có điều kiện** | Cần ít nhất hai kênh đủ điều kiện và có dữ liệu bán. |
| Trợ lý AI — đối chiếu sản phẩm | Quét danh mục các kênh, gợi ý bài đăng cùng mặt hàng; người bán xác nhận | **Có điều kiện** | Cần tệp mô hình riêng, xem [hướng dẫn AI-03](../ai/AI-03-HUONG_DAN.md). |
| Chọn phương án AI theo từng tính năng | Admin đổi phương án ở **Cài đặt AI** | **Đã có** | Phương án chưa sẵn sàng bị khoá kèm lý do. |
| Gợi ý tồn đệm và cảnh báo đồng bộ | Xem lời khuyên/cảnh báo khi có dữ liệu và dịch vụ phù hợp | **Có điều kiện** | Chỉ đọc; gợi ý tồn đệm mặc định tắt/0, không tự áp dụng. Chưa đánh giá trên kênh/đơn thật của shop. |
| Soạn nháp sản phẩm bằng AI | Gợi ý tên, mô tả, biến thể từ đoạn mô tả người bán nhập | **Có điều kiện** | Cần khóa của nhà cung cấp LLM trong Cài đặt. Chỉ soạn nháp, không tự tạo sản phẩm. |
| Thẻ đề xuất AI kiểu cũ | Thẻ minh họa hiện khi không đọc được API | **Minh họa** | Nội dung mẫu. Phát hiện sóng đơn/khóa phiên mới ở mức nghiên cứu mô phỏng. |
| Cài đặt cửa hàng/kho/thành viên/thông báo | Xem giao diện cài đặt | **Minh họa** | Thông tin là dữ liệu mẫu; chưa lưu cấu hình cửa hàng, chưa mời/đổi vai trò; công tắc thông báo bị khóa. |
| Web, máy tính và điện thoại | Giao diện dùng được ở nhiều cỡ màn hình; đóng gói được cho Windows, macOS, Android và iOS | **Có đường triển khai** | Kiểm tra trình duyệt cỡ điện thoại không thay thế bằng chứng chạy trên thiết bị Android/iOS thật. |

## 5. Cách dùng ma trận khi giao việc

1. Chọn một năng lực và xác định đó là **đã có**, **một phần**, **có điều kiện**, **minh họa** hay **chưa có**.
2. Nếu là **có điều kiện**, ghi rõ kênh, quyền, dữ liệu và bước xác minh cần thiết; không đặt tên công việc đơn giản là “bật tính năng”.
3. Nếu là **minh họa**, quyết định hoặc biến thành chức năng dùng dữ liệu thật, hoặc rút khỏi cam kết bàn giao; không dùng ảnh màn hình mẫu làm bằng chứng nghiệm thu.
4. Dùng [kịch bản nghiệm thu](05-nghiem-thu-va-viec-con-lai.md) để đóng công việc theo kết quả quan sát, không theo số nút/màn hình đã vẽ.

## 6. Dấu vết đối chiếu cho trạng thái dễ nhầm

Các liên kết sau chỉ giúp kiểm lại trạng thái; nội dung nghiệp vụ của hồ sơ vẫn nằm trong các bảng phía trên.

- [Màn Tổng quan](../../apps/seller/src/features/dashboard/DashboardPage.tsx) và [màn Báo cáo](../../apps/seller/src/features/reports/ReportsPage.tsx) dùng dữ liệu API; [màn Cài đặt](../../apps/seller/src/features/settings/SettingsPage.tsx) còn phần dữ liệu mẫu.
- [Màn Trợ lý AI](../../apps/seller/src/features/ai/AIPage.tsx), [mô hình dự báo](../ai/forecast/hm_full/final/README.md), [tồn chung hoặc chia riêng](../ai/stock-mode/README.md): phân biệt nhu cầu đã ghi nhận, dự báo và thẻ mẫu.
- [Công bố Shopify](../../apps/api/internal/modules/publications/service.go), [thao tác WooCommerce](../../apps/api/internal/modules/woocommerce/product_lifecycle.go), [thao tác eBay](../../apps/api/internal/modules/ebay/product_lifecycle.go), [ghi giá Lazada](../../apps/api/internal/modules/lazada/price_worker.go), [đăng bán lần đầu](../../apps/seller/src/features/products/useFirstPublication.ts): các luồng ghi kênh được thêm sau nhiều hồ sơ tích hợp cũ.
- [Phân bổ tồn](../../apps/api/internal/modules/syncing/allocation_plan.go), [thực hiện điều chuyển](../../apps/api/internal/modules/syncing/allocation_orchestrator.go), [màn phân bổ của sản phẩm](../../apps/seller/src/features/inventory/components/ProductAllocationPanel.tsx): xem trước và thực hiện kế hoạch.
- [Bằng chứng Shopify](../integrations/shopify-acceptance.md), [bằng chứng WooCommerce](../integrations/woocommerce-acceptance.md), [hướng dẫn kiểm chứng di động](../mobile/README.md): giới hạn xác minh trên môi trường ngoài.
