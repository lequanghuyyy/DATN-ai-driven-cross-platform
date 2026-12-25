# Báo cáo đồ án tốt nghiệp OctoFlow

**Nghiên cứu và xây dựng nền tảng đồng bộ tồn kho đa kênh thích ứng dựa trên nhu cầu bằng học máy**

Đào Nguyễn Hoàng và Lê Quang Huy thực hiện dưới sự hướng dẫn của TS. Lê Văn Vang.

**[Mở báo cáo nộp, bản rút gọn 100 trang](Bao-cao-tot-nghiep.docx)** · [Câu hỏi chuẩn bị bảo vệ](CAU_HOI_BAO_VE.md) · [Quy định và mẫu của khoa](quy-dinh/) · [Nội dung đã cắt hoặc rút gọn](NOI_DUNG_DA_CAT.md)

Cả nhóm chỉnh sửa chung bản Word trên nhánh `main`. Bản đầy đủ, bản Chương 1 và đề cương ở cuối trang chỉ dùng để đối chiếu.

- [Hướng dẫn nộp đồ án và danh sách cần kiểm tra](HUONG_DAN_NOP_DATN.md) theo thông báo của khoa.
- [Poster phản biện dạng PowerPoint](poster/Poster_DATN_52300024_52300029.pptx) dùng để nộp trên ELIT. [Xem trước poster](poster/Poster_DATN_52300024_52300029_xem_truoc.png).
- [Dàn ý 18 slide](DAN_Y_SLIDE_BAO_VE.md) trình bày kết quả ở slide 12–13. [Kịch bản 24 slide](KICH_BAN_BAO_VE_OCTOFLOW.docx) và [60 câu hỏi phản biện](OctoFlow-60-cau-hoi-phan-bien.docx) dùng slide 16–18 cho cùng nội dung.
- [Phiếu theo dõi tiến độ và phiếu chấm điểm của hai thành viên](phieu/) có bản Word và PDF. Đây là bản làm việc chưa có xác nhận của giảng viên hướng dẫn.

## Tình trạng bản báo cáo

**[Bản nộp](Bao-cao-tot-nghiep.docx) có 100 trang**, gồm 2 trang bìa, 11 trang đầu (i–xi), 68 trang từ Chương 1 đến hết Chương 6, 6 trang tài liệu tham khảo và 13 trang phụ lục A, B. Báo cáo có 42 bảng, 23 hình và 49 tài liệu tham khảo. Phụ lục ngắn hơn phần chính, đúng hướng dẫn trình bày của khoa.

Khi bỏ 33 bảng, 12 hình và các tiêu đề đi kèm rồi dàn lại sáu chương theo định dạng gốc, phần nội dung còn 43 trang, đạt yêu cầu 30–80 trang. [Kết quả Turnitin ngày 24/12/2026](Bao-cao-tot-nghiep_turnitin.pdf) ghi nhận mức tương đồng 2% cho bản nộp trước khi đổi tên đề tài.

[Bản đầy đủ](Bao-cao-tot-nghiep_chua_rut_gon.docx) có phụ lục A–H, chỉ giữ để đối chiếu và không dùng để nộp. [Nội dung đã cắt](NOI_DUNG_DA_CAT.md) ghi lại phần lược bỏ khi rút gọn.

## Tra cứu kết quả nghiên cứu

| Vị trí trong báo cáo | Nội dung cần đối chiếu | Nguồn |
|---|---|---|
| Mục 3.4 và 4.5 | Dự báo lượng bán trong 24 giờ theo SKU và quy tắc đề xuất tồn chung hoặc chia riêng | [Mô hình bàn giao](../ai/forecast/hm_full/final/HANDOFF.md) · [Dịch vụ quyết định](../../apps/api/internal/modules/ai/stock_mode_service.go) |
| Bảng 5.10–5.12 | Thí nghiệm trên mẫu 8.505 SKU H&M và các cửa hàng Walmart trong M5, với 24 điều kiện mô phỏng | [Chọn chế độ tồn](../../ml-forecasting/ai01/out/KET_QUA_TEST.md) · [Chia lại hạn mức](../../ml-forecasting/ai02/out/KET_QUA_TEST.md) |
| Mục 4.6(e), Bảng 5.13, Hình 5.1 và mục 6.2 | So sánh bốn mô hình trên cùng 224 ngày H&M | [Sai số dự báo](../ai/forecast/hm_full/model22_significance/README.md) · [Mô phỏng cùng quy tắc](../ai/stock-mode/rolling224/README.md) · [Kiểm định](../ai/stock-mode/rolling224/paired.csv) |
| Phụ lục B, Bảng B.1–B.3 | Bốn đợt đánh giá cuối, so sánh 7, 12, 22 và 27 đặc trưng, sai số dự báo | [So sánh đặc trưng](../ai/forecast/hm_full/feature_ablation/README.md) · [Kiểm định](../ai/forecast/hm_full/feature_significance/README.md) |
| Phụ lục B, Bảng B.4–B.8 | Mô phỏng tồn kho, lựa chọn hệ số quyết định và độ nhạy theo tỷ lệ chi phí | [Phương pháp](../ai/forecast/hm_full/model22_k_search/METHOD.md) · [Chọn k](../ai/forecast/hm_full/model22_k_search/README.md) · [Độ nhạy theo r](../ai/forecast/hm_full/model22_r_k_sensitivity/README.md) |

### Cách đọc Bảng 5.13

Nhóm dùng 31.788.324 dòng giao dịch H&M trong 734 ngày. Sau 62 ngày khởi động là 12 đợt cuốn chiếu. Hai chỉ tiêu cùng xét bốn đợt cuối từ 12/02 đến 22/09/2020. WAPE dùng các mã đủ lịch sử. Mô phỏng chọn lại mẫu trước mỗi đợt, gồm 15.491 SKU và 3.123.316 yêu cầu gốc khi gộp.

| Dự báo | WAPE | k | Nhận vượt | Hụt giao ròng | Điểm trên 1.000 yêu cầu |
|---|---:|---:|---:|---:|---:|
| Mean7 | 79,57% | 5 | 28.971 | 7.961 | 0,31642 |
| Poisson | 63,47% | 5 | 28.582 | 7.311 | 0,31036 |
| NB2 | 65,28% | 5 | 29.225 | 7.587 | 0,31771 |
| LightGBM | 60,77% | 5 | 27.141 | 7.525 | 0,29665 |

Trong mô phỏng, bốn phương pháp dự báo lượng bán kỳ vọng. Tất cả dùng NB2 để tính rủi ro với cùng độ phân tán từng đợt, k = 5 và r = 3. Nhóm giữ nguyên quy tắc chia buổi sáng và không tự chuyển trong ngày. Các cột nhận vượt và hụt giao ròng cộng số chiếc qua 24 điều kiện × 4 lần lặp. Điểm bằng `1.000 × (3 × nhận vượt + hụt giao ròng so với luôn chung) / 299.838.336`. Điểm càng thấp càng tốt.

- **Dự báo.** WAPE được tính trên 20.859.823 lượt SKU–ngày đủ lịch sử trong 224 ngày cuối. LightGBM với 22 đặc trưng giảm 18,80 điểm phần trăm so với Mean7. Riêng mô hình của đợt cuối được tích hợp vào OctoFlow có WAPE 62,36%.
- **Phân bổ.** LightGBM giảm 0,01976 điểm trên 1.000 yêu cầu so với Mean7, tương đương **6,25%**. Mức giảm tính từ số đếm trước khi làm tròn, (94.874 − 88.948) / 94.874. Khoảng tin cậy 95% từ 5,02% đến 7,57%, p sau hiệu chỉnh Holm bằng 0,0006. LightGBM dẫn đầu ba trong bốn đợt.
- **Đối chiếu.** [Mức giảm 5,64%](../ai/stock-mode/evaluation/results.md) chỉ xét đợt 56 ngày cuối đã nằm trong kết quả gộp. [Chênh lệch +271 điểm](../ai/forecast/hm_full/model22_k_search/PHAN_BIEN_MEAN7_LIGHTGBM.md) ở Bảng B.5 thuộc phép thử chọn k riêng trên 8.976.149 yêu cầu, với trễ 300 giây. Khoảng tin cậy 95% của chênh lệch này từ −321 đến +828, chưa đủ để xếp hạng hai cấu hình.
- **Phạm vi.** Kết quả trên là mô phỏng hồi cứu. Các Bảng 5.10–5.12 sử dụng mẫu và điều kiện khác. [Danh mục thử nghiệm 120 sản phẩm, 183 SKU](../data/catalog-hm/README.md) dùng để kiểm tra luồng tích hợp trên phần mềm.

## Việc còn lại trước khi nộp

Cập nhật ngày 24/12/2026. Danh sách đầy đủ nằm trong [hướng dẫn nộp đồ án](HUONG_DAN_NOP_DATN.md).

- [x] Rút gọn báo cáo, phụ lục ngắn hơn phần chính.
- [x] Đặt lề đối xứng với lề trong 3,5 cm và lề ngoài 2 cm để in hai mặt.
- [x] Kiểm tra đạo văn cho bản trước khi đổi tên đề tài, kết quả 2% (yêu cầu dưới 20%).
- [x] Cập nhật phiếu theo dõi tiến độ đến 24/12 và phiếu chấm điểm theo số liệu bản rút gọn.
- [ ] **Hạn theo email ngày 23/12/2026.** Nhập tên đề tài trên hệ thống sinh viên hết 25/12. Nộp bản mềm lên ELIT hết 27/12. Nộp bản cứng tại Văn phòng Khoa trước 11h00 ngày 29/12, khoa không nhận ngày 26 và 27/12.
- [ ] In hai mặt, 3 quyển, bìa giấy cứng trắng theo email của khoa.
- [ ] Mã QR trên poster trỏ đến kho mã nguồn của nhóm. Ngày 24/12/2026 kho còn để riêng tư nên người chưa được mời sẽ không mở được. Trước khi công khai kho, rà soát thông tin cá nhân trong `phieu/` và khóa bí mật ở cả bản hiện tại lẫn lịch sử Git. Quét thử mã khi chưa đăng nhập trước buổi phản biện.
- [ ] Hỏi thầy Vang có cần bổ sung trang Mẫu 4-1 không, vì mẫu báo cáo CNTT của khoa chỉ có Mẫu 4-2.
- [ ] Hỏi khoa có cần nộp kèm đĩa CD hoặc USB không. Tài liệu của khoa có Mẫu 10 là nhãn đĩa CD.
- [ ] Ký tay vào bản in ở Lời cảm ơn và Lời cam đoan. Không dùng chữ ký đánh máy.

## Cách cùng sửa báo cáo Word

Git không tự gộp được nội dung hai bản Word. Mỗi lần, nhóm nên để **một người** chỉnh sửa báo cáo.

1. Báo cho nhóm biết chương hoặc phụ lục sắp sửa.
2. Kiểm tra nhánh bằng `git status -sb`. Khi đang ở `main` và không có thay đổi cục bộ cần giữ, chạy `git pull --ff-only` trước khi mở Word.
3. Sau khi sửa, nhấn **Ctrl+A** rồi **F9**, chọn cập nhật toàn bộ mục lục và kiểm tra danh mục bảng, hình, số trang. Lưu và đóng Word.
4. Từ thư mục gốc của dự án, chạy các lệnh dưới đây để chỉ commit báo cáo. Thay nội dung thông điệp cho phù hợp với phần đã sửa.
5. Sau khi đẩy bản mới, báo cho nhóm biết để người tiếp theo cập nhật.

```bash
git add -- docs/bao-cao/Bao-cao-tot-nghiep.docx
git commit --only -m "docs(bao-cao): cập nhật số liệu đồng bộ ở mục 5.1" -- docs/bao-cao/Bao-cao-tot-nghiep.docx
git push
```

Nếu hai người cùng sửa, hãy **lưu riêng cả hai bản trước khi xử lý xung đột**. Mở **Review → Compare** trong Word để đối chiếu, hợp nhất phần cần giữ rồi kiểm tra lại định dạng. Nếu chỉ góp ý, dùng **Review → New Comment** hoặc bình luận trên pull request.

Để xem lịch sử bản nộp, chạy `git log --oneline -- docs/bao-cao/Bao-cao-tot-nghiep.docx docs/bao-cao/Bao-cao-tot-nghiep-rut-gon.docx`. Trong lịch sử bản đầy đủ, bản nhóm ngày 20/12/2026 nằm tại `c520d1fb`, bản trước khi bổ sung nghiên cứu H&M nằm tại `b77f8dd1`.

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
| [Báo cáo đầy đủ](Bao-cao-tot-nghiep_chua_rut_gon.docx) | Bản đối chiếu có phụ lục A–H, đã cập nhật thí nghiệm 224 ngày. Không dùng để nộp. |
| [Báo cáo Chương 1, bản Word](Bao-cao-tot-nghiep-Chuong-1.docx) | Bản thảo Chương 1 dùng để đối chiếu. |
| [Báo cáo Chương 1, bản PDF](Bao-cao-tot-nghiep-Chuong-1.pdf) | Bản xuất của riêng Chương 1. |
| [Đề cương chi tiết](De-cuong-bao-cao-tot-nghiep.docx) | Khung cấu trúc và hướng dẫn viết ban đầu. |
| [Mã sơ đồ Mermaid](So-do-Mermaid.md) | Nguồn để sửa các sơ đồ kiến trúc và nghiệp vụ. |
| [Trình xem sơ đồ](Xem-so-do.html) | Mở trực tiếp trên trình duyệt để xem và xuất hình. |
| [Tra cứu API](Tra-cuu-API.html) | Phụ lục đối chiếu thao tác người bán với các đường dẫn trong mã nguồn. |
| [Gói đề cương và phụ lục](Bo-de-cuong-OctoFlow.zip) | Bản đóng gói của đề cương, trang tra cứu, sơ đồ và hình xuất. |
