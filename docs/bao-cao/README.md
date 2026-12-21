# Báo cáo đồ án tốt nghiệp

Đề tài: *Đồng bộ tồn kho đa kênh được dẫn dắt bởi AI ở cấp biến thể SKU*. Nhóm thực hiện: Đào Nguyễn Hoàng và Lê Quang Huy; người hướng dẫn: TS. Lê Văn Vang.

| File | Nội dung |
|---|---|
| [Bao-cao-tot-nghiep.docx](Bao-cao-tot-nghiep.docx) | Bản báo cáo duy nhất mà cả nhóm cùng sửa |
| [NOI_DUNG_DA_CAT.md](NOI_DUNG_DA_CAT.md) | Nguyên văn mọi đoạn đã cắt hoặc rút gọn, để đối chiếu |
| [quy-dinh/](quy-dinh/) | Hướng dẫn, quy định trình bày và template của khoa |

Bản trước đợt sửa (20/12/2026) vẫn còn trong lịch sử git, ở commit `docs(bao-cao): add the team's report…`. Để xem bản đó, chạy `git log -- docs/bao-cao/Bao-cao-tot-nghiep.docx`.

## Tình trạng ngày 21/12/2026

Báo cáo đã được sửa theo QĐ 2284/2020 và đã qua bộ kiểm tra:

- Phần chính dài 79 trang (khoa cho tối đa 80), phụ lục 76 trang, tổng cộng 177 trang.
- Mọi bảng và hình đều được nhắc trong bài trước khi xuất hiện.
- Công thức được đánh số liền mạch, cả 49 tài liệu đều có trích dẫn, tiêu mục không quá 3 cấp.

Các phần đã làm trong đợt sửa:

- Thêm trang Mẫu 4-1.
- Đổi Hình 1.1 và Hình 2.1 thành bảng.
- Dọn danh mục chữ viết tắt.
- Thêm phần so sánh với Sapo, KiotViet, Haravan và Nhanh.vn (Bảng 2.5).
- Thêm đối chiếu với các nghiên cứu khác ở Chương 5.
- Đổi chỗ mục 6.2 và 6.3.
- Chia tài liệu tham khảo thành nhóm Tiếng Việt và Tiếng Anh.
- Thêm ảnh giao diện vào Phụ lục F.
- Chương 1: thêm trích dẫn về độ trễ đồng bộ (Nhanh.vn, Sapo) và giới thiệu hai bộ dữ liệu H&M, M5 trước Bảng 1.2.

## Việc còn lại

- [ ] **Huy:** chạy lại các thí nghiệm đồng bộ. Số liệu hiện có là của bản ngày 20/10/2026, đã cũ.
- [ ] **Huy:** đọc `NOI_DUNG_DA_CAT.md` để xem lại các phần đã cắt.
- [ ] **Huy:** đối chiếu nội dung phần đồng bộ với code.
- [ ] Hỏi thầy Vang có cần Mẫu 4-1 không, vì template CNTT của khoa chỉ có Mẫu 4-2. Nếu không cần thì xóa trang đó.
- [ ] Kiểm tra đạo văn, kết quả phải dưới 20%.
- [ ] Hỏi khoa có cần nộp kèm đĩa CD hoặc USB không. Template của khoa có Mẫu 10 là nhãn đĩa CD.
- [ ] Ký tay vào bản in ở Lời cảm ơn và Lời cam đoan. Không dùng chữ ký đánh máy.
- [ ] Nếu chụp lại ảnh giao diện thì sửa ngày ghi trong Phụ lục F. Ảnh hiện tại chụp trên dữ liệu demo ngày 20/12/2026.

## Cách cùng sửa file Word

Git không gộp được hai bản Word như gộp code. Vì vậy mỗi lúc chỉ nên có **một người** sửa file.

1. Báo trong nhóm chat: "Mình đang sửa báo cáo, chương X".
2. Chạy `git pull` để lấy bản mới nhất **trước khi** mở file.
3. Sửa xong thì bấm Ctrl+A rồi F9 để cập nhật mục lục, danh mục bảng/hình và số trang. Lưu file.
4. Commit và đẩy lên ngay, ghi rõ đã sửa gì. Ví dụ:
   `git commit -am "bao-cao: cập nhật số liệu đồng bộ ở 5.1"` rồi `git push`.
5. Báo lại trong nhóm là đã xong.

Nếu lỡ hai người cùng sửa và git báo xung đột (conflict):

- Giữ bản của một người, ví dụ `git checkout --theirs docs/bao-cao/Bao-cao-tot-nghiep.docx`.
- Lưu bản còn lại ra chỗ khác.
- Mở Word, chọn **Review → Compare** để chép phần sửa của người kia sang.

Muốn góp ý mà không sửa trực tiếp thì dùng **Review → New Comment** trong Word, hoặc ghi góp ý vào Pull Request trên GitHub.

## Quy định cần giữ khi sửa (QĐ 2284/2020)

- **Trang và chữ:**
  - Khổ A4. Lề trên 3,5 cm, dưới 3 cm, trái 3,5 cm, phải 2 cm.
  - Times New Roman cỡ 13, giãn dòng 1,5. Số trang đặt ở giữa, phía trên.
- **Độ dài:**
  - Phần chính, từ Chương 1 đến hết Chương 6, dài **30–80 trang**. Phụ lục không được dày hơn phần chính.
  - Nếu bị dài ra, trước hết tìm chỗ trống do hình hoặc bảng bị đẩy sang trang sau. Đừng thu nhỏ chữ hay lề.
- **Tiêu mục:** tối đa 3 cấp (ví dụ 4.3.2). Mỗi nhóm có ít nhất 2 tiểu mục.
- **Bảng và hình:**
  - Đánh số theo chương (Bảng 5.3, Hình 4.2).
  - Tên bảng đặt **trên** bảng, tên hình đặt **dưới** hình.
  - Phải nhắc tới bảng/hình trong bài **trước** chỗ đặt nó.
- **Chèn tên bảng/hình:** chép một tên bảng/hình có sẵn rồi sửa chữ. Như vậy style ThesisTable/ThesisFigure và trường số tự động được giữ lại, và danh mục bảng/hình sẽ tự cập nhật.
- **Công thức:** đánh số ở lề phải, ví dụ (5.7).
- **Chữ viết tắt:** xếp theo ABC. Lần đầu dùng phải ghi đầy đủ, ví dụ "giao diện lập trình ứng dụng (API)".
- **Tài liệu tham khảo:**
  - Theo APA, chia nhóm Tiếng Việt và Tiếng Anh, mỗi nhóm xếp ABC.
  - Tài liệu trên web phải ghi "Truy cập ngày …".
  - Trích dẫn dạng (Tác giả, năm). Từ ba tác giả trở lên viết "và cộng sự".

## Không đưa lên repo

- Dữ liệu bán hàng H&M thô, file `.env` và mật khẩu kênh bán.
- File tạm của Word, dạng `~$*.docx`. Thư mục này đã có `.gitignore` chặn sẵn loại file đó.

## Tài liệu đối chiếu và phụ lục

Nhóm chỉnh sửa [báo cáo chung](Bao-cao-tot-nghiep.docx). Các bản Chương 1 và đề cương bên dưới được lưu để tra cứu. Khi đối chiếu số liệu AI-01, xem [nghiên cứu H&M](../ai/forecast/hm_full/README.md) và [bản bàn giao LightGBM 22](../ai/forecast/hm_full/final/HANDOFF.md).

| Tài liệu | Mục đích |
|---|---|
| [Báo cáo Chương 1, bản Word](Bao-cao-tot-nghiep-Chuong-1.docx) | Bản có thể chỉnh sửa của báo cáo đã soạn. |
| [Báo cáo Chương 1, bản PDF](Bao-cao-tot-nghiep-Chuong-1.pdf) | Bản xuất để đọc và đối chiếu trình bày. Khi sửa Word cần xuất lại PDF. |
| [Đề cương chi tiết](De-cuong-bao-cao-tot-nghiep.docx) | Khung cấu trúc báo cáo và hướng dẫn điền các phần còn lại. |
| [Mã sơ đồ Mermaid](So-do-Mermaid.md) | Nguồn để sửa các sơ đồ kiến trúc và nghiệp vụ. |
| [Trình xem sơ đồ](Xem-so-do.html) | Mở trực tiếp trên trình duyệt để xem và xuất hình. |
| [Tra cứu API](Tra-cuu-API.html) | Phụ lục đối chiếu thao tác người bán với các đường dẫn trong mã nguồn. |
| [Gói đề cương và phụ lục](Bo-de-cuong-OctoFlow.zip) | Bản đóng gói của đề cương, trang tra cứu, sơ đồ và hình xuất. Gói này có phiên bản riêng so với báo cáo Chương 1. |

Các phụ lục mô tả mốc mã nguồn và giới hạn kiểm chứng ngay trong từng tệp. Xem [bản bàn giao AI-01](../ai/BAN_GIAO_DE_TAI_AI_01_CHUYEN_CHE_DO_TON_KHO.md) cho hướng nghiên cứu đã chốt. Nội dung dự kiến và nội dung đã triển khai cần được phân biệt khi hoàn thiện báo cáo.
