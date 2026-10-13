# docs/tracking

Thư mục này chứa các báo cáo tiến độ theo tuần **đã nộp**. Không sửa nội dung của chúng sau khi
nộp: một báo cáo đã theo dõi là dữ liệu lịch sử, và sửa lại nó làm mất đúng thứ duy nhất nó
có giá trị.

Khi một báo cáo khai một hạng mục là "Đã xong" mà mã nguồn chưa có, việc đúng là:

1. **Ghi lại khoảng cách** trong `docs/audits/`, nêu hạng mục nào, bằng chứng thiếu là gì.
2. **Sửa trạng thái trong `docs/plan/Plan.xlsx`** (`LICH_LAM_VIEC`, cột E/G và cột H) theo bằng
   chứng đã chạy.
3. **Không ghi "Đã xong" cho hạng mục chưa có lệnh kiểm chứng tương ứng.** Mỗi dòng "Đã xong"
   trong Plan.xlsx phải trỏ được tới một lệnh đã chạy và một kết quả đã lưu.

## Trạng thái hiện tại

| Báo cáo | Ngày | Ghi chú |
|---|---|---|
| `Bao_Cao_Tien_Do_12_09_2026.docx` | 12/09/2026 | Tuần 1. Nguyên bản. |
| `Bao_Cao_Tien_Do_19_09_2026 (1).docx` | 19/09/2026 | Tuần 1. Nguyên bản. |
| `Bao_Cao_Tien_Do_26_09_2026 (1).docx` | 26/09/2026 | Tuần 2. Nguyên bản. |

Các báo cáo 04/10 và 11/10 nằm ở `Docs/` ở thư mục cha, ngoài repo. Bản 11/10 đã được đối chiếu
tại [docs/audits/2026-10-13-bao-cao-11-10-doi-chieu.md](../audits/2026-10-13-bao-cao-11-10-doi-chieu.md).

## Quy tắc đánh dấu trạng thái

Dùng đúng bốn giá trị trong cột E (Hoàng) và G (Huy):

| Trạng thái | Điều kiện |
|---|---|
| `Đã xong` | Đã chạy thật và có bằng chứng ghi ở cột H. |
| `Đang làm` | Có tiến triển nhưng chưa đủ bằng chứng để đóng. |
| `Chưa làm` | Chưa bắt đầu, hoặc bắt đầu nhưng không có gì để kiểm. |
| `Bị chặn` | Cần điều kiện bên ngoài. Cột H **phải** ghi rõ cần điều kiện gì. |

Cột H (`Ghi chú`) là bắt buộc khi trạng thái là `Đã xong` hoặc `Bị chặn`, và phải chứa lệnh hoặc
đường dẫn tới bằng chứng — không chỉ mô tả bằng lời.