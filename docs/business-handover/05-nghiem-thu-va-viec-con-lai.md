# 05 — Nghiệm thu và việc còn lại

## 1. Định nghĩa “hoàn thành” ở góc nhìn BA/PM

Một năng lực chỉ được tính là hoàn thành khi **người đúng vai trò thực hiện được luồng chính**, trường hợp sai/không chắc kết quả được xử lý rõ, dữ liệu sau thao tác nhất quán và có bằng chứng từ đúng nguồn. Với kênh ngoài, phải phân biệt “sản phẩm có luồng thực hiện” với “cửa hàng thử nghiệm đã được cấp quyền và kênh đã xác nhận kết quả”. Với AI, phải phân biệt kết quả mô phỏng với kết quả trên dữ liệu cửa hàng.

Không dùng số liệu mẫu ở Cài đặt, đơn giả lập, hoặc kiểm tra giao diện kích thước điện thoại để thay bằng chứng vận hành thật của các phạm vi tương ứng.

## 2. Bộ kịch bản nghiệm thu nghiệp vụ

Đây là các kịch bản người tiếp nhận có thể biến thành checklist kiểm thử/bàn giao. Cột “hiện tại” chỉ cho biết mức bằng chứng đã thấy trong dự án, không thay một lần chạy nghiệm thu mới.

| ID | Kịch bản và kết quả phải thấy | Hiện tại |
|---|---|---|
| AC-01 | **Vai trò:** Staff đăng nhập và bán/nhập hàng được; không tạo sản phẩm, điều chỉnh tồn hay ghi kênh như Admin. Hết phiên phải quay về đăng nhập và không để thao tác ghi tiếp. | Luồng đã có. |
| AC-02 | **Danh mục:** Admin tạo sản phẩm hai biến thể khác SKU, giá và ảnh; sản phẩm là nháp, tồn 0. Nhập tệp có một dòng sai thì không có dòng nào được ghi. | Luồng đã có. |
| AC-03 | **Nhận hàng:** Phiếu dự kiến 10, nhận 6 đạt và 2 bị từ chối; chỉ 6 tăng tồn, 2 có lý do/xử lý riêng, 2 còn chờ. Nhận đợt sau hoặc kết thúc thiếu phải giữ lịch sử rõ. | Luồng đã có. |
| AC-04 | **Điều chỉnh:** Admin xem trước thay đổi nhiều SKU; một dòng không hợp lệ hoặc số tồn đã đổi thì không ghi một phần. Gửi lại cùng thao tác không cộng/trừ lần nữa. | Luồng đã có. |
| AC-05 | **Giữ hàng:** Tồn 10, giữ 2, đệm 1 → có thể bán 7. Xác nhận hàng đã giữ làm tồn 8, giữ 0, số bán được vẫn 7. Hủy/hết hạn giải phóng đúng một lần; hai người tranh đơn vị cuối chỉ một người thành công. | Quy tắc/đường xử lý đã có; màn tạo/quản lý giữ thủ công chưa hoàn chỉnh. Cần chốt có phải luồng người bán cần bàn giao hay chỉ phục vụ đơn và xử lý nền. |
| AC-06 | **POS:** Thu ngân thấy giá/tồn đổi trước xác nhận và phải duyệt lại giỏ; bán khi online, tạo đúng một đơn và chỉ báo đã trả tiền sau khi ghi nhận thành công. Mất phản hồi không tạo đơn thứ hai. Dữ liệu mẫu/offline không cho bán. | Luồng đã có; thanh toán là ghi nhận nội bộ. |
| AC-07 | **Đơn nội bộ:** Đơn đi đúng thứ tự đặt → xác nhận → đóng gói → gửi → giao; chỉ hủy trước gửi và lưu lý do. Bàn giao hàng loạt từ nhóm có một đơn sai trạng thái phải bị từ chối cả nhóm. Kết quả giao lô chỉ là trạng thái nội bộ, không được hiển thị như kênh đã xác nhận. | Luồng đã có; xác minh từ kênh là bước riêng. |
| AC-08 | **Trả hàng:** Đơn đã giao trả một phần; chỉ lượng thực nhận và được đánh giá bán được mới cộng kho. Hàng hỏng không cộng kho. Không xuất hiện thông báo đã hoàn tiền nếu chưa có bằng chứng hoàn tiền. | Luồng trả đã có; hoàn tiền tự động ngoài phạm vi. |
| AC-09 | **Ghép SKU và nhận đơn kênh:** Một dòng listing chưa ghép khiến cả sự kiện chờ xử lý và kho chưa đổi; sau khi ghép đúng, xử lý lại tạo một đơn. Sự kiện trùng/hủy đến sai thứ tự không trừ/cộng tồn hai lần. | Luồng đã có; nghiệm thu kênh thật còn phụ thuộc môi trường. |
| AC-10 | **Công bố sản phẩm:** Admin xem trước tình trạng sản phẩm/kênh, tạo bản nháp; chỉ gọi là “đang bán” khi kênh xác nhận. Trạng thái danh mục, công bố và đồng bộ tồn hiển thị tách biệt. Thiếu quyền/kết nối phải đưa lý do xử lý. | Luồng đã có trên bốn kênh. HM-634426-WHITE đã được đăng trên cả bốn ngày 22/12/2026; các sản phẩm khác phụ thuộc quyền và yêu cầu của từng sàn. |
| AC-11 | **Phân bổ tồn:** Admin xem trước và xác nhận kế hoạch; khi chia riêng, tổng mục tiêu các kênh không vượt số có thể bán. Chuyển phần tồn A → B phải giảm/xác minh A trước khi tăng B; nếu có đơn chưa xử lý hoặc số kênh đổi ngoài hệ thống thì dừng và hiện ngoại lệ. | Luồng đã có trên màn Admin. Ngày 23/12/2026 đã chuyển HM-634426-WHITE từ tồn chung 12 sang chia riêng 7/3/1/1 trên Shopify, WooCommerce, Lazada, Tiki; hai lần đọc lại khớp. |
| AC-12 | **Đồng bộ/đối soát:** Người bán phân biệt mục tiêu, đã gửi, kênh báo lại và chênh lệch; thất bại được thử lại có lịch sử; mất xác nhận không bị trình bày là hoàn tất. | Luồng đã có; bằng chứng live tùy kênh. |
| AC-13 | **Báo cáo:** Kỳ 7/30/90 ngày và bộ lọc thay đổi số liệu đúng phạm vi. Giá trị đơn không được gọi là tiền đã thu; loại tiền ngoài không cộng mù vào VND. | Báo cáo dữ liệu thật đã có; xuất/hẹn gửi trên màn chưa có. |
| AC-14 | **AI:** Chưa cấu hình nguồn dự báo thì vẫn xem được nhu cầu đã ghi nhận và thông báo “không có dự báo”. Khi nguồn hoạt động, thấy kỳ, khoảng ước lượng, nguồn và SKU bị bỏ qua/từ chối. Khi nguồn đã cấu hình bị lỗi, không để thẻ minh họa bị hiểu là dự báo thật. Cảnh báo/gợi ý không tự sửa tồn. | Luồng đã có khi chạy dịch vụ AI. Khi API lỗi có thể hiện thẻ mẫu; chất lượng dự báo mới đánh giá trên dữ liệu H&M và M5, chưa trên đơn thật của cửa hàng. |
| AC-14a | **Tồn chung / chia riêng:** Mỗi gợi ý có lý do và số lượng trước/sau từng kênh. Staff không duyệt được. Admin duyệt thì hệ thống chạy kế hoạch và chỉ báo **Đã đúng** khi mọi kênh đọc lại khớp. Tồn đã đổi sau khi tính thì phải tính lại. | Luồng đã có, đã kiểm trên hai kênh mô phỏng ngày 21/12 và một kịch bản trên bốn kênh ngày 23/12/2026. |
| AC-15 | **Tính trung thực của bản trình diễn:** Màn Cài đặt và thẻ đề xuất mẫu có nhãn minh họa hoặc được thay bằng dữ liệu thật theo phạm vi đã chốt. Không coi simulator là marketplace. | Tổng quan đã dùng dữ liệu thật; Cài đặt còn dữ liệu mẫu. |
| AC-16 | **Đa nền tảng nếu là tiêu chí đồ án:** Các luồng bán hàng thiết yếu được chạy trên thiết bị/môi trường Android và iOS tương ứng; kiểm tra trình duyệt điện thoại chỉ là bằng chứng giao diện. | Có đường đóng gói. Báo cáo không đưa việc chạy trên thiết bị Android vào phạm vi đánh giá. |

## 3. Khoảng trống và phụ thuộc còn lại

| Ưu tiên | Việc cần chốt/làm | Lý do và đầu ra mong đợi |
|---|---|---|
| **P0 — đơn thật trên kênh** | Chạy một vòng đơn → trừ tồn → cập nhật các kênh còn lại → hủy/giao → đối soát với đơn đặt từ tài khoản người mua. | Đăng sản phẩm và ghi/đọc lại tồn đã kiểm trên bốn kênh. Lần thử ngày 23/12 không có đơn của khách. |
| **P0 — hiệu quả thực tế** | Theo dõi bán vượt, đơn hủy vì hết hàng và lãi khi dùng gợi ý tồn kho tại một cửa hàng. | Kết quả tồn kho hiện là mô phỏng trên lịch sử bán H&M và M5. |
| **P1 — màn Cài đặt** | Làm thật phần cửa hàng, kho, thành viên, thông báo hoặc ẩn khỏi bản dùng chính thức. | Các phần này còn là dữ liệu mẫu. |
| **P1 — giữ hàng thủ công** | Chốt người bán có cần trực tiếp tạo/quản lý giữ chỗ hay chỉ cần hệ thống áp dụng trong luồng bán. Nếu cần, hoàn thiện màn thao tác và nghiệm thu AC-05 từ góc nhìn người bán. | Quy tắc giữ/hết hạn có nhưng màn hiện chỉ đọc tình trạng giữ. |
| **P1 — trạng thái lỗi của phần AI** | Khi API dự báo lỗi, hiện rõ lỗi thay vì thẻ mẫu. | Người dùng có thể nhầm thẻ mẫu với dự báo thật. |
| **P1 — nền tảng di động** | Nếu Android/iOS là đầu ra bắt buộc, ghi bằng chứng cài/chạy luồng thiết yếu trên môi trường native tương ứng. | Bản dùng trên trình duyệt cỡ điện thoại chưa chứng minh ứng dụng native. |
| **P1 — thực nghiệm đồ án** | Đối chiếu từng mục EX01–EX08 trong kế hoạch ban đầu với kết quả đã chạy. | Kết quả chính đã có trong báo cáo và [bảng đối chiếu](../../README.md#5-đối-chiếu-báo-cáo-với-mã-nguồn); các mục còn lại của kế hoạch chưa được rà hết. |
| **P1 — số liệu/tiện ích** | Chốt việc xuất/hẹn gửi báo cáo, quản trị thành viên, thông báo và cấu hình kho/cửa hàng có là yêu cầu bàn giao không. | Nút hoặc màn minh họa hiện chưa tương ứng một quy trình sử dụng thật. |

P0/P1 ở đây là **thứ tự đề xuất để đóng đồ án**, không phải kế hoạch thời gian hoặc cam kết thêm chức năng đã được phê duyệt. Những việc ngoài phạm vi trong [tài liệu sản phẩm](01-san-pham-va-pham-vi.md) không tự đưa vào backlog.

## 4. Trình tự bàn giao đề xuất

1. **Chốt kịch bản trình diễn:** bốn kênh đã chọn, vai trò, dữ liệu thật được phép dùng, mức AI và yêu cầu Android/iOS.
2. **Chốt chuỗi dữ liệu trung tâm:** danh mục → nhận hàng/điều chỉnh → POS/đơn → trả hàng → báo cáo. Ghi kết quả từng AC và ngoại lệ.
3. **Chốt kênh được chọn:** kết nối/ghép SKU, công bố, phân bổ, đơn, trạng thái thanh toán/giao hàng và đối soát. Lưu bằng chứng kênh xác nhận riêng với kết quả nội bộ.
4. **Chốt phần hiển thị:** mọi số liệu mẫu có nhãn; báo cáo và AI có nguồn/phạm vi/giới hạn rõ; thử các tình huống không có dữ liệu, thiếu quyền và mất kết nối.
5. **Ký nghiệm thu:** đánh dấu từng AC là đạt, đạt có điều kiện, chưa đạt hoặc ngoài phạm vi đã chốt. Ghi rõ ngày/môi trường và điểm chưa kiểm chứng.

## 5. Những rủi ro cần nói đúng khi báo cáo

- Đồng bộ nhiều kênh có độ trễ. Phân bổ và đối soát giảm rủi ro nhưng không chứng minh tuyệt đối không có đơn vượt số bên ngoài.
- Xác nhận thanh toán thủ công và bằng chứng kênh không phải xác nhận quyết toán tiền từ ngân hàng.
- Trả hàng có thể nhập lại tồn, nhưng hoàn tiền là việc riêng và chưa được OctoFlow tự thực hiện.
- Kết quả thử nghiệm AI trên dữ liệu công khai/mô phỏng không đại diện cho chất lượng trên cửa hàng thật.
- Các thay đổi chưa đưa lên nhánh `main` chưa thuộc bản bàn giao này; kiểm lại trạng thái khi lập bản sau.
