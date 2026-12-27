# Bộ câu hỏi bảo vệ OctoFlow

Soạn ngày 24/12/2026, cập nhật ngày 27/12/2026 theo bản báo cáo 82 trang. Số liệu lấy từ báo cáo, có ghi bảng để mở ra khi cần.
Cột "Ai" là người nên trả lời chính: **Hoàng** (Core tồn kho, dự báo 24 giờ, chọn chế độ tồn và chia hạn mức) hoặc **Huy** (Seller App, kết nối kênh, ghép SKU, đánh giá LightGBM). Hai bạn đổi lại nếu phân công thực tế khác.

Đề tài nghiên cứu hai chức năng AI: **dự báo nhu cầu 24 giờ** và **chọn chế độ tồn, chia hạn mức**. Phần mềm còn có **ghép SKU giữa các kênh** và các chức năng AI phụ ở Bảng 4.6 (dự báo 7–30 ngày, chia theo số bán gần đây, cảnh báo đồng bộ bất thường, soạn nội dung sản phẩm). Nếu hội đồng hỏi các thẻ khác trên màn hình Trợ lý AI, nói rõ là chức năng phụ, chưa đánh giá trong báo cáo. Khi trả lời cũng dùng các tên này. Hai thí nghiệm ở Bảng 5.3 và 5.4 gọi là **phép thử chọn chế độ** và **phép thử chia lại**.

## Cách trả lời chung

- Trả lời 3 ý: kết luận, số liệu, giới hạn. Mỗi câu khoảng 30 đến 45 giây.
- Câu nào báo cáo ghi "chưa đủ bằng chứng" thì nói đúng như vậy. Đừng nói mạnh hơn báo cáo.
- Không biết thì nói "phần này nhóm chưa đo", rồi nêu cách sẽ đo. Đừng đoán số.
- Một câu nên thuộc lòng: **"Hệ thống giảm bán vượt nhờ quy tắc chọn chế độ tồn. Riêng quy tắc với trung bình 7 ngày đã giảm 58,1% điểm thiệt hại. Thay bằng học máy thì giảm thêm 6,25%."**

---

## A. Năm câu khó nhất (tập trước)

### 1. Học máy có thật sự cần không? Trung bình 7 ngày có đủ không? (Hoàng)
- Về **độ chính xác dự báo**, LightGBM rõ ràng tốt hơn: WAPE 60,77% so với 79,57% của Mean7, giảm 18,80 điểm, khoảng tin cậy 95% từ 17,11 đến 20,85 (Bảng 5.5).
- Nói luôn điểm yếu trước khi bị hỏi: 79,57% là Mean7 **có làm trơn** (cộng 0,5 vào tổng 7 ngày). Trung bình 7 ngày không làm trơn có WAPE 65,07%, nên so với bản này LightGBM chỉ giảm 4,30 điểm (mục 5.3e).
- Về **thiệt hại khi ra quyết định**, cùng NB2, k = 5 và r = 3: LightGBM thấp hơn Mean7 6,25%, khoảng tin cậy 95% từ 5,02% đến 7,57% (Bảng 5.5).
- Khi mỗi mô hình dùng k tốt nhất của nó, Mean7 có điểm thấp hơn (3.139 so với 3.410), nhưng khoảng tin cậy của chênh lệch từ −321 đến +828, chứa 0. Tức là **chưa đủ bằng chứng** bên nào tốt hơn (Bảng A.1).
- Trong 24 điều kiện mô phỏng, quy tắc dùng Mean7 đạt 0,154 điểm, dùng LightGBM đạt 0,144. Học máy chỉ giảm thêm 0,009 điểm trên 1.000 chiếc (Bảng 5.3).
- Kết luận nên nói: phần lớn lợi ích đến từ quy tắc (giảm 58,1% với Mean7, 60,7% với LightGBM so với luôn dùng chung). Học máy có lợi rõ hơn khi chi phí nhận vượt cao (ở r = 30 LightGBM giảm 4.006 điểm so với Mean7).

### 2. Dự báo chính xác hơn mà sao ở Bảng A.1 kết quả không tốt hơn? (Hoàng)
- Vì sai số dự báo và thiệt hại là hai thước đo khác nhau. Quy tắc chỉ cần biết SKU nào có nguy cơ hết hàng, không cần đoán đúng từng chiếc.
- LightGBM chọn k = 5 nên cho dùng chung nhiều hơn: giao thêm 287 chiếc nhưng nhận vượt thêm 186 chiếc. Với r = 3: 3 × 186 − 287 = +271 điểm.
- Hai phương pháp dùng hai hệ số k khác nhau (5 và 30), nên phép so sánh này chưa tách riêng được tác động của mô hình. Khi cho cùng k = 5 (Bảng 5.5), LightGBM tốt hơn 6,25%.

### 3. Toàn bộ là mô phỏng, vậy kết quả có ý nghĩa gì ngoài thực tế? (Hoàng)
- **Số bán là thật** (H&M, M5). Phần mô phỏng là tồn kho, giờ đặt hàng và độ trễ đồng bộ.
- Kết quả cho biết phương án nào tốt hơn **trong cùng điều kiện**, chưa cho biết mức lợi tuyệt đối ở một cửa hàng cụ thể.
- Báo cáo đã ghi giới hạn này ở mục 6.2. Việc ưu tiên tiếp theo là theo một đơn thật từ sàn về kho rồi đọc lại tồn trên các kênh còn lại.

### 4. Dữ liệu H&M và M5 có phù hợp bài toán đa kênh không? (Huy)
- Không khớp hoàn toàn: H&M không phân biệt cỡ, còn "kênh" của M5 là các cửa hàng cùng bang.
- Nhóm không tìm được dữ liệu công khai có số bán theo SKU trên nhiều kênh, nên dùng hai bộ gần nhất và ghi rõ giới hạn.
- H&M có hai kênh bán (cửa hàng và trực tuyến) nên vẫn phản ánh được việc chia hàng giữa các kênh.

### 5. Sản phẩm dùng k = 5, thí nghiệm lại dùng k = 20 và 40. Vì sao không thống nhất? (Hoàng)
- Đây là hai thí nghiệm khác nhau. Thí nghiệm 24 điều kiện chọn k = 40 (H&M) và 20 (M5). Thí nghiệm cuốn chiếu trên toàn bộ H&M chọn k = 5 trên tám đợt đầu, và sản phẩm dùng kết quả này khi xác minh đúng tệp LightGBM. Khi phải dùng Mean7 dự phòng, sản phẩm dùng k = 20.
- k phụ thuộc mô hình và điều kiện mô phỏng, báo cáo có ghi ở phần hạn chế.
- Việc cần làm thêm: chạy lại so sánh B2 với đúng k = 5 (mục 6.3).

---

## B. Bài toán và phạm vi

### 6. Đề tài giải quyết vấn đề gì? (Ai cũng phải trả lời được)
- Một SKU bán trên nhiều kênh. Mỗi kênh cập nhật tồn chậm khác nhau, nên hai kênh có thể cùng bán chiếc cuối. Ví dụ Bảng 1.1: kho có 5 chiếc, hai kênh nhận 7 đơn, thiếu 2 chiếc.
- Nhóm làm hai việc: xây hệ thống đồng bộ tồn theo SKU, và nghiên cứu xem dự báo có giúp chọn giữa "dùng chung" và "chia riêng" cho từng SKU không.

### 7. Khác gì Sapo, Nhanh.vn, KiotViet? (Huy)
- Các phần mềm đó đồng bộ tồn theo chu kỳ: Nhanh.vn trung bình 5 đến 10 phút, Sapo mỗi 8 giờ khi tồn trên 1.000.
- OctoFlow thêm ba điểm: đọc lại tồn trên kênh để xác minh sau khi ghi, giảm hạn mức kênh cấp trước khi tăng kênh nhận, và đề xuất chế độ tồn theo từng SKU mỗi sáng.
- Nhóm không khẳng định tốt hơn về hiệu năng, vì chưa đo so sánh trực tiếp.

### 8. "Dùng chung" và "chia riêng" khác nhau thế nào? (Hoàng)
- **Dùng chung:** mọi kênh hiển thị toàn bộ tồn. Không ai bị chặn khi còn hàng, nhưng dễ nhận vượt.
- **Chia riêng:** mỗi kênh một hạn mức, tổng không vượt tồn. Không nhận vượt, nhưng một kênh có thể hết phần khi kênh khác còn hàng.
- Hàng nhiều so với sức bán thì dùng chung. Hàng khan thì chia riêng.

### 9. Phạm vi hệ thống đến đâu? (Huy)
- Một cửa hàng, một kho logic.
- Chưa có: thu tiền thật, bán khi mất mạng, nhiều kho, cam kết thời gian đồng bộ.

---

## C. Hệ thống

### 10. Kiến trúc tổng thể? (Hoàng)
- Máy chủ Go (bộ định tuyến chi), cơ sở dữ liệu PostgreSQL. Các mô-đun nghiệp vụ và tiến trình nền chạy trong một tiến trình Go.
- Seller App: React, TypeScript, Vite, đóng gói di động bằng Capacitor.
- Dịch vụ dự báo viết bằng Python. Go gửi lịch sử từng SKU tới `POST /forecast/skus` và nhận dự báo 24 giờ.
- Mô hình **không sửa số dư kho trực tiếp**. Nó chỉ dự báo, việc đổi hạn mức đi qua bộ phân bổ có kiểm tra.

### 11. Làm sao một đơn không bị trừ kho hai lần? (Hoàng)
- Mỗi yêu cầu có một khóa yêu cầu. Gửi lại cùng khóa, cùng nội dung thì Core trả kết quả cũ. Cùng khóa mà khác nội dung thì Core từ chối.
- Đơn, số dư và nhật ký kho ghi trong cùng một giao dịch cơ sở dữ liệu.
- Kiểm chứng: lệnh xác nhận phát lại không làm giảm tồn lần hai (mục 5.1).

### 12. Hai người cùng mua chiếc cuối thì sao? (Hoàng)
- Core chỉ xác nhận một. Thí nghiệm contention: tồn 3 và 1 chiếc, 10 yêu cầu đồng thời, Core xác nhận 4 và từ chối 6, tồn cuối bằng 0 (mục 5.1b).
- Cả 627 bản ghi số dư được kiểm tra đều hợp lệ, không có số âm.
- Giới hạn: mẫu này kiểm tra tính đúng, chưa đo sức chịu tải.

### 13. Core đúng rồi thì vì sao vẫn có đơn vượt? (Hoàng)
- Vì kênh hiển thị tồn cũ. Thí nghiệm stale-channel: kho có 20 chiếc, quầy bán 18 nên còn 2, nhưng kênh B vẫn hiển thị 10 và nhận 10 đơn. Core chỉ xác nhận 2 đơn và từ chối 8 (mục 5.1c).
- Số dư ở kho chưa từng âm, nhưng khách đã đặt thành công trên kênh. Đây là lý do cần xác minh tồn trên kênh và cần chế độ chia riêng.

### 14. "Giảm trước, tăng sau" là gì? (Hoàng)
- Khi chuyển hạn mức từ kênh B sang kênh A, hệ thống giảm B trước, đọc lại để chắc B đã giảm, rồi mới tăng A.
- Nếu mất phản hồi sau lệnh giảm, hệ thống chưa tăng. Tổng hạn mức các kênh không bao giờ vượt lượng còn lại.
- Thử nghiệm bốn kênh: từ cùng hiển thị 12 chiếc sang 7 + 3 + 1 + 1 = 12, mỗi đích đọc lại hai lần đều khớp (Bảng 5.6).

### 15. Dùng polling hay webhook? (Huy)
- Hệ thống nhận đơn qua cả webhook và truy vấn định kỳ, tùy kênh.
- Thí nghiệm chính dùng bộ mô phỏng với polling chu kỳ 2 giây.
- Nhóm **chưa so sánh** hai cách dưới cùng tải. Đây là giới hạn đã ghi ở mục 6.1.

### 16. Độ trễ đồng bộ là bao nhiêu? (Huy)
- Có một lần đo: khoảng 226 ms từ khi kênh A nhận đơn đến khi kênh B cập nhật xong, trên bộ mô phỏng.
- Đây là một lần thử, **không phải** số đo độ trễ chính thức. Nhóm chưa có p50, p95.

### 17. Kết nối thật với các sàn đến mức nào? (Huy)
- Đã ghi và đọc lại tồn trên Shopify thử nghiệm, WooCommerce phát triển, Lazada và Tiki.
- Tiki: đối chiếu đúng bảy cặp định danh. Shopify: bốn biến thể nháp bị chặn liên kết vì chưa bật theo dõi tồn.
- Chưa có đơn mua thật của khách đi trọn luồng.

### 18. Ghép SKU giữa kho và kênh thế nào để không nhầm? (Huy)
- So mã trên kênh, màu, cỡ và tài khoản nguồn. Thuộc tính đã xác minh mà mâu thuẫn thì không ghép.
- Quản trị viên duyệt liên kết. Danh mục thay đổi thì quyết định cũ phải kiểm tra lại.
- Giới hạn: chưa đánh giá trên mẫu lớn có mã trùng, khác cỡ.

### 19. Có 38 ca kiểm thử thất bại, giải thích thế nào? (Huy)
- 38 ca này thất bại ở cả nhánh đang phát triển lẫn nhánh đối chứng, tức không phải do thay đổi của giai đoạn đó gây ra.
- Ba phép thử phục hồi chuyên biệt đều đạt.
- Bộ ca này viết trước khi có kế hoạch phân bổ. Ngày 27/12/2026 nhóm cập nhật dữ liệu mẫu, bỏ các ca kiểm tra cách gửi tồn trực tiếp đã thay thế rồi chạy lại. Mọi ca còn lại đều đạt (mục 5.2 và Bảng III.2 của [phụ lục chi tiết](../ai/PHU_LUC_CHI_TIET.pdf)).
- Nói đúng mức: lần chạy này không cho biết nguyên nhân của từng ca trong 38 ca cũ.

### 20. Ứng dụng chạy trên những nền tảng nào? (Huy)
- Web và di động qua Capacitor. Repo có cấu hình build Android, iOS, Windows, macOS.
- Nhóm **chưa nghiệm thu** trên điện thoại thật (Bảng 4.6).

---

## D. Nghiên cứu dự báo

### 21. Vì sao chọn LightGBM? (Huy)
- Số bán theo ngày là số đếm, nhiều ngày bằng 0. LightGBM học được quan hệ phi tuyến giữa nhịp mua và lượng bán.
- So với hai hồi quy dùng cùng 22 đặc trưng: WAPE thấp hơn Poisson 2,70 điểm và thấp hơn NB2 4,51 điểm, đều có ý nghĩa thống kê.
- Đối chứng: Mean7, hồi quy Poisson, hồi quy NB2.

### 22. Mô hình dùng những đặc trưng gì? (Huy)
- 22 biến, từ tối đa 28 ngày bán gần nhất: lượng bán trễ, thống kê 7 đến 28 ngày, số ngày từ lần bán cuối, thứ trong tuần.
- LightGBM học kỳ vọng với hàm mất mát Poisson, sau đó hiệu chỉnh độ phân tán theo NB2.

### 23. WAPE 60% là cao, mô hình có dùng được không? (Huy)
- Hàng thời trang bán thưa: phần lớn SKU mỗi ngày bán 0 hoặc 1 chiếc, nên sai số tương đối luôn cao.
- Điều cần xem là so với đối chứng: Mean7 là 79,57%.
- Quy tắc dùng cả phân phối xác suất, không chỉ một con số dự báo.

### 24. Vì sao dùng NB2 thay vì Poisson? (Hoàng)
- Poisson giả định phương sai bằng trung bình nên đánh giá thấp những ngày bán đột biến.
- NB2 thêm tham số phân tán. Khi tham số này bằng 0 thì NB2 trở về Poisson.

### 25. Đánh giá thế nào để không rò rỉ dữ liệu? (Huy)
- Cuốn chiếu theo thời gian: 12 đợt, mỗi đợt 56 ngày, tập huấn luyện luôn nằm trước kỳ kiểm tra.
- Chọn k trên tám đợt đầu, cố định rồi chấm trên bốn đợt cuối (224 ngày, 20.859.823 lượt SKU–ngày).
- Số cây và độ phân tán chọn trên 28 ngày hiệu chỉnh, không dùng tập kiểm tra.
- Nói rõ: đây là phân tích hồi cứu, vì nhóm đã xem các kỳ H&M này trong quá trình nghiên cứu.

### 26. Điểm thiệt hại tính thế nào? r và k là gì? (Hoàng)
- Điểm = (r × số chiếc nhận vượt + số chiếc hụt giao), tính trên 1.000 chiếc khách muốn mua. Càng thấp càng tốt.
- **r** dùng để **chấm kết quả**: một chiếc nhận vượt tốn gấp r lần lãi của một chiếc giao được. Nhóm giả định r = 3, thử thêm 1 và 10.
- **k** dùng để **ra quyết định mỗi sáng**: k càng lớn, hệ thống càng dễ đề xuất chia riêng.

### 27. r = 3 lấy từ đâu? (Hoàng)
- Là giả định của nhóm, chưa đo ở cửa hàng thật.
- Nhóm có kiểm tra độ nhạy: nếu chọn lại k theo r, LightGBM có điểm thấp hơn Mean7 khi r vượt khoảng 7,22.
- Đo chi phí hủy đơn thật là việc ưu tiên trong hướng phát triển.

### 28. Kết quả chính của phần chọn chế độ tồn (B1)? (Hoàng)
- Con số gần với phần mềm nhất: mô phỏng 224 ngày, k = 5, không chuyển trong ngày. Số nhận vượt giảm **64,0%** so với luôn dùng chung (mục 5.3e).
- Trong 24 điều kiện ở Bảng 5.3, quy tắc chi phí giảm 87 đến 93% số nhận vượt. Cấu hình này dùng k = 40 hoặc 20 và **có tự chuyển hạn mức trong ngày**, phần mềm chưa có bước chuyển đó. Số giao chỉ giảm 0,09 đến 0,45 chiếc trên 1.000.
- Trên H&M: luôn chung 0,765 điểm, luôn riêng có tự chuyển 0,643, quy tắc với LightGBM 0,144 (Bảng 5.3).

### 29. Kết quả chính của phần chia lại hạn mức (B2)? (Hoàng)
- Phát hiện: SKU đang chia riêng không được chia lại, nên kênh bán hết phần đứng ở 0 đến lần nhập hàng sau, dù kênh khác còn hàng.
- Trên H&M: giữ phần qua đêm 5,934 điểm, chia lại mỗi sáng theo dự báo 0,222 (Bảng 5.4). Số lượt ghi lên kênh 0,82 mỗi đơn, thấp hơn luôn chung (0,91).
- Chia theo tỷ trọng đơn giản đã đạt 0,231, gần bằng chia theo dự báo.
- Giới hạn: chưa có kiểm định ghép cặp cho hiệu số, nên báo cáo ghi "chưa đủ kết quả kiểm định để kết luận trọn vẹn".

### 29b. Hàng bán tại quầy có được tính vào không? (Hoàng)
- Có. Quầy là một nơi bán như các kênh trực tuyến: chung một dự báo, một quy tắc, một tổng tồn. Khi chia riêng, quầy có hạn mức riêng. Khi dùng chung, quầy bán từ tồn chung.
- Mô phỏng 56 ngày trên 8.505 SKU H&M: điểm thiệt hại giảm 20,5% so với cách chỉ tính kênh trực tuyến. Với một kênh trực tuyến và quầy, mức giảm là 51,7% (Bảng 5.7).
- Phải nói cả mặt chưa tốt. Với hai kênh trực tuyến và độ trễ 300 giây, cách này kém hơn 2,8%. Lợi ích đến chủ yếu khi đồng bộ chậm (Bảng 5.8).
- Coi mã kênh 1 của H&M là quầy là quy ước của nhóm, vì H&M không công bố ý nghĩa hai mã kênh. Chưa đo tại cửa hàng thật.

### 29c. Vì sao độ trễ của quầy khác các kênh trực tuyến? (Hoàng)
- Quầy bán thẳng trên số dư ở Core. Đơn trực tuyến tới quầy chỉ mất thời gian đơn về, đơn tại quầy tới kênh trực tuyến chỉ mất thời gian đẩy tồn.
- Hệ thống lấy trung bình các độ trễ này theo tỷ trọng từng cặp nơi bán (mục 3.4).

### 30. Mean7 là gì? (Hoàng)
- Là trung bình lượng bán bảy ngày có làm trơn: tổng bán 7 ngày cộng 0,5 rồi chia 7. Mã thí nghiệm ghi là `tb7`.
- Phân phối đi kèm khác nhau theo phép thử. Bảng 5.5 dùng NB2, Bảng A.1 dùng Poisson, phép thử 24 điều kiện xét cả hai.

### 31. Vì sao WAPE ở Bảng 5.2 là 59,1% mà Bảng 5.5 là 60,77%? (Huy)
- Hai mẫu và hai kỳ đánh giá khác nhau. Báo cáo có ghi chú điều này ngay dưới Bảng 5.5.

---

### 31b. Vì sao cả bốn mô hình ở Bảng 5.5 đều dùng k = 5? Có thiên vị LightGBM không? (Hoàng)
- k = 5 là mức tốt nhất của LightGBM trên tám đợt chọn, còn mức tốt nhất của Mean7 là 30. Vì vậy phải nói rõ: 6,25% là tác động khi **chỉ thay dự báo trong cùng một quy tắc**, chưa phải so hai cấu hình tốt nhất.
- So hai cấu hình tốt nhất là Bảng A.1, và ở đó chênh lệch chưa có ý nghĩa thống kê.

### 31c. Lợi ích có đều không, hay chỉ đến từ một vài trường hợp? (Hoàng)
- Không đều. Số nhận vượt giảm 1,0% khi trễ 30 giây, 23,6% khi trễ 300 giây và 73,3% khi trễ một giờ. Cửa hàng đồng bộ nhanh gần như không được lợi từ việc chia riêng.
- Đợt 03/6 đến 28/7/2020 đóng góp 56% chênh lệch giữa LightGBM và Mean7. Ở đợt đầu, Mean7 nhỉnh hơn nhưng chưa có ý nghĩa thống kê.

### 31d. Hệ thống có tự đổi hạn mức mà không hỏi người bán không? (Hoàng)
- Có bốn chế độ: tắt, chỉ gợi ý, tự áp dụng khi nhập hàng, tự áp dụng cả khi nhập hàng và mỗi sáng (mục 4.5).
- Nếu chưa ai chọn, hệ thống tự áp dụng khi nhập hàng, với điều kiện máy chủ đã bật đồng bộ tự động và có dịch vụ dự báo. Gợi ý mỗi sáng vẫn cần Admin duyệt.
- Lý do xét lại lúc nhập hàng: nguồn hàng vừa đổi, hạn mức cũ không còn đúng. Thiếu dự báo hoặc số trên kênh chưa khớp thì giữ nguyên chế độ.

### 31e. Vì sao không so với Croston, TSB hoặc mạng nơ-ron? (Huy)
- Chưa làm, và báo cáo ghi là hạn chế ở mục 6.2. Bốn mô hình hiện có gồm một mốc đơn giản, hai hồi quy và một mô hình cây.
- Với hàng bán thưa, Croston và TSB là đối chứng nên thêm trước tiên.

### 31f. Có chạy lại được mô phỏng 224 ngày không? (Hoàng)
- Repo có quy trình, số đếm từng ô và kết quả kiểm định. Chương trình phát lại **chưa có** trong mã nguồn nộp, báo cáo ghi rõ ở mục 6.2.
- Các phép thử ở Bảng 5.2–5.4 và 5.7–5.8 có mã để chạy lại.

---

## E. Câu hỏi về nhóm và hướng phát triển

### 32. Mỗi người làm phần nào?
- **Hoàng:** Core tồn kho (giữ hàng, xác nhận, chống trừ lặp), dự báo 24 giờ, quy tắc chọn chế độ tồn, phép thử chọn chế độ và chia lại hạn mức, build đa nền tảng.
- **Huy:** Seller App, kết nối Shopify, WooCommerce, Lazada, Tiki, ghép SKU khi kết nối kênh, đánh giá LightGBM trên H&M, công cụ thực nghiệm.
- Mỗi người phải trả lời được câu hỏi cơ bản về phần của người kia.

### 33. Nếu có thêm ba tháng thì làm gì?
1. Theo một đơn thật từ sàn về kho, đọc lại tồn trên các kênh còn lại.
2. Chạy lại so sánh B2 với k = 5 và tính khoảng tin cậy ghép cặp.
3. Đo độ trễ, chi phí hủy đơn và lãi tại một cửa hàng thật, rồi chọn lại k.

### 34. Đóng góp chính của đồ án là gì?
- Một hệ thống truy vết được một giao dịch dừng ở bước nào: nhận đơn, ghi kho hay cập nhật kênh.
- Cơ chế giảm trước tăng sau có xác minh tại đích.
- Một phép đánh giá tách riêng độ chính xác dự báo khỏi lợi ích của quyết định, và cho thấy hai thứ này không đi cùng nhau.

### 35. Có dùng công cụ AI khi làm đồ án không?
- Trả lời thật. Commit trong repo có ghi dòng đồng tác giả của công cụ AI, nên hội đồng có thể thấy.
- Điều quan trọng là hai bạn giải thích được thiết kế, số liệu và mã nguồn phần mình.

---

## Việc nên làm trước ngày bảo vệ

- Mỗi người tự nói to phần A (năm câu khó) ít nhất ba lần.
- Chuẩn bị demo: ghép SKU, bán một đơn, xem tồn đổi trên các kênh, chia hạn mức 7 + 3 + 1 + 1.
- Mở sẵn Bảng 4.6, 4.7, 5.1, 5.3, 5.4, 5.5 của báo cáo và Bảng III.1, III.2, Hình II.2 của [phụ lục chi tiết](../ai/PHU_LUC_CHI_TIET.pdf) để chỉ khi được hỏi.
- Đọc lại câu 1, 19, 28 và 31b–31f, đây là những chỗ dễ bị hỏi xoáy nhất.
