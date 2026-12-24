# Khi nào nên dùng chung hoặc chia riêng tồn kho?

**Kết quả hồi cứu H&M · 24/12/2026 · OctoFlow**

Điều đáng ưu tiên là biết hàng trên kênh kia cập nhật chậm đến đâu và có thể điều chuyển khi một kênh hết phần hay không. **LightGBM có thêm lợi ích nhỏ** khi giữ cùng quy tắc. Nếu đồng bộ mất một giờ hoặc hủy đơn rất tốn kém, luôn chia riêng và tự chuyển là đối chứng đáng cân nhắc.

## Bốn câu trả lời

1. **Thông tin trễ** giảm trung bình 0,280 điểm trên 1.000 chiếc yêu cầu so với giả định cố định 5 phút. Gần như toàn bộ lợi ích đến từ kịch bản trễ một giờ. Khi nền là 30 giây nhưng có sự cố bất ngờ, dùng trễ nền lại kém hơn giả định 5 phút.
2. **LightGBM** giảm thêm 0,018 điểm so với trung bình 7 ngày làm trơn cùng NB2. Đây là tác động nhỏ so với thông tin trễ. Với quyền tự chuyển như nhau, chênh lệch còn khoảng 0,008 điểm.
3. **Chọn chế độ theo SKU** có điểm trung bình thấp hơn cả ba phương án dự phòng. Lợi thế so với dự phòng theo từng kênh nhỏ nhất. Ở trễ 30 giây không có sự cố, hai cách dự phòng động hầu như không làm gì và điểm gần bằng dùng chung.
4. **Tự chuyển có thể đủ trong một số điều kiện.** Luôn chia riêng và tự chuyển không nhận vượt chiếc nào trong mô phỏng. Phương án chính tốt hơn trung bình ở r = 3 nhưng thua khi trễ một giờ. Ở r = 10 hoặc 30, cách chia đơn giản còn có điểm trung bình thấp hơn cả phương án AI cũng được tự chuyển.

## Thiết kế và thước đo

Dùng lại mô hình 240 cây cùng dữ liệu hai kênh H&M. Giai đoạn 29/07–22/09/2020 có **831.737 chiếc yêu cầu**, 8.505 SKU thuộc 4.637 cụm sản phẩm. Mỗi chuỗi được phát lại trong 24 điều kiện và 4 seed. Tổng 79.846.752 lượt yêu cầu mô phỏng trên mỗi phương án là 96 lần sử dụng cùng dữ liệu. Cỡ mẫu suy luận là 4.637 cụm. Giữ 274 mã không phát sinh đơn trong kỳ.

Mỗi phương án có lịch sử giao riêng, cùng chuỗi yêu cầu, tồn đầu và lượng nhập. Mỗi lượt mua một chiếc. G1 là LightGBM biết trễ nền, chọn chung hoặc riêng mỗi sáng, tính chi phí bằng đúng hạn mức sẽ cấp, không tự chuyển trong ngày. M1 chỉ thay kỳ vọng dự báo bằng trung bình 7 ngày. G0 chỉ thay trễ đầu vào bằng 300 giây. GT và MT cho phép tự chuyển khi đang chia riêng. S2 luôn chia theo tỷ trọng bán có trọng số 28 ngày và tự chuyển kể cả chiếc cuối.

**Điểm càng thấp càng tốt.** Điểm bằng 1.000 × (r × số nhận vượt + số giao của S0 − số giao của phương án) / tổng yêu cầu. S0 luôn dùng chung. Đặt r = 3 để chấm và giữ k = 5 trong quyết định. Một điểm tương ứng một đơn vị thiệt hại quy đổi trên 1.000 chiếc yêu cầu. Không quy thành doanh thu, tiền lãi hay tỷ lệ hủy thực tế.

## Sáu so sánh chính

Chênh lệch tính bằng điểm G1 trừ điểm đối chứng. G1 đạt **0,29468**. Trung bình đều các điều kiện và seed. Dùng chung 9.999 mẫu bootstrap theo cụm, khoảng tin cậy riêng 95% và hiệu chỉnh Holm cho sáu kiểm định hai phía.

| Câu | Đối chứng | Điểm đối chứng | Chênh lệch | Khoảng 95% | p Holm |
|---|---|---:|---:|---:|---:|
| 1 | G0 · trễ cố định 300 giây | 0,57422 | −0,27955 | −0,30493 đến −0,25547 | 0,0006 |
| 2 | M1 · trung bình 7 ngày | 0,31230 | −0,01762 | −0,02457 đến −0,01115 | 0,0006 |
| 3 | R1 · giữ 1 chiếc | 5,23418 | −4,93950 | −5,26080 đến −4,64915 | 0,0006 |
| 3 | R2 · dự phòng động toàn kho | 0,77465 | −0,47997 | −0,50140 đến −0,45886 | 0,0006 |
| 3 | R3 · dự phòng động theo kênh | 0,50738 | −0,21271 | −0,24108 đến −0,18453 | 0,0006 |
| 4 | S2 · luôn chia và tự chuyển | 0,50814 | −0,21346 | −0,25782 đến −0,17159 | 0,0006 |

Các p gốc cùng chạm mức nhỏ nhất 0,0001 của phép lấy mẫu. Khoảng tin cậy phản ánh khác biệt giữa cụm trong cùng kỳ. Chúng không bao quát bất định về cửa hàng, chi phí, thiết kế mô phỏng hay mùa khác.

## Các trường hợp kết luận thay đổi

![Điểm của bốn phương án theo trễ](delay.svg)

| Môi trường | G0 | M1 | G1 | S2 | GT | G1 − S2 và khoảng 95% |
|---|---:|---:|---:|---:|---:|---:|
| 30 giây | 0,0340 | 0,0363 | 0,0359 | 0,4349 | 0,0311 | −0,3991 [−0,4437 đến −0,3577] |
| 5 phút | 0,2718 | 0,2849 | 0,2718 | 0,4870 | 0,1981 | −0,2152 [−0,2659 đến −0,1682] |
| 1 giờ | 1,8949 | 0,8118 | 0,7549 | 0,6710 | 0,6489 | +0,0840 [+0,0258 đến +0,1416] |
| 30 giây kèm sự cố | 0,0962 | 0,1162 | 0,1161 | 0,4396 | 0,1017 | −0,3235 [−0,3715 đến −0,2794] |

Đây là phân tích thăm dò từng mức trễ. Ở một giờ, GT − S2 là −0,0220, khoảng từ −0,0756 đến +0,0315. Chưa phân biệt được hai phương án có cùng quyền tự chuyển trong nhóm này. Ở 30 giây có sự cố, G1 − G0 là +0,0199 [+0,0127 đến +0,0271]. G1 không biết trước ngày nào sẽ lỗi. Ở 300 giây, hai cặp G0/G1 và M0/M1 trùng từng quyết định, trạng thái và bộ đếm trên 11.430.720 lượt SKU-ngày.

**Kiểm tra đóng góp riêng.** Với cùng quyền tự chuyển, GT đạt 0,24496 và MT đạt 0,25301. GT − S2 là −0,26318 [−0,30603 đến −0,22302], p Holm 0,0002. GT − MT là −0,00805 [−0,01319 đến −0,00320], p Holm 0,0015. Hai phép này có hiệu chỉnh riêng. G1 − S2 đo toàn bộ chính sách với quyền khác nhau. Không nên gán toàn bộ khác biệt cho mô hình.

**Tương tác dự báo và trễ.** M1 − M0 là −0,29287, G0 − M0 là −0,03095. Tương tác (G1 − G0) − (M1 − M0) bằng +0,01333 [+0,00272 đến +0,02429]. Trên lưới này, biết trễ giúp trung bình 7 ngày nhiều hơn một chút. Chưa có cơ sở nói LightGBM khuếch đại tác dụng của thông tin trễ.

## Đánh đổi khi vận hành

![Số giao hụt so với luôn chung và số nhận vượt](tradeoff.svg)

| Phương án | Giao | Nhận vượt | Chặn khi còn | Lượt chuyển | Lượt ghi trong ngày / yêu cầu |
|---|---:|---:|---:|---:|---:|
| S0 luôn chung | 67.296.632 | 20.369 | 0 | 0 | 0,84282 |
| S1 luôn riêng theo dự báo | 67.223.504 | 0 | 1.384.540 | 0 | 0 |
| S2 luôn riêng và tự chuyển | 67.256.059 | 0 | 401.856 | 1.011.622 | 0,02547 |
| G0 | 67.296.208 | 15.142 | 98.216 | 0 | 0,77843 |
| M1 | 67.295.075 | 7.793 | 121.140 | 0 | 0,77024 |
| G1 | 67.295.150 | 7.349 | 138.058 | 0 | 0,76896 |
| GT | 67.295.478 | 6.135 | 92.169 | 64.153 | 0,72022 |
| MT | 67.295.456 | 6.342 | 86.751 | 61.506 | 0,72590 |

G1 giao thêm 39.091 chiếc so với S2 nhưng nhận vượt thêm 7.349 trên 96 lượt phát lại. Nếu chỉ thay r và giữ quyết định, hai điểm bằng nhau quanh **r = 5,32**. Khi r lớn hơn, S2 có lợi hơn theo chỉ số này. Đây là tỷ số thực nghiệm, chưa tính phí thao tác. Các lượt ghi là cập nhật chéo và chuyển trong ngày, loại trừ công bố đầu kỳ, đọc lại và chi phí vận hành. Không đồng nhất chúng với số lần gọi API. S2 đã chuyển 1.211.332 chiếc, có 87.836 yêu cầu bị chặn trong thời gian đang chuyển. Không cộng số chặn vào điểm vì chiếc đó còn có thể bán về sau.

| r | G1 | GT | S2 | G1 − S2 |
|---:|---:|---:|---:|---:|
| 1 | 0,1106 | 0,0913 | 0,5081 | −0,3975 |
| 3 | 0,2947 | 0,2450 | 0,5081 | −0,2135 |
| 10 | 0,9389 | 0,7828 | 0,5081 | +0,4308 |
| 30 | 2,7797 | 2,3195 | 0,5081 | +2,2716 |

## Điều chỉnh sản phẩm và kiểm tra độ bền

- **Đúng hạn mức khi tính điểm.** Trên 39.694.753 trạng thái G1 đủ lịch sử và còn hàng, thay cách tính làm đảo 14.622 quyết định (0,03684%). Hai quỹ đạo độc lập cho G1 − V bằng −0,01199 [−0,01430 đến −0,00978]. G1 nhận vượt ít hơn 339 chiếc và giao ít hơn 60. G1 chia vào 2,78% lượt SKU-ngày, thay đổi chế độ 69.242 lần. Giữ mặc định cũ, chỉ bật tùy chọn trong thử nghiệm có theo dõi.
- **Dự phòng.** R2 và R3 không giữ chiếc nào trên cả hai kênh lần lượt ở 96,01% và 96,88% lượt SKU-ngày có tồn. Ở 30 giây hai phương án trùng S0. Dùng 1 chiếc/đơn thay 1,1 cho điểm 0,6304 và 0,5578. Dùng dự báo LightGBM cho hai dự phòng đạt 0,6032 và 0,4849. Giữ 5% làm tròn lên đạt 5,2157.
- **Ước lượng sai trễ.** Chỉ chạy thêm hai quỹ đạo G1, giữ nguyên môi trường. Báo trễ bằng một nửa cho điểm 0,36812. Báo cao gấp đôi cho 0,23838, giảm 0,05630 [−0,06230 đến −0,05070] so với biết trễ nền. Trường hợp thứ hai nhận vượt ít hơn 1.778 nhưng giao ít hơn 839. Đây là dấu hiệu quy tắc còn cần hiệu chỉnh. Không dùng các con số này để chọn hệ số cho chính kỳ đã xem.

## Phạm vi kết luận

Đây là bằng chứng hồi cứu trên số bán H&M được coi như nhu cầu. Không quan sát được khách rời đi khi hết hàng. Giờ mua, tồn kho, lịch nhập, sự cố và độ trễ được mô phỏng. Giả định duyệt ngay đầu ngày và mọi cập nhật xong trước ngày sau. Kênh H&M không đại diện hoàn toàn cho hai sàn của một cửa hàng Việt Nam. Không suy ra lợi nhuận thực, tính tối ưu hay khả năng áp dụng cho mọi cửa hàng.

Kết quả cũ [AI-01, AI-02 và các kỳ 224/734 ngày](../KE_HOACH_KIEM_CHUNG.md#2-bằng-chứng-có-thể-tận-dụng-ngay) được dùng riêng để đối chiếu. Đặc biệt, K3 H&M ở k = 40 cho chênh lệch −0,499 khi cùng quyền chuyển, K5 chỉ −0,009. Kết quả mới cùng hướng về quy mô đóng góp riêng của mô hình. Không gộp hai nghiên cứu hay coi đây là mẫu độc lập. Các kết quả M5 giữ nguyên phạm vi cũ.

Xem [quy trình kiểm tra và đo trễ](replay.md), [cấu hình](config.json), [sổ từng điều kiện](summary.csv), [bảng theo trễ](strata.csv), [các cặp so sánh](paired.csv), [khoảng theo trễ](delay_paired.csv) và [sai số trễ](delay_error.csv).
