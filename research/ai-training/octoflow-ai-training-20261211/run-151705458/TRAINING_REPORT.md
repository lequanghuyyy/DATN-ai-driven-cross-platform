# Kết quả train lại AI-01

Nguồn dữ liệu được gắn synthetic_fixture. Bộ này là mô phỏng theo schema H&M.

Train 412 dòng đủ điều kiện, validation 120 dòng, test 144 dòng. Mỗi dòng là một listing tại một kỳ. Regularization alpha được chọn trên validation bằng 0.01.

| Phương pháp | MAE (chiếc) | WAPE | Bias (chiếc) |
| --- | ---: | ---: | ---: |
| Mean7 | 1.3502 | 41.63% | -0.0595 |
| Poisson đã train | 1.3566 | 41.83% | -0.2609 |
| Cùng thứ tuần trước | 1.7500 | 53.96% | -0.0694 |

Mean7 có MAE và WAPE thấp hơn Poisson trên tập mô phỏng này. Chọn Mean7 làm baseline cho quyết định hiện tại; ML tiếp tục được ghi nhận để so sánh khi có dữ liệu shop.

[Artifact mô hình](model/model.json) · [Báo cáo đầy đủ](model/report.json) · [Log lệnh train](train-stdout.json)
