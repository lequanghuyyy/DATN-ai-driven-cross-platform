# Dàn ý bảo vệ đồ án OctoFlow

**Nghiên cứu và xây dựng nền tảng đồng bộ tồn kho đa kênh thích ứng dựa trên nhu cầu bằng học máy**

Đào Nguyễn Hoàng và Lê Quang Huy · GVHD TS. Lê Văn Vang · Khoa Công nghệ Thông tin, Trường Đại học Tôn Đức Thắng

**Câu hỏi xuyên suốt**

Kho chỉ còn 5 chiếc áo. Cửa hàng nên cho cả hai kênh cùng bán 5 chiếc hay giới hạn số lượng từng kênh được nhận?

Đề xuất 18 slide trong 15 phút, gồm 90 giây minh họa sản phẩm. Thời lượng chưa tính phần hỏi đáp. Dàn ý dùng cho buổi bảo vệ trước hội đồng. [Hướng dẫn nộp của nhóm](HUONG_DAN_NOP_DATN.md) có yêu cầu riêng về poster cho vòng phản biện.

## Phân công và thời lượng

| Phần | Slide | Thời lượng | Người trình bày | Điều hội đồng cần hiểu |
|---|---|---|---|---|
| Bối cảnh, vấn đề và mục tiêu | 1–4 | 2 phút | Huy | Vì sao kho ghi đúng mà khách vẫn có thể đặt quá số hàng còn lại? |
| Sản phẩm và kiểm chứng | 5–9 | 4 phút 30 giây | Huy 5–6, Hoàng 7–9 | OctoFlow liên kết đúng hàng, xử lý đơn và kiểm tra số lượng trên từng kênh ra sao? |
| Phương pháp và kết quả nghiên cứu | 10–15 | 6 phút 15 giây | Hoàng 10, Huy 11–14, Hoàng 15 | Dự báo giúp ích đến đâu khi chọn chế độ tồn và chia lại hạn mức? |
| Đóng góp, giới hạn và kết luận | 16–18 | 2 phút 15 giây | Hoàng | Nhóm đã chứng minh được gì và cần kiểm chứng thêm điều gì? |

Huy trình bày 7 phút 40 giây, Hoàng 7 phút 20 giây. Các mốc đổi người là sau slide 6, 10 và 14. Đây là phân công đề xuất theo [bộ câu hỏi bảo vệ](CAU_HOI_BAO_VE.md). Số bảng, hình và mục dưới đây theo [bản báo cáo nộp 101 trang](Bao-cao-tot-nghiep-rut-gon.docx).

## Phần 1. Bối cảnh, vấn đề và mục tiêu

### 01. OctoFlow

**Huy · 15 giây**

Đặt tên đề tài đầy đủ, sinh viên và giảng viên hướng dẫn trên bìa. Dùng ảnh một biến thể áo trong giao diện quản lý kho của nhóm.

**Lời mở**

“Thưa hội đồng, nếu kho còn 5 chiếc áo nhưng hai kênh cùng nhận tổng cộng 7 đơn, liệu phần mềm có thể ghi sổ hoàn toàn đúng mà cửa hàng vẫn thiếu hàng giao?”

### 02. Vì sao kho có 5 áo mà hai kênh nhận 7 đơn?

**Huy · 40 giây · Bảng 1.1**

Vẽ theo ba thời điểm. Mỗi đơn mua một chiếc áo đen cỡ M, mã hàng nội bộ là `AO-DEN-M`.

| Thời điểm | Kho còn | Tổng đơn hai kênh đã nhận | Điều xảy ra |
|---|---:|---:|---|
| Ban đầu | 5 | 0 | Cả A và B cùng hiển thị 5 chiếc |
| Sau 4 đơn ở A | 1 | 4 | B vẫn hiển thị 5 chiếc |
| B nhận thêm 3 đơn | 0 | 7 | Kho chỉ xác nhận thêm 1 đơn, còn 2 đơn thiếu hàng |

Ghi rõ đây là tình huống minh họa. Phân biệt thời điểm kênh nhận đơn với thời điểm kho xác nhận có hàng.

### 03. Dùng chung hay chia riêng 5 chiếc áo?

**Huy · 40 giây · Mục 1.1 và Chương 2**

Giữ nguyên hình 5 chiếc áo. So sánh hai cách cấp quyền bán trên cùng nhu cầu.

- **Dùng chung.** A và B đều thấy 5 chiếc. Nếu thông tin đến chậm, hai kênh có thể nhận vượt số hàng thực có.
- **Chia riêng.** A được bán 3 chiếc, B được bán 2 chiếc. Khách thứ tư ở A có thể bị chặn trong khi B vẫn còn hàng.

Đồng bộ theo sự kiện hoặc theo chu kỳ giúp cập nhật số tồn. Trong lúc chờ cập nhật, người bán vẫn phải quyết định mỗi kênh được phép bán bao nhiêu chiếc. Đó là lý do nhóm nghiên cứu cách chọn chế độ theo từng SKU mỗi sáng.

### 04. Hai mục tiêu của đồ án

**Huy · 25 giây · Bảng 1.2**

Chia slide làm hai cột. Đặt một câu hỏi và một cách kiểm chứng trong mỗi cột.

| Sản phẩm | Nghiên cứu |
|---|---|
| Làm sao ghép đúng biến thể, ghi kho một lần và xác minh hạn mức sau khi chuyển? | Khi nào nên chia riêng và có nên chia lại mỗi sáng? Với cùng quy tắc, học máy giúp giảm thiệt hại bao nhiêu so với trung bình 7 ngày? |
| Kiểm thử giao dịch, thử lỗi mất phản hồi và đọc lại số tồn trên kênh. | Đo sai số dự báo 24 giờ, thử thay riêng mô hình dự báo rồi so sánh các chính sách tồn kho. |

## Phần 2. Sản phẩm và kiểm chứng

### 05. Một đơn hàng đi qua OctoFlow như thế nào?

**Huy · 45 giây · Mục 1.3, Hình 4.2 và 4.6**

Phạm vi là một cửa hàng, một kho logic, quầy bán hàng có mạng và các kênh trực tuyến. Nhân viên thao tác trên ứng dụng người bán. Quản trị viên duyệt liên kết và phân bổ.

Vẽ sơ đồ rút gọn gồm quầy và kênh bán, dịch vụ xử lý kho bằng Go, PostgreSQL và tiến trình cập nhật kênh. Đánh dấu đường đọc lại tồn tại đích. Đặt dịch vụ dự báo Python bên cạnh bước lập đề xuất để thể hiện ai có quyền thay đổi hạn mức. Dành sơ đồ triển khai chi tiết cho phụ lục.

### 06. Hai bản đăng nào được dùng chung số dư?

**Huy · 40 giây · A2, Bảng 2.1, Hình 4.8 và mục 5.2**

Cho xem hai bản đăng cùng mã `DEN-02` nhưng khác cỡ M và L. Mở màn hình duyệt liên kết. Giải thích cách kiểm tra tài khoản nguồn, màu, cỡ và phiên bản danh mục. Nếu thuộc tính đã xác minh mâu thuẫn, hệ thống chặn ghép.

Minh chứng riêng từ kết nối kênh gồm 7 cặp định danh Tiki khớp và 4 biến thể nháp Shopify bị chặn vì chưa bật theo dõi tồn. Tách hai kết quả này khỏi ví dụ khác cỡ.

**Huy chuyển cho Hoàng**

“Khi đã xác định hai kênh cùng bán đúng một biến thể, điều gì xảy ra nếu nhiều người cùng mua những chiếc cuối?”

### 07. Mỗi đơn chỉ được trừ kho một lần

**Hoàng · 50 giây · A1, Hình 4.5, Bảng 5.3–5.6**

Giải thích ngắn cách dùng khóa yêu cầu để nhận ra lệnh gửi lại. Hệ thống ghi đơn, biến động và số dư trong cùng giao dịch cơ sở dữ liệu.

Trình bày hai phép thử độc lập, mỗi phép thử một hàng.

| Phép thử | Kết quả | Ý nghĩa |
|---|---|---|
| 10 yêu cầu đồng thời trên 2 SKU có tổng cộng 4 chiếc | 4 xác nhận, 6 từ chối, tồn cuối cả hai mã bằng 0 | Kho chỉ xác nhận lượng có thể giao |
| Quầy bán 18 trong 20 chiếc, B vẫn hiển thị 10 | B nhận 10 đơn, kho chỉ đáp ứng 2 đơn | Dù kho ghi đúng, kênh vẫn có thể nhận vượt 8 đơn |

Khi nói, bổ sung rằng phát lại lệnh xác nhận không trừ thêm hàng. Đây là kiểm tra tính đúng của giao dịch. Nhóm chưa dùng phép thử này để kết luận về sức chịu tải.

### 08. Khi nào có thể tăng hạn mức cho kênh nhận?

**Hoàng · 45 giây · A3, Bảng 4.6 và Hình 4.7**

Dùng ví dụ chuyển một chiếc từ B sang A. Vẽ ba bước có đánh số.

1. Gửi lệnh giảm hạn mức của B.
2. Đọc lại đúng bản đăng trên B để xác minh mức mới. Nếu mất phản hồi, tạm dừng tăng ở A.
3. Sau khi xác minh B đã giảm, tăng hạn mức A rồi kiểm tra lại kết quả.

Nhấn mạnh điều kiện tổng hạn mức khi chia riêng không vượt lượng dành cho bán trực tuyến. Trên hình, đánh dấu bước chờ xác minh để hội đồng thấy cách xử lý sự cố.

### 09. Bốn kênh cùng xác nhận phương án chia 12 chiếc

**Hoàng · 90 giây · Bảng 5.15**

Mở bản ghi đã hoàn tất của SKU `HM-634426-WHITE` hoặc dùng ảnh quay sẵn. Dành 20 giây chỉ ra kho có 12 chiếc, 30 giây xem phương án quản trị viên duyệt, 25 giây đọc kết quả và 15 giây đặt câu hỏi chuyển sang nghiên cứu.

| Kênh | Trước khi chia | Hạn mức duyệt | Đọc lần 1 | Đọc lần 2 |
|---|---:|---:|---:|---:|
| Shopify thử nghiệm | 12 | 7 | 7 | 7 |
| WooCommerce phát triển | 12 | 3 | 3 | 3 |
| Lazada | 12 | 1 | 1 | 1 |
| Tiki | 12 | 1 | 1 | 1 |

Ban đầu cả bốn kênh cùng hiển thị 12 chiếc của một kho. Sau khi chia, **7 + 3 + 1 + 1 = 12**. Cả hai lần đọc đều khớp tại từng đích. Phép thử dùng dữ liệu bán giả lập và kết nối bốn kênh. Nhật ký xác nhận việc ghi và đọc lại hạn mức, chưa xác nhận một đơn khách thật hoặc phiên bản mô hình tạo đề xuất.

**Câu chuyển sang nghiên cứu**

“Chúng em đã kiểm tra được bốn kênh có nhận đúng hạn mức hay chưa. Nhưng ngay từ đầu, dựa vào đâu để quyết định mã hàng này cần chia riêng?”

## Phần 3. Phương pháp và kết quả nghiên cứu

### 10. Từ dự báo 24 giờ đến đề xuất cho từng SKU

**Hoàng · 65 giây · Hình 4.9, Bảng 4.7 và 5.14**

Vẽ ba bước theo thứ tự xử lý.

1. LightGBM dùng 22 đặc trưng từ lịch sử bán tối đa 28 ngày và thông tin ngày trong tuần để ước lượng số bán kỳ vọng. Phân phối nhị thức âm NB2 mô tả mức biến động.
2. Quy tắc kết hợp dự báo với tồn bán được, tỷ trọng từng kênh và độ trễ. Hệ thống cân nhắc rủi ro nhận vượt khi dùng chung và nguy cơ mất lượt bán khi chia riêng.
3. Quản trị viên xem đề xuất, duyệt phương án, sau đó hệ thống mới cập nhật hạn mức.

Minh họa bằng phép thử trên **hai kênh giả lập**. Một mã còn 2 chiếc, dự báo khoảng 15 chiếc, được đề xuất chia 1 và 1. Một mã khác còn 14 chiếc, dự báo khoảng 0,35 chiếc, được đề xuất cho cả hai kênh cùng bán 14 chiếc. Hai ví dụ này minh họa đầu ra của quy tắc có nhiều biến đầu vào.

**Hoàng chuyển cho Huy**

“Để biết đề xuất có hữu ích hay không, nhóm đo riêng sai số dự báo và kết quả giao hàng. Huy sẽ trình bày cách nhóm thực hiện hai phép đo này.”

### 11. Cách đánh giá dự báo và chính sách tồn kho

**Huy · 70 giây · Mục 4.6, Bảng 4.9 và Hình 4.10**

Trình bày ba câu hỏi theo thứ tự xuất hiện trong phần kết quả. Ghi kỳ đánh giá và đối chứng ngay trên mỗi slide.

| Câu hỏi | Thiết kế so sánh | Chỉ tiêu |
|---|---|---|
| Dự báo nào sát nhất? (12) | H&M, 224 ngày cuối, 20.859.823 lượt SKU–ngày đủ lịch sử. | WAPE của bốn mô hình |
| Nếu chỉ thay dự báo, quyết định có tốt hơn? (13) | Cùng 224 ngày, chọn lại mẫu mỗi đợt. 15.491 SKU, 3.123.316 yêu cầu gốc. Bốn mô hình dùng chung quy tắc. | Điểm thiệt hại trên 1.000 yêu cầu |
| Nên dùng chung, chia riêng hay chia lại? (14–15) | Mô phỏng chính sách trên H&M và Walmart M5. Các cửa hàng M5 cùng bang đóng vai trò kênh bán. | Số chiếc nhận vượt, lượng giao, điểm trên 1.000 chiếc và số lượt ghi mỗi đơn |

**Ghi chú cho Huy.** Nhóm lấy số bán từ lịch sử và mô phỏng tồn kho, giờ đặt đơn, độ trễ. Ba mức tồn, hai kiểu đặt hàng và bốn tình trạng đồng bộ tạo 24 điều kiện. Hệ số `k` dùng để quyết định chế độ tồn. Khi chấm điểm với giả định `r = 3`, mỗi chiếc nhận vượt tính 3 điểm, sau đó cộng số chiếc hụt giao ròng so với luôn chung. Điểm thấp hơn là tốt hơn.

### 12. WAPE của LightGBM thấp hơn Mean7 18,80 điểm phần trăm

**Huy · 50 giây · B1, Bảng 5.13**

Vẽ biểu đồ thanh ngang, trục bắt đầu từ 0. WAPE là tổng sai số tuyệt đối chia cho tổng lượng bán quan sát, càng thấp càng tốt.

| Phương pháp | WAPE trên 224 ngày cuối của H&M |
|---|---:|
| Mean7, trung bình 7 ngày có làm trơn | 79,57% |
| Hồi quy Poisson | 63,47% |
| Hồi quy NB2 | 65,28% |
| LightGBM kết hợp NB2 | **60,77%** |

Kết quả trên 20.859.823 lượt SKU–ngày đủ lịch sử. Khoảng tin cậy 95% của mức giảm so với Mean7 là 17,11 đến 20,85 điểm phần trăm.

**Chuyển sang câu hỏi về thiệt hại.** “Dự báo sát hơn có giúp chia tồn tốt hơn không? Để trả lời, nhóm giữ nguyên quy tắc phân bổ và so sánh cả bốn mô hình trên cùng 224 ngày. Mô phỏng chỉ giữ các mã đạt ngưỡng bán trước mỗi đợt.”

### 13. LightGBM giảm 6,25% điểm thiệt hại so với Mean7 trong mô phỏng 224 ngày

**Huy · 70 giây · B1, Bảng 5.13, Hình 5.1 và mục 6.2**

Từ 12/02 đến 22/09/2020, nhóm phát lại 3.123.316 yêu cầu của 15.491 SKU H&M trong bốn đợt, mỗi đợt 56 ngày. Cả bốn mô hình dùng NB2 khi tính rủi ro, cùng độ phân tán theo đợt, `k = 5`, `r = 3`, cùng đơn hàng, lịch nhập, thông tin trễ và cách chia mỗi sáng. Không tự chuyển hạn mức trong ngày. Chỉ thay cách dự báo lượng bán kỳ vọng.

| Phương pháp dự báo | Điểm thiệt hại trên 1.000 yêu cầu |
|---|---:|
| Trung bình 7 ngày có làm trơn (Mean7) | 0,31642 |
| Hồi quy Poisson | 0,31036 |
| Hồi quy nhị thức âm (NB2) | 0,31771 |
| LightGBM | **0,29665** |

**Kết quả.** So với Mean7, LightGBM giảm **0,01976 điểm trên 1.000 yêu cầu**, tương đương **6,25%**. Khoảng tin cậy 95% của mức giảm từ 5,02% đến 7,57%. Giá trị p sau hiệu chỉnh Holm bằng 0,0006. LightGBM dẫn đầu ba trong bốn đợt. Đợt đầu Mean7 nhỉnh hơn nhưng chênh lệch chưa rõ.

**Cách trình bày.** Giữ thứ tự bốn mô hình như slide 12. Vẽ các thanh từ mốc 0, làm nổi bật LightGBM. Ghi rõ điểm càng thấp càng tốt. Đưa phép tính và so sánh với cấu hình chọn k riêng vào P4.

**Lời nói gợi ý.** “Trong cùng điều kiện phân bổ tồn, LightGBM đạt điểm thiệt hại thấp nhất. So với trung bình bảy ngày, mức giảm khoảng 6,25%. Chênh lệch tuyệt đối chỉ gần 0,02 điểm trên 1.000 yêu cầu và chủ yếu đến từ tình huống đồng bộ chậm. Nhóm chưa đo được số tiền tiết kiệm tại cửa hàng.”

### 14. Số chiếc nhận vượt giảm 87–93% trong mô phỏng

**Huy · 65 giây · B1, Bảng 5.11**

Chuyển sang thí nghiệm AI-01 trên H&M và M5. So với luôn dùng chung, chính sách dùng quy tắc chi phí và LightGBM **giảm 87–93% số chiếc nhận vượt**. Đổi lại, số giao giảm 0,09–0,45 chiếc trên mỗi 1.000 chiếc khách muốn mua.

Minh họa riêng mẫu H&M bằng ba thanh điểm thiệt hại trên 1.000 chiếc yêu cầu. Luôn chung đạt 0,765, quy tắc dùng trung bình 7 ngày kết hợp NB2 đạt 0,154 và quy tắc dùng LightGBM kết hợp NB2 đạt 0,144.

**Ghi chú cho Huy.** Trên mẫu H&M của Bảng 5.11, hai cấu hình có tự điều chuyển và dùng k riêng (20 với TB7, 40 với LightGBM). Phần lớn mức giảm điểm đã xuất hiện với quy tắc dùng TB7. Mức **87–93%** đo số chiếc nhận vượt của cả chính sách so với luôn chung. Mức **6,25%** ở slide 13 đo điểm thiệt hại khi chỉ thay dự báo ở cùng k = 5. Giữ hai tỷ lệ trên hai slide riêng.

**Huy chuyển cho Hoàng**

“Nếu hôm nay một kênh bán hết phần của mình còn kênh kia vẫn còn hàng, sáng mai có nên giữ nguyên cách chia hôm nay?”

### 15. Chia lại mỗi sáng hay giữ hạn mức qua đêm?

**Hoàng · 55 giây · B2, Bảng 5.12**

Trình bày kết quả mẫu H&M với `k = 20`. Đơn vị là điểm thiệt hại trên 1.000 chiếc yêu cầu.

| Phương án | Điểm |
|---|---:|
| Giữ hạn mức qua đêm | 5,934 |
| Chia lại mỗi sáng theo tỷ trọng bán | 0,231 |
| Chia lại mỗi sáng theo dự báo | 0,222 |

Lợi ích quan sát chủ yếu đến từ việc chia lại. Chia theo dự báo có điểm thấp hơn chia theo tỷ trọng 0,009. Số lượt ghi trên mỗi đơn là 0,82 so với 0,91 khi luôn chung. Nhóm chưa có khoảng tin cậy ghép cặp cho chênh lệch giữa chia lại theo dự báo và giữ qua đêm. Cần kiểm tra lại với `k = 5` của phiên bản tích hợp.

## Phần 4. Đóng góp, hạn chế và kết luận

### 16. Đồ án đóng góp gì cho người bán và cho nghiên cứu?

**Hoàng · 40 giây · Mục 6.1–6.2**

Đặt lại hai cột ở slide 4. Thay mỗi câu hỏi bằng kết quả và một minh chứng.

- **Sản phẩm.** Người bán có thể truy từ đơn nguồn đến biến động kho và lượng đọc lại trên từng kênh. Quản trị viên có thể duyệt phân bổ và kiểm tra những bước chưa hoàn tất. Minh chứng là kế hoạch 12 chiếc trên bốn kênh.
- **Nghiên cứu.** Trên 224 ngày H&M, LightGBM giảm WAPE 18,80 điểm phần trăm so với Mean7. Trong mô phỏng cùng kỳ, giữ chung quy tắc và k = 5, LightGBM giảm 6,25% điểm thiệt hại. Với AI-02, chia lại theo tỷ trọng mỗi sáng đã đem lại phần lớn lợi ích quan sát được.

### 17. Hạn chế và các bước kiểm chứng tiếp theo

**Hoàng · 55 giây · Bảng 6.1 và mục 6.3**

Nêu mỗi giới hạn cùng một việc nhóm sẽ làm để xử lý, theo thứ tự ưu tiên.

| Giới hạn | Hướng phát triển |
|---|---|
| Một cửa hàng, một kho logic. Chưa theo dõi đơn khách thật đi trọn luồng bốn kênh. | Theo một đơn thật từ lúc nhận đến lúc đọc đúng tồn ở các kênh còn lại. Đo độ trễ và thử tình huống mất phản hồi. |
| AI-02 so sánh chia lại mỗi sáng với giữ qua đêm ở k = 20. Phép thử k = 5 ở slide 13 chỉ kiểm định việc thay dự báo. | Chạy lại so sánh chia lại với giữ qua đêm ở k = 5 trên cùng đơn và độ trễ. Tính khoảng tin cậy ghép cặp cho chênh lệch. |
| Mức giảm 6,25% đến từ mô phỏng 224 ngày H&M. Tồn, độ trễ và chi phí dựa trên giả định. Số bán có thể thấp hơn nhu cầu khi hết hàng. | Đo độ trễ, chi phí hủy đơn và lãi đóng góp tại cửa hàng. So sánh lại trên kỳ bán mới để ước tính mức tiết kiệm thực tế. |

### 18. Cửa hàng nên xử lý 5 chiếc áo thế nào?

**Hoàng · 40 giây · Kết luận và hỏi đáp**

Đưa lại hình 5 chiếc áo ở slide 2. Giữ hai dòng trên màn hình về cách xác minh tồn và căn cứ chọn chế độ. Để lời mời đặt câu hỏi ở cuối slide.

**Lời kết gợi ý**

“Với 5 chiếc áo ban đầu, OctoFlow giúp người bán kiểm tra tồn trên từng kênh và quyết định có nên chia hạn mức. Trong mô phỏng 224 ngày trên H&M, khi giữ cùng quy tắc, LightGBM giảm 6,25% điểm thiệt hại so với trung bình 7 ngày. Mức giảm có ý nghĩa thống kê nhưng nhỏ về giá trị tuyệt đối. Bước tiếp theo là đo lợi ích tại cửa hàng thực tế. Nhóm em cảm ơn và kính mời hội đồng đặt câu hỏi.”

## Phụ lục dành cho hỏi đáp

| Slide dự phòng | Câu hỏi | Tài liệu mở sẵn |
|---|---|---|
| P1 | Ngăn trừ kho lặp và phục hồi khi mất phản hồi bằng cách nào? | Hình 4.5–4.7, Bảng 4.6 và 5.3–5.9 |
| P2 | Đã thử được những gì trên từng kênh và môi trường nào? | Bảng 2.3, 5.14, 5.15 và A.1 |
| P3 | Vì sao dùng 22 đặc trưng và NB2? | Bảng B.1–B.3, [tổng hợp mô hình](../ai/forecast/hm_full/final/README.md) |
| P4 | Vì sao cùng 224 ngày mà có cả mức giảm 6,25% và chênh lệch +271 điểm? | Bảng 5.13, Bảng B.5, mục 5.3(b) và phần đối chiếu dưới đây |
| P5 | Vì sao chưa thể kết luận đầy đủ về chia lại mỗi sáng? | Bảng 5.12, mục 6.2 và [kết quả AI-02](../../ml-forecasting/ai02/out/KET_QUA_TEST.md) |
| P6 | Mỗi thành viên phụ trách phần nào? Còn những ca kiểm thử nào cần xem lại? | [Bộ câu hỏi bảo vệ, câu 19 và 32](CAU_HOI_BAO_VE.md) |

### P4. Hai phép so sánh trên cùng 224 ngày H&M

| Nội dung | Chọn k riêng (Bảng B.5) | Giữ chung quy tắc (Bảng 5.13) |
|---|---|---|
| Câu hỏi | Hai cấu hình sau khi chọn k khác nhau thế nào? | Thay dự báo ảnh hưởng thế nào đến điểm thiệt hại? |
| Cấu hình | Mean7 dùng Poisson, k = 30. LightGBM dùng NB2, k = 5. | Bốn mô hình dùng NB2 để quyết định, k = 5. |
| Điều kiện | 8.976.149 yêu cầu đủ lịch sử, trễ 300 giây, mang tồn qua các đợt. | 3.123.316 yêu cầu gốc, 24 điều kiện × 4 lần lặp. Chọn mẫu và khởi tạo lại mỗi đợt. |
| Điểm Mean7 và LightGBM | 3.139 và 3.410 điểm tổng cộng | 0,31642 và 0,29665 điểm trên 1.000 yêu cầu |
| LightGBM so với Mean7 | Tăng 271 điểm. Khoảng tin cậy 95% từ −321 đến +828, p thô = 0,3528. | Giảm 0,01976 điểm trên 1.000 yêu cầu, tương đương 6,25%. Khoảng tin cậy 95% của mức giảm từ 5,02% đến 7,57%. |
| Kết luận | Chưa phân biệt được hai cấu hình ở r = 3. | LightGBM có điểm gộp thấp nhất, thấp hơn Poisson 4,42% và thấp hơn NB2 6,63%. |

**Cách tính.** Ở Bảng B.5, LightGBM giao thêm 287 chiếc và nhận vượt thêm 186 chiếc, nên chênh lệch bằng 3 × 186 − 287 = 271 điểm. Ở Bảng 5.13, cộng số đếm qua các đợt và 96 lượt phát lại trước khi chia. Do cùng mẫu số, mức giảm tương đối bằng (94.874 − 88.948) / 94.874 ≈ 6,25%. Hai phép thử khác mẫu, điều kiện và đơn vị.

**Kiểm định.** Nhóm lấy mẫu lại ghép cặp 9.999 lần trên 8.176 cụm sản phẩm. Giữ các lần xuất hiện của cùng cụm qua các đợt và các lần phát lại. Sau hiệu chỉnh Holm cho sáu cặp, ba so sánh của LightGBM có p = 0,0006. Độ phân tán chung lấy từ giai đoạn hiệu chỉnh LightGBM từng đợt.

**Kỳ cuối.** Mức giảm 5,64% chỉ áp dụng cho 56 ngày cuối, đã nằm trong kết quả gộp. Đợt này có 8.505 SKU, 831.737 yêu cầu, Mean7 đạt 0,31230 và LightGBM đạt 0,29468. Khi cả hai cùng được tự chuyển, mức giảm còn 0,00805 điểm trên 1.000 yêu cầu.

**Nguồn đối chiếu.** [Mô phỏng có kiểm soát](../ai/stock-mode/rolling224/README.md) · [Kiểm định ghép cặp](../ai/stock-mode/rolling224/paired.csv) · [Chọn k riêng](../ai/forecast/hm_full/model22_k_search/PHAN_BIEN_MEAN7_LIGHTGBM.md) · [Các biến thể 56 ngày cuối](../ai/stock-mode/evaluation/results.md).

## Chuẩn bị trước buổi tập

- **Huy** chuẩn bị ảnh duyệt liên kết, sơ đồ kiến trúc rút gọn và biểu đồ cho slide 12–14. Tách hai đơn vị tổng điểm và điểm trên 1.000 chiếc.
- **Hoàng** chuẩn bị bản ghi bốn kênh, ảnh dự phòng khi mất mạng và ví dụ hai SKU trên kênh giả lập. Mở sẵn kết quả để không cần thay đổi tồn trên gian hàng khi thuyết trình.
- **Cả nhóm** tập ba lần chuyển lời, bấm giờ phần minh họa và kiểm tra nguồn số liệu ở chân từng slide. Nếu chỉ có 10 phút, gộp slide 2–3, 5–6, 7–8 và 16–17. Rút minh họa xuống 45 giây, dành ít nhất 4 phút cho phương pháp và kết quả, giữ nguyên kết luận ở slide 13 và 18.
