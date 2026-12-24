# Kiểm tra và tái lập thí nghiệm

[Đọc kết quả](results.md) · [Thiết kế đã khóa](PROTOCOL.md) · [Cấu hình](config.json) · [Mã băm đầu vào](lock.json) · [Kiểm tra sổ](checks.json)

## Phần đã dùng lại

| Nguồn | Cách dùng |
|---|---|
| [AI-01](../../../../ml-forecasting/ai01/out/ket_qua_test.json) và [AI-02](../../../../ml-forecasting/ai02/out/ket_qua_test.json) | Dẫn K3, K5, thí nghiệm chuyển hàng H&M và M5 đúng kỳ, không ghép trung bình với sổ mới |
| [Sổ 224 ngày](../../forecast/hm_full/model22_k_search/daily_eligible.csv), [thí nghiệm 734 ngày](../../forecast/hm_full/channel_allocation/README.md) | Giữ kết quả so sánh cũ và điều kiện áp dụng theo [mục 2](../KE_HOACH_KIEM_CHUNG.md#2-bằng-chứng-có-thể-tận-dụng-ngay) |
| Dữ liệu H&M, [mô hình 22 đặc trưng](../../forecast/hm_full/final/HANDOFF.md), [bộ mô phỏng AI-02](../../../../ml-forecasting/ai02/may_ai02.py) | Không dựng lại tập học, không huấn luyện, không tìm lại k. Dùng lại mô hình đã bàn giao, kiểm tra riêng bộ tính nhanh và bộ xử lý sự kiện |
| 56 ngày mới ghép cặp | Không tìm thấy sổ theo cụm cùng lịch nhập, chuỗi đơn và hạn mức. Chỉ tạo lô 18 phương án theo giao thức, sau đó thêm 2 quỹ đạo sai số trễ. Chấm các r khác trực tiếp trên số đếm. Không chạy thêm M5 |
| Đo trễ | Dùng lại thống kê tác vụ đẩy trong cơ sở dữ liệu cục bộ. Đo mới cả hai chiều bằng trình giả lập và bộ điều phối thật trong schema kiểm thử |

## Kiểm tra kết luận mà không chạy lại thí nghiệm

Từ gốc nhánh này, dùng Python có NumPy. Lệnh dưới đây đọc [số đếm đã bỏ mã cụm](paired_counts.csv.gz), cộng cả 96 lượt trong từng cụm, lấy lại mẫu và đối chiếu mọi dòng trong [paired.csv](paired.csv). Không cần cơ sở dữ liệu, mô hình hay H&M.

```powershell
python -B ml-forecasting/stock-mode-eval/report.py --paired-only
```

Mỗi dòng là một cụm, cùng mẫu số cho mọi phương án. Trên toàn bộ sổ, phép tính độc lập G1 − S2 là 1.000 × (3 × 7.349 − 39.091) / 79.846.752 = −0,21345890. Từ cách cộng riêng theo bốn mức trễ trong [sensitivity.py](../../../../ml-forecasting/stock-mode-eval/sensitivity.py), trung bình các chênh lệch và hai đầu khoảng tin cậy gộp cũng khớp đến 8 chữ số thập phân. Đây là hai cách tính bằng mã, chưa có người thứ hai thẩm định.

## Chỉ khi cần tái tạo sổ gốc

Dùng bản sao làm việc riêng, môi trường trong lock.json, đủ phụ thuộc Python dự báo và bốn tệp H&M ở `apps/ai/results/hm_all`. Thư mục kết quả lớn được Git bỏ qua. Mã chuẩn bị dữ liệu cần bộ mô phỏng AI-02 và mô hình trong kho mã. Chạy từ gốc dự án, giữ mã nguồn, cấu hình và dữ liệu đúng phiên bản. Khi tái lập trên máy mới, so sánh bảng SHA-256 với lock.json đã lưu trước khi dùng số liệu, vì lệnh khóa tạo hồ sơ của lần chạy tại chỗ.

```powershell
$dir = 'apps/ai/results/hm_all/stock-eval-v1'
$env:OMP_NUM_THREADS = '3'
$env:OPENBLAS_NUM_THREADS = '2'
$env:GOMAXPROCS = '6'
$env:GOMEMLIMIT = '430MiB'
python -B ml-forecasting/stock-mode-eval/prepare.py
Push-Location apps/api
go build -o ../ai/results/hm_all/stock-eval-v1/run.exe ./cmd/stockeval
Pop-Location
python -B ml-forecasting/stock-mode-eval/freeze.py pilot
& "$dir/run.exe" -root $dir -run pilot -workers 5
python -B ml-forecasting/stock-mode-eval/freeze.py full
& "$dir/run.exe" -root $dir -run full -workers 5
python -B ml-forecasting/stock-mode-eval/report.py
python -B ml-forecasting/stock-mode-eval/charts.py
```

- Phiên bản nền trong lock.json là commit trước khi bổ sung bộ chạy. Mã băm ghi đúng tệp đã chạy. Lần thử 128 cụm dùng 28 ngày trước kỳ đánh giá, seed 11, có cả các nhánh phụ. Lô đầy đủ gồm 1.056 lượt chính và 672 lượt phụ. Thời gian xử lý phần mô phỏng chính trên máy thử khoảng 270 giây, không gồm chuẩn bị, đọc và phân tích sổ.
- Kiểm tra trước khi chạy gồm 2.048 dự báo so với Python, sai số tuyệt đối lớn nhất 1,43 × 10⁻¹⁴ hoặc thấp hơn. 1.200 ca so với AI-02 khớp cả bảy bộ đếm từ yêu cầu tới lượt chuyển. Khi kiểm thử đã sửa tình huống nguồn bán trong lúc lệnh trừ chưa được xác nhận. Chỉ khóa và chạy chính sau khi khớp.
- Từng cụm được lưu ở `full/<group>.gz` cùng SHA-256. Chỉ sử dụng lại tệp khớp mã băm sau khi xác minh cấu hình và mã. Sổ ghi tổng các ngày theo điều kiện, phương án, trường bằng số nguyên 64 bit little-endian. Tiếp theo là số đếm từng điều kiện, ngày, phương án, trường dưới dạng uvarint. Danh sách và thứ tự ở config.json. Điểm là hàm của các số đếm. Mã băm chung lấy trên từng dòng `<group> <sha256>\n` theo thứ tự panel. Không chia sẻ sổ chi tiết trong Git.
- Kiểm tra số yêu cầu, nhập hàng, số dư từng SKU-ngày và đối chứng 300 giây trong lúc chạy. Khi phân tích, kiểm lại SHA và số đếm tổng của toàn bộ 4.637 tệp, giải mã lại phần từng ngày của 47 cụm cách đều. Các cột closing trong bảng tổng là tổng tồn cuối của từng ngày. Cột zero_reserve đếm ngày có tồn và cả hai kênh cùng hiện đủ, chỉ dùng để diễn giải họ R. Cột flipped được đọc trên G1. Số thay đổi chế độ gồm cả lần đổi đầu tiên từ trạng thái chung.

### Hai nhánh ước lượng sai trễ

Đây là phân tích bổ sung theo mục 6, tách khỏi các kiểm định đã khóa. Chỉ thay trễ quyết định của G1 thành L/2 và 2L. Khi S0 luôn dùng chung, mỗi kênh còn hiển thị ít nhất bằng lượng tồn vật lý cho đến khi hết hàng. Vì thế cuối ngày S0 còn tối đa giữa 0 và tồn đầu trừ tổng yêu cầu. Dùng đẳng thức này để dựng lại lượng nhập, kiểm tra với sổ cũ từng cụm và điều kiện. Không diễn lại 18 phương án đã có. Bỏ qua lệnh Go nếu đã có `delay-v1.bin` cùng mã băm.

```powershell
$env:STOCK_EVAL_ROOT = (Resolve-Path $dir).Path
Push-Location apps/api
go test -timeout 20m -count=1 ./cmd/stockeval -run '^TestStockModeDelaySensitivity$'
Pop-Location
python -B ml-forecasting/stock-mode-eval/sensitivity.py
```

SHA-256 của sổ phụ là `f9d42b015f3fc1df73e5a073f7115d953eeb7e67b882584046ac93cf8237b9a6`.

## Kiểm thử ứng dụng

Bản thử đọc `AI_STOCK_MODE_FORECAST_QUOTA=1` trong tiến trình API. Biến không đặt thì giữ quy tắc cũ. Tạo lại gợi ý khi đổi cờ. Hệ thống từ chối duyệt bản không còn khớp về quy tắc, tồn, kênh hoặc hạn mức. Cờ này không bật tự điều chuyển. Không thay đổi mặc định của ứng dụng hoặc cấu hình triển khai.

```powershell
Push-Location apps/api
go test -count=1 ./cmd/stockeval ./internal/modules/ai
go vet ./cmd/stockeval ./internal/modules/ai
Pop-Location
```

Đã giữ bộ 369 ca cũ và 600 ca chia hạn mức, kiểm thử vét cạn tồn 0–12 cho sáu vector trọng số từ 2 đến 4 kênh và ba kỳ vọng, có trọng số 0. Ca 4 chiếc đổi từ 2–2 khi tính chi phí sang 3–1 và đổi quyết định từ chung sang riêng. Đã kiểm tra ngưỡng, thiếu dữ liệu, hết hàng, trễ 0, chuyển chiếc cuối, mất xác nhận, hai kênh cạn đồng thời và bán tại nguồn trước lệnh giảm.

Tích hợp cần PostgreSQL cục bộ cấu hình DB của môi trường test, Goose và dịch vụ dự báo Python chạy trên loopback. Dùng schema riêng của testdb. Đã chạy hai ngày liên tiếp, thử từ chối gợi ý cũ và kiểm tra mô hình Python xuất bản đúng phiên bản. Khi bật cờ, kiểm thử có bộ điều phối thực đã chia 7–1 ngày đầu, sau khi bán hết phần bên thứ nhất thì chia 1–0 vào sáng sau. Các lệnh sau dùng URL của dịch vụ kiểm thử đã khởi động.

```powershell
$env:APP_ENV = 'test'
$env:AI01_TEST_FORECAST_URL = 'http://127.0.0.1:8092'
$env:STOCK_EVAL_TRACE = Join-Path (Resolve-Path $dir).Path 'trace.csv'
Push-Location apps/api
go test -tags=integration -count=1 ./internal/modules/ai -run '^TestStockMode(ReleaseWithPython|ForecastQuotaTwoMornings|ApprovalRejectsOutdatedSplitTargets|ApprovalRejectsChangedChannelQuantity)$'
$env:AI_STOCK_MODE_FORECAST_QUOTA = '1'
go test -tags=integration -count=1 ./internal/modules/ai -run '^TestStockModeResplitsSplitStockEveryMorning$'
Remove-Item Env:AI_STOCK_MODE_FORECAST_QUOTA
if (-not (Test-Path $env:STOCK_EVAL_TRACE)) {
    go test -tags=integration -timeout 20m -count=1 ./internal/modules/syncing -run '^TestStockModeLatencyProbe$'
}
Pop-Location
python -B ml-forecasting/stock-mode-eval/trace.py
```

## Độ trễ có thể đo tại chỗ

[Truy vấn chỉ đọc](../../../../ml-forecasting/stock-mode-eval/latency.sql) cho [bảng tác vụ đẩy](latency.csv) đến trước ngày 24/12/2026 theo giờ Việt Nam. Hai kênh demo đều có 1.056 mẫu, P95 khoảng 1,76 và 8,79 giây. Những kênh còn lại gộp thành 50 lần thử với 25 mẫu trễ và 15 lỗi thuộc trạng thái failed hoặc dead. Không thể suy ra tổng trễ hai chiều từ các số này. Không dùng chúng làm đầu vào giả định cho H&M.

[Phép đo cục bộ](../../../../apps/api/internal/modules/syncing/stock_latency_integration_test.go) chạy với PostgreSQL, bộ điều phối của ứng dụng và hai đầu mô phỏng. Với mỗi chiều có 160 lần bình thường, 20 lần dồn ba đơn và 20 lần gây lỗi vận chuyển rồi thử lại ngay. Không gửi đơn đến cửa hàng bên ngoài. Đo từ lúc bắt đầu ghi nhận đơn giả lập, sau khi ghi xong giao dịch mô phỏng, ngay trước lệnh đẩy và khi đọc lại lần đầu khớp mã hàng, listing, số lượng cùng phiên bản ở đích. Mỗi lô ba đơn có một lần xác minh phiên bản cuối. Đọc ngay sau khi đẩy, không chờ chu kỳ quét.

| Chiều mô phỏng | Mẫu | Lỗi chủ động | Chưa xác minh sau thử lại | P50 | P95 | P99 thăm dò |
|---|---:|---:|---:|---:|---:|---:|
| A → B | 200 | 20 | 0 | 0,440 s | 1,540 s | 2,260 s |
| B → A | 200 | 20 | 0 | 0,446 s | 1,235 s | 2,481 s |

Xem [tách theo tải và từng công đoạn](latency_probe.csv). Mỗi chiều có 220 lần đẩy gồm 20 lần thử lại. Cả 400 dấu vết đầy đủ và không sai phiên bản. Không diễn giải P99 như cam kết dịch vụ. Thời gian phụ thuộc máy, có công việc khác chạy đồng thời. Phép thử xử lý ngay, không gồm thời gian sàn giữ đơn, lịch nền hay thời gian chờ thử lại thực tế.

[Kiểm tra theo thứ tự thời gian](latency_replay.csv) dùng 100 lượt đầu mỗi chiều ước tính P95 cho 100 lượt sau trong cùng phiên. P95 quan sát nửa sau khoảng 0,516 và 0,523 giây. Dùng ước lượng theo cặp sai khoảng 1,251 và 0,991 giây. Mốc 300 giây sai hơn 299 giây. Mốc mô phỏng cách cộng 300 giây với P95 chậm nhất từ lúc ghi xong đến xác minh sai hơn 301 giây, dùng thước đo thay thế cho khâu đẩy. Không có lượt thiếu dữ liệu trong phép chia này. Không suy ra mức trễ nên cấu hình cho khách hàng từ phiên thử cục bộ. SHA-256 của trace.csv là `30aeef01e25f0b0cb5a0735a9188ab6949f471b2c24904f731b5aefc3e1c49e3`.

**Còn thiếu ngoài môi trường kiểm thử.** Chưa có dấu vết từ thời điểm đặt hàng thực đến lúc xác nhận ở sàn khác, chuỗi nhiều ngày để kiểm tra dự báo trễ ngày kế tiếp, hoặc 28 ngày giám sát độc lập. Chưa đo lãi, chi phí hủy, chi phí thao tác hoặc tỷ lệ người bán làm theo. Không có bằng chứng nhân quả về hiệu quả kinh doanh từ đợt chạy này.
