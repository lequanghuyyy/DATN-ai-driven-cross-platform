# Giao thức kiểm chứng trước khi chấm tập test M5

Chốt ngày 12/12/2026 sau khi xem phân bố SKU ở tập train. Nhóm đề nghị người nghiên cứu khuyến nghị ngưỡng. Mức dưới đây là quy ước nghiên cứu, chưa được xác nhận là chi phí của một shop. Lần thử H&M cũ đã lộ kết quả, chỉ dùng để thăm dò.

## Quy tắc quyết định

So chính sách chính Poisson học trên M5 + tỷ trọng làm trơn 1 trong 7 ngày + tối ưu xác suất có ngưỡng với Recency Weighted có cùng ngưỡng lợi ích (dự báo Mean7 và tỷ trọng RW để chấm đề xuất RW). So phụ với RW gốc, RW có giới hạn thuần số lượng và các biến thể. Cả hai cần không có vi phạm bảo toàn quota, bán quá ngân sách, sử dụng hàng POS/hàng giữ hoặc ghi snapshot lỗi thời. Chỉ cân nhắc thử nghiệm tiếp nếu cận dưới 95% của chênh lệch tỷ lệ đáp ứng ít nhất −0,5 điểm % và tổng yêu cầu duyệt giảm ít nhất 30%. Nhánh cải thiện dịch vụ riêng được ghi nhận nếu cận dưới >0 và số lượt duyệt không tăng. Tránh chọn mô hình thắng tình cờ trong các nhánh phụ. Chỉ diễn giải nhóm phụ theo hướng thăm dò.

## Dữ liệu và thời gian

M5 từ Nixtla, 4 cửa hàng CA_1..CA_4. Mốc d_1857 kết thúc huấn luyện, d_1858–1885 dùng chọn alpha theo MAE, d_1886–1941 là 56 ngày giữ riêng để chấm. Mỗi nhóm hàng FOODS, HOUSEHOLD, HOBBIES chọn ngẫu nhiên 20 SKU trong từng mức tổng bán bình quân 56 ngày cuối train (0;0,5], (0,5;2], (2;15] chiếc/ngày. Seed 20261212. Tổng 180 SKU. Học trên tối đa 365 ngày, dùng lịch sử ngay trước ngày đích. Mô hình Poisson chung dùng log(1+x) của lượng bán trễ 1 và 7 ngày, trung bình 7, 28 ngày, số ngày dương và thứ. Đối chứng Mean7 = (tổng 7 + 0,5)/7. So sai số dự báo cuốn chiếu tổng số chiếc từ bản ghi gốc riêng. Khi chia tồn chỉ thấy lượng được phục vụ trong mô phỏng. Kiểm tra phụ H&M theo SKU đã lọc sẵn, 84 ngày cuối, validation 28 ngày ngay trước. Không trộn trọng số hai tập.

## Mô phỏng

Đơn vị là chiếc. Mỗi lượt phát lại bắt đầu với 0 lịch sử từng kênh. Quyết định đầu ngày khi đã qua 7 ngày quan sát. Tồn online 4/8/16, thêm 2 POS và 2 giữ riêng. Quota và tồn mang sang ngày sau. Cứ 2 ngày bổ sung tới mức đầu, chỉ phân bổ hàng mới, ưu tiên kênh đã cạn rồi luân phiên. Một cặp mỗi ngày, tối đa 2 chiếc, không rút chiếc cuối của nguồn. Duyệt trễ 0/2/6 giờ, khóa snapshot, chặn nếu đã phát sinh thay đổi. Giả định mỗi đề xuất có một lượt xem duyệt, duyệt hợp lệ thực hiện tức thì. Lỗi ghi API và đồng thời nằm ngoài mô phỏng. Giờ mua sinh đều trong ngày, đo thời gian có quota và giao dịch trước khi hết hàng. Bổ sung kịch bản hoán đổi 4 luồng từ ngày 29. Bốn seed x 3 tồn x 3 độ trễ x 2 tình huống ghép cặp. Đếm cả 56 ngày; phân tích bổ sung sau khởi động.

## Thí nghiệm loại bỏ từng thành phần

Giữ nguyên, RW gốc (mục tiêu tỷ trọng qua cùng giới hạn hành động), RW yêu cầu chuyển 2, RW có ngưỡng 0,25 chiếc kỳ vọng, Mean7 + RW + tối ưu, Mean7 + tỷ trọng tần suất thô và làm trơn, Mean7/Poisson + Bayes trung bình, ngưỡng bật/tắt, cửa sổ 7/28, hệ số 0,5/1, ước lượng theo thời gian mở bán, lịch sử đến khi kênh đầu cạn, tích phân dự báo theo hậu nghiệm. So thêm phiên bản tổng cố định, không dự báo. Giữ chi phí như nhau, báo riêng lượt cần duyệt và số lượt/chiếc chuyển thành công. Cùng chuỗi yêu cầu cho mọi chính sách, thuật toán không đọc nhu cầu ẩn. Xác suất giả định Poisson, tốc độ không đổi trong ngày. Tham số cố định để kiểm tra giả thuyết, không tối ưu trên test.

Tỷ lệ đáp ứng là tổng phục vụ / tổng lượng yêu cầu mô phỏng. Đếm số SKU-ngày có bỏ lỡ dù còn quota ở kênh khác lúc phát sinh yêu cầu. Báo số lượt chặn, số lần vi phạm. Bootstrap ghép cặp 2.000 lần theo cụm SKU, giữ nguyên từng chuỗi, lấy phân vị 2,5% và 97,5%. Gộp tổng lượng trên các tổ hợp chính với cùng trọng số kịch bản. Các seed mô phỏng thời điểm không được coi như các mẫu shop độc lập. Không suy rộng sang shop thật.
