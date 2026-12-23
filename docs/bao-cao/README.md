# Báo cáo đồ án tốt nghiệp OctoFlow

**Nghiên cứu và xây dựng hệ thống đồng bộ tồn kho đa kênh tích hợp dự báo nhu cầu theo SKU bằng học máy**

Đào Nguyễn Hoàng và Lê Quang Huy thực hiện dưới sự hướng dẫn của TS. Lê Văn Vang.

**[Mở báo cáo Word của nhóm](Bao-cao-tot-nghiep.docx)** · [Quy định và mẫu của khoa](quy-dinh/) · [Nội dung đã cắt hoặc rút gọn](NOI_DUNG_DA_CAT.md)

Cả nhóm chỉnh sửa chung bản Word trên nhánh `hm-ai01-merged`. Các bản Chương 1 và đề cương ở cuối trang chỉ dùng để đối chiếu.

- [Hướng dẫn nộp đồ án và danh sách cần kiểm tra](HUONG_DAN_NOP_DATN.md) theo thông báo của khoa.
- [Poster phản biện dạng PowerPoint](poster/Poster_DATN_52300024_52300029.pptx) dùng để nộp trên ELIT. [Xem trước poster](poster/Poster_DATN_52300024_52300029_xem_truoc.png).
- [Phiếu theo dõi tiến độ và phiếu chấm điểm của hai thành viên](phieu/) có bản Word và PDF. Đây là bản làm việc chưa có xác nhận của giảng viên hướng dẫn.

## Tình trạng bản báo cáo

Bản `bdd06e94` đã cập nhật tên đề tài, tóm tắt tiếng Việt và tiếng Anh, phương pháp đánh giá cuốn chiếu, kết quả so sánh bốn mô hình và Phụ lục H. Bản xuất kiểm tra bằng Microsoft Word có **181 trang** gồm 16 trang đầu, 79 trang từ Chương 1 đến hết Chương 6, 6 trang tài liệu tham khảo và 80 trang phụ lục.

> **Cần xử lý trước khi nộp.** Theo [hướng dẫn trình bày của khoa](quy-dinh/Huong%20dan%20trinh%20bay%20khoa%20luan%20TN,%20do%20an%20TN.docx), phụ lục không được dày hơn phần chính. Với cách phân trang hiện tại, phụ lục A–H (trang 86–165) dài hơn sáu chương (trang 1–79) một trang. Cần rà soát nội dung, ngắt trang và kiểm tra lại trên bản xuất cuối cùng.

## Tra cứu kết quả nghiên cứu

| Vị trí trong báo cáo | Nội dung cần đối chiếu | Nguồn |
|---|---|---|
| Mục 3.4 và 4.5 | Dự báo lượng bán trong 24 giờ theo SKU và quy tắc đề xuất tồn chung hoặc chia riêng | [Mô hình bàn giao](../ai/forecast/hm_full/final/HANDOFF.md) · [Dịch vụ quyết định](../../apps/api/internal/modules/ai/stock_mode_service.go) |
| Bảng 4.8 và 5.10–5.12 | Thí nghiệm trên mẫu 8.505 SKU H&M và các cửa hàng Walmart trong M5, với 24 điều kiện mô phỏng | [Chọn chế độ tồn](../../ml-forecasting/ai01/out/KET_QUA_TEST.md) · [Chia lại hạn mức](../../ml-forecasting/ai02/out/KET_QUA_TEST.md) |
| Mục 4.6 (e), Bảng 5.13 và mục 6.2 | Đánh giá cuốn chiếu trên lịch sử H&M và kết luận về giá trị của dự báo | [Tổng hợp kết quả](../ai/forecast/hm_full/final/README.md) · [Kiểm định bốn phương pháp](../ai/forecast/hm_full/model22_significance/README.md) |
| Bảng H.1–H.3 | Bốn đợt đánh giá cuối, so sánh 7, 12, 22 và 27 đặc trưng, sai số dự báo | [So sánh đặc trưng](../ai/forecast/hm_full/feature_ablation/README.md) · [Kiểm định](../ai/forecast/hm_full/feature_significance/README.md) |
| Bảng H.4–H.7 | Mô phỏng tồn kho, lựa chọn hệ số quyết định và độ nhạy theo tỷ lệ chi phí | [Phương pháp](../ai/forecast/hm_full/model22_k_search/METHOD.md) · [Chọn k](../ai/forecast/hm_full/model22_k_search/README.md) · [Độ nhạy theo r](../ai/forecast/hm_full/model22_r_k_sensitivity/README.md) |

### Cách đọc Bảng 5.13

Nhóm dùng 31.788.324 dòng giao dịch H&M trong 734 ngày. Sau 62 ngày khởi động, nhóm dùng tám đợt đầu để chọn hệ số quyết định `k` và bốn đợt cuối để đánh giá. Mỗi đợt dài 56 ngày. Tỷ lệ chi phí `r = 3` là giả định dùng để chấm điểm. Mô phỏng có hai kênh, trễ đồng bộ 300 giây và không tự điều chuyển trong ngày.

| Phương pháp | WAPE | k đã chọn | Nhận vượt (chiếc) | Hụt giao ròng (chiếc) | Điểm thiệt hại |
|---|---:|---:|---:|---:|---:|
| Mean7 làm trơn | 79,57% | 30 | 894 | 457 | **3.139** |
| Hồi quy Poisson | 63,47% | 30 | 848 | 682 | 3.226 |
| Hồi quy nhị thức âm (NB2) | 65,28% | 15 | 900 | 1.180 | 3.880 |
| LightGBM kết hợp NB2 | **60,77%** | 5 | 1.080 | 170 | 3.410 |

- **Dự báo.** WAPE được tính trên 20.859.823 lượt SKU–ngày đủ lịch sử trong 224 ngày cuối. LightGBM với 22 đặc trưng giảm 18,80 điểm phần trăm so với Mean7. Riêng mô hình của đợt cuối được tích hợp vào OctoFlow có WAPE 62,36%.
- **Tồn kho.** Trên 8.976.149 yêu cầu đủ lịch sử, điểm bằng `r × số chiếc nhận vượt + hụt giao ròng so với luôn dùng chung`. Mean7 có điểm thấp nhất trong bốn cấu hình. [Chênh lệch 271 điểm giữa LightGBM và Mean7](../ai/forecast/hm_full/model22_k_search/PHAN_BIEN_MEAN7_LIGHTGBM.md) chưa có ý nghĩa thống kê ở mức 5%.
- **Phạm vi.** Kết quả trên là mô phỏng hồi cứu. Các Bảng 5.10–5.12 sử dụng mẫu và điều kiện khác. [Danh mục thử nghiệm 120 sản phẩm, 183 SKU](../data/catalog-hm/README.md) dùng để kiểm tra luồng tích hợp trên phần mềm.

## Việc còn lại trước khi nộp

- [ ] **Hạn mới theo email ngày 23/12/2026.** Nhập tên đề tài trên hệ thống sinh viên hết 25/12. Nộp bản mềm lên ELIT hết 27/12. Nộp bản cứng tại Văn phòng Khoa trước 11h00 ngày 29/12, khoa không nhận ngày 26 và 27/12. Xem [hướng dẫn nộp đồ án](HUONG_DAN_NOP_DATN.md).
- [ ] In hai mặt, 3 quyển, bìa giấy cứng trắng theo email của khoa. Trước khi in, đặt lề đối xứng với lề trong 3,5 cm và lề ngoài 2 cm.
- [ ] Rà soát tên đề tài và số liệu trên poster. Mã QR trỏ đến kho mã nguồn của nhóm. Trước khi công khai kho, rà soát và xử lý thông tin cá nhân trong `phieu/` ở cả bản hiện tại và lịch sử Git. Xóa tệp trong commit mới vẫn để lại bản cũ trong lịch sử. Kiểm tra quyền truy cập công khai bằng cách quét mã khi chưa đăng nhập trước buổi phản biện.
- [ ] Rút gọn và kiểm tra lại độ dài phụ lục trên bản xuất cuối.
- [ ] **Huy** chạy lại các thí nghiệm đồng bộ. Các mục 5.1–5.2 vẫn dùng hồ sơ thử nghiệm ngày 20/10/2026.
- [ ] **Huy** đọc `NOI_DUNG_DA_CAT.md` để xem lại các phần đã cắt.
- [ ] **Huy** đối chiếu nội dung phần đồng bộ với mã nguồn hiện tại.
- [ ] Hỏi thầy Vang có cần Mẫu 4-1 không, vì mẫu báo cáo CNTT của khoa chỉ có Mẫu 4-2. Nếu không cần thì xóa trang đó.
- [ ] Kiểm tra đạo văn, kết quả phải dưới 20%.
- [ ] Hỏi khoa có cần nộp kèm đĩa CD hoặc USB không. Tài liệu của khoa có Mẫu 10 là nhãn đĩa CD.
- [ ] Ký tay vào bản in ở Lời cảm ơn và Lời cam đoan. Không dùng chữ ký đánh máy.
- [ ] Nếu chụp lại ảnh giao diện thì sửa ngày ghi trong Phụ lục F. Ảnh hiện tại chụp trên dữ liệu demo ngày 20/12/2026.

## Cách cùng sửa báo cáo Word

Git không tự gộp được nội dung hai bản Word. Mỗi lần, nhóm nên để **một người** chỉnh sửa báo cáo.

1. Báo cho nhóm biết chương hoặc phụ lục sắp sửa.
2. Kiểm tra nhánh bằng `git status -sb`. Khi đang ở `hm-ai01-merged` và không có thay đổi cục bộ cần giữ, chạy `git pull --ff-only` trước khi mở Word.
3. Sau khi sửa, nhấn **Ctrl+A** rồi **F9**, chọn cập nhật toàn bộ mục lục và kiểm tra danh mục bảng, hình, số trang. Lưu và đóng Word.
4. Từ thư mục gốc của dự án, chạy các lệnh dưới đây để chỉ commit báo cáo. Thay nội dung thông điệp cho phù hợp với phần đã sửa.
5. Sau khi đẩy bản mới, báo cho nhóm biết để người tiếp theo cập nhật.

```bash
git add -- docs/bao-cao/Bao-cao-tot-nghiep.docx
git commit --only -m "docs(bao-cao): cập nhật số liệu đồng bộ ở mục 5.1" -- docs/bao-cao/Bao-cao-tot-nghiep.docx
git push
```

Nếu hai người cùng sửa, hãy **lưu riêng cả hai bản trước khi xử lý xung đột**. Mở **Review → Compare** trong Word để đối chiếu, hợp nhất phần cần giữ rồi kiểm tra lại định dạng. Nếu chỉ góp ý, dùng **Review → New Comment** hoặc bình luận trên pull request.

Để xem lịch sử báo cáo, chạy `git log --oneline -- docs/bao-cao/Bao-cao-tot-nghiep.docx`. Bản nhóm ngày 20/12/2026 nằm tại `c520d1fb`, bản trước khi bổ sung nghiên cứu H&M nằm tại `b77f8dd1`.

## Quy định trình bày cần giữ (QĐ 2284/2020)

- **Trang và chữ** — Khổ A4, lề trên 3,5 cm, dưới 3 cm, trái 3,5 cm, phải 2 cm. Dùng Times New Roman cỡ 13, giãn dòng 1,5. Số trang đặt giữa, phía trên.
- **Độ dài** — Nội dung chính từ 30 đến 80 trang theo cách tính của khoa. Phụ lục không được dày hơn phần chính. Khi cần rút gọn, ưu tiên xử lý nội dung trùng và khoảng trống do ngắt trang, giữ nguyên cỡ chữ và lề.
- **Tiêu mục** — Tối đa ba cấp, ví dụ 4.3.2. Mỗi nhóm có ít nhất hai tiểu mục.
- **Bảng và hình** — Nhắc đến từng bảng hoặc hình trong bài trước khi chèn. Đánh số theo chương. Đặt tên bảng phía trên và tên hình phía dưới. Sao chép chú thích cùng loại để giữ kiểu `ThesisTable` hoặc `ThesisFigure` và trường đánh số tự động.
- **Công thức** — Đánh số ở lề phải, ví dụ (5.7).
- **Chữ viết tắt** — Xếp theo thứ tự chữ cái. Viết đầy đủ khi dùng lần đầu, ví dụ “giao diện lập trình ứng dụng (API)”.
- **Tài liệu tham khảo** — Dùng APA, chia nhóm tiếng Việt và tiếng Anh, xếp theo thứ tự chữ cái trong từng nhóm. Ghi ngày truy cập cho tài liệu trên web. Trích dẫn dạng (Tác giả, năm), dùng “và cộng sự” từ ba tác giả trở lên.

## Tệp không đưa lên Git

- Dữ liệu bán hàng H&M thô, tệp `.env` và mật khẩu kênh bán.
- Tệp tạm của Word có dạng `~$*.docx`. Thư mục này đã có [quy tắc loại trừ](.gitignore).

## Bản thảo và tài liệu đối chiếu

| Tài liệu | Mục đích |
|---|---|
| [Báo cáo Chương 1, bản Word](Bao-cao-tot-nghiep-Chuong-1.docx) | Bản thảo Chương 1 dùng để đối chiếu. |
| [Báo cáo Chương 1, bản PDF](Bao-cao-tot-nghiep-Chuong-1.pdf) | Bản xuất của riêng Chương 1. |
| [Đề cương chi tiết](De-cuong-bao-cao-tot-nghiep.docx) | Khung cấu trúc và hướng dẫn viết ban đầu. |
| [Mã sơ đồ Mermaid](So-do-Mermaid.md) | Nguồn để sửa các sơ đồ kiến trúc và nghiệp vụ. |
| [Trình xem sơ đồ](Xem-so-do.html) | Mở trực tiếp trên trình duyệt để xem và xuất hình. |
| [Tra cứu API](Tra-cuu-API.html) | Phụ lục đối chiếu thao tác người bán với các đường dẫn trong mã nguồn. |
| [Gói đề cương và phụ lục](Bo-de-cuong-OctoFlow.zip) | Bản đóng gói của đề cương, trang tra cứu, sơ đồ và hình xuất. |
