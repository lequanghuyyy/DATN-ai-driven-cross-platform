# Giao thức đánh giá v2 (viết TRƯỚC khi chạy bất kỳ mô hình nào trong v2)

Ngày viết: 2026-10-21. Lý do: v1.1.0 có hai điểm yếu — test Online Retail II đã bị nhìn nhiều lần, và chưa kiểm ngoài miền.
Tài liệu này cố định cách chọn và cách báo cáo để kết quả v2 không phụ thuộc vào việc nhìn kết quả.

## Dữ liệu
* **A – Online Retail II** (đã dùng; coi như dữ liệu "đã bị nhìn"). Dùng cho huấn luyện và chọn mô hình.
* **B – M5 (Walmart, Kaggle/Nixtla mirror)** — **chưa từng được nhìn**. Lấy 3.000 chuỗi item-store ngẫu nhiên (seed 20261021),
  nhu cầu theo ngày. Dùng làm bài kiểm tra ngoài miền. Không chọn hay chỉnh gì dựa trên B.

## Mục tiêu
Tổng số lượng bán 7 ngày tới, ngày gốc mỗi 7 ngày, điều kiện đủ điều kiện như v1
(≥ 56 ngày lịch sử, có bán trong 91 ngày gần nhất).

## Chia thời gian (cả A và B)
Test = 12 ngày gốc cuối. Validation = 12 ngày gốc liền trước. Train = phần còn lại (nhãn kết thúc trước validation).
Với A có thêm backtest 3 fold (test lùi 0, 12, 24 tuần) để xem độ ổn định; fold mới nhất chính là test cũ.

## Ứng viên (cố định danh sách, không thêm sau khi xem kết quả)
1. Baseline: MA91, SES(α chọn trên validation), TSB.
2. ETS tự động (statsmodels, chuỗi tuần) trên mẫu 600 SKU/dataset.
3. Chronos-Bolt-small zero-shot (chuỗi tuần, dự báo 1 bước; kỳ vọng = trung bình các phân vị 0.1–0.9).
4. LightGBM tweedie (đặc trưng v1.1.0, không lịch) + quy tắc lai SES cho nhóm bán ít.
5. GRU toàn cục (log1p tuần, 26 tuần ngữ cảnh, mất mát Poisson).
6. Ensemble: trung bình có trọng số của ≤ 3 ứng viên tốt nhất trên validation của dataset đó.
7. Mọi mô hình được hiệu chỉnh nhân tử c = Σy/Σf trên validation (kẹp [0.8, 1.5]); báo cả bản chưa và đã hiệu chỉnh.

## Quy tắc chọn (trên validation của A, không dùng test, không dùng B)
Điểm = trung bình của WAPE/WAPE_SES và RMSE/RMSE_SES. Thấp hơn là tốt hơn. Bias được báo riêng; một ứng viên có |bias| > 15% trên
validation bị loại khỏi vai trò "mô hình kỳ vọng" (vẫn có thể là thành viên ensemble).

## Tiêu chí "đạt" (đặt trước)
Mô hình cuối được coi là **đạt** khi **tất cả** đúng trên test A **và** B:
* WAPE thấp hơn SES, hiệu bootstrap 90% theo ngày gốc không chứa 0;
* RMSE không tệ hơn SES quá 5%;
* |bias| ≤ 15%;
* bao phủ khoảng 80% trong [75%, 85%].
Nếu không đạt, báo cáo nói rõ tiêu chí nào trượt. Không đổi tiêu chí sau khi xem kết quả.
