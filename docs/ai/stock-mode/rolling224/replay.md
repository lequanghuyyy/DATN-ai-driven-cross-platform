# Kiểm tra và tái lập thí nghiệm H&M 224 ngày

[Kết quả](README.md) · [Giao thức](PROTOCOL.md) · [Khóa dữ liệu và mã chạy](lock.json) · [Kiểm tra sổ](checks.json)

Các lệnh bên dưới chạy tại phiên bản nghiên cứu `3e834058` trên nhánh `hm-rolling224-controlled`. Bộ chạy Go nằm ở `apps/api/cmd/stockeval/rolling224_test.go`, mã phân tích ở `ml-forecasting/stock-mode-eval/rolling224`. Thư mục này chỉ lưu kết quả, sổ đếm và hướng dẫn. Nếu đang ở nhánh khác, có thể mở một thư mục làm việc riêng bằng `git worktree add --detach ../octoflow-rolling224 3e834058` rồi chạy lệnh từ thư mục đó.

Chốt thiết kế ở commit `90fc8341` trước khi xem điểm mới. Mã nền là `405b46f9`. Ngày thực hiện 25/12/2026. Giao thức và các bảng chỉ thuộc nghiên cứu này.

## Kiểm tra kết luận từ Git

Từ thư mục gốc dự án, dùng Python 3.12 và NumPy 1.26.2. Không cần dữ liệu H&M gốc, Go, LightGBM hay cơ sở dữ liệu cho hai lệnh kiểm tra dưới đây.

```powershell
$src = 'ml-forecasting/stock-mode-eval/rolling224'
$env:OPENBLAS_NUM_THREADS = '1'
py -B "$src/inference224.py" --verify
py -B "$src/crosscheck.py"
```

- [Sổ ẩn mã](paired_counts.csv.gz) có 14.890 dòng dữ liệu. Mỗi dòng gồm fold, chỉ số cụm dùng chung xuyên kỳ, tổng yêu cầu và cặp giao, nhận vượt cho S0 rồi bốn mô hình. Mỗi dòng đã cộng đủ 96 ô. Sắp theo thứ tự băm trong giao thức. Chỉ số cụm biểu thị vị trí trong hợp đã sắp, không phải mã sản phẩm.
- [Sổ theo ô](cells.csv) có 4 × 96 × 5 = 1.920 dòng. Mỗi dòng có 19 bộ đếm theo [cấu hình gốc](../evaluation/config.json). Trường `flipped` chỉ ghi phép đối chiếu phụ của LightGBM với quy tắc cũ như G1. Trường `closing` cộng tồn cuối của từng ngày. Không có chuyển trong ngày.
- Mã tính chính `inference224.py` kiểm tra băm, số cụm, đủ ô và đối chiếu hai sổ. Cộng tử, mẫu trong cụm rồi nhân với tần số lấy mẫu. Tính lại 20 điểm, 30 cặp và 13 dòng mô tả, so sánh từng byte với CSV. So khớp cả Δ, hai đầu khoảng và p gốc G1 − M1 với [bảng 56 ngày](../evaluation/paired.csv) ở 8 chữ số thập phân.
- Kiểm tra chéo `crosscheck.py` tự đọc số đếm, ghép bằng từ điển, lấy chỉ số cụm trực tiếp và cộng nguyên 11 cột số đếm cho từng lượt. Khoảng dùng nội suy trên mẫu đã sắp, Holm tính bằng số p không nhỏ hơn từng ngưỡng. Cả 30 p gốc và kết quả Holm khớp. Sai số lớn nhất của điểm, hiệu số, tỷ lệ và đầu khoảng so với CSV 10 chữ số là 4,95 × 10⁻¹¹. Hai đường tính do cùng một tác giả triển khai.
- Vẽ lại [biểu đồ](deltas.svg) bằng `py -B "$src/chart.py"` với Matplotlib 3.8.2. Biểu đồ đọc trực tiếp các cặp đã công bố.

## Đầu vào và mốc thời gian

Mỗi đợt chọn SKU bằng 56 ngày kết thúc ở ngày cuối tập học. Dùng 28 ngày kế tiếp để xác thực và khởi tạo lịch sử. Dự báo sáng đầu tiên chỉ thấy dữ liệu đến hết ngày trước đó. Từ ngày thứ hai, cửa sổ trượt thay từng ngày lịch sử bằng số giao của nhánh. Nhu cầu thực của ngày hiện tại đi vào bộ phát sự kiện và chỉ được cộng vào lịch sử nhập cho ngày sau. Các ngày đầu đợt đều là thứ Tư.

| Fold | Học đến | Xác thực | Kiểm tra | Số cây | L2 Poisson và NB2 | α quyết định chung |
|---:|---|---|---|---:|---:|---:|
| 3 | 14/01 | 15/01–11/02 | 12/02–07/04 | 240 | 0,0001 | 0,27524555 |
| 2 | 10/03 | 11/03–07/04 | 08/04–02/06 | 240 | 0,0001 | 0,37919852 |
| 1 | 05/05 | 06/05–02/06 | 03/06–28/07 | 136 | 0,001 | 0,34390107 |
| 0 | 30/06 | 01/07–28/07 | 29/07–22/09 | 240 | 0,0001 | 0,24253660 |

Tất cả ngày trong bảng thuộc năm 2020. Bộ chạy lấy α đầy đủ trong [khóa](lock.json). Kiểm tra SHA-256 các ma trận và đầu vào 56 ngày, đối chiếu bốn tệp cây với [hồ sơ X22](../../forecast/hm_full/model22_significance/inputs.json) và [hiệu chuẩn](../../forecast/hm_full/feature_ablation/results.json). Đối chiếu từng bản fit với [hồ sơ hệ số](../../forecast/hm_full/model22_significance/models.json) và từng nghiệm trong state, gồm mức phạt, hệ số, hằng số và độ phân tán khi học NB2. Hai hồi quy dùng liên kết log. Chỉ chuyển kỳ vọng sang luật quyết định. Sáu cột đầu được chuẩn hóa trước khi chuyển 22 cột sang float32. Hệ số hồi quy đã được quy đổi tương đương để áp dụng tâm và thang thứ hai. Không tái huấn luyện.

Khóa 56 ngày và phiên bản hiện tại khác SHA-256 của `stock_mode_service.go`. Tệp này điều phối dịch vụ, không nằm trên đường gọi của thí nghiệm. Hai mã băm có trong `v1_differences` và `sha256`. Các tệp luật `stock_mode.go`, `stock_split.go`, bộ sự kiện và các đầu vào còn lại đều khớp khóa cũ. Không sửa tệp dịch vụ. Sổ kỳ cuối đã được đối chiếu đến từng cụm và ô.

## Phát lại từ dữ liệu cục bộ

Dùng Go 1.26.8 windows/amd64, Python 3.12.1, NumPy 1.26.2, LightGBM 4.7.0 và môi trường dự báo có pandas. Biến `HM_DATA` trỏ tới thư mục chứa `q.npy`, `channel1.npy`, `channel2.npy`, `meta.npz`. Biến `HM_MODELS` trỏ tới thư mục chứa `feature_ablation/f{0..3}-22.txt` và `model22_significance/fit-{0..3}.json`, `state-{0..3}.npz`. Biến `HM_V1` trỏ tới `stock-eval-v1` chứa `forest.json`, `panel.json`, `reference.json`, `events.json` và thư mục `full` nếu kiểm tra chi tiết. Ba thư mục nguồn chỉ được đọc. Đặt `HM_PYTHON` là đường dẫn tới Python của môi trường trên.

```powershell
$src = 'ml-forecasting/stock-mode-eval/rolling224'
& $env:HM_PYTHON -B "$src/replay.py" --data $env:HM_DATA --models $env:HM_MODELS --old $env:HM_V1 --detail
```

Lệnh mặc định so sánh khóa và sổ chạy mới với kết quả đã lưu. Bỏ `--detail` nếu chỉ có bốn tệp v1, vẫn kiểm tra 4.637 cặp cụm và 96 ô của S0, M1, G1 từ Git. Thêm `--publish` khi muốn tái tạo các bảng riêng trong thư mục này từ sổ đã kiểm tra. Để chạy từ đầu, dùng bản sao sạch cùng phiên bản mã và chưa có checkpoint. Chạy lại cùng lệnh khi bị gián đoạn.

Bộ chạy dùng tối đa 3 luồng xử lý Go, giới hạn mềm Go 220 MiB, một luồng OpenMP và OpenBLAS. Mở ma trận bằng mmap chỉ đọc, lần lượt từng đợt. Vùng làm việc cục bộ được Git bỏ qua tại `apps/ai/results/hm_all/stock-eval-224/036fa14c2c6e2252/`. Tên thư mục lấy từ băm đầu vào, phiên bản và mã chạy. Mỗi đợt lưu checkpoint sau tối đa 64 cụm. Có 235 tệp gzip, mỗi tệp kèm SHA-256. Dữ liệu bên trong là số nguyên 64 bit little-endian theo thứ tự cụm, ô, nhánh, bộ đếm. Băm sổ từng đợt lấy trên các dòng `<tên tệp> <sha256>\n` theo thứ tự chỉ số cụm. Không đưa mã SKU, dữ liệu gốc hoặc mô hình vào Git.

## Kiểm tra đã hoàn tất

1. Kiểm thử Go và `go vet ./cmd/stockeval` trong `apps/api` đều đạt. Đối chiếu gốc gồm 2.048 dự báo và 1.200 ca AI-02. Kiểm tra thêm 2.048 cửa sổ × 4 mô hình × 4 đợt với Python. Sai số tuyệt đối lớn nhất 5,97 × 10⁻¹³.
2. Chạy fold 0 trước. Bảng đầu vào khớp từng byte với v1. Xác minh tổng băm 4.637 tệp gốc rồi đối chiếu cả 4.637 × 96 × 3 × 19 = 25.373.664 giá trị. G1 = 0,2946769832 và M1 = 0,3122982385. Chỉ sau khi tái lập số đếm theo cụm và theo ô mới chạy tiếp các fold 1, 2, 3.
3. Kiểm tra 144.162.816 lượt SKU-ngày mỗi nhánh, bảo toàn tồn và yêu cầu, không tự chuyển, nhập giống nhau, S0 giao đúng mức nhỏ hơn giữa tồn và nhu cầu. Giữ cụm có 0 yêu cầu. Không thiếu cặp. [Hồ sơ](checks.json) ghi từng băm sổ, sai số dự báo, trùng cụm, trùng SKU và ma trận tương quan giữa seed.
4. Đã chạy lại từ checkpoint và tái tạo bảng. Thống kê tương quan theo seed là chẩn đoán mô tả bổ sung, không tạo kiểm định mới. Không sửa tham số hay tiêu chí phân tích sau khi xem kết quả.
