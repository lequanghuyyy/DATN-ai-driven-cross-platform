# Kế hoạch kiểm chứng quyết định dùng chung hay chia riêng tồn kho

**OctoFlow · Bản đề xuất ngày 24/12/2026 · Mốc mã nguồn `d103556f`**

Mục tiêu là đo riêng giá trị của thông tin độ trễ, của dự báo học máy và của việc chuyển chế độ tồn so với giữ hàng dự phòng. Kết quả cần chỉ ra khi nào người bán nên dùng cách đơn giản hơn. Một kết quả không có lợi cho AI vẫn trả lời được câu hỏi nghiên cứu.

**Trạng thái.** Đã kiểm tra đầu vào H&M, đối chiếu mã nguồn và tính lại một số mốc từ sổ kết quả cũ. Các thí nghiệm mới, thay đổi thuật toán và đo trên kênh bán phía dưới đều là việc dự kiến. Chưa thay đổi bản chạy, báo cáo hay các thí nghiệm đã khóa.

## 1. Việc cần làm trước khi nộp

Theo [lịch nộp của nhóm](../../bao-cao/HUONG_DAN_NOP_DATN.md), hạn bản mềm là hết 27/12 và bản cứng là 11 giờ ngày 29/12. Đề xuất chốt nội dung ngày 26/12 để có thời gian soát bản nộp. Lịch này là ước tính cho hai người. A phụ trách thuật toán và đo hệ thống, B phụ trách dữ liệu và thống kê. Hai người kiểm tra chéo kết quả.

| Thời gian dự kiến | Người A | Người B | Điều kiện hoàn thành |
|---|---|---|---|
| 24/12, buổi chiều, 2–3 giờ | Viết ca kiểm tra 4 chiếc ở mục 3, lưu kết quả của bản hiện tại | Chốt danh sách SKU, xác minh mô hình và bảng mốc bên dưới | Lặp lại được ca đảo quyết định. Khớp 8.505 mã và 831.737 chiếc trong kỳ đánh giá |
| 24/12, cuối ngày, 2–3 giờ | Tạo bản thử dùng cùng hạn mức khi xét và thực hiện. Giữ bản cũ để so sánh | Lập bảng cấu hình mục 4, cố định cách chấm điểm, tạo dữ liệu kiểm thử nhỏ | Khớp kết quả trên các ca biên. Lưu mã nguồn, cấu hình và mã băm trước khi chấm |
| 25/12, buổi sáng, 3–4 giờ | Nối các cách chia và giữ dự phòng vào cùng bộ mô phỏng | Dùng dữ liệu trước kỳ đánh giá để kiểm tra, đo thời gian và bộ nhớ | Chạy thử đủ 10 phương án trên 128 cụm, 2 mức trễ, 1 seed. Không vi phạm cân bằng kho |
| 25/12, buổi chiều và đêm | Chạy theo lô, lưu từng lô để tiếp tục nếu máy dừng | Kiểm tra đủ cặp, số đơn, lịch nhập và không dùng dữ liệu tương lai | Có đầy đủ ô đã chọn theo quy tắc thời gian bên dưới, hoặc nhật ký nêu rõ lỗi |
| 26/12, buổi sáng, 3–4 giờ | Kiểm tra lại các trường hợp đổi quyết định và tác động tới đơn giao | Tính chênh lệch ghép cặp, khoảng tin cậy và biểu đồ | Hai người tính độc lập một ô từ số đếm gốc và ra cùng kết quả |
| 26/12, buổi chiều, 2–3 giờ | Đối chiếu cấu hình thử với phiên bản demo | Chốt bảng bằng chứng, giới hạn và câu trả lời phản biện | Mỗi nhận định truy được tới dữ liệu và cấu hình. Chỉ cập nhật hồ sơ nếu còn trong thời gian được phép |
| Sau mốc chốt, 5–10 ngày làm việc và thời gian thu thập dữ liệu | Đo độ trễ hai chiều, thử độ bền khi kênh lỗi | Mở rộng M5, kiểm định theo thời gian và theo chi phí thực | Tách báo cáo bổ sung ra khỏi bản đã nộp. Xác nhận độc lập cần một kỳ dữ liệu chưa dùng |

**Nếu thiếu thời gian.** Dùng thời gian thực đo của lần chạy thử để ước lượng toàn bộ, gồm cả tính dự báo và lưu kết quả. Chọn quy mô trước khi xem điểm. Ưu tiên đủ phương án và cặp so sánh. Nếu không kịp chạy đủ 24 điều kiện, dùng tồn vừa, đơn rải đều, ba mức trễ 30/300/3.600 giây và bốn seed. Nếu vẫn quá tải, lấy cố định 1.000 cụm theo thứ tự SHA-256 của chuỗi `octoflow-v1-<mã cụm>`, giữ mọi SKU trong cụm. Gọi đây là thử nghiệm thăm dò. Nếu kiểm tra tính đúng chưa đạt, chỉ đưa bằng chứng cũ và hạn chế vào phần phản biện.

**Điểm dừng khi phân tích.** Nếu G1 chưa có lợi thế rõ trước M1, giữ phương án thống kê trong phần khuyến nghị. Nếu G1 không thắng dự phòng động, chỉ nêu những điều kiện mà chuyển chế độ có lợi. Nếu chênh lệch thực tế quá nhỏ so với số lượt cập nhật phát sinh, ưu tiên cách dễ vận hành. Không chọn lại ngưỡng sau khi thấy điểm để làm kết quả đẹp hơn.

## 2. Bằng chứng có thể tận dụng ngay

| Câu hỏi | Đã biết | Cần bổ sung |
|---|---|---|
| Biết độ trễ giúp được bao nhiêu? | [AI-01](../../../ml-forecasting/ai01/out/KET_QUA_TEST.md) đã chạy 24 điều kiện. Trên mẫu H&M, khi trễ từ 30 giây lên 60 phút, điểm của luôn chung tăng từ 0,036 lên 2,554 và của quy tắc chi phí từ 0,022 lên 0,403. Thí nghiệm này có tự chuyển trong ngày | Giữ nguyên mô phỏng và quy tắc, chỉ thay thông tin trễ mà quy tắc được phép biết. So sánh hai quy tắc khác nhau như K6 chưa tách được tác động này |
| Học máy cải thiện điều gì? | [H&M đầy đủ](../forecast/hm_full/final/README.md) cho WAPE 60,77% với LightGBM và 79,57% với Mean7. Với chi phí cơ sở, điểm thiệt hại chênh +271, khoảng tin cậy 95% từ −321 đến +828 | So sánh cùng hệ số, cùng độ phân tán và cách chia trên phiên bản mới. Tách riêng độ chính xác dự báo và hiệu quả vận hành |
| Chuyển chế độ có hơn giữ dự phòng? | [EX03](../buffer/RESULTS.md) đã thử dự phòng cố định, theo tỷ lệ và động. [EX-ALLOC-3](../allocation/RESULTS_3.md) đã thử dự phòng chung và riêng từng kênh | Đưa các đối chứng này vào cùng chuỗi đơn với thuật toán chọn chế độ. Không lấy chênh lệch giữa hai báo cáo khác cơ chế kho |
| Chia riêng thế nào? | [AI-02](../../../ml-forecasting/ai02/out/KET_QUA_TEST.md) cho thấy cần xem xét chia lại đầu ngày. Có cả cấu hình tự chuyển giữa ngày | Dùng cách chia đầu ngày của sản phẩm. Tách riêng tự chuyển trong ngày nếu khảo sát thêm |

### Đối chiếu số liệu trước khi chạy

- [Dữ liệu H&M](../../../datasets/README.md) trên máy có `apps/ai/results/hm_all/{q.npy,channel1.npy,channel2.npy,meta.npz}`. Ba ma trận 105.542 × 734, tổng 31.788.324 chiếc. Đã kiểm tra tổng hai kênh bằng ma trận tổng ở mọi ô. Có thể đọc bằng NumPy mà không phải dựng lại dữ liệu Parquet.
- Áp dụng đúng [bộ lọc AI-01](../../../ml-forecasting/ai01/a1_du_lieu.py) trên 56 ngày trước 01/07/2020, trung bình ≥ 0,2 chiếc/ngày và mỗi kênh ≥ 3 chiếc. Đã khớp **8.505 mã, 4.637 cụm**. Từ 29/07 đến 22/09/2020 có **831.737 chiếc** gồm 320.214 và 511.523 ở hai kênh. Giữ cả 274 mã không bán trong kỳ. Không lọc lại theo kết quả tương lai.
- [Mô hình bàn giao](../forecast/hm_full/final/HANDOFF.md) và [tệp trong ứng dụng](../../../apps/ai/models/sku24h_lgbm_hm.txt) có cùng SHA-256 `730fc26c9c1357ed34653c1a870802236ccae3e551b0830ac37f9b4507c23e10`. Đây là đợt cuối, 240 cây, 22 đặc trưng, huấn luyện đến 30/06, hiệu chỉnh 01–28/07. Dùng cho 56 ngày tiếp theo. WAPE 60,77% là kết quả gộp bốn đợt, không gán cho riêng tệp này.
- Từ [sổ 224 ngày cũ](../forecast/hm_full/model22_k_search/daily_eligible.csv), đã cộng lại `3 × oversold + gap_to_shared` từ 12/02/2020. Mean7 với k = 30 đạt 3.139, LightGBM với k = 5 đạt 3.410. Cùng k = 10 lần lượt là 3.437 và 3.376, [chênh lệch chưa rõ](../forecast/hm_full/model22_k_search/PHAN_BIEN_MEAN7_LIGHTGBM.md). Dùng để kiểm tra cách đọc sổ. Bộ mô phỏng mới có phạm vi và cách chia khác nên không lấy các số này làm đích phải khớp.
- Chưa có M5 tại `ml-forecasting/data/m5/m5.zip` và thiếu các tệp trung gian AI-01/02 trong thư mục hiện hành. Chạy H&M trước. Khi mở rộng, theo [hướng dẫn dữ liệu](../../../datasets/README.md) và kiểm tra mã băm.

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

## 4. Thiết kế một thí nghiệm chung cho ba câu hỏi

### 4.1. Mười phương án

**Hai đầu vào được thay đổi độc lập.** M là trung bình 7 ngày làm trơn, G là LightGBM của đợt cuối. Cả hai dùng NB2 với cùng α của bản bàn giao để chỉ thay kỳ vọng. Mô hình M này là đối chứng mới, khác Mean7 + Poisson ở bảng 224 ngày. Hậu tố 0 dùng trễ giả định cố định 300 giây. Hậu tố 1 dùng mức trễ nền đã biết của kịch bản. Cả hai đều chịu độ trễ thật của cùng thế giới mô phỏng.

| Mã | Cách công bố tồn | Mục đích |
|---|---|---|
| S0 | Mọi kênh công bố toàn bộ tồn khả dụng | Mốc tính số giao và rủi ro bán vượt |
| S1 | Luôn chia riêng, chia lại mỗi sáng bằng cùng dự báo và cách chia của G1 | Đo chi phí của việc luôn tách kênh |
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

### 4.2. Cách dựng chuỗi đơn công bằng

1. Dùng [AI-01](../../../ml-forecasting/ai01/a3_mo_phong.py) để định nghĩa 3 mức tồn × 2 kiểu đơn × 4 tình trạng đồng bộ. Tái sử dụng [bộ mô phỏng AI-02](../../../ml-forecasting/ai02/may_ai02.py) cho thời điểm bán, trừ tại nguồn và truyền sang kênh khác. Tách hàm sinh sự kiện khỏi hàm ra quyết định. Không sửa các tệp từng dùng để khóa kết quả cũ.
2. Ba mức tồn theo [giao thức AI-01](../../../ml-forecasting/ai01/PROTOCOL.md) tương ứng 0,6–1,1, 1,0–1,6 và 1,6–2,4 lần lượng bán ước tính trong 14 ngày. Đơn rải đều hoặc 60% dồn vào một giờ. Dùng seed 11–14 để đối chiếu với thiết kế cũ. Cố định thứ tự đơn, kênh, tồn đầu, thời điểm nhập và sự cố cho mọi phương án bằng cùng mã SKU, điều kiện và seed.
3. Sinh trước lượng nhập bổ sung để mọi nhánh nhận cùng số chiếc. Chẳng hạn, cứ 14 ngày lấy phần thiếu của **một sổ tham chiếu luôn chung** tới mức mục tiêu đã định, rồi cấp cùng lượng này cho tất cả. Tránh nhập bù độc lập đến cùng mức đích nếu nó khiến nhánh bán nhiều được cấp nhiều hơn. Ghi rõ thay đổi này so với AI-02.
4. Mỗi nhánh có sổ kho, lịch sử số giao và trạng thái riêng. Khởi tạo từ 28 ngày trước kỳ so sánh, sau đó chỉ lấy thông tin đến hết hôm trước. Chuỗi yêu cầu gốc dùng để chấm và sinh môi trường. Không tiếp tục cấp cho mô hình số bán mà nhánh của nó đã bỏ lỡ. Không tự chuyển trong ngày. Giả định duyệt ngay đầu kỳ nếu đủ điều kiện. Báo riêng giới hạn của giả định này.
5. **Tách trễ của môi trường và trễ đầu vào.** Trong [`sim_one`](../../../ml-forecasting/ai02/may_ai02.py), tách thời gian nhận đơn và đẩy tồn khỏi giá trị truyền cho `decide`. Thí nghiệm chính có trễ nền 30, 300, 3.600 giây hoặc 30 giây kèm sự cố như AI-01. M1/G1 chỉ biết trễ nền, không biết trước kênh nào sẽ lỗi. Giữ cùng cách xử lý sự cố trong bốn nhánh. Nếu cần phản ứng sau khi phát hiện, chạy thành thí nghiệm phụ.
6. **Kiểm tra âm tính.** Tại 300 giây và không có sự cố, G0 và G1 phải khớp từng quyết định và bộ đếm. M0 và M1 cũng phải khớp. Ở 0 giây, thử riêng S0 với cập nhật tức thì, không để bán vượt. Đặt trễ môi trường về 0 trong mọi nhánh sẽ xóa chính rủi ro cần đo.
7. Ghi số nguyên theo cụm, điều kiện, seed, ngày và phương án. Với một đơn một chiếc, kiểm tra `yêu cầu = giao + nhận vượt + chặn khi kho còn + từ chối khi kho hết` và `tồn cuối = tồn đầu + nhập − giao`. Xác minh số lượng đầu vào trước khi ghép cặp. Nếu một lô lỗi, chạy lại đúng lô và seed, không bỏ cặp bất lợi.

Quy mô đầy đủ là 24 × 4 × 10 = **960 lượt chạy một phương án trên toàn mẫu**. Không coi 960 lượt là 960 quan sát độc lập. Mọi khoảng trễ ở bước này đều là mô phỏng.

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

- **Tương tác.** Tính thêm M1 − M0, G0 − M0 và `(G1 − G0) − (M1 − M0)`. Tương tác âm cho thấy biết trễ có lợi hơn khi dùng LightGBM trong điều kiện khảo sát. Báo G1 − V và G1 so với S0, S1 để giải thích cơ chế. Những so sánh này là bổ sung.
- **Ghép cặp.** Trung bình đều các seed rồi các điều kiện. Theo [cách lấy mẫu của AI-02](../../../ml-forecasting/ai02/b4_bao_cao.py), lấy lại mẫu có hoàn lại theo cụm sản phẩm, cùng cụm cho mọi phương án và điều kiện. Đề xuất 9.999 lượt, seed 20261224. Tính lại tổng và mẫu số trong từng lượt, giữ cụm có ngày bán bằng 0. Bỏ qua và đếm lần mẫu số toàn bộ bằng 0. Xuất khoảng tin cậy riêng 95% theo phân vị và p hai phía từ phân phối chênh lệch đã trừ ước lượng gốc. Dùng [hàm Holm](../forecast/hm_full/model22_significance/inference.py) cho năm so sánh chính, mức 5%.
- **Diễn giải.** Chỉ gọi tốt hơn khi Δ âm, khoảng tin cậy nằm dưới 0 và p đã hiệu chỉnh dưới 0,05. Nếu kết quả ngược thì nói rõ phương án nào tốt hơn. Nếu chưa phân biệt được, không suy ra tương đương. Để tuyên bố thắng cả ba kiểu dự phòng, cả ba so sánh phải đạt. Báo số tuyệt đối trước tỷ lệ phần trăm, đặc biệt khi điểm gốc gần 0.
- **Độ bền.** Chấm lại cùng quyết định ở r = 1, 10, 30. Tách khỏi phân tích chọn lại k cho từng r trên tập hiệu chỉnh với cùng lưới và ngân sách cho mỗi mô hình. [Kết quả độ nhạy cũ](../forecast/hm_full/model22_r_k_sensitivity/README.md) cho thấy hai câu hỏi này có thể cho kết luận trái chiều. Khi chạy chuỗi dài 224 ngày, bổ sung lấy mẫu theo khối 14 ngày và kiểm tra 7/28 ngày.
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

**Mở rộng M5.** Tái dùng [AI-01](../../../ml-forecasting/ai01/README.md) và [AI-02](../../../ml-forecasting/ai02/README.md) với California, Texas, Wisconsin. Ghi đúng cửa hàng là đại diện kênh. Đánh giá riêng d_1886–d_1941 và d_1942–d_1969. Dùng mô hình huấn luyện trên M5 trước kỳ đánh giá, không gán kết quả của mô hình H&M cho M5. Giữ cùng cách chấm và các cặp chính. Báo từng bang, kể cả trường hợp kết quả đảo chiều.

## 7. Hồ sơ thực nghiệm và cách đưa vào báo cáo

Đề xuất tách mã chạy mới trong `ml-forecasting/stock-mode-eval/` và tài liệu kết quả trong `docs/ai/stock-mode/evaluation/`. Các đường dẫn này dành cho bước triển khai sau. Tận dụng cách khóa của [AI-02](../../../ml-forecasting/ai02/khoa.py) và lưu mỗi lần chạy vào một thư mục riêng. Giữ nguyên các tệp `out/` và bảng đã dùng trong báo cáo trước.

| Tệp dự kiến | Nội dung tối thiểu |
|---|---|
| `PROTOCOL.md`, `config.json`, `lock.json` | Mã commit, phiên bản môi trường, mã băm đầu vào, ngày cắt, mẫu, seed, điều kiện, chính sách, năm so sánh chính và quy tắc xử lý dữ liệu thiếu |
| `checks.json`, `replay.md` | Lệnh chạy từ thư mục gốc, kết quả kiểm tra dữ liệu và Go/Python, ca 4 chiếc, trường hợp trễ 300 giây, sai lệch số dư và các lần chạy bị loại kèm lý do |
| `ledger`, `summary.csv` | Sổ chi tiết lưu ngoài Git. Mỗi hàng tổng hợp có tập dữ liệu, điều kiện, seed, phương án, số yêu cầu, số giao, số nhận vượt, số chặn, điểm và lượt ghi. Lưu mã băm sổ và cách tạo lại |
| `paired.csv`, `results.md` | So sánh, Δ, khoảng tin cậy 95%, p gốc, p Holm, mức r, k, cỡ mẫu, nhận xét và ngoại lệ |
| `latency.csv` | Chỉ lưu số tổng hợp đã loại thông tin cá nhân theo môi trường và chiều truyền, số mẫu, tỷ lệ lỗi, P50/P95/P99 và cách xác minh |

**Bảng và hình nên ưu tiên.** Chương 3 mô tả hai loại trễ và công thức. Chương 5 thêm một bảng năm chênh lệch chính, một đồ thị điểm theo độ trễ và một biểu đồ số giao so với số nhận vượt. Tách ký hiệu cấu hình có tự chuyển trong AI-01/02 khỏi cấu hình không tự chuyển ở nghiên cứu mới. Chương 6 ghi rõ điều kiện nào có lợi, chưa rõ hoặc bất lợi. Đặt chi tiết theo từng seed và tham số trong tài liệu kèm theo để tránh kéo dài bản rút gọn.

**Giới hạn của tuyên bố khoa học.** [Kraska và cộng sự](https://cs.brown.edu/people/tkraska/pub/vldb09-consistency_rationing.pdf) đã dùng thống kê cập nhật trong khoảng chờ để điều chỉnh mức nhất quán. [Goedhart và cộng sự](https://edepot.wur.nl/561076) nghiên cứu phân bổ đầu ngày. [Ma và cộng sự](https://www.mdpi.com/0718-1876/20/2/72) xét chi phí hủy đơn. [Đơn sáng chế CH720880A2](https://patents.google.com/patent/CH720880A2/en) mô tả cách giữ hàng dự phòng. Đóng góp cần kiểm tra của OctoFlow là xác định điều kiện mà dự báo và thông tin độ trễ giúp chọn cách công bố tồn theo SKU. Tránh khẳng định đầu tiên trên thế giới hay tối ưu cho mọi cửa hàng.

### Danh sách kiểm tra cuối

- [ ] Khớp dữ liệu đầu vào và lưu phiên bản mô hình. Phân biệt 56 ngày, 224 ngày và toàn bộ 734 ngày.
- [ ] Kiểm tra chia hạn mức, số dư và hai nhánh phải trùng ở 300 giây. Ghi trường hợp bất lợi hoặc không khác biệt.
- [ ] Khóa quy mô và giả thuyết trước khi xem điểm. Không điều chỉnh k theo tập đánh giá.
- [ ] Trả lời từng câu hỏi bằng một chênh lệch có mẫu số, khoảng bất định và phạm vi áp dụng.
- [ ] Tách kết quả quan sát, kết quả mô phỏng và lợi ích kinh doanh chưa kiểm chứng. Đối chiếu lại giữa báo cáo, bảng số liệu và phiên bản demo.
