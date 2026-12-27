# Báo cáo đồ án tốt nghiệp OctoFlow

**Nghiên cứu và xây dựng nền tảng đồng bộ tồn kho đa kênh thích ứng dựa trên dự báo nhu cầu bằng học máy**

Đào Nguyễn Hoàng và Lê Quang Huy thực hiện dưới sự hướng dẫn của TS. Lê Văn Vang.

**[Mở báo cáo nộp, bản 82 trang](Bao-cao-tot-nghiep-rut-gon.docx)** · [Câu hỏi chuẩn bị bảo vệ](CAU_HOI_BAO_VE.md) · [Quy định và mẫu của khoa](quy-dinh/) · [Nội dung đã cắt hoặc rút gọn](NOI_DUNG_DA_CAT.md)

Cả nhóm chỉnh sửa chung bản Word trên nhánh `main`. Bản Chương 1 và đề cương ở cuối trang chỉ dùng để đối chiếu.

- [Bộ file nộp ELIT](nop-elit/) gồm 8 file đã đặt tên sẵn: báo cáo Word và PDF, mã nguồn, dữ liệu, kết quả kiểm tra đạo văn, hai phiếu tiến độ và poster.
- [Hướng dẫn nộp đồ án và danh sách cần kiểm tra](HUONG_DAN_NOP_DATN.md) theo thông báo của khoa.
- [Poster phản biện dạng PowerPoint](poster/Poster_DATN_52300024_52300029.pptx) dùng để nộp trên ELIT. [Xem trước poster](poster/Poster_DATN_52300024_52300029_xem_truoc.png).
- [Phiếu theo dõi tiến độ và phiếu chấm điểm của hai thành viên](phieu/) có bản Word và PDF. PDF phiếu tiến độ của hai thành viên là bản có chữ ký ở cột GVHD, đã sửa lại tên đề tài. Phiếu chấm điểm chưa có chữ ký.

## Tình trạng bản báo cáo

**Bản nộp là [`Bao-cao-tot-nghiep-rut-gon.docx`](Bao-cao-tot-nghiep-rut-gon.docx), 82 trang:** hai trang bìa, 10 trang đầu (i–x), 61 trang từ Chương 1 đến hết Chương 6, 5 trang tài liệu tham khảo và 4 trang phụ lục. Báo cáo có 27 bảng, 15 hình và 39 tài liệu tham khảo. Các bảng và ảnh màn hình không in trong báo cáo nằm ở [phụ lục chi tiết](../ai/PHU_LUC_CHI_TIET.pdf).

Bản này cập nhật ngày 27/12/2026. Bản 115 trang được rút còn 82 trang theo yêu cầu tối đa 80–85 trang. Báo cáo gọi các chức năng AI bằng tên: dự báo nhu cầu 24 giờ, chọn chế độ tồn và chia hạn mức (hai chức năng được nghiên cứu), ghép SKU giữa các kênh và các chức năng AI phụ ở Bảng 4.6. Đánh giá khi quầy là một nơi bán nằm ở mục 3.4, 4.5, 4.6 phần g và 5.3 phần h, Bảng 5.7–5.8. Mục 4.7 nêu phạm vi phần mềm và liên hệ với nghiên cứu. Các số liệu về API, chế độ áp dụng gợi ý và kiểm thử đã đối chiếu lại với mã nguồn. Trang ii là trang chữ ký của người hướng dẫn, Chủ tịch Hội đồng và Trưởng khoa theo mẫu bìa của khoa, để trống để ký tay. Tên đề tài theo bản đã duyệt trên hệ thống của trường, mọi trang cùng lề trái 3,5 cm và lề phải 2 cm. Kết quả kiểm tra đạo văn ngày 24/12/2026 trên bản trước đó là 2%, xem [file Turnitin](Bao-cao-tot-nghiep_turnitin.pdf).

[`Bao-cao-tot-nghiep.docx`](Bao-cao-tot-nghiep.docx) có cùng nội dung với bản nộp. Bản 181 trang và bản 115 trang (commit `50e1eb92`) còn trong lịch sử Git của tệp này. [Nội dung đã cắt](NOI_DUNG_DA_CAT.md) ghi lại phần lược bỏ khi rút gọn.

## Tra cứu kết quả nghiên cứu

| Vị trí trong báo cáo | Nội dung cần đối chiếu | Nguồn |
|---|---|---|
| Mục 3.4 và 4.5 | Dự báo lượng bán trong 24 giờ theo SKU và quy tắc đề xuất tồn chung hoặc chia riêng | [Mô hình bàn giao](../ai/forecast/hm_full/final/HANDOFF.md) · [Dịch vụ quyết định](../../apps/api/internal/modules/ai/stock_mode_service.go) |
| Mục 4.7, Bảng 4.6–4.7 | Chức năng nào đã chạy, chức năng nào cần điều kiện, phần nghiên cứu nào đã vào phần mềm | [Chế độ áp dụng gợi ý](../../apps/api/internal/modules/ai/settings.go) · [Chọn chế độ khi nhập hàng](../../apps/api/internal/modules/ai/stock_mode_service.go) |
| Bảng 5.2–5.4 | Thí nghiệm trên mẫu 8.505 SKU H&M và các cửa hàng Walmart trong M5, với 24 điều kiện mô phỏng | [Chọn chế độ tồn](../../ml-forecasting/ai01/out/KET_QUA_TEST.md) · [Chia lại hạn mức](../../ml-forecasting/ai02/out/KET_QUA_TEST.md) |
| Mục 4.6 (g), Bảng 5.7–5.8 | Đánh giá khi quầy là một nơi bán, theo độ trễ và số kênh trực tuyến | [Kết quả tính quầy](../ai/stock-mode/counter/README.md) · [Quy tắc đặt trước](../ai/stock-mode/counter/PROTOCOL.md) |
| Mục 4.6 (e), Bảng 5.5 và mục 6.2 | Đánh giá cuốn chiếu trên lịch sử H&M và kết luận về giá trị của dự báo | [Tổng hợp kết quả](../ai/forecast/hm_full/final/README.md) · [Kiểm định bốn phương pháp](../ai/forecast/hm_full/model22_significance/README.md) |
| Phần III của [phụ lục chi tiết](../ai/PHU_LUC_CHI_TIET.pdf), Bảng III.1–III.4 | Ca kiểm thử theo từng yêu cầu, kết quả chạy ngày 27/12/2026, các nhóm bảng dữ liệu và trạng thái | [Mã kiểm thử API](../../apps/api/internal/) · [Migration](../../apps/api/db/migrations/) |
| Phụ lục A phần a, chi tiết ở Bảng II.1–II.3 của [phụ lục chi tiết](../ai/PHU_LUC_CHI_TIET.pdf) | Bốn đợt đánh giá cuối, so sánh 7, 12, 22 và 27 đặc trưng, sai số dự báo | [So sánh đặc trưng](../ai/forecast/hm_full/feature_ablation/README.md) · [Kiểm định](../ai/forecast/hm_full/feature_significance/README.md) |
| Phụ lục A phần b và c, Bảng A.1–A.3, chi tiết ở Bảng II.4–II.8 của [phụ lục chi tiết](../ai/PHU_LUC_CHI_TIET.pdf) | Mô phỏng tồn kho, lựa chọn hệ số quyết định và độ nhạy theo tỷ lệ chi phí | [Phương pháp](../ai/forecast/hm_full/model22_k_search/METHOD.md) · [Chọn k](../ai/forecast/hm_full/model22_k_search/README.md) · [Độ nhạy theo r](../ai/forecast/hm_full/model22_r_k_sensitivity/README.md) |

### Cách đọc Bảng 5.5 và Bảng A.1

Bảng 5.5 so sánh bốn mô hình khi cùng dùng phân phối NB2 và k = 5, trên 24 điều kiện mô phỏng. LightGBM có điểm thiệt hại 0,29665 trên 1.000 yêu cầu, thấp hơn 6,25% so với 0,31642 của Mean7. Luôn dùng chung tồn có 0,75498 điểm, nên riêng quy tắc phân bổ với Mean7 đã giảm 58,1%. [Quy trình và số đếm](../ai/stock-mode/rolling224/README.md). Bảng A.1 dưới đây là phép thử khác, trong đó mỗi phương pháp dùng hệ số k đã chọn riêng.

Nhóm dùng 31.788.324 dòng giao dịch H&M trong 734 ngày. Sau 62 ngày khởi động, nhóm dùng tám đợt đầu để chọn hệ số quyết định `k` và bốn đợt cuối để đánh giá. Mỗi đợt dài 56 ngày. Tỷ lệ chi phí `r = 3` là giả định dùng để chấm điểm. Mô phỏng có hai kênh, trễ đồng bộ 300 giây và không tự điều chuyển trong ngày.

| Phương pháp | WAPE | k đã chọn | Nhận vượt (chiếc) | Hụt giao ròng (chiếc) | Điểm thiệt hại |
|---|---:|---:|---:|---:|---:|
| Mean7 làm trơn | 79,57% | 30 | 894 | 457 | **3.139** |
| Hồi quy Poisson | 63,47% | 30 | 848 | 682 | 3.226 |
| Hồi quy nhị thức âm (NB2) | 65,28% | 15 | 900 | 1.180 | 3.880 |
| LightGBM kết hợp NB2 | **60,77%** | 5 | 1.080 | 170 | 3.410 |

- **Dự báo.** WAPE được tính trên 20.859.823 lượt SKU–ngày đủ lịch sử trong 224 ngày cuối. LightGBM với 22 đặc trưng giảm 18,80 điểm phần trăm so với Mean7 có làm trơn, và 4,30 điểm so với trung bình bảy ngày không làm trơn (65,07%). Riêng mô hình của đợt cuối được tích hợp vào OctoFlow có WAPE 62,36%.
- **Tồn kho.** Trên 8.976.149 yêu cầu đủ lịch sử, điểm bằng `r × số chiếc nhận vượt + hụt giao ròng so với luôn dùng chung`. Mean7 có điểm thấp nhất trong bốn cấu hình dùng k riêng. [Chênh lệch 271 điểm giữa LightGBM và Mean7](../ai/forecast/hm_full/model22_k_search/PHAN_BIEN_MEAN7_LIGHTGBM.md) chưa có ý nghĩa thống kê ở mức 5%.
- **Phạm vi.** Kết quả trên là mô phỏng hồi cứu. Các Bảng 5.2–5.4 sử dụng mẫu và điều kiện khác. [Danh mục thử nghiệm 120 sản phẩm, 183 SKU](../data/catalog-hm/README.md) dùng để kiểm tra luồng tích hợp trên phần mềm.

## Việc còn lại trước khi nộp

Cập nhật ngày 24/12/2026. Danh sách đầy đủ nằm trong [hướng dẫn nộp đồ án](HUONG_DAN_NOP_DATN.md).

- [x] Rút gọn báo cáo, phụ lục ngắn hơn phần chính.
- [x] Đặt cùng một lề cho mọi trang: trái 3,5 cm, phải 2 cm.
- [x] Rút báo cáo còn 82 trang, tối đa 80–85 trang.
- [x] Kiểm tra đạo văn, kết quả 2% (yêu cầu dưới 20%).
- [x] Cập nhật phiếu theo dõi tiến độ đến 24/12 và phiếu chấm điểm theo số liệu bản rút gọn.
- [ ] **Hạn theo email ngày 23/12/2026.** Nhập tên đề tài trên hệ thống sinh viên hết 25/12. Nộp bản mềm lên ELIT hết 27/12. Nộp bản cứng tại Văn phòng Khoa trước 11h00 ngày 29/12, khoa không nhận ngày 26 và 27/12.
- [ ] In hai mặt, 3 quyển, bìa giấy cứng trắng theo email của khoa.
- [ ] Mã QR trên poster trỏ đến kho mã nguồn của nhóm. Ngày 24/12/2026 kho còn để riêng tư nên người chưa được mời sẽ không mở được. Trước khi công khai kho, rà soát thông tin cá nhân trong `phieu/` và khóa bí mật ở cả bản hiện tại lẫn lịch sử Git. Quét thử mã khi chưa đăng nhập trước buổi phản biện.
- [x] Hồ sơ mô phỏng 224 ngày mà Phụ lục A dẫn tới đã có tại [`docs/ai/stock-mode/rolling224`](../ai/stock-mode/rolling224/).
- [ ] Hỏi khoa có cần nộp kèm đĩa CD hoặc USB không. Tài liệu của khoa có Mẫu 10 là nhãn đĩa CD.
- [ ] Xin chữ ký ở trang ii: thầy hướng dẫn trước khi nộp, Chủ tịch Hội đồng và Trưởng khoa sau khi bảo vệ.
- [ ] Ký tay vào bản in ở Lời cảm ơn và Lời cam đoan. Không dùng chữ ký đánh máy.

## Cách cùng sửa báo cáo Word

Git không tự gộp được nội dung hai bản Word. Mỗi lần, nhóm nên để **một người** chỉnh sửa báo cáo.

1. Báo cho nhóm biết chương hoặc phụ lục sắp sửa.
2. Kiểm tra nhánh bằng `git status -sb`. Khi đang ở `main` và không có thay đổi cục bộ cần giữ, chạy `git pull --ff-only` trước khi mở Word.
3. Sau khi sửa, nhấn **Ctrl+A** rồi **F9**, chọn cập nhật toàn bộ mục lục và kiểm tra danh mục bảng, hình, số trang. Lưu và đóng Word.
4. Từ thư mục gốc của dự án, chạy các lệnh dưới đây để chỉ commit báo cáo. Thay nội dung thông điệp cho phù hợp với phần đã sửa.
5. Sau khi đẩy bản mới, báo cho nhóm biết để người tiếp theo cập nhật.

```bash
git add -- docs/bao-cao/Bao-cao-tot-nghiep-rut-gon.docx
git commit --only -m "docs(bao-cao): cập nhật số liệu đồng bộ ở mục 5.1" -- docs/bao-cao/Bao-cao-tot-nghiep-rut-gon.docx
git push
```

Nếu hai người cùng sửa, hãy **lưu riêng cả hai bản trước khi xử lý xung đột**. Mở **Review → Compare** trong Word để đối chiếu, hợp nhất phần cần giữ rồi kiểm tra lại định dạng. Nếu chỉ góp ý, dùng **Review → New Comment** hoặc bình luận trên pull request.

Để xem lịch sử báo cáo, chạy `git log --oneline -- docs/bao-cao/Bao-cao-tot-nghiep-rut-gon.docx`. Trong lịch sử bản đầy đủ, bản nhóm ngày 20/12/2026 nằm tại `c520d1fb`, bản trước khi bổ sung nghiên cứu H&M nằm tại `b77f8dd1`.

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
| [Tra cứu API](Tra-cuu-API.html) | Đối chiếu thao tác người bán với các đường dẫn trong mã nguồn, chụp ngày 19/12/2026 với 294 cặp. Bản nộp có 316 cặp, xem mục 4.2.2 của báo cáo. |
| [Gói đề cương và phụ lục](Bo-de-cuong-OctoFlow.zip) | Bản đóng gói của đề cương, trang tra cứu, sơ đồ và hình xuất. |
