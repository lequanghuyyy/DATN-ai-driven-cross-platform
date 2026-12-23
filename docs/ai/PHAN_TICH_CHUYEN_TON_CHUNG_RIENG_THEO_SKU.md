# Dùng dự báo nhu cầu từng SKU để chuyển giữa tồn chung và tồn riêng

## 1. Phạm vi đã chọn

**Chuyển chế độ hai chiều là quyết định nghiên cứu chính.** Đối tượng là một biến thể, một nguồn tồn thật và 2–4 kênh độc lập. Hệ thống quyết định giữ nguyên, chuyển sang chia riêng hoặc mở lại tồn chung. Cách chia hạn mức và điều chuyển sau khi chia là phần hỗ trợ. Bản này cập nhật khuyến nghị trước về việc lấy điều chuyển làm trọng tâm.

> Với cùng lượng hàng và luồng khách mua, dùng dự báo nhu cầu 24 giờ từng SKU để chọn thời điểm chuyển chế độ có giảm số chiếc bán vượt tồn trong khi giữ tỷ lệ đáp ứng trong biên chấp nhận được hay không? Phần cải thiện nào đến từ hồi quy Poisson so với trung bình 7 ngày?

Đây là bài toán ra quyết định dưới điều kiện không chắc chắn. Dự báo cho biết nguy cơ chạm tồn. Quy tắc dùng nguy cơ đó và chế độ hiện tại để chọn hành động. Hệ thống quản lý tồn kho (Core) xác minh hành động có thực hiện được hay không.

## 2. Chọn thời điểm chuyển

Gọi S là số chiếc thực sự có thể bán online của SKU tại thời điểm đánh giá, sau khi trừ đơn đã nhận, phần giữ chỗ và phần dành cho các nguồn bán khác theo sổ kho. Mỗi khoản chỉ trừ một lần. Khi bán chung, bốn kênh cùng hiện 12 không tạo ra 48 chiếc.

Tại mốc đầu kỳ, mô hình ước lượng số chiếc kỳ vọng μ trong 24 giờ tới. Với giả định D có phân phối Poisson với trung bình μ, đặt **p = P(D ≥ S) = 1 − P(D ≤ S − 1)**. Cả Mean7 và hồi quy Poisson có thể cung cấp μ cho cùng công thức.

| Điều kiện | Nếu đang chung | Nếu đang riêng |
|---|---|---|
| S = 0 | Đưa tồn công bố về 0 | Đưa tồn công bố về 0 |
| S > 0 và p > 10% | Đề xuất chia riêng | Giữ riêng |
| S > 0 và 1% ≤ p ≤ 10% | Giữ chung | Giữ riêng |
| S > 0 và p < 1% | Giữ chung | Đề xuất mở chung sau đối soát |

Tính riêng hai ngưỡng cho mỗi SKU. Khoảng giữa giúp hạn chế đổi qua lại. Hai mức xác suất là giả thuyết ban đầu của đề xuất, chưa phải mức đã chứng minh tối ưu cho shop.

| Dự báo chiếc trong 24 giờ | Chung → riêng nếu còn | Giữ nguyên ở khoảng | Riêng → chung khi có từ |
|---:|---:|---:|---:|
| 1,4 | 1–3 | 4–5 | 6 |
| 5 | 1–8 | 9–11 | 12 |
| 8 | 1–12 | 13–15 | 16 |
| 20 | 1–26 | 27–31 | 32 |
| 33 | 1–40 | 41–47 | 48 |

**Ví dụ demo ở ba lần chốt đầu kỳ.** Giữ μ = 8 để tách ảnh hưởng của tồn. Ngày đầu đang chung, còn 12 chiếc, p = 11,19% nên chuyển riêng. Ngày tiếp theo, sau khi tính cả đơn và hàng nhập, còn 14 chiếc, p = 3,42% nên giữ riêng. Ngày sau còn 16 chiếc, p = 0,82% nên có thể mở chung nếu đối soát đạt. Nếu lúc còn 14 chiếc hệ thống đang chung thì giữ chung.

### Lúc nào hệ thống tính lại?

- **Đúng mốc dự báo**, ví dụ 08:00, tính cho kỳ 08:00 hôm nay đến 08:00 hôm sau. Dữ liệu bán theo ngày chỉ đủ để kiểm tra quyết định ở các mốc như vậy.
- **Khi nhập hàng hoặc có biến động lớn trong ngày**, cập nhật S ngay. Để đổi chế độ trong ngày, cần dự báo mới cho 24 giờ tới hoặc ước lượng nhu cầu còn lại đến cuối kỳ. Chỉ dùng tỷ trọng doanh số theo giờ nếu có dữ liệu giờ đáng tin cậy. Nếu chưa có, bản đầu có thể giữ riêng sau nhập đến lần chốt kế, đồng thời thử riêng cách đánh giá lại ngay trên kịch bản giả lập.
- **Không suy ra giờ hết hàng từ dự báo tổng ngày.** Dùng lại toàn bộ dự báo lúc 08:00 với số tồn lúc 16:00 có thể khiến hệ thống chia sớm. Trừ máy móc số đã bán khỏi trung bình ngày cũng bỏ qua khả năng nhu cầu đang tăng đột biến.

## 3. Vì sao không luôn chia riêng rồi tự điều chuyển?

Khi còn một chiếc và hai kênh, chia riêng chỉ có thể là 1/0 hoặc 0/1. Khách vào kênh hiện 0 có thể rời đi mà không tạo đơn. Hệ thống không thấy nhu cầu đó để chuyển kịp. Khi bán chung, cả hai kênh đều có cơ hội bán chiếc cuối. Đổi lại, nếu hai kênh cùng nhận đơn trước khi thông tin hết hàng truyền tới nơi còn lại, một đơn có thể thiếu hàng.

**Ví dụ tính toán độc lập.** Xét 1.000 lần bắt đầu ngày với một chiếc. Giả sử hai kênh có nhu cầu bằng nhau, khách đến độc lập theo quá trình Poisson đều trong ngày, mỗi đơn một chiếc, mỗi kênh tự trừ tồn tức thì và báo kênh kia sau 5 phút. Không nhập thêm hàng, không chuyển khách, chia riêng giữ một kênh suốt ngày. Đây là minh họa cơ chế, không đại diện tỷ lệ thực tế trên sàn.

| Dự báo tổng/ngày | P(chạm tồn) | Nếu bán chung, số chiếc bán vượt kỳ vọng | Nếu chia riêng, số chiếc bán thành công giảm so với chung |
|---:|---:|---:|---:|
| 0,2 | 18,13% | 0,063 | 86,11 |
| 10 | 99,995% | 17,21 | 6,69 |

Với r = μ/2 và δ = 5/1.440 ngày, xác suất bán được chiếc thật trong ngày là 1 − exp(−2r) khi chung và 1 − exp(−r) khi riêng. Xác suất hai kênh đều bán chiếc đó trước cuối ngày là (1 − exp(−rδ)) × (1 − exp(−r(2−δ))). Công thức cuối tính trường hợp hai lượt mua đầu tiên của hai kênh đều trong ngày và cách nhau không quá δ.

**Quy tắc 10% chia cả hai mã.** Nếu hai loại thiệt hại được tính ngang nhau, ví dụ trên lại ủng hộ bán chung cho mã chậm và chia riêng cho mã nhanh. Vì vậy cần đo cả thiệt hại do chia quá sớm. Độ trễ và độ tập trung đơn theo kênh là thông tin bổ sung đáng thử. Không mặc định mọi SKU chỉ còn một chiếc đều phải dùng chung hoặc đều phải chia.

## 4. Bằng chứng và câu hỏi còn mở

### Bảng 4.1 trong tài liệu đề xuất

Trong kịch bản khan hàng, trễ 60 phút và 60% đơn vào cùng một giờ, trên 1.000 chiếc muốn mua ở H&M, bán chung vượt 3,24 chiếc. Chuyển theo Mean7 còn 0,37 và theo hồi quy Poisson còn 0,30. Poisson giảm thêm 0,07 chiếc bán vượt so với Mean7, đồng thời giảm thêm 0,03 chiếc bán thành công. Khi trễ 30 giây và đơn vẫn dồn, bán chung chỉ vượt 0,06 trên H&M và 0,11 trên M5. M5 chưa có kết quả hồi quy Poisson ở bảng này.

Điểm mạnh là có tín hiệu ủng hộ chuyển chế độ trong kịch bản khó. Tuyên bố mức giảm hơn 90% nhờ riêng học máy sẽ gộp tác dụng của thay đổi chính sách, dự báo đơn giản và mô hình học máy. Chưa có số tách riêng tác dụng của việc **mở lại tồn chung**.

### Kiểm tra bổ sung trên mẫu H&M bán thưa

Dùng mã dự báo ở mốc Git `f863c06f`, dữ liệu 183 mã, 56 ngày cuối từ 29/07 đến 22/09/2020, tổng cộng 10.248 lượt SKU-ngày. Mỗi hàng dưới đây là một phép thử độc lập giả định tất cả các lượt đang bán chung và cùng còn S chiếc đầu ngày. Cột cuối đếm trong các lượt đề xuất chia có bao nhiêu lượt số bán lịch sử lớn hơn S.

| S | Lượt đề xuất chia theo Mean7 / hồi quy | Lượt hai phương pháp chọn khác nhau | Số bán lịch sử > S trong các lượt đề xuất chia, Mean7 / hồi quy |
|---:|---:|---:|---:|
| 1 | 4.048 / 5.488 | 1.440 | 644 / 660 |
| 2 | 1.497 / 1.573 | 258 | 382 / 384 |
| 3 | 785 / 780 | 153 | 275 / 270 |
| 5 | 402 / 355 | 89 | 164 / 165 |
| 10 | 145 / 146 | 17 | 67 / 71 |
| 12 | 131 / 116 | 23 | 50 / 48 |

Ở S = 1, trong 1.440 lượt chỉ hồi quy đề xuất chia, 105 lượt bán ít nhất một chiếc, 16 lượt bán từ hai chiếc. Tại S = 3, hai phương pháp có số lượt chia gần bằng nhau nhưng bất đồng ở 153 lượt. **Cần chấm chính các lượt bất đồng** để biết liệu mô hình chọn ngày tốt hơn hay chỉ thận trọng hơn.

Đây là đối chiếu quyết định ở trạng thái giả định. Không thể coi 16 lượt đó là 16 lần bán vượt có thể tránh được. Còn thiếu giờ mua, kênh mua, lượng hàng thực tế và trạng thái đồng bộ. Mẫu 183 mã khác mẫu 200 mã bán chạy trong bảng 4.1. Không dùng kết quả này để đặt ngưỡng chính thức.

**Cách tái lập.** Dùng `apps/ai/forecast/sku24h/run_hm.py` tại mốc trên, dữ liệu `octoflow_hm_products/octoflow_hm_products` có SHA-256 tệp sales_daily bắt đầu bằng `bb87bef0`. Dùng đúng phần chia thời gian, đặc trưng và chọn hệ số điều chuẩn của chương trình. Hệ số đã chọn là 0,0001. Với mỗi S và từng cột μ của dự báo kiểm tra, tạo mặt nạ `poisson.sf(S - 1, mu) > 0.10`. Đếm tổng mặt nạ, số lượt hai mặt nạ khác nhau và số lượt mặt nạ đúng đồng thời `y > S`. Không mở dữ liệu kiểm tra M5.

## 5. Thiết kế thí nghiệm bảo vệ được trước hội đồng

1. **So chiều chuyển.** Chạy luôn chung, luôn riêng, chung → riêng rồi giữ riêng sau lần đầu, và đổi hai chiều. So hai phương án cuối để đo riêng giá trị mở lại. Giữ cùng cách chia và bổ sung hạn mức khi đang riêng.
2. **So với luật mạnh.** Thêm luôn riêng có tự chuyển khi một kênh còn 0 hoặc 1, ngưỡng cố định được chọn trên validation, ngưỡng số ngày đủ bán, tồn dự phòng theo tốc độ bán và độ trễ. Nếu cho phép tự chuyển tức thì, cho mọi nhánh tương ứng cùng quyền tự động. Báo riêng trường hợp phải chờ người duyệt.
3. **Tách hiệu quả học máy.** Thay Mean7 bằng hồi quy Poisson, giữ nguyên công thức xác suất, ngưỡng, quyền chuyển và cách chia. Sau đó so thêm ở cùng tỷ lệ thời gian chia riêng hoặc cùng mức bán vượt đã chọn trên validation. Phân tích cả hai chiều và các lượt hai mô hình bất đồng.
4. **Đo đúng rủi ro.** Phân biệt chạm tồn, yêu cầu mua vượt tồn, kênh thực sự nhận bán vượt và yêu cầu bị từ chối khi kho còn hàng. Ghi số chiếc giao được trên 1.000 chiếc muốn mua, số chiếc bán vượt, số lần đổi mỗi chiều, thời gian ở chế độ riêng, số lượt ghi và thời gian chờ duyệt. Không gộp doanh số mất với số lượt bị chặn tạm thời.
5. **Kiểm tra điều kiện áp dụng.** Đo từ khi kênh A nhận đơn tới lúc kênh B áp dụng tồn mới. Tách lúc bình thường, lúc đông khách và lúc không xác minh được. Nếu chỉ có giờ giả lập, ghi rõ là kịch bản thử tải. Chạy lại với độ trễ khác nhau giữa các kênh, đơn trong lúc chuyển, nhập hàng giữa kỳ và ghi thành công một phần.
6. **Chốt tiêu chí trước thử nghiệm.** Chọn mức giảm tỷ lệ đáp ứng tối đa chấp nhận được với giảng viên, báo cả chi phí chuyển. Dùng cùng chuỗi yêu cầu cho mọi chính sách và lịch sử quan sát riêng của mỗi chính sách. Tính chênh lệch ghép cặp theo cụm sản phẩm. Tách H&M thăm dò và M5 bốn cửa hàng mô phỏng bốn luồng bán. Đối chiếu lịch sử sử dụng M5 trước khi gọi tập kiểm tra là chưa từng xem.

## 6. Quy trình thực thi trên ứng dụng

Tài liệu đề xuất duyệt quy tắc một lần. [Bản bàn giao hướng đã chốt](BAN_GIAO_DE_TAI_AI_01_CHUYEN_CHE_DO_TON_KHO.md) xác định cơ chế phê duyệt mặc định là nội dung cần thống nhất. Nên mô phỏng riêng hai trường hợp duyệt quy tắc và duyệt từng thay đổi. Trong bản demo tự động, chỉ chuyển các SKU thuộc chính sách đã bật và ghi lại dự báo, tồn, hai ngưỡng, lý do chuyển và trạng thái từng kênh.

- **Chung → riêng.** Lập hạn mức nguyên theo tỷ trọng bán 28 ngày có trọng số, tổng không vượt S. Giảm quyền, đọc lại, nhận các đơn phát sinh trong lúc chuyển và tính lại nếu dữ liệu đổi. Khi có lệnh chưa rõ kết quả, giữ trạng thái đang đối soát và chặn cấp thêm quyền có thể trùng.
- **Riêng → chung.** Kiểm tra phiên bản tồn và các đơn đến muộn, bảo đảm không có lệnh cũ chưa xác minh, đối soát rồi mới mở quyền bán chung. Chế độ chung chấp nhận một mức rủi ro khi nhiều kênh nhận đơn độc lập. Không dùng tổng lượng hiển thị ở các kênh để suy ra tồn vật lý.
- **Bảo vệ khi chuyển dở.** Nếu một kênh không phản hồi, không đánh dấu chuyển thành công. Kiểm tra đơn phát sinh trong lúc chờ, lệnh cũ đến sau lệnh mới và phục hồi sau khi khởi động lại.

**Kết luận có thể bảo vệ hiện nay.** Nhóm chọn đánh giá chính sách chuyển hai chiều theo dự báo từng SKU. Học máy tạo đầu vào có ảnh hưởng trực tiếp tới ngưỡng hành động. Ưu thế của hồi quy Poisson so với dự báo đơn giản và giá trị thực tế của chuyển hai chiều vẫn là các giả thuyết cần kiểm chứng.
