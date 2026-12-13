# AI-03 · Đối chiếu sản phẩm đa kênh

Bản thảo sau buổi trao đổi ngày 13/12/2026, đối chiếu mã nguồn tại `4a7b2fe`. Tài liệu này ghi lại lựa chọn của nhóm và các đề xuất cần kiểm chứng. Chưa triển khai hoặc đánh giá mô hình. Dùng cùng đặc tả kỹ thuật AI-03 ban đầu và 22 ca nghiệm thu AT01–AT22.

## 1. Khi nào chủ shop cần đến AI-03?

Chủ shop chủ động chọn **Trợ lý AI → Đối chiếu sản phẩm → Quét các kênh** khi muốn đưa danh mục đang bán về OctoFlow. Sau khi chuyển giao, shop có thể đăng sản phẩm từ OctoFlow và vận hành bình thường mà không cần mở lại công cụ. Không đặt lịch quét AI mặc định. Việc tiếp nhận đơn mới sau chuyển giao vẫn chạy theo cơ chế hiện có.

| Tình trạng shop | Việc cần làm |
|---|---|
| Chưa có sản phẩm ở đâu | Hướng dẫn tạo sản phẩm và đăng qua luồng sẵn có. Nếu quét thấy danh mục trống, kết thúc mà không tạo dữ liệu. |
| Đã bán trên sàn, Core trống | Đối chiếu các listing giữa những kênh đã chọn. Đề xuất tạo một sản phẩm cha và từng biến thể đủ bằng chứng. |
| Đã có danh mục Core, bổ sung kênh hoặc quét lại | Giữ liên kết đã xác minh. Tìm SKU Core tương ứng cho phần chưa liên kết. Chỉ đề xuất tạo mới khi đã kiểm tra trùng. Bảo toàn tồn, đơn và hạn mức đang vận hành. |

**Giá trị cần đo** là số phút người bán tiết kiệm được để có một danh mục đúng và mức cải thiện khi bổ sung ảnh. Khi quét lại một danh mục không đổi, kết quả mong muốn là không có việc cần xử lý.

## 2. Phạm vi đã chọn

- Một shop, một nguồn tồn vật lý. Shopify, WooCommerce, Lazada và Tiki cùng bán toàn bộ danh mục trong kịch bản chính. Vẫn xử lý được kênh thiếu sản phẩm hoặc chưa đọc đủ trang.
- Đơn vị đối chiếu là biến thể vật lý. Mỗi đơn vị bán ứng với một đơn vị kho. Loại combo, nhiều gói và kho ngoài Core khỏi luồng ghi tồn.
- Giữ luồng đăng từ OctoFlow lên sàn. Bổ sung chiều đọc về, đối chiếu, nhập danh mục, nhập lịch sử đơn theo khoảng ngày, kiểm kho rồi tiếp quản đơn và tồn khi đủ điều kiện. Không tự chạy dự báo hoặc phân bổ AI-01/02 khi kết thúc.
- Chấp nhận SKU, tên, ngôn ngữ, giá, ảnh, mô tả và cách ghi thuộc tính khác nhau. SKU hoặc barcode có thể thiếu. Không dùng giá khác nhau để kết luận khác hàng. Giữ mã và ID gốc trên từng sàn.
- Người bán muốn tự động hóa tối đa và tự xử lý ca thiếu bằng chứng. Cách phê duyệt theo phiên dưới đây là đề xuất dung hòa với yêu cầu duyệt mapping mới của đặc tả ban đầu.

## 3. Trải nghiệm người bán và giới hạn tự động hóa

Đặt một thẻ trong [Trợ lý AI](../../../apps/seller/src/features/ai/AIPage.tsx), dùng [mục sidebar hiện có](../../../apps/seller/src/layouts/navigation.ts). Hiển thị lần quét gần nhất, số việc còn lại, nút quét hoặc tiếp tục phiên. Mỗi lần quét có tiến độ, số bản ghi theo kênh, thời điểm đọc và lý do lỗi.

1. **Chọn kênh và thời gian nhập đơn.** Kiểm tra kết nối, quyền, gian hàng và phạm vi lịch sử đọc được. Tải danh mục ở chế độ chỉ đọc. Nếu thiếu trang, ghi trạng thái chưa đầy đủ và cho phép tiếp tục.
2. **Xem bảng tổng quan.** Mỗi dòng là một biến thể dự kiến. Các cột kênh hiển thị ảnh, tên, mã ngoài, màu, size, trạng thái và tồn quan sát. Mở một dòng để so sánh từng listing với Core hoặc đối chiếu giữa các sàn. Cho xem ứng viên thay thế và lý do.
3. **Xử lý ngoại lệ.** Áp dụng bảng quyết định dưới đây. Người bán có thể chọn lại, tạo mới hoặc bỏ qua. Không tự hợp nhất hai SKU Core đang có giao dịch.
4. **Duyệt danh mục.** Cho xem chính xác các liên kết và sản phẩm sẽ tạo. Một lần xác nhận áp dụng cả danh sách đủ điều kiện đã xem. Lưu người duyệt, phiên bản dữ liệu và các quyết định. Nếu dữ liệu nguồn thay đổi, yêu cầu xem lại phần bị ảnh hưởng. Liên kết mới chưa được phép ghi tồn.
5. **Nhập đơn và kiểm kê.** Hiển thị số đơn đã nhập, trùng, chưa đủ dòng, còn nghĩa vụ, khoảng thời gian bị thiếu và ảnh hưởng dự kiến đến tồn. Xác nhận chuyển giao riêng sau khi đối soát.

| Kết quả | Xử lý đề xuất |
|---|---|
| Đã liên kết, đúng gian hàng và định danh ngoài | Tự xác minh, thu gọn khỏi danh sách chờ. Không dùng AI để ghi đè. |
| Liên kết mới có đủ bằng chứng, không mâu thuẫn, hơn rõ ứng viên thứ hai | Chuẩn bị sẵn nhóm cho người bán duyệt một lần. Chỉ bật chọn sẵn sau khi đạt tiêu chí trên tập kiểm định. |
| Thiếu size cần thiết, chỉ trùng ảnh hoặc hai ứng viên gần điểm nhau | Yêu cầu người bán kiểm tra bằng chứng bổ sung. |
| Xác minh khác màu, size, model hoặc đơn vị bán | Chặn ghép dù tên hoặc ảnh trùng. Nếu dữ liệu sai, sửa nguồn và xác minh lại. |
| Không tìm thấy ứng viên | Cho chọn tạo mới, tìm thủ công hoặc bỏ qua. Điểm thấp chưa đủ để tự tạo SKU. |
| Thiếu hoặc trùng mã ngoài, hai listing cùng kênh trỏ một biến thể, liên kết cũ đổi ID | Giữ bản ghi để xử lý. Chặn kích hoạt khi chưa xác minh được định danh hoặc vi phạm ràng buộc. |

Kiểm tra mọi cặp trong nhóm để tránh ghép hai size khác nhau qua một listing thiếu size. Khi ảnh không đọc được, tiếp tục bằng văn bản và thuộc tính. Khi mô hình lỗi, giữ luồng đối chiếu chính xác và thủ công. Go kiểm tra ID ứng viên, quyền và xung đột. Python chỉ nhận thông tin sản phẩm cần thiết.

## 4. Đơn hàng và chuyển giao tồn

- Lưu đủ mọi dòng của đơn thuộc phạm vi, kể cả dòng chưa đối chiếu được. Giữ giá, tiền tệ, số lượng, thời điểm và trạng thái gốc. Hiển thị chung trong Orders. Đánh dấu khoảng thiếu dữ liệu theo từng kênh.
- Ưu tiên lưu lịch sử riêng với khóa chống trùng dùng chung cho nhập lịch sử và nhận đơn mới theo shop, kênh, mã đơn ngoài. Đơn đã đóng không tạo giao dịch bán, giữ hàng hoặc hoàn kho. Ghi nhận các sự kiện đến trong lúc quét và đối chiếu lại trước chuyển giao.
- Người bán nhập số kiểm kê vật lý tại kho, gồm hàng đang giữ cho đơn chưa giao. Ví dụ đếm 50, có 3 đơn vị chưa xuất và chưa hạch toán thì số dư dự kiến là 47. Nếu đã hạch toán, không trừ lần hai. Không cộng tồn các sàn và không đặt lại số dư đã quản lý.
- Nếu đơn mở còn thiếu bằng chứng hoặc xuất một phần chưa đối soát được, khóa tiếp quản SKU liên quan. Cho phép hoàn thành phần nhập chỉ đọc. Khi đủ điều kiện, xác nhận tồn và nghĩa vụ đúng một lần qua Core, kiểm tra phiên bản, phạm vi kho, lượng đang mở bán và đọc lại sàn trước khi tăng hạn mức. Giữ xác minh tồn về 0 của Tiki khi áp dụng. Không tự hạ tồn khi quét.
- Sau chuyển giao, theo dõi đơn mới và tồn bằng luồng hiện có. Chạy lại phiên, nhận webhook trùng hoặc đọc lại lịch sử phải cho cùng kết quả nghiệp vụ.

## 5. Dữ liệu và kế hoạch nghiên cứu

| Bộ dữ liệu | Cách sử dụng |
|---|---|
| [H&M gốc](../../data/catalog-hm/README.md) | Giữ 120 sản phẩm, 183 biến thể màu, size quy ước FREE và lịch sử gốc trong môi trường nghiên cứu nội bộ. |
| Mô phỏng bốn kênh | 183 × 4 = 732 bản ghi biến thể theo kênh nếu đủ danh mục. Đây là số bản ghi giả lập trước khi thêm size. Biến đổi cách viết Việt/Anh, SKU, ảnh hợp lệ và thuộc tính. Không đếm là 732 biến thể vật lý. |
| Size giả lập cho AI-03 | Tạo riêng S/M/L/XL cho mẫu quần áo phù hợp, đánh dấu nguồn giả lập. Giữ cùng ảnh cho một số size để thử ca dễ nhầm. Không chia doanh số lịch sử theo size, không sửa danh mục gốc. |
| Demo trên giao diện bốn sàn | Dùng cùng một bộ sản phẩm có quyền đăng, nội dung và ảnh thuộc quyền sử dụng của nhóm. Kiểm tra từng môi trường cho phép thử nghiệm. [Điều khoản H&M trên Kaggle](https://www.kaggle.com/c/h-and-m-personalized-fashion-recommendations/rules) giới hạn việc chia sẻ dữ liệu. Không mặc định được đưa bộ gốc lên sàn. |

**Thiết kế mô hình đề xuất.** Tìm ứng viên bằng mã, TF-IDF ký tự và MiniLM đa ngôn ngữ. Chấm điểm cặp bằng LightGBM với độ tương đồng văn bản, thương hiệu, model, màu, size, SKU và cờ thiếu dữ liệu. Bổ sung độ tương đồng ảnh từ mô hình huấn luyện sẵn. Tính trước vector ảnh và văn bản khi phù hợp, thử huấn luyện trên CPU hoặc Colab với dữ liệu được phép đưa lên đó. Đo thời gian chạy trên CPU. Ảnh cha dùng chung chỉ là tín hiệu phụ.

**Hai câu hỏi thực nghiệm**

1. Người bán tiết kiệm bao nhiêu phút? So sánh công cụ hiện tại với AI-03 trên hai nhóm nhiệm vụ có độ khó tương đương. Đảo thứ tự thực hiện giữa người thử, đo thời gian đến khi hoàn thành đúng, lượt nhấp, số sửa và lỗi còn lại. Báo tỷ lệ tiết kiệm bằng (thời gian thủ công − thời gian có AI) / thời gian thủ công. Tách thời gian chờ API và thời gian thao tác. Công bố số người thử và giới hạn nếu chỉ có thành viên nhóm.
2. Ảnh giúp ở tình huống nào? So sánh exact SKU, quy tắc thuộc tính, TF-IDF, MiniLM, LightGBM dùng văn bản và thuộc tính, rồi cùng cấu hình LightGBM có thêm ảnh. Giữ cùng tập chia, ứng viên và quy tắc chặn khi đo riêng đóng góp của ảnh. Báo riêng nhóm khác góc chụp, thiếu ảnh, trùng ảnh khác size và tên khác ngôn ngữ. Nếu ảnh không cải thiện, báo đúng kết quả.

Chia theo họ sản phẩm trước khi tạo cặp. Không đưa ID đáp án, tên file, đường dẫn ảnh hay mã nguồn sinh dữ liệu vào đặc trưng. Giữ tập kiểm tra độc lập có ví dụ viết tay, sản phẩm chưa thấy và trường hợp không có đáp án. Không dùng các liên kết đã biết để chấm khả năng tìm mới. Báo Recall@20, precision, mức bao phủ, số ghép sai và số ca chuyển người duyệt. Mục tiêu ban đầu 95% Recall@20 và 98% precision nhóm đề xuất cao chưa phải kết quả. Chọn ngưỡng trên validation, khóa trước khi đánh giá test.

**Phản hồi sau khi sửa.** Lưu lựa chọn ban đầu, ứng viên thay thế, lý do, người duyệt, phiên bản dữ liệu và mô hình. Phân biệt bỏ qua với xác nhận sai. Nhóm kiểm duyệt nhãn, huấn luyện lại theo đợt khi đủ dữ liệu mới và chỉ thay mô hình sau khi so sánh với phiên bản đang dùng. MVP chưa cần cá nhân hóa từng shop hoặc tự học ngay sau mỗi lần sửa.

## 6. Demo hai chiều trên cùng một shop

Chuẩn bị hai nhóm sản phẩm khác nhau, đều có quyền sử dụng trên các kênh được phép. Mở giao diện quản trị từng sàn để hội đồng xem được listing và ID. Ghi rõ kênh nào đã chạy thật, kênh nào chỉ được kiểm tra bằng dữ liệu mô phỏng.

1. **Nhóm A do OctoFlow đăng.** Đăng từ Core qua luồng hiện có. Mở từng sàn đối chiếu ID. Quét lại và kiểm tra các liên kết hợp lệ được giữ nguyên, không tạo thêm SKU.
2. **Nhóm B đã có trên sàn.** Chuẩn bị trước các listing độc lập cho cùng một mẫu với những mã khác nhau, một biến thể khác size dùng chung ảnh và một ca thiếu dữ liệu. Một biến thể có sẵn trong Core nhưng chưa liên kết, một biến thể cần tạo mới. Không xóa mapping nhóm A để dựng tình huống.
3. **Nhập và vận hành.** Quét, so sánh ứng viên, duyệt nhóm đủ bằng chứng, xử lý ngoại lệ. Chọn khoảng nhập đơn. Kiểm tra đơn cũ xuất hiện đủ dòng và tồn không đổi. Kiểm kê, xem trước, xác nhận chuyển giao khi đủ điều kiện. Trong môi trường được phép tạo đơn thử, kiểm tra một đơn mới chỉ tác động tồn một lần.
4. **Quét lần hai.** Nếu dữ liệu không đổi, kết quả cần có 0 SKU mới, 0 đơn trùng và 0 biến động tồn phát sinh do quét. Có thể nối sang màn hình AI-01/02 riêng trong bài demo nếu dữ liệu đủ điều kiện.

## 7. Thứ tự triển khai đề xuất

Theo nhóm, bốn kênh đã hỗ trợ đăng sản phẩm và lấy đơn. Cần kiểm thử chiều đọc sản phẩm về OctoFlow trên từng tài khoản. Các điểm bắt đầu trong mã nguồn gồm [Shopify](../../../apps/api/internal/modules/shopify/products.go), [WooCommerce](../../../apps/api/internal/modules/woocommerce/catalog.go), [Lazada](../../../apps/api/internal/modules/lazada/mapping.go) và [Tiki](../../../apps/api/internal/modules/tiki/catalog.go).

| Bước | Bằng chứng cần có |
|---|---|
| 1. Đọc thử từng kênh, chưa ghi dữ liệu vận hành | Đối chiếu trực tiếp ID sản phẩm, ID biến thể, mã ngoài, ảnh cha hay ảnh biến thể, thuộc tính, phân trang, phạm vi kho và quyền. Ghi trường thiếu và nhu cầu đọc chi tiết. |
| 2. Quét và đối chiếu thủ công | Xem đúng nhóm A/B, có thể tiếp tục phiên lỗi, không thay đổi tồn hoặc đăng lại listing. |
| 3. Thực nghiệm và tích hợp AI | Báo cáo hai câu hỏi nghiên cứu, kiểm tra ràng buộc trong Core và phản hồi người bán. |
| 4. Ghi danh mục đã duyệt, nhập lịch sử | Kiểm tra mapping khác mã ở từng adapter, không bán lại đơn cũ, không xử lý trùng. |
| 5. Chuyển giao và demo | Kiểm tra đơn đang mở, mất quyền giữa phiên, quét lại, nhận đơn mới và ghi nhận kết quả AT01–AT22 theo môi trường. |
