# Cách chạy và kiểm tra

[Quy tắc đã chốt](PLAN.md) · [Báo cáo kết quả](README.md) · [Tiến độ](progress.json)

## Tham số quyết định và chi phí đánh giá

- Hệ số **k** đi vào luật Go mỗi sáng. Với một đầu vào cố định, Go chọn tồn riêng khi k × số chiếc dự kiến nhận vượt nếu chung − số chiếc dự kiến mất bán nếu riêng vượt ngưỡng. Ngưỡng là 0,001 nếu trước đó chung và −0,001 nếu trước đó riêng. Hệ số mặc định của phiên bản đối chiếu là 20. Lưới gồm 1, 2, 3, 5, 10, 15, 20, 30 và 50.
- Tỷ lệ **r = 3** chỉ dùng sau khi phát lại. Điểm trong một cửa sổ bằng 3 × số chiếc nhận bán vượt tồn + số giao của luôn chung − số giao của nhánh đang xét. Một lượt nhận vượt bị hủy. Hụt giao ròng giữ nguyên dấu, có thể âm nếu dùng được tồn chuyển tiếp. Chặn là từ chối vì hết phần của kênh khách chọn khi kênh kia còn hàng. Một chiếc có thể liên quan đến nhiều lượt bị chặn và sau đó vẫn được giao. Điểm không cộng thêm lượt chặn.
- Hai phép tính có thời hạn khác nhau. Go dùng dự báo trong ngày, còn tổng điểm chịu tác động của lượng tồn, hạn mức và lịch sử giao truyền sang các ngày sau. Vì vậy k và r không bắt buộc trùng nhau.

## Điều kiện áp dụng

Dùng [dữ liệu và cách kiểm tra nguồn](../README.md) của [H&M](https://www.kaggle.com/competitions/h-and-m-personalized-fashion-recommendations/data). Giữ ngày, mã và kênh của 31.788.324 dòng. Coi mỗi dòng là một yêu cầu một chiếc. Trong 105.542 mã danh mục, 104.547 có giao dịch. [Bộ tạo đơn](../simulation_four/daily.py) sinh giờ đều trong 12 giờ, hoán vị kênh không hoàn lại với seed 19830921 cộng chỉ số mã. Cùng một dãy đơn được dùng cho cả 36 nhánh.

Mỗi mã vào mô phỏng với 4 chiếc khi xuất hiện lần đầu. Cứ hai ngày, nhập lượng thiếu của sổ luôn chung để đạt mức lớn hơn giữa 2 và 3 lần trung bình yêu cầu đến hết hôm trước trong tối đa 28 ngày, làm tròn lên. Mọi nhánh nhận cùng lượng này. Bán trong chế độ chung trừ ngay tại kênh bán, kênh còn lại nhận cập nhật sau 300 giây. Ở chế độ riêng, hạn mức được chia lại mỗi sáng, không tự điều chuyển trong ngày. Hàng dư được giữ lại, khách bị chặn không quay lại theo giả định.

Giữ [mô hình và chuẩn hóa đã học](../model22_significance/README.md) của từng đợt trong 12 đợt liên tiếp. Mean7 dùng (tổng giao 7 ngày + 0,5) / 7. Mean7 và hồi quy Poisson dùng phân phối Poisson. Hồi quy NB2 dùng độ phân tán ước lượng khi huấn luyện. LightGBM dùng NB2 hiệu chỉnh trên 28 ngày xác thực của từng đợt. Ba mô hình học cùng dùng 22 cột, trong đó thứ là số 0–6. Truyền trực tiếp dự báo của nhánh vào luật Go, bỏ qua bước lựa chọn nguồn dự báo trong ứng dụng. Việc chọn k trên 448 ngày là bước riêng sau huấn luyện.

Mỗi nhánh dùng số giao thành công của chính nó đến hết hôm trước. Trong 62 ngày đầu hoặc khi mã chưa có 7 ngày lịch sử, dùng chung. Sau đó nếu không có tín hiệu giao trong tối đa 28 ngày thì dùng chung, nếu có tín hiệu nhưng hết tồn thì giữ chế độ trước. Khi đủ điều kiện gọi luật, [skuSalesShares](../../../../../apps/api/internal/modules/ai/sku_transfer.go) dùng tối đa 28 ngày giao từng kênh, cộng 0,5 vào điểm từng kênh, trọng số giảm một nửa mỗi 7 ngày. [AdviseStockMode và SplitQuota](../../../../../apps/api/internal/modules/ai/stock_mode.go) dùng trễ đơn 300 giây, cộng 0 giây do thiếu p95, hệ số cao điểm 2 và AutoTransfer=false. Mô phỏng áp dụng được mọi khuyến nghị đầu ngày. Sản phẩm còn có bước vận hành, duyệt và đồng bộ. Xem [đối chiếu với dịch vụ](../stock_mode_go/README.md).

## Tính theo lô

[grid_go.py](grid_go.py) tạo tệp kiểm thử Go bằng overlay trong cache. [Bộ dựng](../stock_mode_go/backend.py) kiểm tra mã Go và dữ liệu chuẩn khớp 180ca63c. Nếu hai đầu lưới cho cùng chế độ, mọi k giữa chúng cho cùng chế độ vì biểu thức quyết định tuyến tính theo k với ngưỡng cố định. Nếu tại 50 đã chọn chung và độ dốc không âm thì cũng suy ra mọi k đều chọn chung. Khi hai đầu khác nhau, gọi Go cho từng k. Hạn mức tại cùng một đầu vào độc lập với k. Kiểm tra kết quả với buildStockModeAdvice cho 2.048 đầu vào × 9 k cùng bộ 369 ca chuẩn.

[run_grid.py](run_grid.py) giữ trạng thái riêng cho từng mã, mô hình và k. Chỉ dùng chung kết quả gọi Go với nhánh k = 1 của cùng mã và mô hình khi tồn, chế độ và toàn bộ lịch sử giao hai kênh trong 28 ngày trước giống nhau. Bộ đệm vòng dài 28 ngày giữ đúng thứ. Sau quyết định, cập nhật lại riêng từng trạng thái. Không suy ra quỹ đạo của k này từ tổng điểm của k khác. Mỗi lô 2.048 mã ghi một tệp tạm rồi đổi tên, có thể tiếp tục từ lô đã hoàn tất khi chạy lại. Kiểm tra không âm, cân bằng tồn và phân loại hết yêu cầu. Các mốc 3 và 20 được chạy lại để kiểm tra từng ngày, sau đó dùng số từ [sổ 3](../model22_cost_sensitivity/daily_k3.csv) và [sổ 20](../model22_significance/daily_stock.csv) khi tính điểm.

## Chọn và kiểm định

1. [choose.py](choose.py) chỉ dùng mảng 448 ngày đủ điều kiện và phần tương ứng của các sổ mốc. Ghi [điểm chọn](validation.csv) và [khóa](locked.json) k riêng từng mô hình cùng k chung. Mỗi mô hình có trọng số như nhau khi chọn k chung. Nếu hòa, ưu tiên 3 rồi k nhỏ nhất. Khóa có SHA-256 của mảng, kế hoạch và mã chọn. Nếu đã có khóa thì kết quả chạy lại phải khớp.
2. [evaluate.py](evaluate.py) kiểm tra khóa trước khi tổng hợp 224 ngày đủ điều kiện cuối. Các quỹ đạo được chạy liên tục với cùng k xuyên suốt từ đầu, kể cả trước mốc khóa. Kết quả đo hiệu quả tiếp tục một chính sách có sẵn. Nếu thực sự bắt đầu đổi k vào ngày 12/02/2020 từ một kho chung duy nhất, kết quả có thể khác.
3. Chênh lệch ngày là 3 × chênh lệch bán vượt − chênh lệch giao. Luôn chung triệt tiêu giữa hai nhánh. Dùng cùng chỉ số khối ngày cho cả tám tương phản để giữ ghép cặp. Lấy lại mẫu **sổ điểm** sau mô phỏng, không nối lại các trạng thái kho. Dùng [hàm suy luận cũ](../model22_significance/inference.py) và quy tắc p, KTC, Holm trong [kế hoạch](PLAN.md). Cấu hình trùng chỉ chiếm chỗ trong họ Holm, không tạo bằng chứng thống kê. Không kiểm định k chung, các chỉ số thành phần, các đợt riêng hay tổng 734 ngày.
4. [audit.py](audit.py) đọc lại hai CSV ngày trong thư mục này. Tái tạo các cửa sổ, kiểm tra cân bằng yêu cầu, chênh lệch giao tích lũy, đối chiếu sổ nguồn, lựa chọn và bảng điểm. Dựng trực tiếp chỉ số từng ngày trong mỗi khối, nhân ma trận tần số với chênh lệch ngày, tính p bằng hai đuôi, kiểm tra KTC bằng nội suy và Holm bằng đếm thứ hạng. Xem [kiểm chứng](checks.json) và [thông số chạy](replay_checks.json). Trường config.coefficient trong thông số chạy ghi cấu hình gốc k = 20, trường grid ghi lưới thực chạy.

Khi còn đủ cache của hai nghiên cứu nguồn, có thể chạy thêm [batches.py](batches.py) sau bước đánh giá và trước bước kiểm chứng. Chương trình ghép lô mới theo ranh giới các lô 6.144 mã của hai lần chạy cũ, đối chiếu cả 14 chỉ số theo từng lô, ngày, nhóm đủ hoặc thiếu lịch sử và mô hình ở k = 3 và 20. Xem [kết quả từng lô](batch_checks.json).

## Tái lập từ thư mục gốc worktree

Dùng Go cùng [môi trường và cache 22 cột](../model22_significance/README.md). Biến HM_CACHE trỏ đến cache H&M chỉ đọc. Dữ liệu trung gian, tệp Go, chương trình thử và lô tiến độ nằm ngoài Git trong `apps/ai/results/hm_all/model22_k_search` ở worktree nghiên cứu. Để đo lại từ đầu dùng cache thí nghiệm trống. Chạy riêng audit.py chỉ cần NumPy, các sổ và kết quả đã lưu trong tài liệu.

```powershell
$ai = 'D:/DATNCNTT/DATT-ai-driven-cross-platform/apps/ai'
$py = "$ai/.venv-ai12/Scripts/python.exe"
$env:HM_CACHE = "$ai/results/hm_all"
$env:OPENBLAS_NUM_THREADS = '1'
$env:MKL_NUM_THREADS = '1'
$env:OMP_NUM_THREADS = '4'
$env:NUMBA_NUM_THREADS = '4'
$dir = 'docs/ai/forecast/hm_full/model22_k_search'
foreach ($script in 'grid_go.py','run_grid.py','choose.py','evaluate.py','audit.py') {
    & $py -B -u "$dir/$script"
    if ($LASTEXITCODE) { throw "$script failed" }
}
```
