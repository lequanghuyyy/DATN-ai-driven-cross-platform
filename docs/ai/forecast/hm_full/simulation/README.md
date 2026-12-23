# AI-01 · Mô phỏng chuyển tồn chung và tồn riêng trên H&M

**Khi độ trễ là 5 phút, NB2 nhận bán vượt ít nhất trong ba mô hình. Poisson giao nhiều nhất và chặn ít yêu cầu nhất khi kho còn hàng.** Nếu cho chuyển cả chiếc cuối của kênh nguồn, số yêu cầu bị chặn giảm hơn 83% ở cả ba mô hình. Cách điều chuyển tác động lớn đến kết quả.

Đây là một thử nghiệm mô phỏng trên [dữ liệu giao dịch H&M](../README.md). Số bán lịch sử là đầu vào giả định cho nhu cầu. Giờ đặt, lượng nhập, mức tồn, độ trễ và các kết quả từ chối hoặc nhận vượt đều do mô phỏng tạo ra. Không thể dùng các số dưới đây làm thống kê bán vượt thật của H&M.

## 1. Toàn bộ 734 ngày

Mỗi chính sách nhận cùng 31.788.324 yêu cầu mua đơn vị từ 20/09/2018 đến 22/09/2020. Tồn xuất phát là 4 chiếc, xét nhập mỗi 2 ngày với mục tiêu 3 ngày bán. Đồng bộ trễ 5 phút, kênh cho hàng giữ lại ít nhất 1 chiếc. Chế độ được quyết định mỗi sáng. Cả ba mô hình khởi động ở tồn chung.

| Phương pháp | Nhận vượt | Chặn khi còn | Giao được | Hụt ròng so với chung | Chuyển hạn mức |
|---|---:|---:|---:|---:|---:|
| Mean7 làm trơn | 2.735 | 1.094.025 | 27.088.000 | 38.518 | 201.231 |
| Poisson | 2.881 | 973.409 | 27.093.495 | 33.023 | 147.785 |
| Nhị thức âm (NB2) | 1.741 | 1.305.041 | 27.088.454 | 38.064 | 404.122 |
| Luôn chung | 5.887 | 0 | 27.126.518 | 0 | 0 |
| Luôn riêng, tự điều chuyển | 0 | 2.271.482 | 27.060.333 | 66.185 | 1.056.631 |
| Ngưỡng 3 và 6 chiếc | 4.535 | 955.269 | 27.068.921 | 57.597 | 309.551 |

- **Nhận vượt** là số chiếc kênh đã nhận bán khi kho vật lý không còn. Mô phỏng hủy phần vượt, không giao bù sau.
- **Chặn khi còn** là số yêu cầu một chiếc bị từ chối khi vẫn còn hàng vật lý ở kênh kia hoặc đang điều chuyển. Đây là cơ hội mất ở thời điểm khách mua. Nhiều người có thể bị chặn vì cùng một chiếc. Khách bị chặn không quay lại trong mô phỏng.
- **Hụt ròng** là số chiếc giao ít hơn so với chính sách luôn chung trên cùng luồng nhập và yêu cầu. Luôn chung giao tối đa trong mô hình vì mọi chiếc có sẵn đều bán được nếu có người muốn mua. Các lượt nhận vượt của nhánh đó không tính vào số giao. Chênh lệch cuối kỳ bằng chênh lệch tồn cuối, không đại diện cho doanh thu hay số khách mất vĩnh viễn.
- **Chuyển hạn mức** là số lượt bắt đầu chuyển một chiếc trong ngày. Đây là số thao tác nghiệp vụ, chưa tính số lệnh gọi API thực tế.

Ví dụ với NB2, có 1.305.041 lượt bị chặn khi còn hàng, nhưng số giao chỉ hụt 38.064 chiếc so với luôn chung. Phần lớn hàng còn lại vẫn có thể bán sau đó.

| Mô hình | Chung → riêng | Riêng → chung | Từ chối khi kho hết |
|---|---:|---:|---:|
| Mean7 làm trơn | 765.216 | 760.980 | 3.603.564 |
| Poisson | 893.339 | 890.915 | 3.718.539 |
| Nhị thức âm (NB2) | 732.537 | 728.548 | 3.393.088 |

Mỗi yêu cầu thuộc đúng một nhóm trong bốn nhóm gồm giao được, nhận vượt, chặn khi còn hàng và từ chối khi hết hàng. Không cộng hụt ròng vào tổng số yêu cầu.

## 2. Khi cả ba có thể dùng dự báo

Có 4.009.329 yêu cầu trong 62 ngày đầu hoặc khi mã hàng chưa đủ 7 ngày lịch sử. Cả ba cùng dùng tồn chung, tạo ra 696 chiếc nhận vượt giống nhau. Để so tác dụng của dự báo, bảng dưới dùng 27.778.995 yêu cầu còn lại. Các đối chứng cũng dùng tồn chung trong giai đoạn khởi động, sau đó mới áp dụng chính sách ghi trong bảng.

| Phương pháp | Nhận vượt | Chặn khi còn | Giao được | Hụt ròng so với chung | Chuyển hạn mức |
|---|---:|---:|---:|---:|---:|
| Mean7 làm trơn | 2.039 | 1.094.025 | 23.858.986 | 38.518 | 201.231 |
| Poisson | 2.185 | 973.409 | 23.864.481 | 33.023 | 147.785 |
| Nhị thức âm (NB2) | 1.045 | 1.305.041 | 23.859.440 | 38.064 | 404.122 |
| Luôn chung | 5.191 | 0 | 23.897.504 | 0 | 0 |
| Luôn riêng, tự điều chuyển | 0 | 1.905.582 | 23.836.693 | 60.811 | 901.650 |
| Ngưỡng 3 và 6 chiếc | 3.979 | 814.460 | 23.844.073 | 53.431 | 272.150 |

So với Poisson, NB2 giảm 1.140 chiếc nhận vượt nhưng chặn thêm 331.632 lượt khi còn hàng và giao ít hơn 5.041 chiếc. Trên toàn bộ 734 ngày, mức giảm nhận vượt tương đối là 39,57%. Khi chỉ tính những kỳ có dự báo, mức giảm là 52,17%. Chênh lệch tuyệt đối bằng nhau do cùng khởi động.

### Đối chiếu 224 ngày đánh giá dự báo trước đó

Giữ nguyên lịch sử mô phỏng và tồn chuyển tiếp, xét 8.976.149 yêu cầu trên 20.859.823 lượt mã hàng theo ngày đủ điều kiện từ 12/02 đến 22/09/2020. Chênh lệch so với luôn chung trong cửa sổ này có thể chịu ảnh hưởng từ số tồn chuyển tiếp.

| Phương pháp | Nhận vượt | Chặn khi còn | Giao được | Hụt ròng so với chung | Chuyển hạn mức |
|---|---:|---:|---:|---:|---:|
| Mean7 làm trơn | 462 | 407.544 | 7.733.520 | 9.479 | 52.862 |
| Poisson | 507 | 355.779 | 7.735.159 | 7.840 | 37.275 |
| Nhị thức âm (NB2) | 228 | 481.566 | 7.733.515 | 9.484 | 112.017 |

## 3. Tự chuyển cả chiếc cuối có giúp không?

Giữ nguyên độ trễ, lịch nhập, giờ mua và cách chia. Thay đổi duy nhất là sau khi một kênh bán hết hạn mức, kênh kia có thể nhường cả chiếc cuối. Kênh nguồn mất quyền bán chiếc đó ngay, kênh nhận có quyền sau 5 phút. Việc chuyển phải được kích hoạt bởi một giao dịch bán hết hạn mức. Mô phỏng không dùng nhu cầu bị từ chối để đoán kênh cần hàng.

| Phương pháp | Nhận vượt | Chặn khi còn | Giao được | Hụt ròng so với chung | Chuyển hạn mức |
|---|---:|---:|---:|---:|---:|
| Mean7 làm trơn | 2.709 | 168.458 | 27.117.677 | 8.841 | 1.410.370 |
| Poisson | 2.843 | 154.684 | 27.118.346 | 8.172 | 1.132.553 |
| Nhị thức âm (NB2) | 1.691 | 215.741 | 27.117.067 | 9.451 | 1.649.053 |
| Luôn chung | 5.887 | 0 | 27.126.518 | 0 | 0 |
| Luôn riêng, tự điều chuyển | 0 | 328.800 | 27.112.968 | 13.550 | 3.285.891 |
| Ngưỡng 3 và 6 chiếc | 4.493 | 138.825 | 27.115.053 | 11.465 | 2.190.461 |

So với giữ một chiếc tại nguồn, số lượt bị chặn khi còn hàng giảm 84,60% với Mean7, 84,11% với Poisson và 83,47% với NB2. Số lượt điều chuyển của Poisson tăng từ 147.785 lên 1.132.553. Luôn riêng có thể loại bỏ nhận vượt theo giả định giữ chỗ an toàn, nhưng phải điều chuyển 3.285.891 lượt nếu cho chuyển chiếc cuối.

Khi ưu tiên tuyệt đối việc tránh nhận vượt, luôn riêng có tự chuyển là đối chứng mạnh. Nếu cần cân bằng, hãy so chi phí hủy đơn với lợi nhuận từ phần giao tăng và chi phí điều chuyển. Chưa có trọng số thực tế để xác định một phương pháp tốt nhất cho mọi cửa hàng.

## 4. Độ nhạy và độ bất định

Mỗi ô ghi **nhận vượt / chặn khi còn** trên toàn bộ 734 ngày. Mỗi hàng chỉ thay đổi yếu tố đã nêu so với kịch bản trễ 5 phút.

| Kịch bản | Mean7 | Poisson | NB2 |
|---|---:|---:|---:|
| Đồng bộ tức thì | 0 / 1.086.886 | 0 / 966.507 | 0 / 1.276.598 |
| Trễ 1 phút | 539 / 1.088.502 | 567 / 967.990 | 329 / 1.283.167 |
| Trễ 5 phút | 2.735 / 1.094.025 | 2.881 / 973.409 | 1.741 / 1.305.041 |
| Trễ 30 phút | 16.182 / 1.122.067 | 17.133 / 999.949 | 10.155 / 1.397.083 |
| Mục tiêu 2 ngày | 4.019 / 1.998.347 | 4.532 / 1.768.586 | 2.454 / 2.338.927 |
| Mục tiêu 5 ngày | 1.606 / 421.152 | 1.576 / 376.193 | 1.206 / 476.131 |
| Cho chuyển chiếc cuối | 2.709 / 168.458 | 2.843 / 154.684 | 1.691 / 215.741 |
| Lần sinh giờ mua B | 2.766 / 1.092.982 | 2.952 / 971.430 | 1.736 / 1.302.481 |
| Lần sinh giờ mua C | 2.825 / 1.093.434 | 2.981 / 972.165 | 1.761 / 1.304.365 |

Khi độ trễ bằng 0, luôn chung giao 27.126.518 chiếc với 0 nhận vượt và 0 lượt bị chặn khi còn hàng. Trong điều kiện lý tưởng này, chia hạn mức không cải thiện hai chỉ tiêu đó. Ở các độ trễ dương đã thử, NB2 luôn giảm số chiếc nhận vượt và Poisson luôn giao nhiều nhất trong ba phương pháp dự báo.

### Khoảng tin cậy 95% cho chênh lệch trên 1.000 yêu cầu

Tính trên kịch bản chính, 2.000 lượt bootstrap ghép cặp theo 46.834 nhóm sản phẩm có mua, giữ chung các mã cùng nhóm và toàn bộ chuỗi thời gian. Số âm là ít hơn, số dương là nhiều hơn.

| So sánh | Nhận vượt | Chặn khi còn | Giao được |
|---|---:|---:|---:|
| NB2 trừ Mean7 làm trơn | -0,0336 đến -0,0289 | 6,4120 đến 6,8842 | 0,0069 đến 0,0215 |
| NB2 trừ Poisson | -0,0382 đến -0,0334 | 10,2061 đến 10,6659 | -0,1660 đến -0,1511 |

Những khoảng này chỉ phản ánh biến thiên giữa nhóm sản phẩm khi giữ cố định mô hình và kịch bản. Chúng không đo bất định về tải giờ cao điểm, độ trễ thật hay tồn thực. Ba lần sinh giờ không tạo ra ba bộ dữ liệu độc lập.

## 5. Quy trình mô phỏng

1. **Luồng mua.** Dùng cả 105.542 mã trong danh mục, trong đó 104.547 mã có giao dịch. Giữ đúng số chiếc theo mã, ngày và hai kênh gốc. Hai kênh mang vai trò hai điểm nhận bán độc lập giả định. Mỗi dòng được phát lại như một yêu cầu mua một chiếc. Sinh thời điểm độc lập phân bố đều trong 12 giờ mỗi ngày và xáo thứ tự các kênh theo số lượng quan sát. Cùng mã và hạt giống cho chuỗi yêu cầu giống nhau giữa các phương pháp. Không mô phỏng giỏ mua nhiều chiếc cùng lúc.
2. **Lịch nhập chung.** Bắt đầu với 4 chiếc tại ngày bán đầu tiên của từng mã. Mỗi hai ngày, đặt mục tiêu bằng số ngày phủ hàng nhân mức bán trung bình H&M của tối đa 28 ngày trước, làm tròn lên, tối thiểu 2. Một sổ tham chiếu giao ngay khi còn hàng tính lượng nhập bằng phần thiếu đến mục tiêu. Mọi chính sách nhận đúng cùng số chiếc vào cùng ngày và giữ hàng dư sang ngày sau. Sổ tham chiếu là giả định về nguồn cung bên ngoài. Nó dùng lịch sử H&M đến hết hôm trước, độc lập với kết quả từng chính sách.
3. **Dự báo.** Giữ [bốn lượt mô hình cũ](../models.json), huấn luyện thêm [tám lượt trước đó](earlier_models.json). Mỗi lượt dự báo 56 ngày và chỉ huấn luyện, hiệu chỉnh trên các ngày trước đợt. Mô hình chung được ước lượng từ lịch sử H&M. Trong phát lại, các biến đầu vào cho từng nhánh và tỷ trọng kênh chỉ dùng số chiếc nhánh đó giao được trước ngày dự báo. Không huấn luyện lại hệ số trên lịch sử riêng của từng nhánh. Mean7 dùng (tổng giao 7 ngày + 0,5) / 7 với phân phối Poisson. Hai hồi quy dùng lại đặc trưng và phân phối của thí nghiệm dự báo.
4. **Quyết định.** Đầu ngày sau nhập và đối soát, dùng P(D ≥ S) với S là tồn thực của nhánh. Từ chung sang riêng khi xác suất > 10%, từ riêng sang chung khi < 1%. Các trường hợp khác giữ nguyên. Khi hết hàng thì đóng bán và ghi nhớ chế độ. Nhánh ngưỡng cố định chia khi còn tối đa 3 và mở chung từ 6, chỉ để tham khảo, chưa tối ưu ngưỡng. Không chuyển chế độ giữa ngày.
5. **Tồn chung.** Hai kênh cùng hiển thị S đầu ngày. Giao dịch trừ tồn trên kênh nhận ngay và truyền sang kênh kia sau độ trễ. Đơn được nhận theo số lượng đang hiện. Nếu sổ vật lý đã hết thì ghi nhận vượt. Đến sáng hôm sau, các lệnh đã được đối soát.
6. **Tồn riêng.** Chia lại S đầu ngày theo tỷ trọng số giao tối đa 28 ngày, trọng số giảm một nửa mỗi 7 ngày và cộng 0,5 mỗi kênh. Nếu có ít nhất 2 chiếc thì mỗi kênh nhận tối thiểu 1, chia phần còn lại theo phần dư lớn nhất. Nếu chỉ có 1 chiếc thì giao cho kênh có trọng số cao hơn, hòa chọn kênh 1. Tự chuyển một chiếc khi giao dịch làm một kênh hết hạn mức, nguồn đủ điều kiện và không có lượt chuyển đang chờ. Cả hai kênh đều không được bán chiếc đang chuyển. Giả định khóa hạn mức, đối soát và thao tác đầu ngày thành công. Không mô phỏng lỗi API, đơn đến muộn qua đêm hay thời gian người bán duyệt.

## 6. Tái lập và kiểm tra

Dùng môi trường và dữ liệu đệm của [thí nghiệm H&M đầy đủ](../README.md). Bước đầu cần bảng giao dịch Parquet, ma trận số bán và các hệ số hồi quy đã lưu. Chạy từ thư mục gốc dự án.

```powershell
py -3.12 -B docs/ai/forecast/hm_full/simulation/prepare_replay.py
py -3.12 -B docs/ai/forecast/hm_full/simulation/simulate.py
py -3.12 -B docs/ai/forecast/hm_full/simulation/paired.py
```

- [Bộ mô phỏng](engine.py) và [chương trình chạy các kịch bản](simulate.py). Hai nhánh `matched` và `matched_move_last` dùng cùng giai đoạn khởi động cho các đối chứng.
- [Bảng kết quả CSV](comparison.csv), [kết quả JSON](replay.json) và [khoảng tin cậy](paired.json). Cột `blocked_with_stock` đếm cơ hội bị chặn. Cột `gap_to_pooled_fulfilled` tính hụt giao ròng trong khoảng đang xét. Các cửa sổ thời gian có giao nhau, không cộng các hàng `all`, `eligible` và `last224` với nhau.
- Kiểm tra cục bộ đã đối chiếu 1.000 luồng mua ngẫu nhiên với cách tính độc lập, ngưỡng xác suất với SciPy, bảo toàn số chiếc và các trường hợp đặc biệt. Mã và báo cáo kiểm thử kỹ thuật được giữ cục bộ. Đây là mô phỏng ngoại tuyến, không ghi tồn lên kênh thực.
