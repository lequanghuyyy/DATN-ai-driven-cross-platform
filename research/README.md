# Nghiên cứu dự báo và phân bổ tồn kho

| Câu hỏi | Dữ liệu và kết quả |
|---|---|
| Dự báo bán hàng theo SKU trong 24 giờ | [So sánh các mô hình H&M](../docs/ai/forecast/hm_full/README.md) và [tải dữ liệu đầy đủ](../datasets/hm-original/README.md) |
| Mô hình học trên dữ liệu mô phỏng hoạt động ra sao? | [Báo cáo huấn luyện](ai-training/octoflow-ai-training-20261211/run-151705458/TRAINING_REPORT.md) với 412 dòng huấn luyện, 120 dòng xác thực và 144 dòng kiểm thử |
| Mức sai số trên 183 SKU H&M | [Dữ liệu theo ngày](hm-demo/README.md) và [kết quả kiểm tra trên 84 ngày](ai-evaluation/octoflow-ai-evaluation-20261210/hm_backtest.json) |
| Ba chính sách tồn kho khác nhau thế nào? | [Bảng so sánh theo 24 kịch bản](ai-evaluation/octoflow-ai-evaluation-20261210/combined_summary.csv) và [tổng hợp mô phỏng](ai-evaluation/octoflow-ai-evaluation-20261210/sim_totals.json) |
| Phân bổ giữa các kênh khi thiếu hàng | [Thí nghiệm thăm dò H&M](allocation/octoflow-allocation-research-20261212/pilot.json), [giao thức M5](allocation/octoflow-allocation-research-20261212/review/PROTOCOL.md) và kết quả dự báo [H&M](allocation/octoflow-allocation-research-20261212/review/hm_forecast.json), [M5](allocation/octoflow-allocation-research-20261212/review/m5_forecast.json) |

## Đọc kết quả

Bộ huấn luyện `synthetic_fixture` sử dụng dữ liệu mô phỏng. Trong thí nghiệm phân bổ, nhu cầu từng kênh được tạo theo kịch bản. Các số liệu này không đại diện cho hiệu quả kinh doanh thực tế của một cửa hàng.

Hai nhóm seed [1–30](ai-evaluation/octoflow-ai-evaluation-20261210/paired_runs.csv) và [101–130](ai-evaluation/octoflow-ai-evaluation-20261210/seeds-101-130/paired_runs.csv) cùng so sánh ba chính sách trên 24 kịch bản. Mỗi chính sách có 1.440 lượt chạy. Các khoảng tin cậy mô tả so sánh cặp trong từng kịch bản.

Bản lưu thí nghiệm M5 có sáu file `cell_*.npz` ứng với ba chỉ số seed 0, 1, 2 và hai chế độ chuyển kênh. [simulate.py](allocation/octoflow-allocation-research-20261212/review/simulate.py) quy định thêm chỉ số 3. Hai file của chỉ số này không có trong bộ kết quả gốc. Mỗi file có các mảng `raw`, `names` và `metrics`. Đọc bằng `numpy.load(path, allow_pickle=False)`.

## Chạy lại thí nghiệm

Chạy trong bản sao riêng vì các script ghi kết quả vào thư mục cạnh mã nguồn. Từ thư mục gốc, dùng Python 3.12 với NumPy, pandas, SciPy và scikit-learn. Mô phỏng ba chính sách còn cần Go theo phiên bản của API.

```powershell
$ev = "research/ai-evaluation/octoflow-ai-evaluation-20261210"
py -3.12 -B "$ev/hm_backtest.py"
py -3.12 -B "$ev/run_sim.py" . 1
py -3.12 -B "$ev/run_sim.py" . 101
py -3.12 -B "$ev/combine.py"
py -3.12 -B research/allocation/octoflow-allocation-research-20261212/pilot.py
```

Xem [tham số đánh giá](ai-evaluation/octoflow-ai-evaluation-20261210/manifest.json). Để chạy lại phần M5, đặt bộ M5 của Nixtla vào `m5.zip` trong [review](allocation/octoflow-allocation-research-20261212/review/). Kiểm tra SHA-256 theo [prepare.py](allocation/octoflow-allocation-research-20261212/review/prepare.py). Chạy `prepare.py` rồi `simulate.py` từ thư mục đó, với Numba cho bước mô phỏng.

## Phạm vi công bố

Git lưu mã, báo cáo, bảng tổng hợp và kết quả mô phỏng. Dữ liệu đầu vào gốc, ảnh, log, nội dung làm việc nội bộ và kết quả truy vấn cơ sở dữ liệu vận hành được giữ cục bộ. Xem [phạm vi tài liệu AI](prompts/README.md) và [tổng hợp kiểm thử giao diện](ui-history/README.md).
