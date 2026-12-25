# Bộ câu hỏi bảo vệ OctoFlow

Bộ câu hỏi theo báo cáo rút gọn 100 trang. Kết quả chính ở Bảng 5.13 và Hình 5.1. Xem [số liệu gốc của mô phỏng 224 ngày](../ai/stock-mode/rolling224/README.md) để đối chiếu.
Cột "Ai" là người nên trả lời chính: **Hoàng** (Core tồn kho, dự báo 24 giờ, chọn chế độ tồn, AI-02) hoặc **Huy** (Seller App, kết nối kênh, ghép SKU, đánh giá LightGBM). Hai bạn đổi lại nếu phân công thực tế khác.

## Cách trả lời chung

- Trả lời 3 ý: kết luận, số liệu, giới hạn. Mỗi câu khoảng 30 đến 45 giây.
- Câu nào báo cáo ghi "chưa đủ bằng chứng" thì nói đúng như vậy. Đừng nói mạnh hơn báo cáo.
- Không biết thì nói "phần này nhóm chưa đo", rồi nêu cách sẽ đo. Đừng đoán số.
- Một câu nên thuộc lòng: **"Hệ thống giảm bán vượt nhờ quy tắc chọn chế độ tồn. Nhóm đã đo riêng phần học máy đóng góp: có, nhưng nhỏ."**

---

## A. Năm câu khó nhất (tập trước)

### 1. Học máy có thật sự cần không? Trung bình 7 ngày có đủ không? (Hoàng)
- **Dự báo.** Trên 20.859.823 lượt SKU–ngày đủ lịch sử, WAPE của LightGBM là 60,77%, thấp hơn Mean7 (79,57%) 18,80 điểm phần trăm. Khoảng tin cậy 95% của chênh lệch từ 17,11 đến 20,85 điểm phần trăm.
- **Quyết định.** Trên cùng 224 ngày H&M, nhóm lọc 15.491 SKU với 3.123.316 yêu cầu gốc. Bốn mô hình cùng dùng NB2 khi quyết định, k = 5 và r = 3. Điểm trên 1.000 yêu cầu lần lượt là Mean7 0,31642, Poisson 0,31036, NB2 0,31771 và LightGBM **0,29665** (Bảng 5.13).
- **Mức giảm.** Dùng số đếm trước khi làm tròn, (94.874 − 88.948) / 94.874 ≈ **6,25%** so với Mean7. Khoảng tin cậy 95% từ 5,02% đến 7,57%, p sau hiệu chỉnh Holm bằng 0,0006. Chênh lệch tuyệt đối là 0,01976 điểm trên 1.000 yêu cầu.
- **Ứng dụng.** Trung bình bảy ngày là mốc so sánh hữu ích. LightGBM dẫn đầu ba trong bốn đợt nhưng lợi ích tập trung ở tình huống trễ một giờ. Cần đo tiếp trên cửa hàng thật trước khi quy đổi thành tiền.

### 2. Vì sao có cả mức giảm 6,25%, mức giảm 5,64% và mức tăng 271 điểm? (Hoàng)
- **Bảng 5.13** đo riêng tác động của dự báo. Nhóm giữ cùng quy tắc, thông tin trễ và cách chia mỗi sáng. [Mức giảm 6,25%](../ai/stock-mode/rolling224/README.md) gộp bốn đợt, mỗi đợt 56 ngày.
- **Mục 5.3(b)** chỉ xét đợt cuối trên 8.505 SKU và 831.737 yêu cầu. Điểm từ 0,31230 xuống 0,29468, giảm 5,64%. Đợt này đã nằm trong 224 ngày.
- **Bảng B.5** so cấu hình trên 8.976.149 yêu cầu với trễ 300 giây. Mean7 dùng Poisson, k = 30, đạt 3.139 điểm. LightGBM dùng NB2, k = 5, đạt 3.410 điểm. Giao thêm 287 chiếc nhưng nhận vượt thêm 186 chiếc nên 3 × 186 − 287 = +271 điểm. Khoảng tin cậy 95% từ −321 đến +828 chứa 0. Chưa rõ cấu hình nào tốt hơn.

### 3. Toàn bộ là mô phỏng, vậy kết quả có ý nghĩa gì ngoài thực tế? (Hoàng)
- **Số bán là thật** (H&M, M5). Phần mô phỏng là tồn kho, giờ đặt hàng và độ trễ đồng bộ.
- Kết quả cho biết phương án nào tốt hơn **trong cùng điều kiện**, chưa cho biết mức lợi tuyệt đối ở một cửa hàng cụ thể.
- Báo cáo đã ghi giới hạn này ở mục 6.2. Việc ưu tiên tiếp theo là theo một đơn thật từ sàn về kho rồi đọc lại tồn trên các kênh còn lại.

### 4. Dữ liệu H&M và M5 có phù hợp bài toán đa kênh không? (Huy)
- Không khớp hoàn toàn: H&M không phân biệt cỡ, còn "kênh" của M5 là các cửa hàng cùng bang.
- Nhóm không tìm được dữ liệu công khai có số bán theo SKU trên nhiều kênh, nên dùng hai bộ gần nhất và ghi rõ giới hạn.
- H&M có hai kênh bán (cửa hàng và trực tuyến) nên vẫn phản ánh được việc chia hàng giữa các kênh.

### 5. Sản phẩm dùng k = 5, thí nghiệm lại dùng k = 20 và 40. Vì sao không thống nhất? (Hoàng)
- Đây là hai thí nghiệm khác nhau. Thí nghiệm 24 điều kiện chọn k = 40 (H&M) và 20 (M5). Thí nghiệm cuốn chiếu trên toàn bộ H&M chọn k = 5 trên tám đợt đầu, và sản phẩm dùng kết quả này.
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
- Mô hình **không sửa số dư kho trực tiếp**. Nó chỉ đề xuất, việc thay đổi đi qua bộ phân bổ có kiểm tra.

### 11. Làm sao một đơn không bị trừ kho hai lần? (Hoàng)
- Mỗi yêu cầu có một khóa yêu cầu. Gửi lại cùng khóa, cùng nội dung thì Core trả kết quả cũ. Cùng khóa mà khác nội dung thì Core từ chối.
- Đơn, số dư và nhật ký kho ghi trong cùng một giao dịch cơ sở dữ liệu.
- Kiểm chứng: lệnh xác nhận phát lại không làm giảm tồn lần hai (mục 5.1).

### 12. Hai người cùng mua chiếc cuối thì sao? (Hoàng)
- Core chỉ xác nhận một. Thí nghiệm contention: tồn 3 và 1 chiếc, 10 yêu cầu đồng thời, Core xác nhận 4 và từ chối 6, tồn cuối bằng 0 (Bảng 5.3).
- Cả 627 bản ghi số dư được kiểm tra đều hợp lệ, không có số âm.
- Giới hạn: mẫu này kiểm tra tính đúng, chưa đo sức chịu tải.

### 13. Core đúng rồi thì vì sao vẫn có đơn vượt? (Hoàng)
- Vì kênh hiển thị tồn cũ. Thí nghiệm stale-channel: kênh nhận 10 đơn, Core chỉ xác nhận 3 và từ chối 8 (tính cả một giao dịch tại quầy).
- Số dư ở kho chưa từng âm, nhưng khách đã đặt thành công trên kênh. Đây là lý do cần xác minh tồn trên kênh và cần chế độ chia riêng.

### 14. "Giảm trước, tăng sau" là gì? (Hoàng)
- Khi chuyển hạn mức từ kênh B sang kênh A, hệ thống giảm B trước, đọc lại để chắc B đã giảm, rồi mới tăng A.
- Nếu mất phản hồi sau lệnh giảm, hệ thống chưa tăng. Tổng hạn mức các kênh không bao giờ vượt lượng còn lại.
- Thử nghiệm bốn kênh: từ cùng hiển thị 12 chiếc sang 7 + 3 + 1 + 1 = 12, mỗi đích đọc lại hai lần đều khớp (Bảng 5.15).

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
- Phân tích nguyên nhân 38 ca là việc còn lại, đã ghi ở hướng phát triển.
- **Hai bạn nên mở hồ sơ kiểm thử xem lại tên các ca trước khi bảo vệ.**

### 20. Ứng dụng chạy trên những nền tảng nào? (Huy)
- Web và di động qua Capacitor. Repo có cấu hình build Android, iOS, Windows, macOS.
- Phần đánh giá trong báo cáo **chưa gồm** triển khai trên thiết bị Android.

---

## D. Nghiên cứu dự báo

### 21. Vì sao chọn LightGBM? (Huy)
- Số bán theo ngày là số đếm, nhiều ngày bằng 0. LightGBM học được quan hệ phi tuyến giữa nhịp mua và lượng bán.
- So với hai hồi quy dùng cùng 22 đặc trưng: WAPE thấp hơn Poisson 2,70 điểm và thấp hơn NB2 4,51 điểm, đều có ý nghĩa thống kê.
- Khi giữ chung quy tắc phân bổ, điểm thiệt hại của LightGBM thấp hơn Mean7 6,25%, thấp hơn hồi quy Poisson 4,42% và thấp hơn hồi quy NB2 6,63%.

### 22. Mô hình dùng những đặc trưng gì? (Huy)
- 22 biến, từ tối đa 28 ngày bán gần nhất: lượng bán trễ, thống kê 7 đến 28 ngày, số ngày từ lần bán cuối, thứ trong tuần.
- LightGBM học kỳ vọng với hàm mất mát Poisson, sau đó hiệu chỉnh độ phân tán theo NB2.

### 23. WAPE 60% là cao, mô hình có dùng được không? (Huy)
- Hàng thời trang bán thưa: phần lớn SKU mỗi ngày bán 0 hoặc 1 chiếc, nên sai số tương đối luôn cao.
- Điều cần xem là so với đối chứng: Mean7 là 79,57%.
- Quy tắc dùng cả phân phối xác suất, không chỉ một con số dự báo.

### 24. Vì sao dùng NB2 thay vì Poisson? (Hoàng)
- Poisson giả định phương sai bằng trung bình nên đánh giá thấp những ngày bán đột biến.
- NB2 thêm tham số phân tán. Ở Bảng 5.13, “hồi quy NB2” là một mô hình dự báo. Còn phân phối NB2 dùng để tính rủi ro là bước chung của cả bốn mô hình. Nhóm lấy cùng độ phân tán từ giai đoạn hiệu chỉnh LightGBM từng đợt.

### 25. Đánh giá thế nào để không rò rỉ dữ liệu? (Huy)
- H&M có 12 đợt, mỗi đợt 56 ngày. Huấn luyện trước 28 ngày hiệu chỉnh, rồi mới chấm dự báo. Bốn đợt cuối tạo thành 224 ngày đánh giá.
- Ở Bảng B.5, nhóm chọn k riêng trên tám đợt đầu. Ở Bảng 5.13, nhóm giữ k = 5 cho cả bốn mô hình. Từng đợt chọn SKU bán bình quân từ 0,2 chiếc/ngày và ít nhất 3 chiếc mỗi kênh trong 56 ngày trước kỳ hiệu chỉnh.
- Đây là phân tích hồi cứu vì nhóm đã xem các kỳ H&M này trong quá trình nghiên cứu. Từng mô hình chỉ dùng dữ liệu có sẵn trước thời điểm dự báo.
- Để ước lượng độ bất định của điểm thiệt hại, nhóm lấy mẫu lại ghép cặp 9.999 lần theo 8.176 cụm sản phẩm, giữ các đợt và các lần phát lại của cùng cụm. Nhóm hiệu chỉnh Holm cho sáu cặp mô hình.

### 26. Điểm thiệt hại tính thế nào? r và k là gì? (Hoàng)
- Ở Bảng 5.13, điểm trên 1.000 yêu cầu bằng `1.000 × (r × số nhận vượt + số giao khi luôn dùng chung − số giao của phương án) / tổng số yêu cầu phát lại`. Điểm càng thấp càng tốt.
- **r = 3** là trọng số chấm điểm. Một chiếc nhận vượt tính ba điểm. **k = 5** là hệ số ra quyết định mỗi sáng. k càng lớn, hệ thống càng dễ đề xuất chia riêng.
- Nhóm cộng số đếm rồi mới chia. 24 điều kiện × 4 lần lặp tạo 96 lượt phát lại của 3.123.316 yêu cầu, tức 299.838.336 lượt mỗi mô hình. Các lượt phát lại cùng yêu cầu có liên hệ với nhau.

### 27. r = 3 lấy từ đâu? (Hoàng)
- Là giả định của nhóm, chưa đo ở cửa hàng thật.
- Mốc r khoảng 7,22 chỉ thuộc phân tích độ nhạy khi chọn lại k theo r ở Phụ lục B. Ở Bảng 5.13, nhóm giữ k = 5 và dùng r = 3 để chấm cả bốn mô hình.
- Đo chi phí hủy đơn thật là việc ưu tiên trong hướng phát triển.

### 28. Kết quả chính của phần chọn chế độ tồn (B1)? (Hoàng)
- Bảng 5.11 đo tác động của cả chính sách. Trong 24 điều kiện, quy tắc chi phí giảm 87–93% số nhận vượt so với luôn chung. Trên H&M, luôn chung đạt 0,765 điểm, luôn riêng có tự chuyển 0,643, quy tắc dùng TB7 0,154 và dùng LightGBM 0,144.
- Bảng 5.13 đo đóng góp của dự báo khi giữ cùng quy tắc. Mức giảm 6,25% so với Mean7 là mức giảm điểm thiệt hại mô phỏng. Hai tỷ lệ có đối chứng và đơn vị khác nhau.

### 29. Kết quả chính của phần chia lại hạn mức (B2)? (Hoàng)
- Phát hiện: SKU đang chia riêng không được chia lại, nên kênh bán hết phần đứng ở 0 đến lần nhập hàng sau, dù kênh khác còn hàng.
- Trên H&M: giữ phần qua đêm 5,934 điểm, chia lại mỗi sáng theo dự báo 0,222 (Bảng 5.12). Số lượt ghi lên kênh 0,82 mỗi đơn, thấp hơn luôn chung (0,91).
- Chia theo tỷ trọng đơn giản đã đạt 0,231, gần bằng chia theo dự báo.
- Giới hạn: chưa có kiểm định ghép cặp cho hiệu số, nên báo cáo ghi "chưa đủ kết quả kiểm định để kết luận trọn vẹn".

### 30. TB7 và Mean7 khác gì nhau? (Hoàng)
- Cả hai lấy tổng số bán bảy ngày cộng 0,5 rồi chia cho 7.
- Phân phối dùng để tính rủi ro tùy phép thử. Mean7 ở Bảng B.5 dùng Poisson. Ở Bảng 5.13, Mean7 và ba mô hình còn lại cùng dùng NB2.

### 31. Vì sao WAPE ở Bảng 5.10 là 59,1% mà Bảng 5.13 là 60,77%? (Huy)
- Hai mẫu và hai kỳ đánh giá khác nhau. Báo cáo có ghi chú điều này ngay dưới Bảng 5.13.

---

## E. Câu hỏi về nhóm và hướng phát triển

### 32. Mỗi người làm phần nào?
- **Hoàng:** Core tồn kho (giữ hàng, xác nhận, chống trừ lặp), dự báo 24 giờ, quy tắc chọn chế độ tồn, thí nghiệm AI-02 và chia lại hạn mức, build đa nền tảng.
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
- Mở sẵn Bảng 5.3, 5.11, 5.12, 5.13, B.5, Hình 5.1 và [số liệu gộp 224 ngày](../ai/stock-mode/rolling224/scores.csv).
- Xem lại hồ sơ 38 ca kiểm thử thất bại (câu 19).
