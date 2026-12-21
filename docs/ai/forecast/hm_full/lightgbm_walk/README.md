# Dự báo H&M 24 giờ với LightGBM qua bốn đợt walk-forward

**LightGBM cho MAE, WAPE, Brier và NLL thấp nhất trong cả bốn đợt.** Trên 20.859.823 lượt mã hàng theo ngày, mô hình giảm MAE 8,88% và giảm WAPE 5,99 điểm phần trăm so với hồi quy Poisson. So với hồi quy nhị thức âm NB2, mô hình giảm Brier 3,89% và NLL 2,84%. Mỗi phép so sánh dùng đối thủ có điểm gộp tốt nhất trong ba phương pháp cũ ở chỉ số tương ứng.

## Kết quả gộp 224 ngày

Bốn mô hình cùng dự báo 103.880 mã đủ lịch sử, tổng cộng 8.976.149 chiếc bán ra trong các lượt được chấm. LightGBM dự báo trung bình và dùng phân phối NB2 cho xác suất. Cả bốn chỉ số càng thấp càng tốt.

| Mô hình | MAE (chiếc) | WAPE | Brier | NLL |
|:--|--:|--:|--:|--:|
| Mean7 làm trơn | 0,342393 | 79,57% | 0,0165378 | 0,385143 |
| Hồi quy Poisson | 0,290380 | 67,48% | 0,0154277 | 0,345527 |
| Hồi quy NB2 | 0,313007 | 72,74% | 0,0153534 | 0,304650 |
| **LightGBM + NB2** | **0,264597** | **61,49%** | **0,0147560** | **0,296006** |

MAE là sai số tuyệt đối trung bình của kỳ vọng số bán. WAPE là tổng sai số tuyệt đối chia tổng số bán thực tế. Brier lấy trung bình đều của sai số bình phương xác suất bán ít nhất 1, 2, 3, 5, 10 và 12 chiếc. NLL là trung bình âm log tự nhiên của xác suất gán cho số bán thực tế. Khi gộp, cộng tổng trước khi chia, tương ứng với trọng số theo số lượt cho MAE, Brier và NLL, theo số chiếc bán cho WAPE. Các tỷ lệ cải thiện dùng điểm chưa làm tròn trong [comparison.json](comparison.json).

## Lịch và kết quả từng đợt

Các mốc dưới đây thuộc năm 2020, tính cả hai đầu. Tất cả các đợt bắt đầu huấn luyện từ ngày đích 27/09/2018. Cột ID giữ cách đánh số trong [models.json](../models.json), đợt gần nhất có ID 0.

| Đợt | ID | Train đến | Lượt train | Validation 28 ngày | Lượt validation | Test 56 ngày | Lượt test | Chiếc bán khi test |
|:--|--:|:--|--:|:--|--:|:--|--:|--:|
| 1 | 3 | 14/01 | 26.903.529 | 15/01–11/02 | 2.273.446 | 12/02–07/04 | 4.783.350 | 1.911.008 |
| 2 | 2 | 10/03 | 31.529.501 | 11/03–07/04 | 2.430.824 | 08/04–02/06 | 5.108.582 | 2.277.911 |
| 3 | 1 | 05/05 | 36.479.355 | 06/05–02/06 | 2.589.552 | 03/06–28/07 | 5.342.338 | 2.768.148 |
| 4 | 0 | 30/06 | 41.711.454 | 01/07–28/07 | 2.699.791 | 29/07–22/09 | 5.625.553 | 2.019.082 |

| Đợt | Mô hình | MAE (chiếc) | WAPE | Brier | NLL |
|:--|:--|--:|--:|--:|--:|
| 1 | Mean7 làm trơn | 0,320672 | 80,27% | 0,0167618 | 0,375506 |
| 1 | Hồi quy Poisson | 0,275833 | 69,04% | 0,0156838 | 0,340449 |
| 1 | Hồi quy NB2 | 0,282047 | 70,60% | 0,0156400 | 0,308207 |
| 1 | **LightGBM + NB2** | **0,256170** | **64,12%** | **0,0151804** | **0,302073** |
| 2 | Mean7 làm trơn | 0,367501 | 82,42% | 0,0165234 | 0,397051 |
| 2 | Hồi quy Poisson | 0,308805 | 69,25% | 0,0153832 | 0,357616 |
| 2 | Hồi quy NB2 | 0,339906 | 76,23% | 0,0152801 | 0,300414 |
| 2 | **LightGBM + NB2** | **0,278588** | **62,48%** | **0,0145783** | **0,291189** |
| 3 | Mean7 làm trơn | 0,387389 | 74,76% | 0,0183833 | 0,436000 |
| 3 | Hồi quy Poisson | 0,328586 | 63,41% | 0,0171384 | 0,390574 |
| 3 | Hồi quy NB2 | 0,360845 | 69,64% | 0,0171318 | 0,344429 |
| 3 | **LightGBM + NB2** | **0,299271** | **57,76%** | **0,0163943** | **0,334287** |
| 4 | Mean7 làm trơn | 0,295332 | 82,29% | 0,0146078 | 0,334227 |
| 4 | Hồi quy Poisson | 0,249736 | 69,58% | 0,0136259 | 0,296086 |
| 4 | Hồi quy NB2 | 0,269475 | 75,08% | 0,0134875 | 0,267697 |
| 4 | **LightGBM + NB2** | **0,226128** | **63,00%** | **0,0130007** | **0,258869** |

Đợt 3 có WAPE thấp nhất của LightGBM dù MAE cao nhất. Đợt này có số chiếc bán trung bình mỗi lượt lớn nhất, nên cùng một sai số tuyệt đối sẽ chiếm tỷ lệ nhỏ hơn trong tổng số bán.

### Riêng các mã có bán trong tối đa 28 ngày trước ngày đích

Nhóm này có 6.326.007 lượt và 8.930.991 chiếc. LightGBM vẫn dẫn đầu cả bốn chỉ số khi loại các lượt có lịch sử gần đây hoàn toàn bằng 0. Khoảng cách WAPE với hồi quy Poisson thu hẹp còn 2,56 điểm phần trăm.

| Mô hình | MAE (chiếc) | WAPE | Brier | NLL |
|:--|--:|--:|--:|--:|
| Mean7 làm trơn | 0,958683 | 67,91% | 0,0516966 | 1,086042 |
| Hồi quy Poisson | 0,879836 | 62,32% | 0,0494209 | 1,042721 |
| Hồi quy NB2 | 0,985169 | 69,78% | 0,0493907 | 0,935549 |
| **LightGBM + NB2** | **0,843695** | **59,76%** | **0,0474835** | **0,920602** |

## Dữ liệu và cách huấn luyện

- Dùng lại cache của [thí nghiệm H&M](../README.md) từ [bộ dữ liệu Kaggle](https://www.kaggle.com/competitions/h-and-m-personalized-fashion-recommendations/data) qua [bản Parquet đã cố định phiên bản](../source.json). [Bước kiểm tra](experiment.py) đối chiếu kích thước và SHA-256 của bảy tệp giao dịch và một tệp danh mục, SHA-256 của `q.npy` với [data.json](../data.json) và [models.json](../models.json), thứ tự mã và nhóm với Parquet, ngày bán đầu tiên với ma trận. Kết quả khớp 31.788.324 dòng trên 734 ngày từ 20/09/2018 đến 22/09/2020, danh mục 105.542 mã. Phép đối chiếu này dùng bản lưu của lần trước, không tải lại CSV trực tiếp từ Kaggle.
- Mỗi dòng tính một chiếc, cộng hai kênh, giữ lượt mua lặp. Dự báo cho ngày t khi đã có ít nhất 7 ngày tính từ ngày bán đầu tiên. Các ngày không bán sau khi xuất hiện vẫn được tính. Mỗi lần dự báo chỉ đọc lịch sử đến hết t−1 và thứ của ngày t. Có cập nhật lịch sử bằng số bán đã quan sát trong đợt test, giữ nguyên cây và hệ số hiệu chỉnh suốt đợt.
- Mean7 làm trơn dùng (tổng bán 7 ngày + 0,5) / 7. Mean7 và hồi quy Poisson dùng xác suất Poisson. Hồi quy NB2 dùng độ phân tán ước lượng trên train của chính nó. Hai hồi quy dùng lại hệ số đã chọn mức phạt L2 trên validation. [Bước chấm](compare.py) tính lại cả ba đối chứng cùng LightGBM trên từng lượt và so với [điểm lưu trước](../results.json).
- LightGBM dùng đúng 12 cột của hai hồi quy theo [design.py](../design.py). Sáu cột số gồm log trung bình làm trơn 7 và tối đa 28 ngày, log(1 + số bán) ở độ trễ 1 và 7, tỷ lệ ngày có bán và log độ dài lịch sử tối đa 28 ngày. Dùng trung bình và độ lệch chuẩn của train từng đợt rồi thêm sáu biến chỉ báo thứ trong tuần. [Bản sản phẩm](../../../../../apps/ai/forecast/sku24h/features.py) có 22 cột, gồm sáu biến số nền và 16 biến khác như độ trễ 2–6, trung bình 14 ngày, độ biến động, xu hướng, trung bình có trọng số mũ và thứ dạng số. Thí nghiệm này chỉ đánh giá cấu hình 12 cột.
- [Huấn luyện](fit.py) tuần tự bốn mô hình mới. Với mỗi bộ đầu vào giống hệt, lưu số lượt w, tổng nhãn s, truyền trọng số w và nhãn s/w. Phần Poisson NLL phụ thuộc kỳ vọng μ là wμ − s log μ. Như vậy giữ nguyên đóng góp của mọi lượt, kể cả số 0. Khi hiệu chỉnh còn giữ biểu đồ tần số nhãn gốc cho các số hạng gamma. Phép gộp bảo toàn hàm mất mát về mặt toán học. Việc chia khoảng đặc trưng, ràng buộc số dòng trong lá và làm tròn float32 có thể khiến cây khác cách huấn luyện trực tiếp trên dòng chưa gộp.
- LightGBM 4.7.0, mục tiêu Poisson, tốc độ học 0,1, tối đa 31 lá, `min_data_in_leaf=100`, `max_delta_step=2`, tối đa 255 khoảng, seed 42, bốn luồng. Không lấy mẫu dòng hoặc cột. Giới hạn dựng khoảng 5 triệu lớn hơn số bộ đầu vào phân biệt của từng đợt. Chọn số cây có Poisson NLL validation thấp nhất trong tối đa 240 vòng, dừng sau 25 vòng không cải thiện. Ba đợt chọn đúng giới hạn 240, nên chưa xác định được liệu thêm cây có tốt hơn.

## Từ dự báo số lượng đến xác suất

Giữ nguyên kỳ vọng μ của LightGBM cho MAE và WAPE. Dùng NB2 có phương sai μ + αμ², tham số r = 1/α và p = 1/(1 + αμ). Với số cây đã chọn, tối thiểu hóa NLL trên cùng 28 ngày validation theo log α trong [−12, 5], so với biên Poisson α = 0. Chỉ hiệu chỉnh một α cho mỗi đợt. Cả bốn đợt đều chọn NB2. Hai cột NLL dưới đây cùng dùng kỳ vọng của LightGBM.

| Đợt | Bộ đầu vào train | Số cây | α | NLL validation Poisson | NLL validation NB2 |
|:--|--:|--:|--:|--:|--:|
| 1 | 3.298.203 | 240 | 0,285657 | 0,343533 | 0,329613 |
| 2 | 3.545.118 | 240 | 0,390489 | 0,292811 | 0,271276 |
| 3 | 3.801.186 | 193 | 0,363282 | 0,351550 | 0,327249 |
| 4 | 4.107.163 | 240 | 0,253331 | 0,320041 | 0,305166 |

**Giới hạn diễn giải.** Các ngày test đã được xem trong nghiên cứu trước. Lần chạy này chỉ chọn số cây và độ phân tán bằng validation, sau đó mới chấm test. Bốn tập test tách ngày nhưng dùng lại nhiều mã, các cửa sổ train chồng lấn và lịch sử của đợt sau có thể chứa ngày đã chấm ở đợt trước. Kết quả cho thấy tính nhất quán trên dữ liệu lịch sử, chưa phải xác nhận độc lập trên thời gian mới. Số bán quan sát có thể bị giới hạn bởi tồn kho. Không suy ra mức giảm bán vượt hoặc hiệu quả chuyển chế độ tồn từ các điểm này.

## Kiểm tra và tái lập

Đã chạy kiểm tra trên toàn bộ **9.993.613 lượt validation và 20.859.823 lượt test**. Sai khác tuyệt đối lớn nhất giữa phép tính độc lập bằng SciPy và quy trình LightGBM lần lượt là 7,20 × 10⁻¹², 1,02 × 10⁻¹², 3,08 × 10⁻¹² và 2,39 × 10⁻¹² qua bốn đợt. Điểm chấm lại của ba đối chứng khớp kết quả cũ trong dung sai tuyệt đối 10⁻¹⁰ ở cả hai nhóm, từng đợt và gộp. Kiểm tra tính lại điểm gộp từ điểm từng đợt đạt dung sai 10⁻¹².

Chạy từ gốc worktree bằng Python 3.12 có các gói trong [requirements.txt](requirements.txt). Dùng cache đã chuẩn bị như [hướng dẫn gốc](../README.md). Nếu cache ở ngay worktree thì bỏ dòng đặt `HM_CACHE` và dùng Python tương ứng. Lệnh sau dùng lại đường dẫn có sẵn trên máy thử nghiệm.

```powershell
$ai = 'D:/DATNCNTT/DATT-ai-driven-cross-platform/apps/ai'
$py = "$ai/.venv-ai12/Scripts/python.exe"
$env:HM_CACHE = "$ai/results/hm_all"
$env:OPENBLAS_NUM_THREADS = '1'
$env:MKL_NUM_THREADS = '1'
$env:OMP_NUM_THREADS = '4'
$dir = 'docs/ai/forecast/hm_full/lightgbm_walk'
foreach ($script in 'fit.py', 'compare.py', 'check.py') {
    & $py -B -u "$dir/$script"
    if ($LASTEXITCODE) { throw "$script failed" }
}
```

Cache nguồn được mở chỉ đọc. Dữ liệu trung gian, bộ nhớ đệm Numba và bốn tệp cây `fold-<ID>.txt` nằm trong `apps/ai/results/hm_all/lightgbm_walk/` của worktree, được Git bỏ qua. [Kết quả JSON](comparison.json) giữ điểm, thông tin hiệu chỉnh, cấu hình và mã băm từng mô hình. [Kiểm tra độc lập](check.py) dựng lại dữ liệu từng dòng bằng tổng tích lũy, dự báo lại và dùng SciPy tính NLL validation cùng các điểm test, sau đó kiểm tra trọng số gộp.
