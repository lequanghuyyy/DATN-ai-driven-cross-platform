# Dữ liệu H&M

Nghiên cứu dự báo dùng một bảng danh mục và bảy phần giao dịch từ [H&M Personalized Fashion Recommendations](https://huggingface.co/datasets/dinhlnd1610/HM-Personalized-Fashion-Recommendations/tree/c335faf3386d3c760997c37ba4cc1b0d90265c1f). [source.json](source.json) ghi phiên bản, kích thước và SHA-256 của từng file. Kiểm tra điều kiện sử dụng tại nguồn trước khi tải hoặc phân phối dữ liệu.

## Tải hoặc kiểm tra dữ liệu

Chạy từ thư mục gốc của repo bằng Python 3.11 trở lên và thư viện `requests`. Trên Windows với Python 3.12, dùng lệnh sau để tải các file còn thiếu hoặc sai mã kiểm tra.

```powershell
py -3.12 -B datasets/hm-original/download.py
```

Để kiểm tra dữ liệu đã có mà không truy cập mạng hoặc ghi file, dùng tùy chọn `--check`.

```powershell
py -3.12 -B datasets/hm-original/download.py --check
```

Script dùng chung bộ tải và thư mục dữ liệu của [quy trình dự báo](../../docs/ai/forecast/hm_full/README.md). Các file Parquet nằm trong `apps/ai/results/hm_all/articles/` và `apps/ai/results/hm_all/transactions/` trên máy. Git chỉ lưu hướng dẫn, bộ tải và thông tin kiểm tra trong thư mục này.

Bộ dữ liệu theo ngày của [thí nghiệm 183 SKU](../../research/hm-demo/README.md) là một tập con riêng. Có thể chạy lại thí nghiệm đó mà không cần tải tám file Parquet.
