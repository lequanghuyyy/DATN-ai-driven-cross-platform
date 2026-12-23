# Bàn giao AI-01 cho nhánh sản phẩm

[Quyết định nghiên cứu](README.md) · [Tệp cây](model/sku24h_lgbm_hm.txt) · [Cột, độ phân tán và mã băm](model/sku24h_lgbm_hm.json) · [Đối chiếu toàn bộ đợt cuối](parity.json)

## Cấu hình đề xuất

| Thành phần | Giá trị |
|---|---|
| Dự báo | Một SKU trong 24 giờ, phương pháp `lgbm_nb`, LightGBM mục tiêu Poisson, phân phối dự báo NB2 |
| Dữ liệu gửi vào | 7 đến 28 ngày liền trước, số chiếc nguyên không âm, cũ đến mới. Thứ của ngày đích từ 0 là thứ hai đến 6 là chủ nhật |
| Luật tồn kho | `stock_mode_cost_v2`, hệ số `coefficient = 5` khi nguồn là LightGBM của bản bàn giao |
| Giao diện đề xuất | Khởi đầu ở `suggest`, chủ shop xem gợi ý và lý do. Đặt k ở backend, không bắt người dùng nhập. r chỉ xuất hiện trong đánh giá |
| Điều kiện thí nghiệm | Hai kênh, trễ 300 giây, không tự điều chuyển trong ngày. Áp dụng với độ trễ đo được hoặc nhiều kênh hơn cần kiểm chứng tiếp |

## Phiên bản có thể nạp

Đây là **mô hình gốc của đợt cuốn chiếu cuối, fold 0** đã được chuyển sang định dạng nạp của sản phẩm. Huấn luyện với ngày đích từ 27/09/2018 đến 30/06/2020, chọn số cây và hiệu chỉnh NB2 từ 01/07 đến 28/07/2020, đánh giá từ 29/07 đến 22/09/2020. Dùng 240 cây, 22 cột, α = 0,24253659839174654 cố định. Không huấn luyện lại trên phần kiểm tra.

WAPE của riêng đợt này là 62,36%. Mức 60,77% trong báo cáo là kết quả gộp bốn mô hình được huấn luyện theo thời gian ở bốn đợt cuối. Các điểm chuyển tồn dựa trên chuỗi 12 đợt, không gán cho tệp của riêng đợt cuối.

- [Tệp xuất](export.py) giữ nguyên cấu trúc và giá trị lá. Với sáu cột được chuẩn hóa khi huấn luyện, mỗi ngưỡng t được chuyển thành trung bình + độ lệch chuẩn × t. Đã kiểm tra phân nhánh theo miền giá trị rời rạc của số chiếc và độ dài lịch sử ở 2.364 ngưỡng. Phần còn lại giữ nguyên. Dùng [gbm_features](../../../../../apps/ai/forecast/sku24h/features.py) đúng như hiện tại, **không chuẩn hóa lần nữa**.
- Độ phân tán của LightGBM được ghi thành cặp [log(α), 0] để [bộ nạp v1](../../../../../apps/ai/forecast/sku24h/lgbm.py) trả đúng α. Giữ tham số dự phòng Mean7 và Poisson đang có của dịch vụ. Nếu dùng hàng hóa tính theo cân nặng hoặc số lượng lẻ, phải kiểm tra riêng.
- [Kiểm chứng](verify_export.py) so sánh kỳ vọng trước và sau chuyển trên toàn bộ 5.625.553 lượt SKU–ngày của đợt cuối, bao gồm ngày không bán. Chênh lệch tuyệt đối lớn nhất bằng 0. [Thử API](verify_api.py) nạp mô hình trong tiến trình biệt lập, gọi router thật qua FastAPI TestClient, khớp 154 trường hợp giả lập và trả thiếu lịch sử cho trường hợp 6 ngày. Chưa kiểm tra bản này qua Docker, giao diện hay kênh bán thật.

## Phạm vi tích hợp tiếp theo

1. Phân phối cặp tệp cùng tên trong thư mục `model` vào dịch vụ dự báo. Dùng `SKU24H_LGBM` trỏ đến tệp .txt trong môi trường chạy. Tệp JSON phải cạnh tệp cây. Kiểm tra SHA-256 trong [parity.json](parity.json), sau đó kiểm tra `/health`, `POST /forecast/skus` và nguồn dự báo lưu trong khuyến nghị.
2. [Dịch vụ Python](../../../../../apps/ai/forecast/sku24h/serve24.py) hiện chọn Mean7 cho `auto` trên kết quả chính. [Dịch vụ Go](../../../../../apps/api/internal/modules/ai/stock_mode_service.go) đọc thêm các dự báo song song và ưu tiên nguồn LightGBM hợp lệ. Xác nhận `forecast_source = lgbm_nb` và hệ số có hiệu lực cùng lúc. Dùng k = 5 cho cấu hình LightGBM này. Mặc định hiện tại của Go là 20, các shop có thể đã lưu cấu hình riêng. Tránh tự động ghi đè lựa chọn cũ.
3. Khi thiếu mô hình, phải hiển thị đúng nguồn dự phòng. Mean7 trong nghiên cứu được làm trơn và dùng α = 0. Nguồn `mean7_nb` của sản phẩm có độ phân tán riêng, nên không áp dụng máy móc k = 30 hay kết quả của Mean7 nghiên cứu cho nguồn này.
4. Dùng [cơ chế bơm dữ liệu demo](../../../stock-mode/README.md#L119) thử đủ trường hợp chung, chia riêng, thiếu lịch sử và lỗi mô hình. Tiếp theo xác minh việc áp dụng kế hoạch trên kênh kết nối, ghi nhận thời gian đồng bộ, hủy vì hết hàng và lãi đóng góp. Giữ nguyên r = 3 cho báo cáo, ước lượng chi phí thực riêng cho từng shop trước khi đổi mặc định.

## Tái lập

Từ gốc repo, dùng môi trường Python 3.12 có LightGBM 4.7.0, NumPy, SciPy, pandas, FastAPI và httpx. Không cần toàn bộ dữ liệu H&M để chạy hai lệnh kiểm tra đầu tiên. Lệnh so sánh ghi lại `k_decision.json` bằng sổ đã lưu.

```powershell
$dir = 'docs/ai/forecast/hm_full/final'
$env:OMP_NUM_THREADS = '3'
python -B "$dir/verify_api.py"
python -B "$dir/compare_k.py"
```

Để tạo lại cặp tệp cần [mô hình gốc f0-22](../feature_ablation/README.md) trong cache của nhánh, [thư viện nghiên cứu](../lightgbm_walk/requirements.txt), q.npy và meta.npz trong HM_CACHE. Các lệnh dưới chỉ ghi vào thư mục nghiên cứu và cache, không cài vào sản phẩm.

```powershell
$env:HM_CACHE = (Resolve-Path 'apps/ai/results/hm_all').Path
python -B "$dir/export.py"
python -B "$dir/verify_export.py"
python -B "$dir/verify_api.py"
```

[Giá trị dự báo tham chiếu](api_reference.json) được tạo từ mô hình gốc và các lịch sử giả lập có seed cố định. Tham số `--reference` của verify_api.py chỉ dùng khi tạo lại bộ tham chiếu từ bản gốc đã xác minh.
