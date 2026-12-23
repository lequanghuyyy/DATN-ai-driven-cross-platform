# Phản biện và lựa chọn hướng nghiên cứu đồng bộ tồn kho

> Tài liệu phản biện tại thời điểm cân nhắc các phương án nghiên cứu. Xem [bản bàn giao AI-01](BAN_GIAO_DE_TAI_AI_01_CHUYEN_CHE_DO_TON_KHO.md) để theo dõi hướng đã chốt sau các lần thực nghiệm.

**Đề xuất ngày 17/12/2026 · Dành cho buổi trao đổi với giảng viên**

## 1. Hướng nên chọn

**Sửa trọng tâm.** Với shop dùng một kho và cần giới hạn quyền bán riêng trên từng kênh, chọn bài toán **phân bổ hạn mức khi nhập hàng, sau đó ưu tiên các điều chuyển còn có ích**. Giữ chuyển qua lại giữa bán chung và chia riêng làm thí nghiệm phụ. Giữ người bán duyệt từng đề xuất điều chuyển trong bản đầu.

> Khi nhập thêm hàng cho một SKU, dự báo nhu cầu từng kênh có giúp bán được nhiều hơn quy tắc cấp cho kênh còn ít hạn mức nhất không? Sau khi đã cấp hàng hợp lý, nếu chỉ được duyệt K đề xuất mỗi ngày thì những lần điều chuyển nào còn đáng làm?

K là tổng số lượt người bán có thể xem trên toàn danh mục trong ngày. Một SKU vẫn chỉ có tối đa một cặp điều chuyển mỗi kỳ. Đây là đề xuất nghiên cứu mới cần thống nhất với giảng viên. Con số K phải lấy từ khả năng của người dùng hoặc ghi rõ là giả định và thử nhiều mức.

**Tên gợi ý** nếu được phép điều chỉnh là *Dự báo nhu cầu và phân bổ hạn mức bán đa kênh theo biến thể SKU*. Nếu giữ tên hiện tại, mô tả rõ mô hình dự báo, cách chọn hành động và phần xác minh tồn của hệ thống.

| Hướng | Giá trị cần chứng minh | Điều khiến nhóm nên dừng hoặc đổi vai trò |
|---|---|---|
| Dùng chung và đồng bộ nhanh | Đáp ứng cao với mức bán vượt chấp nhận được và số lần ghi phù hợp | Nếu đã đạt mục tiêu ở tải thực tế, đây có thể là lựa chọn vận hành tốt nhất. |
| Tự chuyển chung ↔ riêng | Bán vượt giảm đủ lớn sau khi tính thời gian phát hiện, duyệt, ghi và đối soát | Hướng phụ nếu chỉ thắng ở giả định trễ dài, hoặc kênh chậm đến mức không thể giảm tồn kịp. |
| Phân bổ khi nhập hàng và điều chuyển có chọn lọc | Cấp quyền bán mới đi đâu, sau đó bán thêm bao nhiêu với cùng số lượt duyệt | Hướng chính nếu shop cần giới hạn quyền bán hoặc có chi phí đáng kể khi dùng chung. Phải đo riêng lợi ích của từng quyết định. |

**Điều kiện có thể đảo ngược khuyến nghị.** Cần hỏi người bán hoặc giảng viên liệu shop có thực sự phải giới hạn tổng quyền bán, có mất cơ hội bán vì lệch hạn mức, và ai sẽ duyệt. Nếu bán chung đã đủ an toàn, chi phí cập nhật thấp, không có nhu cầu dành hàng riêng và không phải duyệt thủ công, cả hai hướng đều yếu về giá trị thực tiễn. Khi đó nên tập trung bài toán AI vào ghép đúng biến thể liên sàn nếu có tập nhãn được xác minh, giữ dự báo và đồng bộ làm phần ứng dụng.

## 2. Phát hiện từ thử nghiệm độc lập trên 183 mã H&M

Trong [mô phỏng điều chuyển cũ](https://github.com/lequanghuyyy/DATN-ai-driven-cross-platform/blob/93cbfdca/apps/ai/forecast/sku24h/simulate_hm.py), mỗi hai ngày hệ thống nhập thêm hàng và chia đều. Khi chia không hết, phần dư luôn ưu tiên kênh đứng trước. Trên đúng tệp có mã băm bắt đầu bằng bb87bef0, **153/183 mã chỉ nhập một chiếc mỗi đợt**. Mọi chiếc nhập thêm của 153 mã này đều vào kênh đầu. Cộng cả danh mục, mỗi đợt bốn kênh lần lượt nhận 208, 51, 35 và 31 chiếc. Kênh đầu chiếm 64% lượng cấp mới.

Phép kiểm tra độc lập cục bộ giữ cùng nhu cầu, tồn khởi tạo, ngày nhập, lượng nhập và giới hạn chuyển. Ba ô hàng đầu của bảng dưới khớp số cũ khi làm tròn. Các hàng tiếp theo chỉ thay cách cấp lượng **mới nhập**. Chỉ số là phần trăm số chiếc khách muốn mua trong mô phỏng được đáp ứng.

| Cách cấp hàng mới | Không chuyển (A) | Chuyển theo tỷ trọng (D) | Chuyển theo Mean7 và tối ưu (F) | F tăng so với A |
|---|---:|---:|---:|---:|
| Chia đều, phần dư luôn vào kênh đầu | 68,70% | 77,27% | 76,67% | +7,97 điểm % |
| Luân phiên kênh nhận phần dư | 73,17% | 77,35% | 77,36% | +4,18 điểm % |
| Ưu tiên kênh còn ít hạn mức nhất | 78,43% | 78,78% | 78,96% | +0,53 điểm % |
| Ưu tiên kênh có xác suất bán thêm cao nhất theo Mean7 | 78,59% | 78,83% | 79,04% | +0,44 điểm % |

**Hệ quả.** Chỉ cần cấp từng chiếc mới cho kênh còn ít hạn mức nhất, không chuyển sau đó, đã vượt cả D và F dùng cách nhập cũ. Phần cải thiện của F so với A giảm từ 7,97 xuống 0,53 điểm phần trăm khi cả hai cùng được cấp hàng theo luật này. Khoảng 95% thăm dò của phần cải thiện còn lại là từ 0,38 đến 0,73 điểm. Phần lớn lợi ích ban đầu phụ thuộc vào cách tạo ra lệch hạn mức trong mô phỏng.

Khi không cho phép chuyển, cấp hàng theo Mean7 chỉ hơn luật ưu tiên kênh ít hạn mức khoảng **0,165 điểm phần trăm**, khoảng 95% thăm dò từ 0,063 đến 0,258. Dùng chung một kho và cập nhật tức thì đạt **80,28%**, là mốc lý tưởng trong chính thử nghiệm này. Khoảng cách giữa mốc đó và cách đơn giản đạt 78,43% chỉ còn 1,85 điểm. Không thể quy phần thiếu còn lại đến 100% cho thuật toán chia hàng.

**Giới hạn.** Đây là kiểm tra độ nhạy sau khi đã xem kết quả, dùng 56 ngày cuối H&M, bốn kênh giả lập, ba kịch bản tỷ trọng, ba mức tồn đầu và bốn lần sinh nhu cầu theo kênh. Khoảng 95% dùng 2.000 lần lấy mẫu lại theo cụm sản phẩm, ghép cặp các chính sách. Mô phỏng duyệt tức thì. Lượt xem chỉ tính điều chuyển, chưa tính công cấp hàng mới. F dùng trung bình bảy ngày và giả định phân phối Poisson, chưa dùng hồi quy Poisson. Kết quả không kiểm chứng bảng 4.1 của tài liệu gốc hay mô phỏng 87–93% ở mục 6.

Lần kiểm tra này dùng Python 3.12, NumPy 1.26.2 và SciPy 1.16.2. Script kiểm thử được giữ cục bộ. Quy trình nghiên cứu tiếp theo có thể tái lập từ [thí nghiệm toàn bộ H&M](forecast/hm_full/README.md).

## 3. Vì sao chưa chọn tự chuyển chế độ

### Rủi ro mà công thức đo khác sự cố cần ngăn

Hai mốc tồn 3 và 40 trong tài liệu khớp với công thức Poisson ở ngưỡng 10%. Với trung bình 1,4 chiếc/ngày, xác suất cần ít nhất 3 chiếc là 16,65% và ít nhất 4 chiếc là 5,37%. Với trung bình 33 chiếc/ngày, các xác suất cho 40 và 41 chiếc lần lượt là 13,02% và 9,88%.

Nhưng bán đúng chiếc cuối vẫn có thể hoàn thành mọi đơn. Ví dụ kho còn 1 chiếc, hai khách cùng muốn mua trong ngày. Nếu họ mua cách nhau 6 giờ và đồng bộ mất 30 giây, kênh sau đã có thể chặn đơn. Nếu họ mua ở hai kênh cách nhau 2 giây, cả hai có thể nhận đơn. Tổng nhu cầu và xác suất chạm tồn theo ngày giống nhau.

Muốn bảo vệ hướng đổi chế độ, cần đo thời gian từ lúc kênh A nhận đơn đến lúc kênh B **thực sự áp dụng** tồn mới. Tách phần chỉ xác minh được bằng đọc lại. Ghi phân vị 50, 95, 99 theo cặp kênh, tỷ lệ lỗi, thời gian chưa rõ kết quả và tỷ trọng đơn rơi vào lúc kênh chậm. Không suy thời gian đầu cuối từ chu kỳ đọc đơn. Nếu chưa đo được, mô tả là kiểm thử sức chịu tải.

**Nghịch lý khi kênh lỗi.** Chính lúc cần rút quyền bán, lệnh giảm tồn có thể không tới được kênh. Nếu chưa xác nhận thu hồi và chưa đối soát đơn đang tới, hệ thống phải coi phần quyền đó vẫn có thể bị dùng. Chặn cấp lại phần ấy ở nơi khác. Thử riêng kịch bản chậm nhưng ghi được, mất phản hồi sau khi ghi, và mất kết nối hoàn toàn. Phòng ngừa trước khuyến mãi có lịch là một tình huống khả thi hơn phản ứng sau khi kênh đã mất kết nối.

### Bảng 4.1 cho biết gì?

Trong kịch bản khan hàng, 60% đơn dồn vào một giờ, trễ 60 phút, tính trên 1.000 chiếc khách muốn mua theo mô phỏng H&M:

- Đẩy toàn bộ tồn có 3,24 chiếc bán vượt. Đổi theo Mean7 còn 0,37. Đổi theo Poisson còn 0,30.
- Mean7 đã đạt (3,24 − 0,37) / (3,24 − 0,30) = **97,6%** mức giảm của phương án Poisson. Thay Mean7 bằng Poisson tránh thêm **0,07** chiếc bán vượt và giảm thêm **0,03** chiếc bán thành công. Đây là chênh lệch trên số đã làm tròn, chưa xác lập quan hệ nhân quả hay ý nghĩa thống kê.
- Khi trễ 30 giây và đơn vẫn dồn dập, bảng 4.2 cho biết bán chung chỉ vượt 0,06 chiếc trên H&M và 0,11 trên M5. Ngay cả phương án hoàn hảo cũng chỉ cứu được tối đa chừng đó số chiếc bán vượt ở hai kịch bản này.
- M5 chưa có dòng Poisson. Tỷ lệ giảm 82–93% trong tài liệu mô tả các chính sách được thử với điều kiện cụ thể. Chưa thể gán toàn bộ mức giảm cho học máy.

### Đổi giá thiệt hại thì phương án đứng đầu thay đổi

Gọi c là **chi phí tăng thêm** do bán vượt một chiếc, quy ra phần lợi ích mất đi khi bán thiếu một chiếc. Dùng chỉ số minh họa L = lượng bán thành công giảm so với bán chung + c × số chiếc bán vượt. L càng thấp càng tốt. Cần tránh tính hai lần cùng một khoản mất bán. Nếu một đơn có nhiều chiếc và bị phạt theo đơn thì cần số đơn bị ảnh hưởng để tính lại.

| Bộ dữ liệu | Phương án có L thấp nhất theo c, từ trái sang phải |
|---|---|
| H&M | Bán chung → **0,066** → Mean7 → **0,429** → Poisson → **1,10** → luôn chia |
| M5 | Bán chung → **0,338** → Mean7 → **4,30** → ngưỡng 40 → **12,40** → luôn chia |

Các số in đậm là điểm giao xấp xỉ từ bảng 4.1. Ví dụ M5 ở c = 5, ngưỡng 40 có L = 6,78 + 5 × 0,05 = **7,03**, tốt hơn luôn chia (7,40) và Mean7 (7,75). Mốc 4,68 khi so riêng Mean7 với luôn chia là đúng cho cặp đó. Nếu xét cả bảng thì ngưỡng 40 vẫn đứng đầu tới khoảng 12,40. Chưa tính chi phí API, công duyệt, hai chiều chuyển chế độ hoặc bất định lấy mẫu. Không dùng các điểm giao này làm ngưỡng triển khai.

## 4. Đặt AI vào quyết định đáng kiểm chứng

**Khi nhập hàng**, với từng chiếc mới, tính xác suất kênh i có thể bán thêm một chiếc ngoài hạn mức hiện có, tức P(nhu cầu i ≥ qi + 1). Cấp cho kênh có xác suất cao nhất trong số các kênh hợp lệ rồi cập nhật qi. Gộp kết quả thành một kế hoạch ghi. So với quy tắc cấp cho kênh còn ít nhất và quy tắc luân phiên. Nếu thời gian tới lần bổ sung tiếp theo dài hơn 24 giờ, thử riêng dự báo đúng kỳ đó.

**Sau khi nhập hàng**, điều chuyển một hạn mức đã cấp có thêm rủi ro làm mất bán ở kênh cho.

Một kênh được thêm một quyền bán chỉ có lợi khi có khách sử dụng quyền đó. Kênh cho cũng có thể mất một cơ hội bán. Với hạn mức hiện tại của A và B lần lượt là qA và qB, lợi ích kỳ vọng khi chuyển một chiếc từ A sang B trong một kỳ cố định là:

**G = P(nhu cầu B ≥ qB + 1) − P(nhu cầu A ≥ qA).**

Công thức giả định không có bổ sung giữa kỳ, không chuyển khách giữa kênh, một chiếc có giá trị như nhau ở hai kênh và chuyển trước khi phát sinh nhu cầu. Khi chuyển nhiều chiếc, tính lần lượt lợi ích biên và cộng lại. Đây là cách diễn giải phép tính trong [allocate.py ở nhánh dự báo](https://github.com/lequanghuyyy/DATN-ai-driven-cross-platform/blob/f863c06f/apps/ai/forecast/sku24h/allocate.py).

**Ví dụ giả định** với A còn 4 quyền, B còn 1, nhu cầu mỗi kênh theo Poisson. Tổng dự báo trong cả hai trường hợp đều là 5 chiếc.

| Dự báo A / B | Xác suất B dùng chiếc thứ 2 | Xác suất A cần chiếc thứ 4 | Lợi ích khi chuyển A → B |
|---|---:|---:|---:|
| 4 / 1 | 26,4% | 56,7% | −0,30 chiếc, nên giữ |
| 1 / 4 | 90,8% | 1,9% | +0,89 chiếc, nên chuyển nếu khả thi |

Đây là lý do để thử học **nhu cầu theo kênh**. Dự báo tổng tốt vẫn có thể chuyển sai nếu tỷ trọng 28 ngày chậm phản ánh thay đổi. Thử trước một mô hình Poisson dùng chung nhiều chuỗi SKU × kênh, với lịch sử gần của kênh, tổng SKU và thứ trong tuần. So với dự báo tổng nhân tỷ trọng và với Mean7 riêng từng kênh. Chỉ dùng tín hiệu có sẵn trước thời điểm quyết định. Không huấn luyện để bắt chước các nhãn chuyển do chính quy tắc sinh ra.

Mỗi sáng, chọn phương án khả thi có G cao nhất cho từng SKU, kể cả giữ nguyên. Xếp các đề xuất có lợi ích dương theo G rồi lấy tối đa K đề xuất cho shop. Cách xếp này phù hợp khi mỗi đề xuất tốn một lượt duyệt ngang nhau và từng SKU độc lập. Khi người bán duyệt, kiểm tra lại tồn, đơn và phiên bản. Nếu dữ liệu đã đổi, hủy đề xuất cũ hoặc tính lại với dự báo phù hợp phần kỳ còn lại.

## 5. Bằng chứng cũ vừa khuyến khích vừa cảnh báo

[Báo cáo bàn giao AI-01/02 tại 93cbfdca, mục 4](https://github.com/lequanghuyyy/DATN-ai-driven-cross-platform/blob/93cbfdca/docs/ai/listing-allocation/AI-01-AI-02-BAN-GIAO.md) dùng 183 SKU bán thưa và bốn kênh chia giả lập. Đây là thí nghiệm riêng, khác bảng 4.1 và khác con số 87–93% ở mục 6 của tài liệu phản biện.

| Cách chọn | Đáp ứng | Lượt xem / 100 SKU-ngày |
|---|---:|---:|
| Không chuyển | 68,7% | 0 |
| Quy tắc tỷ trọng gần đây (D) | 77,3% | 17,3 |
| Mean7 + tối ưu (F) | 76,7% | 3,8 |
| Poisson + tối ưu (G) | 76,8% | 3,9 |

- F giảm khoảng 78% lượt xem so với D. Tuy nhiên, chênh lệch đáp ứng là −0,60 điểm phần trăm, khoảng tin cậy 95% từ −1,16 đến −0,04. Cận dưới chưa đạt biên −0,5 đã đặt trước. G so với F tăng 0,11 điểm, khoảng từ −0,12 đến +0,39, nên chưa rõ phần tăng do mô hình học máy.
- Khi bỏ ngưỡng lợi ích 0,10, báo cáo cho biết F tăng 1,55 điểm đáp ứng và cần 21,3 lượt xem. Cần so với cách chọn ngẫu nhiên tối đa K đề xuất khả thi mỗi ngày và cách ưu tiên đơn giản với cùng K.
- [Commit 8e317549](https://github.com/lequanghuyyy/DATN-ai-driven-cross-platform/commit/8e317549) báo cáo Poisson mới cải thiện điểm dự báo xác suất trên mẫu H&M 1.200 mã. Cần đánh giá lại hành động với đúng phiên bản này. Chưa thể lấy kết quả điều chuyển cũ để kết luận mô hình mới vô ích.

## 6. Thử nghiệm quyết định có theo hướng này hay không

1. **Đo dư địa.** Phát lại bán chung, chia riêng cố định và chia lại bằng tỷ trọng. Trên cùng trạng thái đầu kỳ, tính thêm phương án biết trước nhu cầu ngày hôm đó với cùng giới hạn chuyển, chỉ để đo mức tối đa có thể cứu trong một kỳ. Nếu cả phương án biết trước cũng chỉ cứu được rất ít thì ưu tiên bài toán khác.
2. **So công bằng.** Trên cùng danh mục, cùng lượng nhập, lịch đơn, giới hạn chuyển, thời gian duyệt và K, chạy ngẫu nhiên, luật ưu tiên kênh sắp cạn theo số ngày đủ hàng, Mean7 × tỷ trọng, Poisson × tỷ trọng, Mean7 từng kênh, Poisson từng kênh. Giữ nguyên phần chọn cặp và lượng chuyển khi đo riêng tác dụng của mô hình. So thêm với chia lại hằng ngày và bán chung để biết chi phí cơ hội của việc giới hạn quyền bán.
3. **Tách hai câu hỏi.** Câu chính là với cùng K thì phương án nào phục vụ thêm nhiều chiếc hơn. Báo cả số lượt thực tế sử dụng, số lần chuyển, lượng bán vượt, lượt ghi API và tỷ lệ đề xuất hết hiệu lực. Câu phụ là để giữ mức đáp ứng thì tiết kiệm được bao nhiêu lượt xem. Nếu giữ tiêu chí cũ, phải công bố cả hai chỉ tiêu giảm ít nhất 30% lượt xem và giữ cận dưới chênh lệch đáp ứng ở mức −0,5 điểm phần trăm trở lên. Khóa câu hỏi, mức K và biên trước khi mở tập kiểm tra.
4. **Chặn rò rỉ.** Lịch nhập và mức tồn phải dựa trên lịch sử có sẵn tại thời điểm quyết định hoặc được công bố rõ là kịch bản giả lập. Trong mô phỏng nhiều ngày, mỗi chính sách chỉ học từ số bán nó có thể quan sát. Đánh dấu ngày hết hạn mức, tránh coi ngày bị chặn bán là bằng chứng không có nhu cầu. Tách kết quả so trên cùng trạng thái với kết quả chạy nhiều ngày có phản hồi.
5. **Đo độ chắc chắn.** So chênh lệch ghép cặp trên cùng luồng nhu cầu. Lấy mẫu lại theo cụm sản phẩm và kiểm tra độ nhạy theo khối ngày. Giữ các kênh của một sản phẩm cùng nhau. Nếu tranh cùng K, tính lại thứ hạng trong các lần lấy mẫu hoặc so trên tổng theo ngày của cả danh mục. Không coi nhiều lần sinh giờ đặt hàng là nhiều shop độc lập.
6. **Thử nhánh đổi chế độ sau cùng.** Thêm luật ngưỡng đã chọn trên tập hiệu chỉnh, ngưỡng theo số ngày đủ hàng, dự phòng theo tốc độ bán cao điểm và độ trễ biết tại thời điểm đó, giới hạn riêng kênh chậm, cùng phương án giảm độ trễ. So có và không có tín hiệu trễ. Chỉ nâng thành hướng chính nếu lợi ích còn đủ lớn ở độ trễ thực tế sau khi tính chi phí chuyển và lỗi ghi dở.

## 7. Dữ liệu và giới hạn đóng góp

- [Mã chuẩn bị H&M](https://github.com/lequanghuyyy/DATN-ai-driven-cross-platform/blob/f863c06f/apps/ai/forecast/sku24h/prepare_hm.py) gộp theo article và gán size FREE. Cần nguồn bán riêng theo kênh để tái lập bảng hai kênh. Thí nghiệm này chưa xác nhận hiệu quả ở cấp màu × size. Demo bằng biến thể thật kiểm tra được luồng phần mềm.
- M5 gồm các cửa hàng bán lẻ. Bốn cửa hàng California cho phép kiểm tra với bốn chuỗi bán quan sát được. Chúng chưa chứng minh hành vi khách, độ trễ hay mức lợi ích trên bốn sàn. H&M và M5 ghi lại số bán, phần nhu cầu bị mất khi hết hàng vẫn chưa quan sát được.
- [Báo cáo M5 cũ](../../ml-forecasting/README_v2.md) và [hàm chia 12 tuần cuối](../../ml-forecasting/src/exp_common.py) cho thấy dự án từng đánh giá dự báo trên mẫu M5. Cần đối chiếu ngày và mã trùng trước khi gọi 56 ngày cuối là hoàn toàn chưa từng xem. Chưa có bằng chứng chính sách mới đã được chọn từ kết quả trên đoạn đó.
- Trong phạm vi tra cứu, [Kim, Montreuil và Klibi (2022)](https://doi.org/10.1016/j.ejor.2022.02.007) đã nghiên cứu lượng tồn cam kết với nhiều nhà bán lẻ và mức cho phép cam kết vượt. [Goedhart, Haijema và Akkerman (2022)](https://edepot.wur.nl/561076) nghiên cứu phân bổ động giữa cửa hàng và online. [OneWarehouse](https://support.onewarehouse.net/hc/en-us/articles/9601094986383-Inventory-Allocation-Mode) có cả chế độ chung và riêng. Chưa xác minh được công trình trùng hoàn toàn phương án tự đổi hai chiều theo độ trễ, cũng chưa đủ cơ sở tuyên bố đầu tiên.
- [Theodorou và cộng sự (2025)](https://doi.org/10.1016/j.ejor.2024.12.033) phân tích trên M5 cho thấy quan hệ giữa độ chính xác dự báo và kết quả quản lý tồn phụ thuộc chính sách, mặt hàng và chi phí. Đóng góp nên bảo vệ là đo riêng giá trị dự báo cho quyết định phân bổ có giới hạn người duyệt và kiểm chứng quy trình ghi an toàn.

**Phạm vi kiểm chứng của bản phản biện.** Đã tính lại các so sánh từ bảng tóm tắt trong HUONG_DE_TAI_DE_PHAN_BIEN.md và đối chiếu mã, báo cáo liên quan ở các mốc Git nêu trên. Chưa tìm thấy mo_phong_che_do_ban.py và hai tệp kết quả nêu ở mục 9 trong phiên bản dự án đã kiểm tra. Chưa tái lập mô phỏng đổi chế độ, chưa kiểm tra được khoảng tin cậy gốc của bảng 4.1 hoặc con số 87–93% ở mục 6. Không mở dữ liệu kiểm tra M5 trong lần phản biện này.
