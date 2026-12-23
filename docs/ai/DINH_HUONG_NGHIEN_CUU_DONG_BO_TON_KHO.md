# Đồng bộ tồn kho đa kênh được dẫn dắt bởi AI ở cấp biến thể SKU

> Tài liệu tham khảo trong quá trình lựa chọn hướng nghiên cứu. Xem [bản bàn giao AI-01](BAN_GIAO_DE_TAI_AI_01_CHUYEN_CHE_DO_TON_KHO.md) để theo dõi hướng đã chốt và các nội dung còn cần kiểm chứng.

**Bản đề xuất để trao đổi với giảng viên hướng dẫn · 17/12/2026**

| Nội dung | Thông tin |
|---|---|
| Đề tài | Phát triển phần mềm đa nền tảng được dẫn dắt bởi AI để xây dựng các ứng dụng thông minh |
| Nhóm thực hiện | Đào Nguyễn Hoàng và Lê Quang Huy |
| Giảng viên hướng dẫn | TS. Lê Văn Vang |
| Phạm vi | Một nguồn tồn vật lý, từng biến thể SKU, từ 2 đến 4 kênh trong Shopify, WooCommerce, Lazada và Tiki |

## 1. Hướng nhóm đề xuất chốt

**Giữ tên đề tài và hướng triển khai hiện tại.** Nhóm tập trung vào quyết định khi nào nên để các kênh bán chung tồn, khi nào nên chia riêng và khi nào có thể quay lại bán chung. Khi đã chia, nhóm nghiên cứu cách điều chuyển quyền bán để hạn chế tình trạng kênh có khách hết hàng trong khi kênh khác còn dư.

> **Câu hỏi nghiên cứu chính** <br>
> Với từng SKU, AI có thể giúp người bán biết khi nào nên chia hàng cho từng kênh và khi nào nên cho các kênh bán chung trở lại không?
>
> Khi làm theo đề xuất của AI, người bán có giảm được tình trạng nhận đơn lúc kho đã hết hàng mà vẫn bán được nhiều hàng như trước không?

Nhóm sẽ so sánh cách dùng AI với ba cách quen thuộc gồm luôn bán chung, luôn chia riêng và chỉ chia khi tồn kho xuống dưới một mức cố định. Các cách đều được thử với cùng lượng hàng và cùng nhu cầu mua.

Nhóm đề xuất chốt câu hỏi, phạm vi và cách đánh giá. Mô hình cuối cùng, ngưỡng chuyển và mức cải thiện chấp nhận được sẽ được xác định theo giao thức thực nghiệm. Trong phiên bản đầu, AI đưa ra đề xuất có giải thích, người bán duyệt, hệ thống quản lý tồn kho (Core) kiểm tra và thực thi.

**Điểm thay đổi so với đặc tả cũ.** Trước đây AI-01 dự báo 24 giờ và AI-02 đề xuất tối đa một lần điều chuyển thành công giữa hai kênh cho mỗi SKU trong một kỳ. Nhóm xin bổ sung quyết định đổi chế độ cho toàn bộ các kênh của SKU. Đề xuất theo dõi hai loại quyết định riêng, giữ giới hạn cũ cho điều chuyển từng cặp và không cho hai kế hoạch thực thi đồng thời trên cùng nguồn tồn của SKU.

**Hai kết quả sẽ trình bày với giảng viên**

- Một bảng cho biết trong điều kiện nào chuyển chế độ giúp giảm bán vượt tồn, mức đánh đổi về đơn hàng bị mất và phần cải thiện đến từ mô hình học máy.
- Một bản demo trên web và di động, dùng mô hình đã huấn luyện để xử lý đơn mô phỏng, cho người bán duyệt và kiểm tra kết quả trên từng kênh.

### Ví dụ xuyên suốt

Một SKU là một biến thể cụ thể, chẳng hạn áo thun đen size M. Các con số dưới đây là **minh họa nghiệp vụ**. Thứ tự các kênh là Shopify, WooCommerce, Lazada và Tiki.

| Thời điểm | Tồn có thể bán online | Số công bố trên bốn kênh | Lý do |
|---|---:|---|---|
| Buổi sáng | 100 | 100 / 100 / 100 / 100 | Cùng bán một nguồn hàng. Khi một kênh bán, hệ thống cập nhật số còn lại cho các kênh khác. |
| Đơn tăng nhanh, một kênh cập nhật chậm | 20 | 10 / 5 / 3 / 2 | Sau khi duyệt và xác minh, mỗi kênh có một hạn mức bán riêng (quota). |
| Shopify bán thêm 9 chiếc | 11 | 1 / 5 / 3 / 2 → 3 / 3 / 3 / 2 | Nếu WooCommerce dự kiến dư, đề xuất chuyển 2 quyền bán sang Shopify. Tổng vẫn là 11. |
| Nhập thêm 100 chiếc | 111 | 111 / 111 / 111 / 111 | Nếu rủi ro đã giảm, các kênh ổn định và số tồn đã được đối soát, đề xuất quay lại bán chung. |

Kho vật lý vẫn là một. Bốn kênh cùng hiển thị 100 nghĩa là cùng tiếp cận 100 chiếc. Khi chia riêng, tổng quota phải nằm trong lượng có thể bán online sau khi tính các khoản giữ hàng và phần dành cho bán tại quầy.

## 2. Hiện trạng và khoảng trống nghiên cứu

### 2.1. Vấn đề của người bán

- **Tồn chung** giúp khách ở bất kỳ kênh nào tiếp cận hàng còn trong kho. Nếu Shopify vừa bán chiếc cuối cùng nhưng Lazada chưa nhận cập nhật, Lazada vẫn có thể nhận thêm đơn.
- **Tồn riêng** giới hạn quyền bán của mỗi kênh. Nếu Shopify đã hết quota trong khi Tiki còn hàng, khách trên Shopify có thể bỏ đi dù kho vẫn còn.
- **Chuyển chế độ cũng có rủi ro.** Đơn vẫn phát sinh khi chờ duyệt hoặc khi mới một số kênh cập nhật thành công. Chi phí và thời gian chuyển cần được tính vào kết quả.

### 2.2. Các giải pháp đã có

| Nguồn đã khảo sát | Điều liên quan đến đề tài |
|---|---|
| [OneWarehouse – Inventory Allocation Mode](https://support.onewarehouse.net/hc/en-us/articles/9601094986383-Inventory-Allocation-Mode) | Có chế độ dùng chung và phân bổ riêng. Tài liệu hướng dẫn người dùng đổi chế độ và cảnh báo khi đổi trong lúc đang đồng bộ. |
| [Haravan – Tần suất đồng bộ và tỷ lệ phân phối](https://help.haravan.com/docs/marketplaces/sync-config/huong-dan-ve-thiet-lap-tan-suat-dong-bo-va-ti-le-phan-pho-ton-kho-qua-san-thuong-mai-dien-tu/) và [ChannelDock – Channel Priority Inventory Rules](https://channeldock.com/en/blogs/channel-priority-inventory-rules/) | Gợi ý phân phối theo sức bán, dùng ngưỡng tồn hoặc số ngày đủ hàng để thay đổi mức ưu tiên của kênh. |
| [Kim, Montreuil và Klibi, 2022](https://doi.org/10.1016/j.ejor.2022.02.007) | Nghiên cứu lượng hàng có thể cam kết với nhiều nhà bán lẻ khi nhu cầu chưa chắc chắn, trong bối cảnh giao hàng trực tiếp từ nhà cung cấp. |
| [Goedhart, Haijema và Akkerman, 2022](https://doi.org/10.1016/j.cor.2021.105647) | Nghiên cứu phân bổ động và bổ sung tồn giữa kênh tại cửa hàng và kênh online. |
| [Theodorou, Spiliotis và Assimakopoulos, 2025](https://doi.org/10.1016/j.ejor.2024.12.033) | Kết quả trên M5 cho thấy quan hệ giữa độ chính xác dự báo và hiệu quả quản lý tồn còn phụ thuộc chính sách, chi phí và đặc điểm mặt hàng. |

**Khoảng trống nhóm chọn kiểm chứng** là hiệu quả của việc chuyển qua lại trên từng SKU khi nhiều sàn độc lập cùng bán một kho, nhận cập nhật ở các thời điểm khác nhau và cần người bán duyệt. Trong các nguồn đã khảo sát, chưa đủ bằng chứng để kết luận khi nào cách này tốt hơn luôn bán chung, luôn chia riêng hoặc dùng ngưỡng đơn giản. Nhóm sẽ đo riêng lợi ích của dự báo bằng học máy (ML) và lợi ích của thông tin độ trễ. Phạm vi khảo sát này chưa đủ để tuyên bố đây là giải pháp đầu tiên.

### 2.3. Nhóm đã có gì?

| Thành phần | Hiện trạng đã đối chiếu | Phần cần bổ sung |
|---|---|---|
| Sản phẩm đa kênh | Đã có ghép SKU, tiếp nhận đơn, quản lý quota, kế hoạch đồng bộ và đối soát. Core đang giới hạn tổng quota theo ngân sách online. | Quy tắc riêng cho tồn chung và quy trình chuyển hai chiều có phục hồi. |
| Dữ liệu và mô hình | Nhánh sản phẩm có dịch vụ dự báo 7 ngày và luồng xuất dữ liệu bán 24 giờ. Nhánh nghiên cứu có Poisson 24 giờ, đối chứng Mean7 và gợi ý chuyển quota. | Kết nối mô hình đã đánh giá với luồng dữ liệu sản phẩm, xác minh phiên bản và phương pháp thực sự chạy. |
| Thực nghiệm | Bộ mô phỏng đã so sánh tồn chung, giữ hàng dự phòng, giới hạn theo độ trễ và chia riêng. | Cho phép đổi chế độ trong cùng lần chạy, mô phỏng thời gian chờ duyệt, nhập hàng và lỗi ghi dở dang. |

**Bằng chứng ban đầu của nhóm.** Trong [EX-ALLOC-3](allocation/RESULTS_3.md), một kịch bản giả lập 3 kênh cân bằng, 6.000 sản phẩm/ngày, độ trễ ở phân vị 95 (P95) là 5 phút, chạy 14 ngày với 30 lần lặp, ghi nhận trung bình 6,6 sản phẩm bán vượt tồn khi dùng chung và 0 khi chia riêng. Khi chia riêng có trung bình 63,8 lượt yêu cầu mua một chiếc bị từ chối lúc kho còn hàng. Hai cách đều bán thành công 79.800 chiếc trong kịch bản này. Lượt bị từ chối không đồng nghĩa doanh số cuối kỳ giảm tương ứng. [Giao thức cũ](allocation/PROTOCOL_3.md) chưa kiểm chứng chuyển đổi hai chiều hay hiệu quả trên sàn thật.

## 3. Các chức năng phối hợp trong sản phẩm

| Thành phần | Nhiệm vụ | Người bán sử dụng ở đâu? |
|---|---|---|
| **AI-03 · Ghép SKU** | Gợi ý các sản phẩm trên các sàn tương ứng với cùng biến thể. Người bán xác nhận trước khi gộp lịch sử bán. | Kết nối gian hàng, nhập và rà soát danh mục. |
| **AI-01 · Dự báo nhu cầu** | Dự báo số chiếc bán online trong 24 giờ, khoảng dự báo và mức độ đầy đủ của dữ liệu. | Trang AI, chi tiết SKU và cảnh báo trên trang tổng quan. |
| **Giám sát đồng bộ** | Theo dõi độ trễ, lỗi và lệnh chưa xác định kết quả. Isolation Forest hỗ trợ phát hiện bất thường. | Trạng thái kết nối và trung tâm cảnh báo. |
| **Lựa chọn chế độ** | Kết hợp dự báo, tốc độ bán, tồn khả dụng và tình trạng từng kênh để đề xuất giữ nguyên hoặc chuyển chế độ. | Chi tiết tồn kho, màn hình xem trước và duyệt. |
| **AI-02 · Phân bổ và điều chuyển** | Đề xuất quota ban đầu theo sức bán. Khi đã chia, tìm kênh dư và kênh thiếu, tính lượng có thể chuyển và ảnh hưởng tới kênh cho. | Trang chia hàng và lịch sử điều chuyển. |
| **Core đồng bộ** | Kiểm tra quyền, tồn mới nhất và các lệnh đang xử lý. Ghi lên kênh, đọc lại, đối soát và lưu lịch sử. | Tiến độ đồng bộ, cảnh báo lỗi và phục hồi. |

### Luồng xử lý một SKU

1. AI-03 xác định đúng các listing (bản đăng bán) sau khi người bán xác nhận. Core tổng hợp số bán theo đúng SKU, nguồn tồn và tập kênh tham gia.
2. AI-01 dự báo số bán. Bộ giám sát cung cấp độ trễ và độ tin cậy của từng kênh. Khi có đơn, nhập hàng, hủy đơn hoặc kênh bất thường, hệ thống đánh giá lại tình trạng hiện tại.
3. Nếu đề xuất chia riêng, AI-02 lập bảng số lượng trước và sau cho từng kênh. Người bán xem lý do, thời điểm dự báo, dữ liệu còn thiếu và quyết định duyệt hoặc giữ nguyên.
4. Core kiểm tra lại trước khi ghi. Nếu có đơn mới làm kế hoạch lỗi thời, phải tính lại. Khi điều chuyển quota, giảm kênh cho và xác minh trước khi tăng kênh nhận.
5. Chỉ xác nhận đã đổi chế độ khi đọc lại được kết quả phù hợp. Nếu một kênh mất phản hồi, giữ trạng thái đang đối soát, chặn mở rộng quyền bán chưa an toàn và xử lý các đơn đến trong lúc chuyển.

**Phân vai kỹ thuật.** Mô hình học máy dự báo nhu cầu và hỗ trợ phát hiện bất thường. Thuật toán lựa chọn chế độ và tối ưu quota sử dụng các kết quả này. Người bán duyệt thay đổi chính sách hoặc điều chuyển. Core tự xử lý các đơn bình thường theo chính sách đã duyệt.

## 4. Cách hệ thống đề xuất chuyển chế độ

### Ba thông tin dùng để quyết định

| Thông tin | Cách hiểu và cách đo đề xuất |
|---|---|
| Nhu cầu sắp tới | AI-01 dự báo tổng số bán của SKU từ 08:00 đến 08:00 hôm sau theo giờ Việt Nam. Tại mốc chốt, ước lượng khả năng nhu cầu chạm lượng tồn khả dụng. |
| Tốc độ bán gần đây | Tính số **chiếc** bán được trên mỗi kênh trong các khoảng gần nhất, thử cửa sổ 15 và 60 phút. So với mức thường ngày, ghi rõ thời gian kênh hết quota hay thiếu dữ liệu. |
| Thời gian thông tin tồn có thể bị cũ | Đo từ khi kênh A phát sinh đơn đến khi xác minh được tồn mới trên kênh B. Ghi nhận riêng lệnh lỗi, quá hạn và chưa rõ kết quả. Độ trễ của các lệnh thành công hiện có chỉ phản ánh một phần quá trình. |

**Ví dụ kết hợp tốc độ bán với độ trễ.** Nếu các kênh khác bán tổng cộng 12 chiếc/giờ và Tiki chậm 10 phút, trung bình có thể có khoảng 2 chiếc chưa phản ánh trên Tiki, tính theo 12 × 10/60. Nếu Tiki chỉ chậm 10 giây, con số này khoảng 0,03 chiếc. Khi Tiki đang hiện 3 chiếc, tình huống đầu đáng chú ý hơn. Đây là ước lượng với tốc độ bán ổn định. Để xảy ra bán vượt tồn còn cần có đơn được chấp nhận khi kho đã hết.

### Chính sách ứng viên để kiểm chứng

- **Chung → riêng.** Xem xét chuyển sớm khi dự báo cho thấy sắp cạn hàng và lượng bán có thể chưa phản ánh trở nên đáng kể so với số còn lại. Khi tốc độ bán tăng đột biến hoặc độ trễ tăng mạnh, đánh giá lại trong ngày.
- **Riêng → chung.** Sau khi nhập thêm hàng hoặc khi nhu cầu giảm, chỉ đề xuất mở lại tồn chung khi rủi ro duy trì ở mức thấp, số tồn đã đối soát và các kênh hoạt động ổn định.
- **Giữ nguyên.** Dùng hai ngưỡng khác nhau cho hai chiều và thử khoảng thời gian ổn định để tránh chuyển qua lại liên tục. Nếu thiếu dữ liệu, cảnh báo và giữ chính sách đang an toàn. Không tự mở rộng quyền bán khi còn lệnh chưa rõ kết quả.
- **Tránh suy luận sai.** Không so dự báo cả ngày lúc 08:00 với tồn còn lại giữa chiều. Phiên bản đầu dùng tốc độ bán và sự kiện trong ngày để đánh giá bổ sung. Doanh số giảm vì hết quota không đủ để kết luận nhu cầu đã giảm.

Các ngưỡng và thời gian chờ sẽ được chọn trên tập hiệu chỉnh. Dự báo theo giờ là hướng mở rộng nếu có đủ giao dịch có dấu thời gian đáng tin cậy.

## 5. Kế hoạch thực nghiệm

### 5.1. Phân biệt dữ liệu thật và dữ liệu giả lập

| Nguồn | Dùng để làm gì? | Giới hạn khi kết luận |
|---|---|---|
| [H&M – giao dịch gốc](https://www.kaggle.com/competitions/h-and-m-personalized-fashion-recommendations/data) | Huấn luyện và đánh giá dự báo bán hàng thời trang, thử phân bổ theo hai mã kênh gốc. | Giữ tên Kênh 1 và Kênh 2. Dữ liệu theo ngày. Phần kiểm tra đã được xem nhiều lần chỉ dùng thăm dò. |
| [M5 – Walmart](https://www.kaggle.com/competitions/m5-forecasting-accuracy/data) | Dùng cùng mã hàng tại CA_1, CA_2, CA_3, CA_4 để đánh giá dự báo và phân bổ giữa bốn nơi bán. | Bốn cửa hàng đại diện cho bốn luồng nhu cầu. Việc cùng sử dụng một kho là giả định mô phỏng. |
| Bộ mô phỏng | Sinh tồn đầu kỳ, thời điểm đơn trong ngày, nhập hàng, độ trễ, lỗi và thời gian chờ duyệt. | H&M và M5 không cung cấp đủ lịch sử tồn và độ trễ thực. Số bán quan sát được cũng chưa phản ánh hết nhu cầu bị mất. |
| Dữ liệu bơm vào ứng dụng | Kiểm tra sản phẩm gọi đúng mô hình, nhận đơn, tính tồn và thực hiện kế hoạch. | Gắn nhãn thử nghiệm và tách khỏi dữ liệu bán tự nhiên. Không dùng tỷ lệ kênh tự đặt để chứng minh mô hình học được hành vi thực. |

**Quy trình chống rò rỉ dữ liệu.** Theo [đặc tả AI-01/AI-02](listing-allocation/TASK-AI-01-AI-02-24H.md), đề xuất dùng M5 đến `d_1857` để huấn luyện, `d_1858–d_1885` để chọn mô hình và ngưỡng, giữ riêng `d_1886–d_1941` cho 56 ngày kiểm tra chính thức. Kiểm tra đủ dữ liệu và lịch sử sử dụng tập kiểm tra trước khi chạy. Khóa danh sách SKU, đặc trưng, kịch bản, chỉ số chính và tiêu chí kết luận trước khi xem kết quả. Nếu không đủ dữ liệu, báo rõ giới hạn và thống nhất lại giao thức trước khi đánh giá.

### 5.2. Bốn câu hỏi cần trả lời bằng thực nghiệm

| Câu hỏi | Cách kiểm chứng | Chỉ số chính |
|---|---|---|
| **A. Dự báo theo SKU có tốt hơn cách đơn giản?** | So Poisson Regression với trung bình 7 ngày (Mean7) trên cùng SKU và kỳ. Thử thêm trung bình có trọng số (EWMA) nếu cần. | Sai số tuyệt đối trung bình (MAE), sai số tuyệt đối tổng hợp theo lượng bán (WAPE), tỷ lệ thực tế nằm dưới phân vị dự báo P90. |
| **B. Khi nào chuyển chế độ có lợi?** | So sánh các chính sách bên dưới trên cùng chuỗi nhu cầu, lịch nhập, điều kiện trễ và lỗi. | Sản phẩm bán vượt tồn trên 1.000 chiếc được yêu cầu, tỷ lệ nhu cầu đáp ứng và số chiếc bị từ chối khi kho còn hàng. |
| **C. Sau khi chia, điều chuyển có giúp giảm kẹt hàng?** | So chia đều, chia theo sức bán, chia theo sức bán kèm điều chuyển 1–2 chiếc và phương án bảo vệ thêm phần của kênh cho. | Tỷ lệ đáp ứng, số lượt cần duyệt và số lần kênh cho mất khách do đã chuyển hàng. |
| **D. Mô hình có hoạt động trong sản phẩm?** | Phát lại cùng đầu vào trên nhánh nghiên cứu và trong ứng dụng. Chạy luồng từ nhận đơn tới duyệt, ghi và đọc lại tồn. | Mức khớp kết quả, số lần ghi sai hoặc trùng, thời gian chuyển, số lỗi phục hồi được và trường hợp cần can thiệp. |

### 5.3. Thực nghiệm trọng tâm về chuyển đổi hai chiều

| Mã | Chính sách | Mục đích so sánh |
|---|---|---|
| P1 | Luôn bán chung | Mốc đo bán vượt tồn do thông tin chậm. |
| P2 | Luôn chia riêng theo sức bán | Mốc đo kẹt hàng. |
| P3 | Dùng chung, có giữ hàng dự phòng theo tốc độ bán và độ trễ (`ai_cap`) | Kiểm tra liệu giữ hàng dự phòng có đủ tốt hay chưa. |
| P4 | Chuyển theo ngưỡng tồn cố định, thử mốc 10 chiếc | Đối chứng đơn giản, không cần dự báo. |
| P5 | Chuyển theo dự báo Mean7 | Đo giá trị của dự báo riêng cho từng SKU. |
| P6 | Chuyển theo dự báo Poisson | So với P5 để tách phần đóng góp của ML. |
| P7 | Chuyển theo dự báo Poisson, tốc độ bán gần đây và độ trễ | So với P6 để đo lợi ích của thông tin vận hành. |

Với P5 và P6, giữ cùng công thức đánh giá rủi ro, thay nguồn dự báo. Với P7, thay Poisson bằng Mean7 trong một lượt đối chứng để kiểm tra liệu ML còn giúp ích khi đã biết tốc độ bán và độ trễ. Chạy thêm hai biến thể bỏ lần lượt từng tín hiệu vận hành để tách tác động. Giữ cùng cách chia quota khi vào chế độ riêng và cùng giả định thời gian duyệt. Đánh giá điều chuyển AI-02 riêng ở câu hỏi C để tránh nhầm hiệu quả điều chuyển với hiệu quả đổi chế độ.

**Cách chạy.** Mở rộng [bộ mô phỏng hiện có](../../apps/api/internal/modules/ai/allocsim/pool.go) để cùng một lần chạy có thể đi qua cả hai chiều. Phát lại cùng yêu cầu mua cho các phương pháp, kể cả những yêu cầu một phương pháp từ chối. Mỗi phương pháp chỉ được thấy số bán và thông tin đồng bộ mà nó thực sự quan sát được. Thử ngày thường, bán lệch kênh, livestream, nhập hàng, một kênh chậm, lỗi giữa chừng và có đơn trong lúc chờ duyệt.

**Cách kết luận.** Đề xuất chạy 30 lần cho mỗi kịch bản với các cặp cùng hạt giống ngẫu nhiên, báo chênh lệch và khoảng tin cậy 95%. Báo thêm số lần đổi chế độ, số lượt duyệt, số lệnh cập nhật và thời gian tồn bị lệch. Trước khi chạy chính thức, thống nhất mức giảm tỷ lệ đáp ứng tối đa có thể chấp nhận khi giảm bán vượt tồn. Nếu không có phương án vượt trội, báo rõ điều kiện phù hợp cho từng phương án. Không kết luận ML có lợi cho vận hành chỉ từ sai số dự báo thấp hơn.

## 6. Tích hợp vào sản phẩm theo góp ý của giảng viên

Nhóm sẽ bàn giao hai loại bằng chứng. **Báo cáo nghiên cứu** cho biết mô hình học và được đánh giá trên dữ liệu nào. **Bản chạy thử trên ứng dụng** cho thấy cùng mô hình đó tham gia vào quyết định và kết quả đồng bộ ra sao.

### 6.1. Đưa mô hình từ nhánh nghiên cứu vào ứng dụng

1. Đóng gói mô hình cùng phiên bản, mã kiểm tra tệp, bộ xử lý đặc trưng, thời điểm chốt dữ liệu và kết quả đánh giá. Lưu một bộ đầu vào kèm đầu ra chuẩn để so sánh.
2. Nối dịch vụ AI với dữ liệu 24 giờ theo SKU. Tách rõ kỳ thiếu thông tin, kỳ bị giới hạn quota và kỳ đủ căn cứ để ghi nhận bán 0 chiếc. Giữ dịch vụ dự báo 7 ngày hiện tại để các chức năng cũ tiếp tục hoạt động.
3. Gửi cùng đầu vào cho bản nghiên cứu và bản tích hợp. Kiểm tra kết quả trong sai số số học đã định, phiên bản mô hình và phương pháp thực sự chạy. Nếu không tải được Poisson và phải dùng Mean7, giao diện và nhật ký phải ghi rõ.
4. Trên web và di động, cho phép đi từ SKU đến bản dự báo, lý do đề xuất, bảng tồn trước/sau, người duyệt, kế hoạch đồng bộ và kết quả đọc lại từng kênh. Lưu các mã định danh để truy lại cùng một quyết định.

### 6.2. Bơm dữ liệu giả để kiểm thử toàn luồng

Dùng cửa hàng và cơ sở dữ liệu thử nghiệm tách biệt, với bốn kênh mô phỏng. Bộ phát sự kiện gửi đơn qua API tiếp nhận của ứng dụng. Core cập nhật tồn, dịch vụ AI chạy dự báo, người bán duyệt trên Seller App, các kênh mô phỏng nhận lệnh và trả lại số tồn để đối soát. Tất cả lệnh ghi trong bài thử chỉ gửi đến kênh mô phỏng.

Luồng [Sales Feed hiện tại](../../apps/api/internal/modules/onboarding/SALES-FEED.md) loại đơn giả lập và dữ liệu chưa rõ nguồn. Vì vậy, nhóm sẽ xây đường cấp dữ liệu thử nghiệm riêng, gắn nhãn mô phỏng và dùng chung cách tính đặc trưng với bản nghiên cứu. Giữ nguyên điều kiện kiểm soát dữ liệu thật. Cho phép chạy lại bằng cùng cấu hình và tua nhanh thời gian để trình diễn một chu kỳ nhiều ngày.

| Kịch bản trình diễn | Điều cần quan sát để nghiệm thu |
|---|---|
| Bán đều, kho dồi dào | Một kênh bán thì tồn chung giảm đúng một lần. Các kênh còn lại phản ánh số mới. |
| Livestream và một kênh chậm | Hiển thị sức bán, độ trễ, lý do đề xuất và quota dự kiến. Có đơn mới khi chờ duyệt thì kiểm tra lại kế hoạch. |
| Một kênh gần hết quota, kênh khác dư | Xem trước điều chuyển, giảm và xác minh bên cho trước khi tăng bên nhận. |
| Nhập thêm hàng, độ trễ ổn định | Đánh giá quay về bán chung, đối soát các đơn phát sinh trong thời gian chuyển. |
| Webhook trùng, mất phản hồi hoặc ứng dụng khởi động lại | Không trừ tồn hai lần, không báo hoàn tất sớm. Đọc lại và tiếp tục hoặc yêu cầu xử lý. |
| Thiếu lịch sử hoặc mô hình không tải được | Hiển thị đúng lý do, nguồn dự báo dự phòng hoặc giữ chính sách hiện tại. |

Bằng chứng gồm cấu hình kịch bản, nhật ký sự kiện, dự báo và quyết định, số tồn trước/sau, ảnh hoặc video trên web và di động. Ghi riêng kết quả của môi trường giả lập và từng tài khoản sàn thật đã xác minh được.

## 7. Thứ tự công việc và sản phẩm bàn giao

| Bước | Nhóm thực hiện | Kết quả để xem xét trước bước tiếp theo |
|---|---|---|
| 1. Thống nhất phạm vi | Chốt câu hỏi, dữ liệu, tiêu chí và cách xử lý thời gian duyệt. | Giao thức thực nghiệm có phiên bản và danh sách tiêu chí kết luận. |
| 2. Chuẩn bị song song | Một luồng hoàn thiện Mean7, Poisson và đầu vào 24 giờ. Luồng còn lại mở rộng mô phỏng chuyển hai chiều và bộ phát đơn. | Mô hình có thể chạy lại, bộ kịch bản cố định, quy ước dữ liệu dùng chung. |
| 3. So sánh chính sách | Chạy các đối chứng, đánh giá AI-02 và phân tích trường hợp có lợi, bất lợi. | Bảng kết quả, độ bất định, giới hạn và lý do chọn chính sách để tích hợp. |
| 4. Tích hợp | Kết nối mô hình, Core và Seller App. Bổ sung phê duyệt, đối soát và phục hồi. | Một SKU có thể đi trọn chu kỳ chung → riêng → chung trong môi trường thử nghiệm. |
| 5. Nghiệm thu | Phát lại kịch bản, so sánh với nhánh nghiên cứu và kiểm tra trên web, di động. | Bản demo, nhật ký truy vết, báo cáo khoa học và hướng dẫn tái lập. |

**Mốc mã nguồn tham chiếu.** Nhánh `ai-inventory-sync` ở `4a7b2feb` chứa đặc tả ban đầu. Bản AI 24 giờ được đối chiếu ở `origin/feat/ai-24h-poisson-full-hm` tại `f863c06f`. Nhánh sản phẩm `ai03-multichannel-onboarding` được đối chiếu tại `cffd49d4`. Khi tích hợp cần xử lý các phiên bản thay đổi cơ sở dữ liệu trùng số `00124–00126` và giữ ràng buộc tổng quota của chế độ riêng.

## 8. Các điểm xin ý kiến giảng viên

1. **Phạm vi nghiên cứu.** Thầy có đồng ý lấy chuyển đổi hai chiều theo SKU làm câu hỏi chính, giữ phân bổ và điều chuyển quota làm phần tiếp nối khi chia riêng không?
2. **Dữ liệu.** Nhóm dự kiến dùng H&M để thăm dò theo ngành thời trang, M5 làm đối chứng chính theo nhiều nơi bán, mô phỏng tồn và độ trễ. Cách phân chia bằng chứng này đã đáp ứng yêu cầu nghiên cứu chưa?
3. **Tiêu chí đánh giá.** Khi giảm bán vượt tồn phải đánh đổi một phần tỷ lệ đáp ứng, nhóm nên ưu tiên mức bảo vệ nào và chấp nhận mức giảm tối đa bao nhiêu điểm phần trăm?
4. **Phạm vi nghiệm thu.** Nhóm đề xuất người bán duyệt thay đổi chế độ và điều chuyển, trình diễn đầy đủ trên bốn kênh giả lập, báo riêng bằng chứng trên từng sàn thật. Thầy mong muốn kiểm chứng thêm bước nào trên tài khoản thật?

**Việc nhóm sẽ làm ngay sau buổi trao đổi** là khóa giao thức, kiểm tra khả năng tái lập mô hình Poisson và xây một kịch bản có đủ hai chiều chuyển đổi. Kết quả đầu tiên cần xem là bảng so sánh với các luật đơn giản trên cùng một chuỗi đơn hàng.
