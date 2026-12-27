# Hướng dẫn nộp Đồ án tốt nghiệp – TDTU HK1/2026–2027 (nhóm 2 sinh viên)

Nguồn đã đối chiếu, cập nhật ngày 24/12/2026:
- **Email gia hạn** của Giáo vụ Khoa ngày 23/12/2026. Hạn ghi trong email này thay cho hạn cũ.
- Email của Giáo vụ Khoa (cô Trần Thị Thẩm Tuyến) ngày 25/11/2026, kèm email bổ sung ngày 27/11.
- QĐ 2284/2020, lưu trong `Docs/BaoCaoDoAn/`.

## Hạn nộp: tên đề tài hết 25/12, bản mềm hết 27/12, bản cứng 11h00 ngày 29/12/2026

| Việc | Thời gian | Ghi chú |
|---|---|---|
| Nộp bản cứng tại Văn phòng Khoa | Đến **11h00 thứ Ba 29/12** | Khoa **không nhận** ngày 26 và 27/12. Chỉ nhận hồ sơ đầy đủ. |
| Kiểm tra đạo văn | 17/12 – 27/12 | Email không ghi ngưỡng, nhưng QĐ 2284 yêu cầu **dưới 20%**. |
| Nhập tên đề tài trên hệ thống thông tin sinh viên, mục "Khóa luận/Môn thay thế tốt nghiệp", và báo GVHD duyệt | **Hết 25/12** | Bắt buộc. Cả hai sinh viên phải tự đăng nhập bằng tài khoản của mình. |
| Nộp hồ sơ lên ELIT | Hết 27/12 | Không gia hạn. Trường cúp điện cả ngày 27/12 nên nộp trước ngày đó. |

> Theo email: sinh viên không hoàn tất trên hệ thống KLTN và ELIT thì GVHD và GVPB không thấy bài, coi như **không có điểm GVHD và GVPB**.

## 1. Hồ sơ bản cứng

Nộp theo nhóm tại Văn phòng Khoa CNTT. Tất cả bỏ vào **1 túi hồ sơ bìa nút**, ghi rõ họ tên bên ngoài.

| Hồ sơ | SL | Yêu cầu theo email | Chữ ký GVHD |
|---|---|---|---|
| Quyển báo cáo | 3 | **In 2 mặt.** Không cần bìa mica mạ vàng. Bìa in giấy cứng màu trắng, không bìa kính. | Có xác nhận phê duyệt trên cả 3 quyển, ở trang "Cán bộ hướng dẫn khoa học". |
| Phiếu theo dõi tiến độ | 2 | Mỗi thành viên 1 phiếu, in hai mặt. Phiếu dài 3 trang nên cần 2 tờ, bấm lại với nhau. | Có xác nhận GVHD |
| Phiếu chấm điểm của GVHD | 2 | Mỗi sinh viên 1 phiếu. Phiếu 1 trang nên in một mặt. | **Bắt buộc** có chữ ký GVHD |
| Quyển check đạo văn | 1 | | Không yêu cầu |
| Tờ trình công nhận thành tích NCKH (bản scan) | Nếu có | Hồ sơ phải làm với cô Lê Thị Cẩm Giang **trước 05/12/2026**, nay đã qua hạn. Nhóm không có nên **bỏ qua**. | – |

**Tổng cộng:** 4 quyển (3 báo cáo + 1 đạo văn), 4 phiếu, 1 túi. Các phiếu để rời, không đóng chung vào báo cáo.

**Bản đã điền sẵn:** `phieu/`, có Word và PDF.

**Biểu mẫu và template (link lấy từ email):**
- [Thư mục biểu mẫu, gồm phiếu tiến độ và phiếu chấm điểm](https://drive.google.com/drive/folders/188R6hRGjDS2JMoyI6LEQOCmJpcdcjc2k)
- [Mẫu poster (.pptx)](https://docs.google.com/presentation/d/1Ng2_HE4jNTTIwQFGHyGHRUb9WJS3Xd0K/edit)
- [Quy định trình bày, template báo cáo và poster](https://drive.google.com/drive/folders/1sikiO1sd4kc_7p3zghtoT_JrYTYK-sUY)

### Trước khi in báo cáo hai mặt

Bản rút gọn **đã bật lề đối xứng** từ ngày 24/12/2026: lề trong 3,5 cm, lề ngoài 2 cm. Chỉ cần chọn in hai mặt, lật theo cạnh dài.
- QĐ 2284 viết cho in một mặt (lề trái 3,5 cm, lề phải 2 cm). Khi in hai mặt, lề đối xứng giữ phần lề rộng luôn nằm ở gáy.
- In thử vài tờ trước khi in cả 3 quyển để kiểm tra gáy và số trang.

## 2. Hồ sơ bản mềm

Bộ file gồm: file báo cáo (.doc/.pdf), source code, file data, file check đạo văn, phiếu theo dõi tiến độ, và **poster theo mẫu**.

| Thành phần | Ghi chú |
|---|---|
| Source code | Nén từ repo, nhưng **bỏ file `.env`** vì nó chứa khóa thật của Shopify, eBay, Lazada và WooCommerce. Bỏ luôn `node_modules`, `.venv` và các thư mục build. |
| Data | H&M và M5 lấy từ Kaggle: chỉ nộp link và script tải, không kèm file gốc. Dữ liệu demo do nhóm tự sinh thì kèm được. |
| Poster (.pptx) | Bản của nhóm: `poster/Poster_DATN_52300024_52300029.pptx`. Dùng thay cho file trình chiếu khi phản biện. Chỉ được tự do nội dung **trong ô ở giữa poster**, còn định dạng tổng thể phải giữ nguyên. Nộp lên ELIT dưới dạng .pptx. |

Nộp qua 2 hệ thống:

| Hệ thống | Việc cần làm |
|---|---|
| Hệ thống Quản lý KLTN/TTTN (trên hệ thống thông tin sinh viên) | Cập nhật tên đề tài, rồi báo GVHD duyệt. **Cả 2 sinh viên đều phải tự đăng nhập tài khoản cá nhân để nhập.** |
| ELIT | Nộp bộ file để GV phản biện xem trước. ELIT cũng là nơi tính điểm tự động và phân công GVPB. |

**Lưu ý về tên đề tài:**
- Khoa căn cứ vào hệ thống KLTN để ra quyết định lập hội đồng. Nếu tên đề tài sai, sinh viên phải chịu trách nhiệm trước hội đồng.
- Tên trên hệ thống phải là **"Nghiên cứu và xây dựng nền tảng đồng bộ tồn kho đa kênh thích ứng dựa trên dự báo nhu cầu bằng học máy"**, khớp với báo cáo và các phiếu.
- Nếu hệ thống vẫn để tên cũ "Phát triển phần mềm đa nền tảng…", phải trao đổi với thầy rồi sửa.

**Turnitin:** Hoàng đã được thêm vào lớp "ĐỒ ÁN TỐT NGHIỆP 2026-2027" (email ngày 20/12). Huy cần kiểm tra mình có nhận được email mời vào lớp chưa.

**Báo cáo tiến độ hằng tuần trên KLTN:**
- Email ngày 27/11 ghi có menu "Tiến độ" trên hệ thống KLTN, để nhập tiến độ theo tuần. Khoa sẽ thông báo sau thời điểm bắt đầu.
- Nên vào hệ thống xem đã mở chưa. Nếu đã mở, nhập theo nội dung phiếu tiến độ.

## 3. Những việc cần nhờ GVHD

- Xác nhận phê duyệt trên 3 quyển báo cáo.
- Xác nhận 2 phiếu theo dõi tiến độ.
- Chấm điểm và ký 2 phiếu chấm điểm.
- Trên hệ thống KLTN: duyệt tên đề tài và **xác nhận cho sinh viên tham gia phản biện lần 1**.

## 4. Checklist (5/21, cập nhật 24/12/2026)

**Hồ sơ bản cứng**
- [ ] Bật lề đối xứng, rồi in 3 quyển báo cáo hai mặt, bìa giấy cứng trắng
- [ ] In 2 phiếu theo dõi tiến độ (hai mặt)
- [ ] In 2 phiếu chấm điểm GVHD
- [ ] In 1 quyển check đạo văn
- [ ] Chuẩn bị túi bìa nút, ghi họ tên

**Xác nhận của GVHD**
- [ ] Xác nhận 3 quyển báo cáo
- [ ] Xác nhận 2 phiếu tiến độ
- [ ] Ký 2 phiếu chấm điểm
- [ ] Duyệt tên đề tài trên hệ thống KLTN
- [ ] Xác nhận cho phép phản biện

**Hồ sơ trực tuyến**
- [x] Check đạo văn trên Turnitin (dưới 20%): kết quả 2% ngày 24/12
- [x] Chuẩn bị file báo cáo: bản 115 trang ngày 27/12, Word và PDF
- [x] Chuẩn bị source code (đã bỏ `.env`) và data
- [x] Chuẩn bị file kết quả đạo văn
- [ ] Chuẩn bị file phiếu theo dõi tiến độ (bản đã ký)
- [x] Hoàn thành poster .pptx
- [ ] Cả 2 thành viên hoàn tất trên hệ thống KLTN
- [ ] Nộp đủ hồ sơ lên ELIT

**Nộp hồ sơ**
- [ ] Hai sinh viên ký ở Lời cảm ơn và Lời cam đoan trên cả 3 quyển
- [ ] Thầy hướng dẫn ký ở trang ii (Lời cam đoan đồ án tốt nghiệp) trên cả 3 quyển
- [ ] Kiểm tra đủ giấy tờ và chữ ký
- [ ] Nộp túi hồ sơ tại Văn phòng Khoa (trước 11h00 ngày 29/12, trừ ngày 26 và 27/12)

## 5. Sau khi nộp (theo email)

1. **Bước 1.** GVHD xác nhận tên đề tài và cho sinh viên tham gia phản biện lần 1. Khoa công bố danh sách nhóm đủ điều kiện và danh sách GVPB.
2. **Bước 2.** Sinh viên chủ động liên hệ GVPB để báo cáo; hình thức do GVPB quyết định. Sinh viên không đủ điều kiện (CCTA hoặc môn học theo cam kết), hoặc không được GVHD xác nhận, sẽ bị **0 điểm**.
3. **Bước 3.** GVPB chấm điểm và quyết định có cho ra hội đồng hay không. Nếu không cho, sinh viên chỉ có điểm GVHD và GVPB.
4. **Bước 4.** Bảo vệ trước hội đồng, dự kiến **13/01 – 18/01/2027**.
5. **Bước 5.** Công bố điểm trước **21/01/2027**.
6. **Sau khi bảo vệ** (theo QĐ 2284):
   - Sửa báo cáo theo góp ý của hội đồng.
   - Đóng bìa simili xanh dương đậm, chữ nhũ vàng.
   - Nộp cho Khoa 01 bản in và 01 thư mục file, đặt tên `MSSV_Họ tên`.

## Lưu ý

- **Năm trong email bị gõ nhầm:** email ghi lịch hội đồng "13/1/2026 – 18/1/2026" và công bố điểm "trước 21/1/2026"; đúng ra là năm 2027 (13/01/2027 là thứ Tư). Đầu email cũng ghi nhầm "học kỳ 2, năm học 2025–2026".
- **Lịch hội đồng chỉ là dự kiến:** email ghi "tùy theo tình hình thực tế".
