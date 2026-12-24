# Kế hoạch kiểm chứng quyết định dùng chung hay chia riêng tồn kho

**OctoFlow · Bản cập nhật ngày 24/12/2026 · Mốc mã nguồn `d103556f` · Kế hoạch gốc `39562074`**

Nhóm cần trả lời bốn câu hỏi bằng số liệu có thể kiểm tra lại.

1. Biết độ trễ đồng bộ giúp giảm thiệt hại bao nhiêu so với luôn giả định 5 phút?
2. LightGBM đóng góp gì so với dự báo bằng trung bình 7 ngày khi giữ cùng quy tắc?
3. Khi nào chọn chế độ chung hoặc riêng có lợi hơn giữ tồn dự phòng?
4. **Nếu luôn chia riêng và tự động chuyển cả chiếc cuối khi một kênh hết phần, người bán còn cần AI để chọn chế độ tồn không?**

**Ưu tiên dùng lại kết quả.** Câu 4 đã có đối chứng trong AI-01 và AI-02. Mục 2 tổng hợp lại bằng chứng cho các cấu hình đó. Việc mới là đối chiếu chính sách đề xuất ở k = 5 với phương án tự chuyển đơn giản trên cùng chuỗi đơn. Chỉ bổ sung một phương án vào đợt chạy chính.

**Đã thực hiện ngày 24/12/2026.** Xem [kết quả bốn câu hỏi](evaluation/results.md), [sáu so sánh chính và hai so sánh cùng quyền chuyển](evaluation/paired.csv) cùng [các bước tái lập](evaluation/replay.md). Đã chạy đủ 24 điều kiện, 4 seed, 8.505 SKU H&M. Tận dụng mô hình và các kết quả nghiên cứu cũ. Quy tắc thử nghiệm chưa được bật mặc định. Đã đo hai chiều trên kênh mô phỏng, còn thiếu quan sát thực ở cửa hàng.

Các mục sau lưu kế hoạch gốc để đối chiếu với lần chạy. Phân tích sai số trễ và phân tầng theo trễ được báo cáo riêng với các kiểm định đã khóa.

## 1. Việc cần làm trước khi nộp

Theo [lịch nộp của nhóm](../../bao-cao/HUONG_DAN_NOP_DATN.md), hạn bản mềm là hết 27/12 và bản cứng là 11 giờ ngày 29/12. Đề xuất chốt nội dung ngày 26/12 để có thời gian soát bản nộp. Lịch này là ước tính cho hai người. A phụ trách thuật toán và đo hệ thống, B phụ trách dữ liệu và thống kê. Hai người kiểm tra chéo kết quả.

| Thời gian dự kiến | Người A | Người B | Điều kiện hoàn thành |
|---|---|---|---|
| 24/12, buổi chiều, 2–3 giờ | Chuyển ca 4 chiếc ở mục 3 thành kiểm thử, kiểm tra cơ chế tự chuyển sẵn có | Dẫn lại bảng K3, K5 và AI-02 ở mục 2, ghi phiên bản và điều kiện áp dụng | Tách được kết quả cũ và phép so sánh còn thiếu. Không chạy lại lưới mô hình |
| 24/12, cuối ngày, 2–3 giờ | Tạo bản thử dùng cùng hạn mức khi xét và thực hiện. Giữ bản cũ để so sánh | Lập bảng cấu hình mục 4, cố định cách chấm điểm, tạo dữ liệu kiểm thử nhỏ | Khớp kết quả trên các ca biên. Lưu mã nguồn, cấu hình và mã băm trước khi chấm |
| 25/12, buổi sáng, 3–4 giờ | Nối các cách chia, giữ dự phòng và tự chuyển S2 vào cùng bộ mô phỏng | Kiểm tra trước kỳ đánh giá, đo thời gian và bộ nhớ | Chạy thử 11 phương án trên 128 cụm, 2 mức trễ, 1 seed. Khớp kiểm tra chuyển chiếc cuối và cân bằng kho |
| 25/12, buổi chiều và đêm | Chạy theo lô, chỉ bổ sung ô thiếu sau khi kiểm tra cấu hình và mã băm | Kiểm tra đủ cặp, số đơn, lịch nhập và không dùng dữ liệu tương lai | Có sổ ghép cặp cho cả bốn câu hỏi, hoặc ghi rõ các ô lỗi |
| 26/12, buổi sáng, 3–4 giờ | Kiểm tra lại các trường hợp đổi quyết định và tác động tới đơn giao | Tính chênh lệch ghép cặp, khoảng tin cậy và biểu đồ | Hai người tính độc lập một ô từ số đếm gốc và ra cùng kết quả |
| 26/12, buổi chiều, 2–3 giờ | Đối chiếu cấu hình thử với phiên bản demo | Chốt bảng bằng chứng, giới hạn và câu trả lời phản biện | Mỗi nhận định truy được tới dữ liệu và cấu hình. Chỉ cập nhật hồ sơ nếu còn trong thời gian được phép |
| Sau mốc chốt, 5–10 ngày làm việc và thời gian thu thập dữ liệu | Đo độ trễ hai chiều, thử độ bền khi kênh lỗi | Dùng lại kết quả M5, chỉ mở rộng các phép so sánh còn thiếu | Tách báo cáo bổ sung khỏi bản nộp. Xác nhận độc lập cần một kỳ dữ liệu chưa dùng |

**Nếu thiếu thời gian.** Dùng thời gian thực đo của lần chạy thử để ước lượng toàn bộ, gồm cả tính dự báo và lưu kết quả. Chọn quy mô trước khi xem điểm. Ưu tiên đủ phương án và cặp so sánh. Nếu không kịp chạy đủ 24 điều kiện, dùng tồn vừa, đơn rải đều, ba mức trễ 30/300/3.600 giây và bốn seed. Nếu vẫn quá tải, lấy cố định 1.000 cụm theo thứ tự SHA-256 của chuỗi `octoflow-v1-<mã cụm>`, giữ mọi SKU trong cụm. Gọi đây là thử nghiệm thăm dò. Nếu kiểm tra tính đúng chưa đạt, chỉ đưa bằng chứng cũ và hạn chế vào phần phản biện.

**Điểm dừng khi phân tích.** Nếu G1 chưa có lợi thế rõ trước M1, giữ phương án thống kê trong phần khuyến nghị. Nếu G1 không thắng dự phòng động hoặc luôn chia riêng có tự chuyển, báo rõ điều kiện khiến từng cách có lợi. Xem cả tỷ lệ hủy và khối lượng cập nhật trước khi đề xuất áp dụng.

## 2. Bằng chứng có thể tận dụng ngay

| Câu hỏi | Đã biết | Cần bổ sung |
|---|---|---|
| 1. Biết độ trễ giúp được bao nhiêu? | [AI-01](../../../ml-forecasting/ai01/out/KET_QUA_TEST.md) đã chạy 24 điều kiện. Trên mẫu H&M, khi trễ từ 30 giây lên 60 phút, điểm của luôn chung tăng từ 0,036 lên 2,554 và của quy tắc chi phí từ 0,022 lên 0,403. Thí nghiệm này có tự chuyển trong ngày | Giữ nguyên mô phỏng và quy tắc, chỉ thay thông tin trễ mà quy tắc được phép biết. So sánh hai quy tắc khác nhau như K6 chưa tách được tác động này |
| 2. Học máy cải thiện điều gì? | [H&M đầy đủ](../forecast/hm_full/final/README.md) cho WAPE 60,77% với LightGBM và 79,57% với Mean7. Với chi phí cơ sở, điểm thiệt hại chênh +271, khoảng tin cậy 95% từ −321 đến +828 | So sánh cùng hệ số, cùng độ phân tán và cách chia trên phiên bản mới. Tách riêng độ chính xác dự báo và hiệu quả vận hành |
| 3. Chuyển chế độ có hơn giữ dự phòng? | [EX03](../buffer/RESULTS.md) đã thử dự phòng cố định, theo tỷ lệ và động. [EX-ALLOC-3](../allocation/RESULTS_3.md) đã thử dự phòng chung và riêng từng kênh | Đưa các đối chứng này vào cùng chuỗi đơn với thuật toán chọn chế độ. Không lấy chênh lệch giữa hai báo cáo khác cơ chế kho |
| 4. Còn cần AI khi có tự chuyển? | [AI-01, K3 và K5](../../../ml-forecasting/ai01/out/KET_QUA_TEST.md#L109) đã so sánh khi cùng được tự chuyển. [AI-02](../../../ml-forecasting/ai02/out/KET_QUA_TEST.md#L72) đã thử nhiều ngưỡng chuyển | So sánh cấu hình đề xuất không tự chuyển trong ngày với đối chứng đơn giản S2. Tách lợi ích của cả chính sách khỏi phần riêng của mô hình |

### Câu 4 đã có câu trả lời đến đâu?

**Kết quả AI-01.** Khi cả hai phương án có quyền tự chuyển lúc kênh hết phần, K3 so sánh quy tắc dùng LightGBM với luôn chia riêng theo tỷ trọng bán. K5 thay LightGBM bằng TB7 + NB2 trong cùng họ quy tắc, với k đã chọn riêng. Số dưới đây lấy từ [kết quả gốc AI-01](../../../ml-forecasting/ai01/out/ket_qua_test.json), mục `mo_phong_*/so_sanh`, trung bình 24 điều kiện tại r = 3. Đơn vị là điểm thiệt hại trên 1.000 chiếc yêu cầu. Δ âm có lợi cho cấu hình LightGBM.

| Dữ liệu | Luôn chia riêng, tự chuyển | Quy tắc LightGBM | Δ K3 và khoảng tin cậy 95% | Δ K5 so với TB7 + NB2 |
|---|---:|---:|---:|---:|
| H&M, k = 40 | 0,643 | 0,144 | −0,499 [−0,553 đến −0,450] | −0,009 |
| M5 California, k = 20 | 1,416 | 0,633 | −0,782 [−0,855 đến −0,716] | −0,023 |
| M5 Texas, k = 20 | 1,720 | 0,626 | −1,094 [−1,213 đến −0,987] | −0,016 |
| M5 Wisconsin, k = 20 | 1,334 | 0,501 | −0,832 [−0,920 đến −0,756] | −0,014 |

Chênh lệch được tính trước khi làm tròn. Trên H&M, quy tắc với TB7 + NB2 đã đạt 0,154 điểm. Phần cải thiện thêm của cấu hình LightGBM nhỏ hơn nhiều so với mức cải thiện của toàn bộ chính sách. Luôn chia riêng vẫn có ưu thế riêng với 0 chiếc nhận vượt và 0,39 lượt ghi/đơn, so với 0,017 chiếc nhận vượt trên 1.000 chiếc và 0,72 lượt ghi/đơn ở cấu hình LightGBM. Đây là số đếm mô phỏng.

**Ba kết quả cần giữ khi phản biện.**

- [Chia theo kênh, 734 ngày](../forecast/hm_full/channel_allocation/README.md) cho thấy khi được chuyển cả chiếc cuối, NB2 chỉ giao thêm 99 chiếc so với tỷ trọng 28 ngày có trọng số ở trễ 5 phút. Khoảng tin cậy chứa 0. Vì vậy, chọn tỷ trọng có trọng số làm đối chứng đơn giản.
- [So sánh bốn mô hình, 734 ngày](../forecast/hm_full/simulation_four/README.md#L7) dùng quy tắc ngưỡng xác suất cũ. LightGBM giao thêm 4.167 chiếc, nhận vượt thêm 1.819 chiếc và cần ít hơn 1.598.864 lượt điều chuyển so với luôn riêng. Áp công thức r = 3 vào số đếm này cho chênh lệch tổng điểm **+1.290** (3 × 1.819 − 4.167), nghiêng về luôn riêng. Đây là phép tính mô tả trên toàn kỳ. Không gộp với K3 vì khác quy tắc, lịch nhập, thời gian và mẫu.
- [AI-02, H&M](../../../ml-forecasting/ai02/out/KET_QUA_TEST.md#L72) ghi nhận khi chia lại theo tỷ trọng mỗi sáng, điểm từ 1,374 khi không chuyển giảm xuống 0,643 khi chuyển lúc hết và 0,619 khi chuyển ở ngưỡng ≤ 2. Với cấu hình chuyển sớm, [K5 của AI-02](../../../ml-forecasting/ai02/out/KET_QUA_TEST.md#L47) cho Δ LightGBM − TB7 + NB2 bằng −0,001 [−0,004 đến +0,002]. Chưa phân biệt được hai mô hình ở điều kiện đó.

**Kết luận dùng được ngay.** Tự chuyển giúp giảm hụt giao khi hàng nằm ở kênh bán chậm. Giá trị tăng thêm của học máy phụ thuộc quy tắc và chi phí. K3 đo cả chính sách. K5 đo chênh lệch giữa hai cấu hình dự báo. Chưa có căn cứ nói mọi cửa hàng đều cần LightGBM.

### Cách tránh chạy lại

| Dùng thẳng từ nghiên cứu trước | Chỉ tính hoặc chạy bổ sung khi cần |
|---|---|
| [So sánh bộ đặc trưng](../forecast/hm_full/feature_significance/README.md), kết quả bốn mô hình, [lưới k](../forecast/hm_full/model22_k_search/README.md) và [độ nhạy r](../forecast/hm_full/model22_r_k_sensitivity/README.md) | Dùng tệp mô hình đã xuất. Thay r trên cùng quỹ đạo thì chấm lại từ số đếm. Chỉ phát lại khi quyết định hoặc môi trường thay đổi |
| [Kết quả AI-01](../../../ml-forecasting/ai01/out/ket_qua_test.json) và [AI-02](../../../ml-forecasting/ai02/out/ket_qua_test.json) trên H&M, M5 | Trích K3, K5, ngưỡng chuyển và khoảng tin cậy đã có. Không lặp hai lần kết quả 0,643 trên cùng mẫu H&M như hai bằng chứng độc lập |
| Dữ liệu, mã mô phỏng, kiểm thử và mô hình cũ | Tạo sổ ghép cặp mới cho cấu hình k = 5, cách chia nhất quán và lịch nhập chung. Chỉ dùng lại dự báo đã lưu khi đúng phiên bản và cùng lịch sử giao đầu vào |

Trước khi chạy, tìm sổ chi tiết khớp **phiên bản mã, dữ liệu, bộ lọc SKU, mô hình, lịch sử khởi tạo, chính sách, k, trễ, quy tắc chuyển, lịch nhập, chuỗi sự kiện và seed**. Nếu khớp, tái sử dụng lô đó và lưu mã băm nguồn. Nếu chỉ có bảng tổng hợp thì dùng để dẫn chứng cho thí nghiệm cũ. Không ghép số trung bình cũ với lô mới để tính khoảng tin cậy.

### Đối chiếu số liệu trước khi chạy

- [Dữ liệu H&M](../../../datasets/README.md) trên máy có `apps/ai/results/hm_all/{q.npy,channel1.npy,channel2.npy,meta.npz}`. Ba ma trận 105.542 × 734, tổng 31.788.324 chiếc. Đã kiểm tra tổng hai kênh bằng ma trận tổng ở mọi ô. Có thể đọc bằng NumPy mà không phải dựng lại dữ liệu Parquet.
- Áp dụng đúng [bộ lọc AI-01](../../../ml-forecasting/ai01/a1_du_lieu.py) trên 56 ngày trước 01/07/2020, trung bình ≥ 0,2 chiếc/ngày và mỗi kênh ≥ 3 chiếc. Đã khớp **8.505 mã, 4.637 cụm**. Từ 29/07 đến 22/09/2020 có **831.737 chiếc** gồm 320.214 và 511.523 ở hai kênh. Giữ cả 274 mã không bán trong kỳ. Không lọc lại theo kết quả tương lai.
- [Mô hình bàn giao](../forecast/hm_full/final/HANDOFF.md) và [tệp trong ứng dụng](../../../apps/ai/models/sku24h_lgbm_hm.txt) có cùng SHA-256 `730fc26c9c1357ed34653c1a870802236ccae3e551b0830ac37f9b4507c23e10`. Đây là đợt cuối, 240 cây, 22 đặc trưng, huấn luyện đến 30/06, hiệu chỉnh 01–28/07. Dùng cho 56 ngày tiếp theo. WAPE 60,77% là kết quả gộp bốn đợt, không gán cho riêng tệp này.
- Từ [sổ 224 ngày cũ](../forecast/hm_full/model22_k_search/daily_eligible.csv), đã cộng lại `3 × oversold + gap_to_shared` từ 12/02/2020. Mean7 với k = 30 đạt 3.139, LightGBM với k = 5 đạt 3.410. Cùng k = 10 lần lượt là 3.437 và 3.376, [chênh lệch chưa rõ](../forecast/hm_full/model22_k_search/PHAN_BIEN_MEAN7_LIGHTGBM.md). Dùng để kiểm tra cách đọc sổ. Bộ mô phỏng mới có phạm vi và cách chia khác nên không lấy các số này làm đích phải khớp.
- Có thể trích kết quả M5 trực tiếp từ hai tệp JSON trên. Chỉ cần [tải lại M5](../../../datasets/README.md) và dựng tệp trung gian nếu thực hiện phép so sánh mới thiếu sổ chi tiết.

## 3. Kiểm tra cách chọn chế độ trước khi so sánh

[AdviseStockMode](../../../apps/api/internal/modules/ai/stock_mode.go) tính mất bán với `SplitQuota`. [Dịch vụ](../../../apps/api/internal/modules/ai/stock_mode_service.go) lại lập hạn mức bằng [ForecastSplit](../../../apps/api/internal/modules/ai/stock_split.go). Hai cách chia đã được thử riêng. Cần đo ảnh hưởng khi ghép chúng trong một quyết định.

Ca đã chạy riêng hai hàm Go có 4 chiếc, dự báo 11 chiếc, tỷ trọng 70/30, trễ 300 giây, k = 5, α = 0,24253659839174654 và trước đó dùng chung.

| Phương án | Điểm kỳ vọng trong ngày, thấp hơn tốt hơn |
|---|---:|
| Dùng chung | 0,13880 |
| Chia 2–2 bằng tỷ trọng và bảo đảm tối thiểu | 0,24736 |
| Chia 3–1 bằng xác suất bán được chiếc tiếp theo | 0,10261 |

Bản đang chạy chọn chung khi so với 2–2. Dùng 3–1 trong phép tính làm kết luận đổi sang chia riêng. Đây là phản ví dụ cho sự nhất quán, chưa nói được mức độ phổ biến. Điểm này khác điểm thực nghiệm trên 1.000 chiếc.

1. Giữ phiên bản cũ làm đối chứng. Trong bản thử, tính hạn mức ứng viên một lần bằng `ForecastSplit`, dùng đúng vector đó để tính số bán hụt, hiển thị và lập kế hoạch. Kiểm tra lại khi tồn hoặc danh sách kênh đổi trước khi duyệt. Giữ nguyên kiểm tra quyền, xác minh giảm trước tăng và cơ chế chống đổi qua lại.
2. Giữ nguyên bộ 369 ca cho quy tắc cũ và 600 ca cho cách chia. Tạo bộ riêng cho quy tắc mới. Thử hết các cách chia hợp lệ khi tồn 0–12 và 2–4 kênh. Kiểm tra tổng hạn mức, số không âm, tồn ít hơn số kênh, kênh có tỷ trọng 0, thiếu lịch sử, hết hàng và sát ngưỡng đổi chế độ. So sánh với phương án vét cạn có cùng ràng buộc tối thiểu.
3. Trên **cùng trạng thái đầu ngày**, tính cả hai quyết định và đếm số lần đảo chiều trên tổng lượt đủ điều kiện. Sau đó chạy **hai quỹ đạo riêng** để đo ảnh hưởng tích lũy. Không suy ra lợi ích kinh doanh từ số lần đổi quyết định.
4. Chạy kiểm thử cũ và mới trong `apps/api` bằng `go test -count=1 ./internal/modules/ai -run 'Test(StockMode|ForecastSplit|SplitQuota|DemandTail|Exposure)'`. Kiểm tra hai ngày liên tiếp ở cấp dịch vụ. Lưu riêng kết quả tích hợp khi có PostgreSQL và dịch vụ dự báo. Chỉ đề xuất đổi mặc định sau khi biết tác động thực nghiệm.

## 4. Thiết kế một thí nghiệm chung cho bốn câu hỏi

### 4.1. Mười một phương án chính

**Hai đầu vào được thay đổi độc lập.** M là trung bình 7 ngày làm trơn, G là LightGBM của đợt cuối. Cả hai dùng NB2 với cùng α của bản bàn giao để chỉ thay kỳ vọng. Mô hình M này là đối chứng mới, khác Mean7 + Poisson ở bảng 224 ngày. Hậu tố 0 dùng trễ giả định cố định 300 giây. Hậu tố 1 dùng mức trễ nền đã biết của kịch bản. Cả hai đều chịu độ trễ thật của cùng thế giới mô phỏng.

| Mã | Cách công bố tồn | Mục đích |
|---|---|---|
| S0 | Mọi kênh công bố toàn bộ tồn khả dụng | Mốc tính số giao và rủi ro bán vượt |
| S1 | Luôn chia riêng, chia lại mỗi sáng bằng cùng dự báo và cách chia của G1 | Đo chi phí của việc luôn tách kênh |
| S2 | Luôn chia theo tỷ trọng 28 ngày có trọng số, tự chuyển khi hết phần, kể cả chiếc cuối. Không dùng dự báo học máy | Đối chứng cho câu 4, kế thừa B1 của AI-01 |
| R1 | Dùng chung, giữ lại 1 chiếc cho toàn kho | Đối chứng dự phòng cố định theo EX03 |
| R2 | Dùng chung, dự phòng động theo tổng tốc độ bán và độ trễ lớn nhất bằng `GlobalReserve` | Đối chứng dự phòng động cho toàn kho |
| R3 | Dùng chung, mỗi kênh giữ biên an toàn theo tốc độ bán của các kênh khác và độ trễ của chính nó bằng `ExposureReserves` | Đối chứng dự phòng theo kênh |
| M0 | Trung bình 7 ngày, trễ cố định, chọn chung hoặc riêng | Mốc của thí nghiệm 2 × 2 |
| M1 | Trung bình 7 ngày, biết trễ nền, chọn chung hoặc riêng | Tác dụng của thông tin trễ với dự báo đơn giản |
| G0 | LightGBM, trễ cố định, chọn chung hoặc riêng | Tác dụng của mô hình khi chưa biết độ trễ theo kịch bản |
| G1 | LightGBM, biết trễ nền, chọn chung hoặc riêng | Cấu hình đề xuất |
| V | Giống G1, nhưng xét chi phí bằng `SplitQuota` rồi cấp bằng `ForecastSplit` như bản hiện tại | Tách tác động của thay đổi ở mục 3 |

- **M0, M1, G0, G1** cùng k = 5, hệ số cao điểm 2, cách tính tỷ trọng, quy tắc đổi chế độ, điều kiện đủ lịch sử và chia lại đầu ngày. M dùng `(tổng số giao 7 ngày + 0,5) / 7`. G dùng lịch sử giao của đúng nhánh qua [mã phục vụ dự báo](../../../apps/ai/forecast/sku24h/serve24.py). Khi thiếu dữ liệu, ghi rõ lý do và áp dụng cùng quy tắc giữ chế độ. Chưa có căn cứ xem k = 5 là tối ưu cho các cấu hình mới.
- **R1–R3** cập nhật số công bố bằng `max(0, tồn kênh đang biết − dự phòng)`. Tồn vật lý không bị trừ bởi phần dự phòng. Tính lại mức giữ đầu ngày, với R2–R3 lấy tốc độ giao 7 ngày của từng kênh và độ trễ nền giống G1. Tái sử dụng [hàm Go của EX-ALLOC-3](../../../apps/api/internal/modules/ai/exposure.go), ghi rõ phân vị 90%, tham số phân tán 4 và giả định 1,1 chiếc/đơn. Thử thêm 1 chiếc/đơn trong phân tích độ nhạy. Tránh gọi nguyên [cấu hình EX03](../../../apps/ai/buffer/policy.py) vì tại r = 3 nó có thể tự tắt và trùng S0.
- Kiểm tra tỷ lệ R2/R3 trả dự phòng bằng 0. Nếu phần lớn trùng S0, công bố tỷ lệ này. Thử thêm mức 5% tồn làm tròn lên và biến thể R2/R3 nhận cùng dự báo G1 để tách lợi ích của việc đổi chế độ khỏi lợi ích của nguồn dự báo. Ghi các nhánh bổ sung là phân tích phụ.

**Cách chạy S2.** Dùng lại [quy tắc B1 của AI-01](../../../ml-forecasting/ai01/PROTOCOL.md#L51) và [cơ chế điều chuyển của bộ mô phỏng](../../../ml-forecasting/ai01/may_mo_phong.py#L357). Chia lại mỗi sáng theo số giao 28 ngày, trọng số giảm một nửa sau mỗi 7 ngày. Khi một kênh vừa hết phần, lấy từ kênh còn nhiều nhất đang hoạt động. Dùng quy tắc lượng chuyển sẵn có, cho phép chuyển cả chiếc cuối. Trừ và xác minh bên nguồn trước khi cộng bên đích. Thời gian danh nghĩa là 2L với L bằng thời gian nhận đơn cộng thời gian đẩy tồn. Khi có sự cố, xử lý theo sự kiện thực tế trong mô phỏng.

Kiểm thử S2 với một chiếc còn lại, đơn tới trong lúc chuyển, mất phản hồi và hai yêu cầu chuyển đồng thời. Chiếc đang chuyển không được cấp hai lần. Ghi riêng số lần chuyển, số chiếc chuyển, số lượt ghi, thời gian chờ và đơn bị chặn khi hàng đang chuyển. Giữ lại chiếc cuối ở kênh nguồn trong nghiên cứu cũ là một quy tắc điều chuyển, khác R1 giữ dự phòng cho cả kho.

### 4.2. Cách dựng chuỗi đơn công bằng

1. Dùng [AI-01](../../../ml-forecasting/ai01/a3_mo_phong.py) để định nghĩa 3 mức tồn × 2 kiểu đơn × 4 tình trạng đồng bộ. Tái sử dụng [bộ mô phỏng AI-02](../../../ml-forecasting/ai02/may_ai02.py) cho thời điểm bán, trừ tại nguồn và truyền sang kênh khác. Tách hàm sinh sự kiện khỏi hàm ra quyết định. Không sửa các tệp từng dùng để khóa kết quả cũ.
2. Ba mức tồn theo [giao thức AI-01](../../../ml-forecasting/ai01/PROTOCOL.md) tương ứng 0,6–1,1, 1,0–1,6 và 1,6–2,4 lần lượng bán ước tính trong 14 ngày. Đơn rải đều hoặc 60% dồn vào một giờ. Dùng seed 11–14 để đối chiếu với thiết kế cũ. Cố định thứ tự đơn, kênh, tồn đầu, thời điểm nhập và sự cố cho mọi phương án bằng cùng mã SKU, điều kiện và seed.
3. Sinh trước lượng nhập bổ sung để mọi nhánh nhận cùng số chiếc. Chẳng hạn, cứ 14 ngày lấy phần thiếu của **một sổ tham chiếu luôn chung** tới mức mục tiêu đã định, rồi cấp cùng lượng này cho tất cả. Tránh nhập bù độc lập đến cùng mức đích nếu nó khiến nhánh bán nhiều được cấp nhiều hơn. Ghi rõ thay đổi này so với AI-02.
4. Mỗi nhánh có sổ kho, lịch sử số giao và trạng thái riêng. Khởi tạo từ 28 ngày trước kỳ so sánh, sau đó chỉ lấy thông tin đến hết hôm trước. Chuỗi yêu cầu gốc dùng để chấm và sinh môi trường. Không tiếp tục cấp cho mô hình số bán mà nhánh của nó đã bỏ lỡ. Trong 11 phương án chính, chỉ S2 tự chuyển trong ngày. Giả định duyệt ngay đầu kỳ nếu đủ điều kiện. Báo riêng giới hạn của giả định này.
5. **Tách trễ của môi trường và trễ đầu vào.** Trong [`sim_one`](../../../ml-forecasting/ai02/may_ai02.py), tách thời gian nhận đơn và đẩy tồn khỏi giá trị truyền cho `decide`. Thí nghiệm chính có trễ nền 30, 300, 3.600 giây hoặc 30 giây kèm sự cố như AI-01. M1/G1 chỉ biết trễ nền, không biết trước kênh nào sẽ lỗi. Giữ cùng cách xử lý sự cố trong bốn nhánh. Nếu cần phản ứng sau khi phát hiện, chạy thành thí nghiệm phụ.
6. **Kiểm tra âm tính.** Tại 300 giây và không có sự cố, G0 và G1 phải khớp từng quyết định và bộ đếm. M0 và M1 cũng phải khớp. Ở 0 giây, thử riêng S0 với cập nhật tức thì, không để bán vượt. Đặt trễ môi trường về 0 trong mọi nhánh sẽ xóa chính rủi ro cần đo.
7. Ghi số nguyên theo cụm, điều kiện, seed, ngày và phương án. Với một đơn một chiếc, kiểm tra `yêu cầu = giao + nhận vượt + chặn khi kho còn + từ chối khi kho hết` và `tồn cuối = tồn đầu + nhập − giao`. Xác minh số lượng đầu vào trước khi ghép cặp. Nếu một lô lỗi, chạy lại đúng lô và seed, không bỏ cặp bất lợi.

Quy mô đầy đủ là 24 × 4 × 11 = **1.056 lượt chạy một phương án trên toàn mẫu**, trong đó S2 thêm tối đa 96 lượt so với kế hoạch gốc. Bản rút gọn ba mức trễ cần 3 × 4 × 11 = 132 lượt. Đây là quy mô trước khi trừ các lô đã khớp. Các lượt dùng chung chuỗi đơn không độc lập. Mọi khoảng trễ ở bước này đều là mô phỏng.

## 5. Khóa cách chấm trước khi xem kết quả

**Chỉ số chính** là điểm thiệt hại trên 1.000 chiếc khách muốn mua. Với mỗi điều kiện và seed, cộng số chiếc trước khi chia. Điểm càng thấp càng tốt.

```text
Điểm(P) = 1000 × [r × nhận_vượt(P) + giao(S0) − giao(P)] / tổng_yêu_cầu
Δ(A,B)  = Điểm(A) − Điểm(B)
```

Giữ nguyên dấu của chênh lệch giao. Không cộng thêm số lượt bị chặn vì cùng một chiếc có thể được bán về sau. **r = 3** là giả định chấm điểm cơ sở. **k = 5** là hệ số điều khiển quyết định. Báo riêng số giao, nhận vượt, chặn khi còn hàng, tỷ lệ ngày chia riêng, số lần đổi chế độ và lượt ghi kênh trên đơn. Chỉ ghi chỉ tiêu có thể đo bằng bộ đếm đã kiểm tra. Chấm WAPE trên cùng lịch sử quan sát nếu đánh giá riêng chất lượng dự báo.

| Câu hỏi | So sánh chính đã định trước | Cách hiểu nếu Δ âm |
|---|---|---|
| 1. Có nên dùng thông tin trễ? | G1 − G0 | Biết trễ nền giúp giảm điểm so với giả định 5 phút |
| 2. Học máy đóng góp bao nhiêu? | G1 − M1 | Thay giá trị dự báo trung bình bằng LightGBM giúp giảm điểm, với cùng độ phân tán và quy tắc |
| 3. Chuyển chế độ có hơn dự phòng? | G1 − R1, G1 − R2, G1 − R3 | Kết luận riêng cho từng loại dự phòng |
| 4. Còn cần AI nếu luôn chia riêng và tự chuyển được cả chiếc cuối? | G1 − S2 | Chính sách đề xuất có điểm thấp hơn cách chia đơn giản có tự chuyển trong cùng môi trường |

**Cách trả lời câu 4.** G1 − S2 so sánh hai lựa chọn vận hành. G1 có thể chọn chế độ và chia theo dự báo nhưng không tự chuyển trong ngày. S2 luôn chia riêng và được tự chuyển. Do khác quyền điều chuyển, không quy toàn bộ chênh lệch cho AI. Đối chiếu thêm G1 − M1 và các kết quả K3/K5 ở mục 2.

- Nếu G1 thắng S2 nhưng chưa thắng M1, chỉ kết luận có lợi thế về chính sách. Nếu S2 giao tương đương về mặt thực tiễn, nhận vượt ít hơn và chi phí thao tác chấp nhận được, cân nhắc cách chia đơn giản. Không suy ra tương đương thống kê từ việc kiểm định chưa phân biệt được hai bên.
- **Chỉ khi cần kết luận riêng cho k = 5 với cùng quyền tự chuyển**, đăng ký trước hai nhánh phụ GT và MT. Dùng G1 và M1, cùng bật tính chi phí có chuyển và cùng cơ chế chuyển khi hết phần như S2 trong chế độ chia riêng. So GT − S2 để đánh giá chính sách, GT − MT để tách mô hình. Tái dùng sổ S2 đã khớp. Tối đa thêm 192 lượt cho 24 điều kiện × 4 seed. Phân tích riêng với Holm cho hai phép so sánh, không đưa vào sáu kiểm định chính. Nếu chỉ trình bày kết quả AI-01/02 cũ thì bỏ qua hai nhánh này.
- Báo riêng chênh lệch số giao, nhận vượt, lượt chuyển và lượt ghi trên đơn theo từng mức trễ. Nếu chưa có đơn giá thao tác thực, trình bày chúng cạnh điểm thiệt hại. Không tự gán chi phí hay coi lượt chuyển là lượt gọi API thật.

- **Tương tác.** Tính thêm M1 − M0, G0 − M0 và `(G1 − G0) − (M1 − M0)`. Tương tác âm cho thấy biết trễ có lợi hơn khi dùng LightGBM trong điều kiện khảo sát. Báo G1 − V và G1 so với S0, S1 để giải thích cơ chế. Những so sánh này là bổ sung.
- **Ghép cặp.** Trung bình đều các seed rồi các điều kiện. Theo [cách lấy mẫu của AI-02](../../../ml-forecasting/ai02/b4_bao_cao.py), lấy lại mẫu có hoàn lại theo cụm sản phẩm, cùng cụm cho mọi phương án và điều kiện. Đề xuất 9.999 lượt, seed 20261224. Tính lại tổng và mẫu số trong từng lượt, giữ cụm có ngày bán bằng 0. Bỏ qua và đếm lần mẫu số toàn bộ bằng 0. Xuất khoảng tin cậy riêng 95% theo phân vị và p hai phía từ phân phối chênh lệch đã trừ ước lượng gốc. Dùng [hàm Holm](../forecast/hm_full/model22_significance/inference.py) cho sáu so sánh chính của đợt mới (1 + 1 + 3 + 1), mức 5%.
- **Diễn giải.** Chỉ gọi tốt hơn khi Δ âm, khoảng tin cậy nằm dưới 0 và p đã hiệu chỉnh dưới 0,05. Nếu kết quả ngược thì nói rõ phương án nào tốt hơn. Nếu chưa phân biệt được, không suy ra tương đương. Để tuyên bố thắng cả ba kiểu dự phòng, cả ba so sánh phải đạt. Báo số tuyệt đối trước tỷ lệ phần trăm, đặc biệt khi điểm gốc gần 0.
- **Độ bền.** Chấm lại sổ mới với r = 1, 10, 30 bằng cách thay trọng số trong công thức, giữ quyết định cố định. Với câu hỏi chọn lại k theo r, dẫn [phân tích độ nhạy cũ](../forecast/hm_full/model22_r_k_sensitivity/README.md) đúng phạm vi 224 ngày. Chỉ tối ưu lại nếu có mục tiêu riêng cho quy tắc mới và tập hiệu chỉnh tách biệt. Không chạy lại thí nghiệm 224 ngày để lặp kết luận đã có.
- **Giới hạn suy rộng.** H&M và hai kỳ M5 đã được xem trong nghiên cứu trước. Việc khóa kế hoạch mới chỉ giúp tránh chọn kết quả thuận lợi trong lần chạy này. Tất cả kết quả trên các kỳ này là hồi cứu. Seed mới không biến chúng thành dữ liệu cửa hàng mới.

## 6. Đo độ trễ và kiểm chứng ngoài mô phỏng

| Bước | Việc thực hiện | Bằng chứng cần lưu |
|---|---|---|
| 1. Định nghĩa điểm đo | Gắn cùng mã truy vết cho đơn tại kênh nguồn, giao dịch kho hoàn tất, lệnh đẩy tồn và lần đọc lại đầu tiên xác nhận đúng SKU, số lượng và phiên bản ở đích | `t_source`, `t_commit`, `t_push`, `t_verified`, mã kênh nguồn/đích, SKU ẩn danh, phiên bản, trạng thái, số lần thử |
| 2. Đo hai chiều | Bắt đầu bằng hai kênh thử nghiệm, A → B và B → A. Tách tải bình thường, tải dồn và lỗi chủ động trong môi trường kiểm thử. Dùng cùng đồng hồ quan sát hoặc kiểm tra sai lệch đồng hồ. Ghi chu kỳ đọc lại vì nó tạo thêm thời gian chờ | Phân biệt thời gian đơn về kho, thời gian từ ghi kho tới xác minh ở đích và tổng thời gian. Không gộp kênh giả lập, sandbox và cửa hàng thật |
| 3. Thống kê | Tính P50, P95, P99 theo từng chiều, khung giờ và số mẫu. Đếm riêng lỗi, hết thời gian chờ, sai phiên bản và thiếu mốc. Không thay giá trị thiếu bằng 0 | Mục tiêu thăm dò 200 lần mỗi chiều. Ưu tiên ≥ 1.000 lần mỗi chiều khi diễn giải P99, kèm khoảng bất định. Đây là mức đề xuất, không bảo đảm độ chính xác |
| 4. Phát lại | Dùng dữ liệu các ngày trước để ước lượng trễ tại giờ chốt, đánh giá trên ngày sau. So sánh cố định 300 giây, cách tính của dịch vụ, ước lượng theo cặp kênh và trường hợp biết trước độ trễ làm mốc tham khảo | Tỷ lệ phải dùng mặc định và sai số giữa trễ ước lượng với trễ quan sát. Thử ước lượng hụt 50% và cao gấp đôi |
| 5. Theo dõi độc lập | Khóa cấu hình rồi ghi gợi ý song song trong kỳ mới, đề xuất tối thiểu 28 ngày và kéo dài nếu quá ít sự kiện. Ghi chi phí hủy, phần lãi sau chi phí biến đổi, thời điểm hết hàng và số lần người bán thực hiện gợi ý | Không tự đổi tồn trên kênh thật. Theo dõi song song kiểm tra dự báo và vận hành. Hiệu quả kinh doanh nhân quả cần một thử nghiệm triển khai có đối chứng riêng |

[ChannelSyncProfile](../../../apps/api/db/queries/ai.sql) và [ChannelProfiles](../../../apps/api/internal/modules/ai/channelprofile.go) đã có P50/P95 của lần giao thành công. Ngưỡng tối thiểu hiện tại là 20 mẫu. [Dịch vụ chọn chế độ](../../../apps/api/internal/modules/ai/stock_mode_service.go) cộng trễ nhận đơn đã cấu hình với P95 đẩy tồn lớn nhất có số đo. Không dùng trực tiếp số này thay cho thời gian từ khi khách đặt tới khi kênh khác xác nhận. Nếu đã đo tổng thời gian thì không cộng trễ nhận đơn lần nữa. Nếu bộ đọc xác minh chỉ chạy theo chu kỳ, báo cả thời điểm kiểm tra cuối còn sai và lần đầu đúng.

**Mở rộng M5.** Trước mắt dùng trực tiếp K3/K5 của [AI-01](../../../ml-forecasting/ai01/out/KET_QUA_TEST.md) và các ngưỡng tự chuyển của [AI-02](../../../ml-forecasting/ai02/out/KET_QUA_TEST.md). Tách d_1886–d_1941 và d_1942–d_1969. Chỉ triển khai các cặp mới chưa có sổ phù hợp khi cần kiểm tra khả năng áp dụng sang California, Texas và Wisconsin. Dùng mô hình M5 có sẵn đúng kỳ và ghi rõ cửa hàng là đại diện kênh. Báo riêng từng bang.

## 7. Hồ sơ thực nghiệm và cách đưa vào báo cáo

Đề xuất tách mã chạy mới trong `ml-forecasting/stock-mode-eval/` và tài liệu kết quả trong `docs/ai/stock-mode/evaluation/`. Các đường dẫn này dành cho bước triển khai sau. Tận dụng cách khóa của [AI-02](../../../ml-forecasting/ai02/khoa.py) và lưu mỗi lần chạy vào một thư mục riêng. Giữ nguyên các tệp `out/` và bảng đã dùng trong báo cáo trước.

| Tệp dự kiến | Nội dung tối thiểu |
|---|---|
| `PROTOCOL.md`, `config.json`, `lock.json` | Mã commit, phiên bản môi trường, mã băm đầu vào, ngày cắt, mẫu, seed, điều kiện, chính sách, sáu so sánh chính và quy tắc xử lý dữ liệu thiếu |
| `checks.json`, `replay.md` | Lệnh chạy, nguồn sổ cũ và mã băm từng lô dùng lại, lý do phải chạy mới, kết quả đối chiếu Go/Python, ca 4 chiếc, trễ 300 giây, chuyển chiếc cuối và cân bằng kho |
| `ledger`, `summary.csv` | Sổ chi tiết lưu ngoài Git. Ghi tập dữ liệu, cụm, ngày, điều kiện, seed, phương án, yêu cầu, giao, nhận vượt, chặn, điểm, số lần chuyển, số chiếc chuyển và lượt ghi. Lưu mã băm sổ và cách tạo lại |
| `paired.csv`, `results.md` | So sánh, Δ, khoảng tin cậy 95%, p gốc, p Holm, mức r, k, cỡ mẫu, nhận xét và ngoại lệ |
| `latency.csv` | Chỉ lưu số tổng hợp đã loại thông tin cá nhân theo môi trường và chiều truyền, số mẫu, tỷ lệ lỗi, P50/P95/P99 và cách xác minh |

**Bảng và hình nên ưu tiên.** Chương 3 mô tả hai loại trễ và cơ chế chuyển chiếc cuối. Chương 5 tách bảng kết quả đã có (K3/K5, AI-02) và bảng sáu chênh lệch mới. Thêm đồ thị điểm theo độ trễ và số giao so với nhận vượt. Ghi rõ k, r và quyền điều chuyển của từng cấu hình. Chương 6 trả lời riêng bốn câu, gồm trường hợp cách chia đơn giản phù hợp. Đặt chi tiết theo từng seed và tham số trong tài liệu kèm theo.

**Giới hạn của tuyên bố khoa học.** [Kraska và cộng sự](https://cs.brown.edu/people/tkraska/pub/vldb09-consistency_rationing.pdf) đã dùng thống kê cập nhật trong khoảng chờ để điều chỉnh mức nhất quán. [Goedhart và cộng sự](https://edepot.wur.nl/561076) nghiên cứu phân bổ đầu ngày. [Ma và cộng sự](https://www.mdpi.com/0718-1876/20/2/72) xét chi phí hủy đơn. [Đơn sáng chế CH720880A2](https://patents.google.com/patent/CH720880A2/en) mô tả cách giữ hàng dự phòng. Đóng góp cần kiểm tra của OctoFlow là xác định điều kiện mà dự báo và thông tin độ trễ giúp chọn cách công bố tồn theo SKU. Tránh khẳng định đầu tiên trên thế giới hay tối ưu cho mọi cửa hàng.

### Danh sách kiểm tra cuối

- [x] Truy nguồn K3/K5 của AI-01, so sánh ngưỡng chuyển AI-02 và đối chiếu số đếm 734 ngày.
- [x] Đánh dấu từng lô dùng lại hoặc chạy mới. Phân biệt 56 ngày, 224 ngày và toàn bộ 734 ngày.
- [x] Kiểm tra chia hạn mức, chuyển chiếc cuối ở S2, số dư và các cặp phải trùng ở 300 giây. Ghi mọi trường hợp bất lợi hoặc không khác biệt.
- [x] Khóa quy mô và giả thuyết trước khi xem điểm. Không điều chỉnh k theo tập đánh giá.
- [x] Trả lời bốn câu hỏi với sáu chênh lệch chính, mẫu số, khoảng bất định và phạm vi áp dụng. Với câu 4, phân biệt lợi ích của chính sách và đóng góp riêng của mô hình.
- [x] Tách kết quả quan sát, kết quả mô phỏng và lợi ích kinh doanh chưa kiểm chứng. Đối chiếu bảng số liệu, kiểm thử Go/Python và chạy hai ngày ở cấp dịch vụ.
- [ ] Đo đầu cuối nhiều ngày tại cửa hàng và theo dõi gợi ý độc lập. Kiểm tra phiên bản triển khai thực tế trước khi đổi mặc định.
