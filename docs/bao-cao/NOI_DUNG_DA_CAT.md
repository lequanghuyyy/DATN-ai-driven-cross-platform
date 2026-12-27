# Nội dung đã cắt hoặc rút gọn khỏi phần chính

Bản gốc: `Bao-cao-tot-nghiep.docx` ở commit đầu tiên của thư mục này (bản của nhóm ngày 20/12/2026). Bản mới: `Bao-cao-tot-nghiep.docx` hiện tại.

Mỗi mục ghi nguyên văn đoạn cũ. "Rút gọn" kèm câu mới thay vào. Số [..] là vị trí phần tử trong bản gốc, chỉ để đối chiếu.

Tổng: 211 đoạn xóa, 171 đoạn rút gọn.

Bảng đã xóa: Bảng 4.7 (các giai đoạn phân bổ, nay là một câu), Bảng 4.8 (trùng Bảng 2.1), Bảng 5.10 (trùng Bảng 2.2). Công thức đã xóa: (4.1)–(4.5), (4.7)–(4.10), (5.13)–(5.15); (4.6) đổi thành (4.1), (4.11) đổi thành (4.2). Công thức bị xóa chỉ có dạng hình, không ghi được nguyên văn ở đây; xem bản gốc.


## 1.1. Lý do chọn đề tài

- **Rút gọn** [226]: Kênh A nhận 4 đơn và hệ thống trung tâm (Core) xác nhận cả 4. Trong khi Core chỉ còn 1 chiếc, kênh B vẫn hiển thị 5 và nhận thêm 3 đơn. Nếu xử lý lần lượt, Core chỉ có thể xác nhận thêm 1 đơn. Cửa hàng đã nhận yêu cầu giao 7 chiếc, vượt số có thể giao 2 chiếc, dù số dư cuối tại Core bằng 0. Người bán cần liên hệ với hai khách bị ảnh hưởng.
  - **Thành:** Kênh A nhận 4 đơn và hệ thống trung tâm (Core) xác nhận cả 4. Khi Core chỉ còn 1 chiếc, kênh B vẫn hiển thị 5 và nhận thêm 3 đơn, nhưng Core chỉ xác nhận được thêm 1. Cửa hàng đã nhận yêu cầu giao 7 chiếc, vượt số có thể giao 2 chiếc dù số dư cuối tại Core bằng 0, và phải liên hệ hai khách bị ảnh hưởng.
- **Rút gọn** [227]: Nếu cấp hạn mức riêng gồm 3 chiếc cho A và 2 chiếc cho B, yêu cầu thứ tư tại A sẽ bị chặn ngay cả khi B chưa bán chiếc nào. Cách chia này giới hạn số áo mỗi bên được bán, đồng thời có thể làm người bán bỏ lỡ đơn khi nhu cầu tập trung ở một kênh. Để cấp thêm cho A quyền bán một chiếc, người bán cần xác minh B đã giảm hạn mức tương ứng. Đó là lý do đề tài xem xét cả việc ghi sổ tại kho và việc xác minh số lượng trên từng kênh.
  - **Thành:** Nếu cấp riêng 3 chiếc cho A và 2 chiếc cho B, yêu cầu thứ tư tại A bị chặn dù B chưa bán chiếc nào, nên người bán có thể bỏ lỡ đơn khi nhu cầu dồn về một kênh; muốn cấp thêm cho A một chiếc, người bán phải xác minh B đã giảm hạn mức tương ứng. Vì vậy, đề tài xem xét cả việc ghi sổ tại kho và việc xác minh số lượng trên từng kênh.

## 1.3. Đối tượng và phạm vi

- **Rút gọn** [235]: Đối tượng nghiên cứu. Đề tài khảo sát sự thay đổi số lượng có thể bán của một biến thể khi cửa hàng tiếp nhận đơn tại quầy hoặc qua kênh trực tuyến. Đơn vị theo dõi gồm biến thể nội bộ, nguồn tồn và các mặt hàng trên kênh đã được phép sử dụng nguồn tồn đó. Một mã do người bán đặt trên hai gian hàng chỉ là dấu hiệu để đối chiếu. Quyết định liên kết còn phụ thuộc vào tài khoản nguồn, thuộc tính sản phẩm và phiên bản danh mục được duyệt.
  - **Thành:** Đối tượng nghiên cứu. Đề tài khảo sát sự thay đổi số lượng có thể bán của một biến thể khi cửa hàng nhận đơn tại quầy hoặc qua kênh trực tuyến, với đơn vị theo dõi gồm biến thể nội bộ, nguồn tồn và các mặt hàng trên kênh được phép dùng nguồn tồn đó. Mã do người bán đặt trùng nhau trên hai gian hàng chỉ là dấu hiệu để đối chiếu; quyết định liên kết còn dựa vào tài khoản nguồn, thuộc tính sản phẩm và phiên bản danh mục được duyệt.
- **Rút gọn** [236]: Phạm vi chức năng. Với một cửa hàng và một kho logic, hệ thống quản lý biến thể, ghi nhận nhập hàng, giữ hàng, bán hàng, hủy đơn và đối soát tồn kho. Lượng có thể bán được tính bằng số lượng hiện có trừ phần đang giữ cho các đơn và phần dự phòng. Giao diện trên trình duyệt phục vụ nhân viên và quản trị viên. Cả hai vai trò có thể tạo đơn tại điểm bán (POS) khi có mạng và xem trước phương án phân bổ. Việc phê duyệt liên kết và khởi chạy phương án phân bổ thuộc quyền quản trị viên. Quyền đọc dữ liệu từ một gian hàng không tự động cho phép thay đổi tồn kho của gian hàng đó.
  - **Thành:** Phạm vi chức năng. Với một cửa hàng và một kho logic, hệ thống quản lý biến thể, nhập hàng, giữ hàng, bán hàng, hủy đơn và đối soát tồn kho; lượng có thể bán bằng số lượng hiện có trừ phần đang giữ cho các đơn và phần dự phòng. Nhân viên và quản trị viên dùng giao diện trình duyệt để tạo đơn tại điểm bán (POS) khi có mạng và xem trước phương án phân bổ, còn phê duyệt liên kết và khởi chạy phân bổ thuộc quyền quản trị viên.
- **Rút gọn** [237]: Phạm vi kết nối. Trong mã định tuyến đồng bộ tồn, Shopify dùng môi trường thử nghiệm, WooCommerce dùng môi trường phát triển. Bộ kết nối Lazada và Tiki mang nhãn môi trường vận hành chính thức. Mỗi kết nối còn phụ thuộc vào cấu hình và quyền ghi. Bộ mô phỏng tạo tình huống kiểm thử cục bộ, tách biệt với các sàn.
  - **Thành:** Phạm vi kết nối. Đề tài khảo sát bộ kết nối Shopify, WooCommerce, Lazada và Tiki, mỗi kết nối còn phụ thuộc vào cấu hình và quyền ghi (mục 2.2); bộ mô phỏng tạo tình huống kiểm thử cục bộ, tách biệt với các sàn.
- **Rút gọn** [238]: Giới hạn xác minh. Với WooCommerce, hồ sơ ghi nhận thao tác đọc và kiểm thử cơ sở dữ liệu, còn chuỗi đặt hàng đến cập nhật tồn chưa được kiểm thử trong đợt đó. Lần kiểm tra Shopify ngày 17/12/2026 xác minh cấu hình nhận thông báo. Cùng đợt, dữ liệu Lazada có nhiều kho nên chưa xác định được số lượng cần đồng bộ. Tài liệu tích hợp Tiki yêu cầu xác minh quyền ghi cho từng tài khoản bán hàng. Các kiểm thử cục bộ chưa xác nhận được việc ghi tồn trên tài khoản thực.
  - **Thành:** Giới hạn xác minh. Với các kênh thực, hồ sơ hiện có mới ghi nhận thao tác đọc, cấu hình nhận thông báo hoặc kiểm thử cục bộ; việc ghi tồn trên tài khoản bán hàng thực chưa được xác nhận.

## 1.4. Phương pháp nghiên cứu

- **Rút gọn** [241]: Phân tích và thiết kế. Đề tài sử dụng cách tiếp cận nghiên cứu tình huống, lấy vòng đời của một dòng hàng làm đơn vị phân tích. Mỗi tình huống xác định tác nhân, điều kiện ban đầu, thao tác được phép và trạng thái sau giao dịch. Đối với một đơn từ kênh, ba mốc được tách riêng là lúc kênh tiếp nhận, lúc Core xác nhận hoặc từ chối và lúc đọc lại số tồn ở đích. Cách tách này giúp phân biệt một đơn bị từ chối ngay khi đặt với một đơn kênh đã nhận nhưng kho không đủ hàng.
  - **Thành:** Phân tích và thiết kế. Đề tài dùng cách tiếp cận nghiên cứu tình huống với đơn vị phân tích là vòng đời của một dòng hàng; mỗi tình huống xác định tác nhân, điều kiện ban đầu, thao tác được phép và trạng thái sau giao dịch. Với đơn từ kênh, ba mốc kênh tiếp nhận, Core xác nhận hoặc từ chối và đọc lại số tồn ở đích được tách riêng, để phân biệt đơn bị từ chối ngay khi đặt với đơn kênh đã nhận nhưng kho không đủ hàng.
- **Xóa** [242]: Hiện thực và truy vết. Tại quầy, giao diện gửi giỏ hàng cùng khóa nhận diện lần bán đến giao diện lập trình ứng dụng (API) qua yêu cầu POST /api/v1/orders. Dịch vụ xử lý đơn viết bằng Go đối chiếu khóa và nội dung yêu cầu. Nếu lệnh đã hoàn tất, việc gửi lại đúng nội dung cho phép lấy kết quả cũ. Nếu nội dung thay đổi nhưng khóa giữ nguyên, dịch vụ báo xung đột. Đối với đơn từ kênh, hệ thống còn phân biệt cửa hàng, kênh và mã đơn bên ngoài. Điều này đặc biệt cần thiết khi thông báo có thể đến lặp hoặc sai thứ tự, như trường hợp Shopify mô tả (Shopify, n.d.-a).
- **Xóa** [243]: Khi tạo đơn mới, dịch vụ lấy khóa trên các dòng số dư theo thứ tự mã định danh biến thể, kiểm tra số lượng, giữ hàng rồi xác nhận bán trong giao dịch. PostgreSQL duy trì khóa cập nhật đến khi giao dịch kết thúc. Trong chế độ đồng bộ theo sự kiện, hệ thống ghi sự kiện thay đổi tồn trong cùng giao dịch. Sau khi giao dịch hoàn tất, tiến trình nền kiểm tra phiên bản và gửi số lượng cho từng đích. Như vậy, thao tác khóa tại kho không ngăn được một kênh bên ngoài tiếp tục nhận đơn trong lúc chờ cập nhật (PostgreSQL Global Development Group, n.d.-a).
- **Rút gọn** [244]: Kiểm chứng phần mềm. Mỗi trường hợp được đối chiếu bằng mã yêu cầu, số dư trước và sau, biên nhận đơn, phiên bản tồn và kết quả đọc lại. Đối với liên kết danh mục, bằng chứng gồm quyết định duyệt và phiên bản nguồn. Đối với điều chuyển, cần đối chiếu thời điểm xác minh giảm với thời điểm bắt đầu tăng. Một lần gửi thành công nhưng chưa đọc lại được số tồn ở đích vẫn được xếp vào nhóm chưa xác minh. Kết quả chỉ được ghi nhận trong phạm vi của lần chạy có hồ sơ.
  - **Thành:** Hiện thực và kiểm chứng. Hệ thống được hiện thực bằng Go và PostgreSQL. Đơn tại quầy mang khóa nhận diện lần bán: gửi lại đúng nội dung thì nhận kết quả cũ, đổi nội dung mà giữ khóa thì bị báo xung đột; đơn từ kênh được phân biệt theo cửa hàng, kênh và mã đơn bên ngoài. Mỗi trường hợp được đối chiếu bằng mã yêu cầu, số dư trước và sau, biên nhận đơn, phiên bản tồn và kết quả đọc lại; lần gửi thành công nhưng chưa đọc lại được số tồn ở đích vẫn được xếp vào nhóm chưa xác minh.

## 1.5. Ý nghĩa thực tiễn và đóng góp

- **Rút gọn** [247]: Ý nghĩa đối với người bán. Khi khách cho biết đã đặt hàng thành công nhưng nhân viên không tìm thấy hàng, thông tin cần tra cứu đầu tiên là mã đơn trên kênh và biến thể mà đơn đó sử dụng. Nếu đơn chưa được liên kết với đúng biến thể, nhân viên cần kiểm tra danh mục. Nếu kênh đã nhận đơn khi số hiển thị còn cũ, người bán cần xác định phần thiếu và những khách bị ảnh hưởng. Hai tình huống có cùng biểu hiện tại quầy nhưng đòi hỏi hai cách xử lý khác nhau.
  - **Thành:** Ý nghĩa đối với người bán. Khi khách báo đã đặt hàng thành công mà nhân viên không tìm thấy hàng, người bán cần tra mã đơn trên kênh và biến thể của đơn đó. Đơn chưa liên kết đúng biến thể đòi hỏi kiểm tra danh mục, còn đơn được kênh nhận khi số hiển thị còn cũ đòi hỏi xác định phần thiếu và khách bị ảnh hưởng, dù hai tình huống có cùng biểu hiện tại quầy.
- **Rút gọn** [248]: Đóng góp về thiết kế. Đề tài kết nối ba quyết định của người bán trong cùng một quy trình. Quyết định duyệt danh mục xác định mặt hàng nào được dùng chung số dư. Giao dịch bán xác định số lượng đã xuất cho một đơn. Kế hoạch phân bổ xác định mỗi kênh còn được bán bao nhiêu. Khi chuyển hạn mức, bước đọc lại số lượng đã giảm giúp phát hiện trường hợp phản hồi bị mất hoặc số trên kênh thay đổi trước khi tăng hạn mức ở nơi khác.
  - **Thành:** Đóng góp về thiết kế. Đề tài kết nối ba quyết định của người bán trong một quy trình: duyệt danh mục xác định mặt hàng nào được dùng chung số dư, giao dịch bán xác định số lượng đã xuất cho một đơn, còn kế hoạch phân bổ xác định mỗi kênh còn được bán bao nhiêu. Khi chuyển hạn mức, bước đọc lại phần đã giảm giúp phát hiện phản hồi bị mất hoặc số trên kênh đã đổi trước khi tăng hạn mức ở nơi khác.
- **Rút gọn** [249]: Đóng góp về kiểm chứng. Việc đối chiếu đơn theo nguồn giúp giải thích một kết quả dễ đọc sai. Trong kịch bản mô phỏng stale-channel ngày 20/10/2026 (UTC), mặt hàng mang mã SHOE-001-BLK-41 có số dư ban đầu là 20 đơn vị. Quầy bán 18 đơn vị trước lần đồng bộ kế tiếp. Kênh B vẫn hiển thị 10 và nhận 10 đơn, mỗi đơn một đơn vị. Core chỉ xác nhận 2 đơn từ B và từ chối 8 đơn. Tổng cộng có 3 giao dịch được xác nhận vì số này bao gồm cả lần bán trực tiếp. Khi số dư biến thể về 0, kho vẫn thiếu hàng cho 8 đơn đã nhận.
  - **Thành:** Đóng góp về kiểm chứng. Đối chiếu đơn theo nguồn giúp đọc đúng một kết quả dễ hiểu sai: trong kịch bản mô phỏng stale-channel, quầy bán 18 trong 20 đơn vị của SHOE-001-BLK-41 trước lần đồng bộ kế tiếp, còn kênh B vẫn hiển thị 10 và nhận 10 đơn. Core xác nhận 3 giao dịch, gồm lần bán tại quầy và 2 đơn từ B, và từ chối 8 đơn; khi số dư về 0, kho vẫn thiếu hàng cho 8 đơn đã nhận.
- **Rút gọn** [250]: Giới hạn. Lần chạy trên phiên bản 610b1b46 chỉ phản ánh tác động của độ trễ trong cấu hình mô phỏng đã thử. Tần suất xảy ra ở cửa hàng thực còn phụ thuộc vào nhịp phát sinh đơn, cách chia hạn mức và thời gian cập nhật trên từng kênh. Khi chưa có dữ liệu về đơn bị hủy, khả năng bổ sung hàng và lựa chọn thay thế của khách, chưa thể ước lượng thiệt hại doanh thu hay kết luận một cách phân bổ luôn tốt hơn.
  - **Thành:** Giới hạn. Kết quả trên chỉ phản ánh độ trễ trong cấu hình mô phỏng đã thử; tần suất ở cửa hàng thực còn phụ thuộc vào nhịp phát sinh đơn, cách chia hạn mức và thời gian cập nhật của từng kênh. Khi chưa có dữ liệu về đơn bị hủy, khả năng bổ sung hàng và lựa chọn thay thế của khách, chưa thể ước lượng thiệt hại doanh thu hay kết luận một cách phân bổ luôn tốt hơn.

## 2.1.1. Từ danh mục rời đến một biến thể

- **Rút gọn** [254]: Khi đưa một gian hàng mới vào hệ thống, người bán phải xác định từng mặt hàng trên gian đó sẽ lấy hàng từ đâu. Một trang bán áo thường cho phép chọn nhiều màu và cỡ. Đơn vị cần đối chiếu là lựa chọn cụ thể mà khách có thể đặt. Trong báo cáo, bản đăng (listing) chỉ bản ghi trên kênh dùng để liên kết lựa chọn ấy với biến thể trong kho. Một biến thể nội bộ có thể xuất hiện trên nhiều kênh với tên và mã khác nhau.
  - **Thành:** Khi đưa một gian hàng mới vào hệ thống, người bán phải xác định mỗi mặt hàng trên đó lấy hàng từ đâu, với đơn vị đối chiếu là lựa chọn màu và cỡ cụ thể mà khách có thể đặt. Trong báo cáo, bản đăng (listing) là bản ghi trên kênh liên kết lựa chọn ấy với biến thể trong kho; một biến thể nội bộ có thể xuất hiện trên nhiều kênh với tên và mã khác nhau.
- **Rút gọn** [255]: Xét ba bản đăng của cùng mẫu áo, cùng quy cách một chiếc và cùng hệ cỡ. Người bán đã kiểm tra màu và kích cỡ trên từng bản. Các mã ở khung dưới đây chỉ dùng để minh họa quá trình đối chiếu với SKU AO-DEN-M của Chương 1 (xem Bảng 2.1).
  - **Thành:** Xét ba bản đăng của cùng mẫu áo, cùng quy cách một chiếc và cùng hệ cỡ, đã được kiểm tra màu và cỡ; các mã trong Bảng 2.1 chỉ minh họa việc đối chiếu với SKU AO-DEN-M của Chương 1.
- **Rút gọn** [259]: Trước khi duyệt, cả A và B đều là ứng viên. Sau khi chuẩn hóa, “Black” và “Đen” cùng chỉ màu đen. Hai mã trên kênh khác nhau vẫn có thể cùng chỉ một biến thể. Ngược lại, dòng C trùng mã với B nhưng cỡ L mâu thuẫn với cỡ M đã được xác minh. Nếu chỉ ghép theo mã, đơn mua cỡ L sẽ trừ nhầm tồn cỡ M và làm sai số công bố ở cả A lẫn B.
  - **Thành:** Trước khi duyệt, cả A và B đều là ứng viên: sau khi chuẩn hóa, “Black” và “Đen” cùng chỉ màu đen, nên hai mã khác nhau vẫn có thể cùng chỉ một biến thể. Ngược lại, C trùng mã với B nhưng cỡ L mâu thuẫn với cỡ M đã xác minh; nếu chỉ ghép theo mã, đơn mua cỡ L sẽ trừ nhầm tồn cỡ M và làm sai số công bố ở cả A lẫn B.
- **Rút gọn** [260]: Quyết định liên kết còn gắn với phiên bản danh mục. Ví dụ, nếu người bán sửa cỡ trên B sau khi mở màn hình duyệt, quyết định dựa trên thông tin cũ cần đượckiểm tra lại. Khi xem trước cũng như khi phê duyệt, hệ thống kiểm tra quyết định có còn thuộc đúng phiên đối chiếu hay không. Quyền ghi tồn lên kênh vẫn phụ thuộc vào cấu hình kết nối và quyền của tài khoản bán hàng.
  - **Thành:** Quyết định liên kết còn gắn với phiên bản danh mục. Nếu người bán sửa cỡ trên B sau khi mở màn hình duyệt, quyết định dựa trên thông tin cũ cần được kiểm tra lại, cả khi xem trước lẫn khi phê duyệt.

## 2.1.2. Theo dõi một đơn qua ba sổ

- **Rút gọn** [262]: Một đơn hàng để lại ba loại dấu vết. Sổ đơn trên kênh cho biết người bán đã nhận yêu cầu nào của khách. Sổ đơn tại Core cho biết giao dịch nào đã được xử lý. Sổ kho cho biết số lượng có thể bán sau mỗi giao dịch. Khi đối soát, mỗi dòng đơn phải gắn được với đúng cửa hàng, kênh, mã đơn bên ngoài và biến thể.
  - **Thành:** Một đơn hàng để lại ba loại dấu vết: sổ đơn trên kênh cho biết người bán đã nhận yêu cầu nào, sổ đơn tại Core cho biết giao dịch nào đã được xử lý, sổ kho cho biết số lượng có thể bán sau mỗi giao dịch. Khi đối soát, mỗi dòng đơn phải gắn với đúng cửa hàng, kênh, mã đơn bên ngoài và biến thể.
- **Rút gọn** [263]: Hình 2.1 giữ nguyên thứ tự đặt mua ở Chương 1. Các lượt trên A diễn ra trước, tiếp đến là các lượt trên B. Mỗi đơn mua một chiếc. Hai phương án bắt đầu độc lập với cùng 5 chiếc, không có dự phòng, hàng giữ trước hay phần dành cho quầy.
  - **Thành:** Hình 2.1 giữ thứ tự đặt mua ở Chương 1 (các lượt trên A trước, rồi đến B, mỗi đơn một chiếc); hai phương án cùng bắt đầu với 5 chiếc, không có dự phòng, hàng giữ trước hay phần dành cho quầy.
- **Rút gọn** [267]: Ở phương án dùng chung, giả sử đơn thứ hai trên B có mã B-02. Kênh tiếp nhận đơn khi còn hiển thị số cũ. Chiếc cuối cùng vừa đủ cho đơn đầu trên B. Khi đối chiếu B-02, người bán thấy biên nhận ở kênh, lý do Core từ chối đơn là thiếu hàng và số dư giữ nguyên ở 0. Đơn thứ ba cũng có cùng kết quả.
  - **Thành:** Ở phương án dùng chung, chiếc cuối cùng chỉ đủ cho đơn đầu trên B; với đơn thứ hai và thứ ba, người bán thấy biên nhận ở kênh, lý do Core từ chối là thiếu hàng và số dư giữ nguyên ở 0.
- **Rút gọn** [268]: Với hạn mức riêng, yêu cầu thứ tư tại A bị chặn khi kho còn 2 chiếc dành cho B. Đến cuối chuỗi, B dùng cả 2 chiếc ấy. Kết quả là cả hai phương án đều bán được 5 chiếc, nhưng chỉ phương án dùng chung phát sinh 2 đơn đã nhận mà không thể giao. Lượt bị chặn khi A hết hạn mức cũng chưa chắc là doanh thu bị mất, vì số hàng đó đã được bán ở B.
  - **Thành:** Với hạn mức riêng, yêu cầu thứ tư tại A bị chặn khi kho còn 2 chiếc dành cho B, và B dùng hết 2 chiếc ấy. Cả hai phương án đều bán được 5 chiếc, nhưng chỉ phương án dùng chung phát sinh 2 đơn đã nhận mà không thể giao; lượt bị chặn tại A cũng chưa chắc là doanh thu bị mất, vì số hàng đó đã được bán ở B.
- **Rút gọn** [269]: Nếu không tìm thấy giao dịch bán ở Core, người bán còn phải kiểm tra trạng thái tiếp nhận. Một đơn thiếu liên kết hợp lệ có thể được giữ lại để xử lý sau, chưa đi tới bước kiểm tra số dư. Xếp tất cả các đơn này vào nhóm thiếu hàng sẽ làm sai kết quả đối soát.
  - **Thành:** Nếu không thấy giao dịch bán ở Core, người bán còn phải xem trạng thái tiếp nhận: đơn thiếu liên kết hợp lệ có thể đang được giữ lại, chưa đến bước kiểm tra số dư, nên không được xếp vào nhóm thiếu hàng.

## 2.2. So sánh kênh và môi trường

- **Rút gọn** [271]: Khả năng kết nối được xét theo từng thao tác. Bảng 2.2 ghi riêng chức năng có trong mã và kết quả được lưu trong hồ sơ. Ngày đi kèm kết quả là ngày kiểm tra. Khi chỉ có mã hoặc đặc tả, bảng ghi ngày đối chiếu 19/12/2026.
  - **Thành:** Khả năng kết nối được xét theo từng thao tác: Bảng 2.2 ghi riêng chức năng có trong mã và kết quả lưu trong hồ sơ, kèm ngày kiểm tra, hoặc ngày đối chiếu 19/12/2026 khi chỉ có mã hoặc đặc tả. Trong bảng, “đọc lại” là lần truy vấn sau thao tác ghi để xác minh đúng mặt hàng và số lượng tại đích; lần đọc trước khi ghi chưa đủ xác nhận kết quả cập nhật.
- **Xóa** [275]: Trong bảng, “đọc lại” chỉ lần truy vấn sau thao tác ghi nhằm xác minh đúng mặt hàng và số lượng tại đích. Một lần đọc trước khi ghi chưa đủ xác nhận kết quả cập nhật.
- **Xóa** [276]: Cập nhật số lượng tại từng địa điểm trên Shopify
- **Xóa** [277]: Bộ định tuyến so khớp mã kênh với môi trường đã đăng ký. Trong luồng ghi tồn, Shopify cần được bật, có cờ cho phép ghi tương ứng và chạy ngoài môi trường chính thức. Cờ ghi này mặc định tắt trong cấu hình Docker Compose. Việc cấp quyền trên tài khoản bán hàng là điều kiện riêng.
- **Xóa** [279]: Giả sử lần đọc đầu cho biết còn 5 chiếc và mục tiêu là 3. Nếu khách đặt một chiếc trước khi yêu cầu cập nhật tới nơi, giá trị 5 đã cũ. Kiểm tra giá trị trước khi ghi giúp phát hiện trường hợp này. Khi phản hồi bị mất, bộ kết nối đọc lại để phân biệt một lần ghi đã có hiệu lực với một lần chưa xác định được kết quả (Shopify, n.d.-b).
- **Xóa** [280]: Biên bản ngày 27/10/2026 ghi nhận các kiểm thử cục bộ, đồng thời nêu trở ngại về trạng thái bản đăng và theo dõi tồn. Ngày 17/12/2026, một SKU được đọc hai lần với cùng kết quả là 3. Phép kiểm tra này đi kèm thay đổi cấu hình nhận thông báo.Không có lệnh thay đổi số lượng giữa hai lần đọc, nên kết quả không xác nhận khả năng ghi tồn.
- **Xóa** [281]: Đối tượng và cách ghi số lượng trên WooCommerce và Lazada
- **Xóa** [283]: Với AO-DEN-M, phép kiểm tra có ý nghĩa là đọc lại đúng biến thể M dưới đúng sản phẩm cha. Nếu chỉ đọc trang sản phẩm và thấy trạng thái “còn hàng”, người bán vẫn chưa biết cỡ M còn bao nhiêu chiếc. Hơn nữa, đơn có thể đến qua thông báo từ cửa hàng hoặc qua lượt truy vấn bù. Việc cùng một đơn xuất hiện qua cả hai đường đòi hỏi đối chiếu định danh trước khi ghi nhận lần bán.
- **Xóa** [284]: Hồ sơ ngày 30/10/2026 ghi nhận 4 trường hợp kiểm thử tích hợp với PostgreSQL và một lượt đọc danh mục qua API REST. Các trường hợp này bao gồm nhận trùng đơn và đối soát. Quyền nhập đơn và quyền ghi tồn được bật riêng trong cấu hình. Chuỗi đặt hàng, ghi tồn rồi đọc lại trên cửa hàng kết nối chưa được thực hiện trong lần kiểm tra đó.
- **Xóa** [286]: Việc tính chênh lệch chỉ có ý nghĩa khi hai số cùng chỉ một phạm vi kho. Ngày 17/12/2026, dữ liệu của một mặt hàng tại Lazada trả về nhiều kho. Bộ kết nối không xác minh được lượng bán tương ứng với liên kết đang xét. Biên bản ghi nhận khônggửi lệnh điều chỉnh. Cộng gộp số dư các kho sẽ làm mất thông tin về nơi có quyền xuất hàng.
- **Xóa** [287]: Tiki, quầy bán và môi trường mô phỏng
- **Xóa** [289]: Hồ sơ ngày 13/12/2026 cho thấy cả 7 cặp SKU Tiki và mã hàng của người bán trên giao diện đều khớp với phản hồi API. Một bản nháp riêng có thể tra cứu qua mã yêu cầu nhưng chưa xuất hiện như biến thể thứ tám trong danh mục đã đăng. Kết quả này xác nhận thao tác đọc danh mục. Việc ghi tồn và đọc lại sau khi ghi vẫn cần bằng chứng riêng.
- **Xóa** [290]: Đơn Tiki có thể được tiếp nhận từ hàng đợi hoặc qua tác vụ lấy bổ sung. Với đơn đang xếp hàng và chờ người bán xác nhận, Tiki đã nhận yêu cầu mua của khách. Quy tắc tiếp nhận cho phép ghi nhận đơn ở trạng thái đã đặt. Việc chuyển sang đã xác nhận cần thông tin mới về từng dòng hàng. Đây là trường hợp cụ thể mà một biên nhận đơn chưa đủ chứng minh khả năng giao hàng.
- **Xóa** [291]: Tại quầy, nhân viên thao tác trực tiếp với Core. Nếu kết nối gián đoạn sau khi gửi giỏ hàng, lần gửi lại phải giữ nguyên khóa của lần bán và nội dung giỏ. Bằng chứng cần đối chiếu là mã đơn và biến động kho của chính giao dịch đó. Việc xác nhận đã thu tiền có bước xử lý riêng. Hồ sơ ngày 24/10/2026 ghi nhận kiểm tra giao diện và thanh toán nội bộ, chưa thử toàn bộ luồng bán tại quầy.
- **Xóa** [292]: Bộ mô phỏng cho phép tạo lỗi khi truyền dữ liệu và theo dõi lần thử lại. Hồ sơ ngày 24/10 ghi nhận kiểm thử trên cơ sở dữ liệu tách biệt, kể cả trường hợp phản hồi cũ về muộn. Kết quả này chưa phản ánh độ trễ mạng hay quyền truy cập của gian hàng thực.

## 2.3. Các hướng tiếp cận và khoảng trống

- **Rút gọn** [297]: Khi đồng bộ tự động được bật, hệ thống chọn một trong hai cơ chế xử lý. Theo kiến trúc hướng sự kiện (EDA), tiến trình nhận các bản ghi đến hạn, kiểm tra phiên bản và gửi theo từng đích. Với truy vấn định kỳ, mỗi chu kỳ chọn lại các bản đăng đủ điều kiện. Cả hai cần tránh cập nhật chồng lên kế hoạch phân bổ đang thực thi.
  - **Thành:** Đồng bộ tự động dùng kiến trúc hướng sự kiện (EDA) hoặc truy vấn định kỳ (mục 4.3.3); cả hai cần tránh cập nhật chồng lên kế hoạch phân bổ đang thực thi.
- **Rút gọn** [298]: Ngay cả khi hàng đợi đã hết việc, người bán vẫn cần đối soát để biết số lượng trên kênh có còn khớp với mục tiêu hay không. Trong phiên bản khảo sát, tiến trình đối soát định kỳ chỉ khởi chạy khi được bật riêng và ứng dụng chạy ngoài môi trường chính thức.
  - **Thành:** Ngay cả khi hàng đợi đã hết việc, người bán vẫn cần đối soát để biết số lượng trên kênh có còn khớp với mục tiêu hay không.

## 2.3.1. Khoảng trống giữa kết quả cục bộ và khả năng giao hàng

- **Rút gọn** [300]: Hai hồ sơ mô phỏng cho thấy vì sao phải theo dõi đến từng lần gửi. Ở kịch bản a-to-b, mỗi kênh nhận hạn mức ban đầu là 10. Một đơn mua 2 đơn vị trên A làm số dư giảm từ 20 xuống 18. Ở chu kỳ tiếp theo, hai kênh cùng báo lại 9 đơn vị cho phiên bản 4. B thay đổi hạn mức do chia lại nguồn tồn dù không phát sinh đơn.
  - **Thành:** Hai hồ sơ mô phỏng cho thấy vì sao phải theo dõi đến từng lần gửi. Ở kịch bản a-to-b, đơn mua 2 đơn vị trên A làm số dư giảm từ 20 xuống 18, và ở chu kỳ sau B cũng đổi hạn mức do nguồn tồn được chia lại dù B không có đơn. Ở kịch bản failure-recovery, một lần gửi lỗi truyền dữ liệu được tiếp nối bằng lần gửi đạt đúng số đích cho cùng bản đăng và phiên bản. Chỉ giữ kết quả cuối sẽ bỏ qua khoảng chờ, còn chỉ đếm lỗi sẽ bỏ qua việc đích đã phục hồi.
- **Xóa** [301]: Trong kịch bản failure-recovery, bản ghi số 9 cho thấy lỗi truyền dữ liệu. Bản ghi số 13 cho cùng bản đăng và phiên bản 4 ghi nhận kênh báo lại 9 đơn vị, đúng bằng số đích. Nếu chỉ giữ kết quả cuối, người đọc sẽ bỏ qua khoảng chờ giữa hai lần gửi. Nếu chỉ đếm lỗi, người đọc lại bỏ qua thông tin rằng đích đã phục hồi. Cả hai kịch bản đều dùng đồng bộ định kỳ.
- **Rút gọn** [302]: Các hồ sơ này chưa cho phép kết luận xử lý theo sự kiện nhanh hơn. Phép so sánh cần giữ cùng lịch đặt đơn, số bản đăng và tình huống lỗi. Thời gian sai lệch được tính từ lúc giao dịch kho hoàn tất. Mốc kết thúc là lần đầu đọc lại đúng số lượng tại đích cho phiên bản đang xét. Nếu xuất hiện phiên bản mới trước khi xác minh, phiên bản cũ được ghi nhận riêng. Các đích chưa xác minh lúc kết thúc quan sát được thống kê riêng.
  - **Thành:** Vì cả hai kịch bản đều dùng đồng bộ định kỳ, các hồ sơ này chưa cho phép kết luận xử lý theo sự kiện nhanh hơn; phép so sánh cần cùng lịch đặt đơn, số bản đăng và tình huống lỗi, với độ trễ đo theo quy tắc ở Bảng 3.1.
- **Rút gọn** [303]: Khi đánh giá hạn mức, đơn kênh đã nhận nhưng kho từ chối do thiếu hàng phải được tách khỏi lượt đặt bị chặn khi nơi khác còn phần chưa dùng. Trường hợp thứ hai cần có dấu vết của yêu cầu mua bị chặn và số dư tại cùng thời điểm. Danh sách đơn thành công không cho biết có bao nhiêu khách đã bị chặn. Khoảng trống này đặt ra yêu cầu mô tả rõ tính nhất quán, định danh và trạng thái xác minh trong phần cơ sở lý thuyết.
  - **Thành:** Khi đánh giá hạn mức, cần tách đơn kênh đã nhận nhưng kho từ chối do thiếu hàng khỏi lượt đặt bị chặn khi nơi khác còn phần chưa dùng; trường hợp sau cần dấu vết của yêu cầu bị chặn và số dư cùng thời điểm, vốn không có trong danh sách đơn thành công. Khoảng trống này đặt ra yêu cầu mô tả rõ tính nhất quán, định danh và trạng thái xác minh trong phần cơ sở lý thuyết.

## 3.1. Tồn khả dụng và tính nhất quán

- **Rút gọn** [307]: Trong hệ thống bán hàng đa kênh, một đơn vị hàng hóa có thể xuất hiện đồng thời trên nhiều gian hàng nhưng chỉ được sử dụng để thực hiện một nghĩa vụ giao hàng tại một thời điểm. Việc quản lý tồn kho vì vậy đòi hỏi sự phân biệt giữa số lượng hàng hiện có, số lượng đã được giữ cho khách hàng và số lượng còn được phép tiếp tục chào bán.
  - **Thành:** Trong bán hàng đa kênh, một đơn vị hàng có thể xuất hiện trên nhiều gian hàng nhưng chỉ dùng được cho một nghĩa vụ giao hàng tại một thời điểm. Vì vậy, cần phân biệt số lượng hiện có, số lượng đã giữ cho khách và số lượng còn được chào bán, đồng thời giữ tính nhất quán khi nhiều giao dịch cùng phát sinh, khi yêu cầu được gửi lại hoặc khi kênh chưa kịp phản ánh thay đổi tại kho trung tâm.
- **Xóa** [308]: Bên cạnh việc xác định đúng số lượng, hệ thống còn phải duy trì tính nhất quán khi nhiều giao dịch cùng phát sinh, khi một yêu cầu được gửi lại hoặc khi thông tin tồn kho trên các kênh chưa kịp phản ánh thay đổi tại kho trung tâm. Những vấn đề này tạo thành cơ sở cho việc xây dựng cơ chế quản lý tồn kho và đồng bộ dữ liệu của OctoFlow.

## 3.1.1. Tồn, giữ hàng và quyền bán

- **Rút gọn** [322]: Biểu thức (3.3) cho phép xác định số lượng tối đa mà kho còn có thể dành cho các giao dịch mới trước khi áp dụng những giới hạn riêng của từng kênh bán.
  - **Thành:** Biểu thức (3.3) cho biết số lượng tối đa kho còn có thể dành cho giao dịch mới, trước khi áp dụng giới hạn riêng của từng kênh.
- **Xóa** [323]: Trong mã nguồn OctoFlow, ba đại lượng , ,  tương ứng với các trường on_hand, reserved và safety_buffer của bảng inventory_balances. Hàm AvailableToSell() kiểm tra tính hợp lệ của các đại lượng trước khi thực hiện phép trừ. Trường hợp số lượng đang giữ và số lượng dự phòng vượt quá số lượng hiện có được xác định là tình trạng dữ liệu không nhất quán. Cách xử lý này giúp phân biệt trường hợp hết hàng hợp lệ với trường hợp số dư cần được kiểm tra lại. Một ràng buộc CHECK trong PostgreSQL có thể kiểm tra quan hệ giữa nhiều cột trên cùng một dòng số dư (PostgreSQL Global Development Group, n.d.-c).
- **Rút gọn** [326]: Như vậy, mặc dù trên sổ kho còn 8 chiếc áo, cửa hàng chỉ có thể tiếp tục nhận các giao dịch mới trong phạm vi 5 chiếc nếu chưa phát sinh thêm thay đổi.
  - **Thành:** Như vậy, dù sổ kho còn 8 chiếc áo, cửa hàng chỉ có thể nhận thêm giao dịch mới trong phạm vi 5 chiếc nếu chưa phát sinh thay đổi khác.
- **Rút gọn** [328]: Giữ hàng là nghiệp vụ dành trước một phần tồn kho cho một giao dịch trong khoảng thời gian xác định. Việc giữ hàng làm giảm khả năng tiếp nhận giao dịch mới, trong khi số lượng hàng hiện có trên sổ kho vẫn được bảo toàn.
  - **Thành:** Giữ hàng là nghiệp vụ dành trước một phần tồn kho cho một giao dịch trong khoảng thời gian xác định; việc giữ hàng làm giảm khả năng tiếp nhận giao dịch mới, trong khi số lượng hiện có trên sổ kho vẫn được bảo toàn.
- **Rút gọn** [336]: Trở lại ví dụ AO-DEN-M, nếu khách hàng hoàn tất giao dịch mua cả 2 chiếc áo đang giữ thì số lượng hiện có giảm từ 8 xuống 6, số lượng đang giữ giảm từ 2 xuống 0 và tồn dự phòng vẫn là 1. Số lượng còn có thể bán được xác định như sau.
  - **Thành:** Trở lại ví dụ AO-DEN-M, nếu khách hàng hoàn tất mua cả 2 chiếc áo đang giữ thì số lượng hiện có giảm từ 8 xuống 6, số lượng đang giữ giảm từ 2 xuống 0, tồn dự phòng vẫn là 1, và số lượng còn có thể bán là
- **Xóa** [342]: Các phép biến đổi trên được thể hiện trong cơ chế xử lý giữ hàng của OctoFlow. Khi xác nhận bán, hệ thống kiểm tra trạng thái lượt giữ, số lượng đang giữ và thời hạn hiệu lực. Đối với lượt giữ đã hết hạn, hệ thống thực hiện giải phóng số lượngtương ứng. Tiến trình xử lý các lượt giữ hết hạn cũng đối chiếu những bản ghi thực sự được chuyển trạng thái trước khi cập nhật số dư.
- **Rút gọn** [343]: Đối với một đơn bán mới tại quầy, quá trình giữ và xác nhận bán có thể diễn ra trong cùng một giao dịch cơ sở dữ liệu. Khi đó, nếu không có lượt giữ từ trước và các điều kiện bán đều được đáp ứng, kết quả cuối cùng của giao dịch là
  - **Thành:** Với một đơn bán mới tại quầy không có lượt giữ từ trước, việc giữ và xác nhận bán có thể diễn ra trong cùng một giao dịch cơ sở dữ liệu; khi các điều kiện bán đều được đáp ứng, kết quả cuối cùng của giao dịch là
- **Rút gọn** [345]: Sự khác biệt giữa biểu thức (3.8) và biểu thức (3.12) xuất phát từ trạng thái ban đầu của lượng hàng được bán. Một giao dịch sử dụng hàng đã giữ trước đó và một giao dịch bán mới có thể cùng làm giảm số lượng hiện có, nhưng mức thay đổi của tồn khả dụng phụ thuộc vào việc số lượng tương ứng đã được dành trước hay chưa.
  - **Thành:** Biểu thức (3.8) và (3.12) khác nhau ở trạng thái ban đầu của lượng hàng được bán. Cả hai giao dịch đều làm giảm số lượng hiện có, nhưng mức thay đổi của tồn khả dụng phụ thuộc vào việc số lượng tương ứng đã được dành trước hay chưa.
- **Xóa** [347]: Tồn khả dụng phản ánh khả năng đáp ứng của kho trung tâm. Số lượng được phép công bố trên từng kênh còn phụ thuộc vào chính sách phân phối quyền bán của cửa hàng.
- **Rút gọn** [348]: Trong phương thức sử dụng tồn chung, nhiều kênh có thể cùng hiển thị một số lượng hàng khả dụng. Giả sử hai kênh A và B cùng hiển thị 5 chiếc áo AO-DEN-M. Tổng số lượng hiển thị trên hai kênh là 10 chiếc, trong khi kho chỉ có khả năng đáp ứng thêm 5 chiếc. Do các kênh cùng sử dụng một nguồn hàng, phép cộng số lượng hiển thị không phản ánh tổng số lượng hàng thực tế mà cửa hàng có thể giao.
  - **Thành:** Tồn khả dụng phản ánh khả năng đáp ứng của kho trung tâm, còn số lượng công bố trên từng kênh phụ thuộc vào chính sách phân phối quyền bán. Khi dùng tồn chung, nếu A và B cùng hiển thị 5 chiếc AO-DEN-M thì tổng hiển thị là 10 trong khi kho chỉ đáp ứng thêm 5, nên phép cộng số hiển thị không phản ánh số hàng có thể giao.
- **Rút gọn** [354]: Phần chênh lệch giữa ngân sách trực tuyến và tổng hạn mức đã cấp có thể được giữ lại để phục vụ việc điều chỉnh sau đó. Vì vậy, phương án phân bổ không bắt buộc sử dụng toàn bộ ngân sách hiện có.
  - **Thành:** Phần chênh lệch giữa ngân sách trực tuyến và tổng hạn mức đã cấp có thể được giữ lại để điều chỉnh sau, nên phương án phân bổ không bắt buộc dùng hết ngân sách.
- **Rút gọn** [355]: Đối với POS, cần phân biệt hạn mức được cấp ban đầu, hạn mức còn lại sau các giao dịch bán và hạn mức dự kiến trong một phương án đang thay đổi. Trong OctoFlow, hàm PlanningRemaining() xác định phần số lượng cần dành cho POS dựa trên chế độ sử dụng kho và trạng thái chuyển đổi hạn mức.
  - **Thành:** Với POS, cần phân biệt hạn mức cấp ban đầu, hạn mức còn lại sau các lần bán và hạn mức dự kiến trong phương án đang thay đổi. Ở trạng thái ổn định, phần dành cho quầy bằng 0 nếu POS dùng tồn chung và bằng hạn mức còn lại nếu POS dùng hạn mức riêng; khi đang chuyển sang hạn mức riêng, phương án dùng hạn mức dự kiến, còn khi đang chuyển về dùng chung, phần dành cho POS bằng 0.
- **Xóa** [356]: Khi POS sử dụng tồn chung ở trạng thái ổn định, hệ thống không dành riêng một lượng hàng cho quầy. Khi POS sử dụng hạn mức riêng ở trạng thái ổn định, phần dành cho quầy được xác định bằng hạn mức còn lại. Nếu đang chuyển sang hạn mức riêng, hệ thống sử dụng hạn mức dự kiến để lập phương án. Trường hợp đang chuyển về chế độ dùng chung, phần dành riêng cho POS trong phương án mới bằng 0.
- **Rút gọn** [361]: Kết quả này cho thấy một giao dịch đã sử dụng phần hàng dành riêng cho POS không làm giảm thêm quyền bán đã dành cho các kênh trực tuyến, với điều kiện các thành phần khác của phương án giữ nguyên.
  - **Thành:** Như vậy, giao dịch dùng phần hàng dành riêng cho POS không làm giảm quyền bán đã dành cho các kênh trực tuyến, nếu các thành phần khác của phương án giữ nguyên.
- **Xóa** [362]: Trong quá trình chuyển đổi hạn mức, việc lưu một giá trị dự kiến chưa đồng nghĩa với việc POS được phép sử dụng ngay giá trị đó. Cơ chế kiểm tra bán hàng tại quầy từ chối giao dịch khi phương án đang ở trạng thái chờ chuyển đổi. Việc kích hoạt hạn mức mới phụ thuộc vào kết quả xác minh phương án, phiên bản số dư kho và phiên bản phân bổ tương ứng.

## 3.1.2. Giao dịch, phát lại và sự kiện

- **Rút gọn** [365]: Một giao dịch bán hàng có thể bao gồm nhiều thao tác liên quan đến số dư tồn kho, lượt giữ hàng, thông tin đơn hàng, chi tiết mặt hàng và lịch sử biến động. Nếu một phần thao tác được lưu thành công trong khi phần còn lại thất bại, dữ liệu giữa các thành phần có thể trở nên mâu thuẫn.
  - **Thành:** Một giao dịch bán hàng có thể gồm nhiều thao tác trên số dư, lượt giữ hàng, đơn hàng, chi tiết mặt hàng và lịch sử biến động; nếu chỉ một phần được lưu, dữ liệu giữa các thành phần có thể mâu thuẫn.
- **Rút gọn** [367]: Trong môi trường có nhiều người dùng, tính nguyên tử cần được kết hợp với cơ chế kiểm soát truy cập đồng thời. Xét trường hợp kho chỉ còn 1 chiếc áo AO-DEN-M khả dụng và hai nhân viên tại hai thiết bị cùng thực hiện giao dịch bán chiếc áo cuối cùng.
  - **Thành:** Trong môi trường nhiều người dùng, tính nguyên tử phải đi kèm kiểm soát truy cập đồng thời. Khi kho chỉ còn 1 chiếc AO-DEN-M và hai nhân viên cùng bán chiếc cuối, nếu cả hai giao dịch đều đọc được số khả dụng bằng 1 trước khi cập nhật thì cả hai có thể cùng chấp nhận đơn; vì vậy, cần kiểm soát thứ tự truy cập dòng số dư.
- **Xóa** [368]: Nếu cả hai giao dịch đều đọc được số lượng khả dụng bằng 1 trước khi cập nhật, mỗi giao dịch có thể đưa ra quyết định chấp nhận đơn dựa trên cùng một trạng thái ban đầu. Để xử lý tình huống này, hệ thống cần kiểm soát thứ tự truy cập dòng số dư tương ứng.
- **Rút gọn** [370]: Trong OctoFlow, dịch vụ tạo đơn sử dụng mức cô lập READ COMMITTED kết hợp với việc khóa các dòng số dư liên quan. Đối với đơn có nhiều biến thể, các dòng được khóa theo thứ tự tăng dần của variant_id. Việc thống nhất thứ tự lấy khóa giúp hạn chế tình trạng hai giao dịch cùng giữ một phần tài nguyên và chờ phần tài nguyên do giao dịch còn lại quản lý.
  - **Thành:** Trong OctoFlow, dịch vụ tạo đơn dùng mức cô lập READ COMMITTED và khóa các dòng số dư liên quan theo thứ tự tăng dần của định danh biến thể, tránh việc hai giao dịch mỗi bên giữ một phần tài nguyên rồi chờ nhau. Với chiếc áo cuối cùng, giao dịch nhận khóa trước sẽ bán nếu đủ điều kiện, còn giao dịch thứ hai xét số dư đã thay đổi và bị từ chối khi tồn khả dụng bằng 0.
- **Xóa** [371]: Với tình huống bán chiếc áo cuối cùng, giao dịch nhận được khóa trước sẽ kiểm tra số dư và thực hiện bán hàng nếu đủ điều kiện. Sau khi giao dịch này hoàn tất, giao dịch thứ hai tiếp tục xử lý trên số dư đã thay đổi. Nếu tồn khả dụng đã bằng 0, yêu cầu bán tiếp theo bị từ chối.
- **Rút gọn** [372]: Phạm vi bảo vệ của cơ chế khóa nằm trong cơ sở dữ liệu do hệ thống quản lý. Trong khoảng thời gian một kênh bên ngoài chưa nhận được số tồn mới, kênh đó vẫn có thể tiếp nhận đơn dựa trên dữ liệu đã công bố trước đó. Đây là giới hạn cần được xem xét khi đánh giá khả năng hạn chế bán vượt tồn của hệ thống đa kênh.
  - **Thành:** Khóa chỉ bảo vệ cơ sở dữ liệu do hệ thống quản lý: khi kênh bên ngoài chưa nhận được số tồn mới, kênh vẫn có thể nhận đơn theo số đã công bố, và đây là giới hạn cần xét khi đánh giá khả năng hạn chế bán vượt tồn.
- **Rút gọn** [374]: Một yêu cầu có thể được gửi nhiều lần do kết nối mạng gián đoạn, thiết bị chờ phản hồi quá lâu hoặc người sử dụng thực hiện lại thao tác. Trong các trường hợp này, việc xác định hai yêu cầu có cùng đại diện cho một giao dịch nghiệp vụ hay không có ý nghĩa trực tiếp đối với tính chính xác của số dư.
  - **Thành:** Một yêu cầu có thể được gửi nhiều lần do mạng gián đoạn, thiết bị chờ phản hồi quá lâu hoặc người dùng thao tác lại, nên cần xác định hai yêu cầu có cùng đại diện cho một giao dịch nghiệp vụ hay không.
- **Rút gọn** [376]: Trong quy trình bán hàng tại quầy, OctoFlow sử dụng khóa yêu cầu và dấu vân tay của nội dung đã chuẩn hóa. Khóa yêu cầu đại diện cho lần thực hiện nghiệp vụ, còn dấu vân tay nội dung giúp xác định dữ liệu gửi lại có tương ứng với yêu cầu ban đầu hay không.
  - **Thành:** Trong bán hàng tại quầy, OctoFlow dùng khóa yêu cầu để đại diện cho lần thực hiện nghiệp vụ và dấu vân tay của nội dung đã chuẩn hóa để xác định dữ liệu gửi lại có tương ứng với yêu cầu ban đầu hay không.
- **Rút gọn** [377]: Bảng inventory_commands lưu thông tin nhận diện theo cặp operation và request_key, cùng dấu vân tay nội dung và kết quả xử lý. Trong phạm vi bản ghi nhận diện còn được lưu giữ, hệ thống phân biệt ba trường hợp.
  - **Thành:** Trong phạm vi bản ghi nhận diện còn được lưu giữ, có ba trường hợp: khóa chưa dùng thì yêu cầu được tiếp nhận và thực hiện; khóa đã dùng với cùng nội dung và giao dịch trước đã hoàn tất thì hệ thống trả lại kết quả đã lưu; khóa đã dùng với nội dung khác thì hệ thống báo xung đột và từ chối yêu cầu.
- **Xóa** [378]: –Khóa chưa được sử dụng. Hệ thống tiếp nhận yêu cầu và thực hiện nghiệp vụ.
- **Xóa** [379]: –Khóa đã được sử dụng với cùng nội dung và giao dịch trước đã hoàn tất. Hệ thống trả lại kết quả đã lưu.
- **Xóa** [380]: –Khóa đã được sử dụng với nội dung khác. Hệ thống xác định xung đột và từ chối yêu cầu.
- **Rút gọn** [381]: Giả sử một nhân viên bán 2 chiếc áo AO-DEN-M, giao dịch đã hoàn tất tại máy chủ nhưng thiết bị mất kết nối trước khi nhận được kết quả. Khi thiết bị gửi lại đúng khóa và nội dung, hệ thống có thể trả về đơn hàng đã tạo mà không làm giảm thêm 2 chiếc áo trong kho.
  - **Thành:** Ví dụ, nếu giao dịch bán 2 chiếc AO-DEN-M đã hoàn tất nhưng thiết bị mất kết nối trước khi nhận kết quả, gửi lại đúng khóa và nội dung sẽ nhận về đơn đã tạo mà không bị trừ thêm 2 chiếc; nếu đổi số lượng thành 3 mà vẫn giữ khóa cũ, yêu cầu bị từ chối.
- **Xóa** [382]: Nếu nhân viên thay đổi số lượng thành 3 chiếc nhưng vẫn sử dụng khóa cũ, yêu cầu mới không còn tương ứng với nội dung của lần bán trước. Việc từ chối yêu cầu giúp tránh tình trạng một khóa nhận diện được sử dụng cho hai nghĩa vụ bán hàng khác nhau.
- **Rút gọn** [385]: Trong hệ thống phân tán, việc cập nhật cơ sở dữ liệu và gửi thông báo đến một dịch vụ bên ngoài có thể xảy ra tại hai thời điểm khác nhau. Nếu giao dịch bán hàng đã hoàn tất nhưng tiến trình gặp sự cố trước khi gửi thông báo, kênh bên ngoài có thể tiếp tục sử dụng số tồn cũ. Ngược lại, nếu thông báo được gửi trước khi giao dịch hoàn tất, kênh có thể nhận được một thay đổi chưa được xác nhận tại kho trung tâm.
  - **Thành:** Trong hệ thống phân tán, cập nhật cơ sở dữ liệu và gửi thông báo ra dịch vụ bên ngoài diễn ra ở hai thời điểm khác nhau. Nếu giao dịch đã hoàn tất mà tiến trình gặp sự cố trước khi gửi, kênh tiếp tục dùng số tồn cũ; nếu thông báo đi trước khi giao dịch hoàn tất, kênh có thể nhận một thay đổi chưa được kho trung tâm xác nhận.
- **Rút gọn** [387]: OctoFlow áp dụng nguyên tắc trên thông qua bảng sync_events. Khi phát sinh biến động kho, bộ ghi sự kiện lưu thông tin biến thể, SKU, loại nghiệp vụ, trạng thái số dư trước và sau thay đổi, phiên bản dữ liệu và mã liên kết với giao dịch nguồn. Thao tác ghi sự kiện sử dụng cùng giao dịch cơ sở dữ liệu với thao tác cập nhật số dư.
  - **Thành:** OctoFlow áp dụng nguyên tắc này: mỗi biến động kho sinh một sự kiện ghi biến thể, SKU, loại nghiệp vụ, số dư trước và sau, phiên bản dữ liệu và mã giao dịch nguồn, được lưu trong cùng giao dịch với thao tác cập nhật số dư.
- **Rút gọn** [388]: Nhờ đó, khi giao dịch bán hàng bị hoàn tác, sự kiện mô tả giao dịch này cũng không được ghi nhận. Khi giao dịch hoàn tất, thông tin cần đồng bộ đã tồn tại trong cơ sở dữ liệu và có thể được tiếp tục xử lý sau khi tiến trình đồng bộ khởi động lại.
  - **Thành:** Nhờ đó, giao dịch bị hoàn tác thì sự kiện cũng không được ghi, còn giao dịch đã hoàn tất thì sự kiện vẫn được xử lý sau khi tiến trình đồng bộ khởi động lại. Tính nguyên tử chỉ bao trùm dữ liệu nghiệp vụ và bản ghi sự kiện tại Core; kết quả trên từng kênh vẫn phụ thuộc vào tiến trình gửi và phản hồi của dịch vụ bên ngoài.
- **Xóa** [389]: Tính nguyên tử trong trường hợp này được bảo đảm giữa dữ liệu nghiệp vụ và bản ghi sự kiện tại Core. Kết quả cập nhật trên từng kênh vẫn phụ thuộc vào hoạt động của tiến trình gửi, khả năng kết nối và phản hồi của dịch vụ bên ngoài.
- **Rút gọn** [392]: Trong OctoFlow, truy vấn ClaimSyncEvents sử dụng FOR UPDATE SKIP LOCKED để chọn các sự kiện đủ điều kiện xử lý. Sau khi tiếp nhận công việc, tiến trình ghi một thời hạn chiếm quyền xử lý (lease) thông qua trường lease_until. Khi tiến trình gặp sự cố và không hoàn tất công việc, sự kiện có thể được tiến trình khác tiếp nhận sau khi thời hạn này kết thúc, nếu các điều kiện xử lý vẫn được đáp ứng.
  - **Thành:** Trong OctoFlow, tiến trình đồng bộ chọn sự kiện đủ điều kiện bằng FOR UPDATE SKIP LOCKED và ghi một thời hạn chiếm quyền xử lý (lease); nếu tiến trình gặp sự cố, sự kiện có thể được tiến trình khác nhận lại khi thời hạn này kết thúc.
- **Rút gọn** [393]: Cơ chế trên hỗ trợ phục hồi công việc bị gián đoạn nhưng vẫn tồn tại khả năng một thao tác được gửi nhiều lần. Chẳng hạn, kênh bán đã cập nhật thành công số lượng nhưng phản hồi bị mất trên đường truyền. Tại thời điểm đó, Core chưa có đủ thông tin để xác định thao tác ghi đã thành công hay thất bại.
  - **Thành:** Cơ chế này hỗ trợ phục hồi nhưng không loại trừ việc gửi lặp: khi kênh đã cập nhật mà phản hồi bị mất, Core chưa biết thao tác ghi đã thành công hay chưa. Lệnh đặt số lượng về một giá trị xác định và lệnh cộng hoặc trừ một lượng hàng có tác động khác nhau khi gửi lặp: với cập nhật theo chênh lệch, gửi lại cùng mức điều chỉnh có thể làm tồn kho thay đổi thêm một lần (xem trường hợp Lazada ở mục 2.2).
- **Xóa** [394]: Khả năng thực hiện lại một thao tác còn phụ thuộc vào cách thức cập nhật của từng kênh. Một yêu cầu đặt số lượng về một giá trị xác định và một yêu cầu cộng hoặc trừ một lượng hàng có tác động khác nhau khi được gửi lặp. Với phương thức cập nhật theo chênh lệch, việc gửi lại cùng một mức điều chỉnh có thể khiến tồn kho thay đổi thêm một lần.
- **Xóa** [395]: Trong mã nguồn tích hợp Lazada, giá trị điều chỉnh được tính từ hiệu giữa số lượng mục tiêu và số lượng quan sát trước khi ghi. Sau thao tác cập nhật, bộ kết nối thực hiện kiểm tra lại trạng thái tồn kho. Khi kết quả ghi chưa xác định và việc đọc lại không thành công, thao tác có thể được chuyển sang trạng thái chờ xác minh.
- **Rút gọn** [397]: Một biến thể có thể phát sinh nhiều thay đổi liên tiếp trước khi các sự kiện trước đó được chuyển đến kênh. Vì vậy, thứ tự hoàn tất các lần gửi có thể khác với thứ tự phát sinh biến động kho.
  - **Thành:** Một biến thể có thể thay đổi nhiều lần trước khi các sự kiện trước đó được chuyển đến kênh, nên thứ tự hoàn tất các lần gửi có thể khác thứ tự phát sinh biến động kho.
- **Rút gọn** [399]: Để hạn chế tình huống này, tiến trình đồng bộ phải đối chiếu phiên bản sự kiện với phiên bản số dư hiện tại và phiên bản phân bổ đang được áp dụng. Trong OctoFlow, một công việc có thể được đánh dấu superseded khi dữ liệu nguồn hoặc mục tiêu đã được thay thế trước khi hoàn tất xử lý.
  - **Thành:** Để hạn chế tình huống này, tiến trình đồng bộ đối chiếu phiên bản sự kiện với phiên bản số dư hiện tại và phiên bản phân bổ đang áp dụng; công việc có nguồn hoặc mục tiêu đã bị thay thế được đánh dấu superseded.
- **Rút gọn** [400]: Đối với nghiệp vụ điều chuyển hạn mức, yêu cầu về tính nhất quán còn liên quan đến thứ tự giảm và tăng quyền bán giữa các kênh. Xét phương án chuyển từ mức cấp ban đầu 3 chiếc cho kênh A và 2 chiếc cho kênh B sang mức 4 chiếc cho A và 1 chiếc cho B.
  - **Thành:** Với điều chuyển hạn mức, tính nhất quán còn phụ thuộc vào thứ tự giảm và tăng quyền bán. Khi chuyển từ 3 chiếc cho A và 2 chiếc cho B sang 4 chiếc cho A và 1 chiếc cho B, tăng A trước khi B giảm sẽ tạm thời tạo ra 6 chiếc quyền bán trên ngân sách 5 chiếc, nên phải xác minh B đã giảm xuống 1 trước khi tăng A.
- **Xóa** [401]: Nếu A được tăng lên 4 chiếc trong khi B vẫn giữ quyền bán 2 chiếc, tổng quyền bán tạm thời trên hai kênh sẽ là 6 chiếc, vượt quá ngân sách 5 chiếc. Để duy trì giới hạn phân bổ, hệ thống cần xác minh B đã giảm xuống 1 chiếc trước khi tăng quyền bán cho A.
- **Xóa** [402]: Trong quy trình điều chuyển của OctoFlow, các bước giảm được thực hiện và kiểm tra trước khi chuyển sang giai đoạn tăng. Nếu không đọc được trạng thái tại kênh, bước tương ứng được giữ ở trạng thái chờ xác minh. Nếu số lượng quan sát khác với mục tiêu đã xác định, phương án có thể bị tạm dừng để tránh tiếp tục dựa trên dữ liệu không còn phù hợp.
- **Rút gọn** [403]: Như vậy, việc xác nhận đồng bộ cần gắn với đúng bản đăng, đúng số lượng mục tiêu và đúng phiên bản dữ liệu. Một phản hồi thành công từ thao tác gửi chỉ phản ánh một phần của quá trình kiểm chứng trạng thái tại đích.
  - **Thành:** Như vậy, việc xác nhận đồng bộ cần gắn với đúng bản đăng, đúng số lượng mục tiêu và đúng phiên bản dữ liệu; phản hồi thành công của thao tác gửi chỉ là một phần của việc kiểm chứng trạng thái tại đích.

## 3.2. Định danh nguồn và trạng thái nghiệp vụ

- **Rút gọn** [406]: Trong hệ thống đa kênh, cùng một mặt hàng có thể được mô tả bằng nhiều tên gọi và mã nhận diện khác nhau. Một sản phẩm trên kênh bán có thể gồm nhiều lựa chọn về màu sắc, kích cỡ hoặc quy cách đóng gói. Mỗi lựa chọn có khả năng tồn kho độc lập và cần được đối chiếu với đúng biến thể tại kho trung tâm.
  - **Thành:** Trong hệ thống đa kênh, một mặt hàng có thể mang nhiều tên và mã khác nhau, còn một sản phẩm trên kênh có thể gồm nhiều lựa chọn màu, cỡ hoặc quy cách, mỗi lựa chọn có tồn kho độc lập và phải được đối chiếu với đúng biến thể tại kho trung tâm.
- **Rút gọn** [407]: Trong phạm vi đề tài, các thành phần định danh được phân biệt như sau.
  - **Thành:** Trong phạm vi đề tài: sản phẩm (Product) là nhóm hàng có chung đặc điểm cơ bản, như một mẫu áo thun; biến thể (Variant) là một cấu hình cụ thể của sản phẩm được quản lý số lượng riêng, như áo thun đen cỡ M; SKU nội bộ là mã cửa hàng dùng để nhận diện biến thể trong hệ thống trung tâm, còn SKU trên kênh là mã hàng người bán dùng trong phạm vi một gian hàng; bản đăng (Listing) là quan hệ giữa mặt hàng chào bán trên kênh và biến thể tại hệ thống trung tâm; tài khoản kênh xác định phạm vi nguồn dữ liệu và quyền truy cập đối với bản đăng, đơn hàng và thông tin tồn kho.
- **Xóa** [408]: –Sản phẩm (Product) đại diện cho nhóm hàng có chung đặc điểm cơ bản, chẳng hạn một mẫu áo thun.
- **Xóa** [409]: –Biến thể (Variant) đại diện cho một cấu hình cụ thể của sản phẩm được quản lý số lượng riêng, chẳng hạn áo thun màu đen, kích cỡ M.
- **Xóa** [410]: –SKU nội bộ là mã nghiệp vụ được cửa hàng sử dụng để nhận diện biến thể trong hệ thống trung tâm.
- **Xóa** [411]: –SKU trên kênh là mã hàng do người bán sử dụng trong phạm vi gian hàng tương ứng.
- **Xóa** [412]: –Bản đăng (Listing) đại diện cho quan hệ giữa một mặt hàng được chào bán trên kênh và biến thể được quản lý tại hệ thống trung tâm.
- **Xóa** [413]: –Tài khoản kênh xác định phạm vi nguồn dữ liệu và quyền truy cập đối với các bản đăng, đơn hàng và thông tin tồn kho.
- **Rút gọn** [414]: Trong cơ sở dữ liệu của OctoFlow, số dư kho được quản lý theo định danh biến thể variant_id. SKU hỗ trợ việc nhận diện và tra cứu trong nghiệp vụ. Các thông tin liên kết với nền tảng bên ngoài được lưu tại channel_listings, bao gồm định danh kênh, biến thể nội bộ và các mã nhận diện của mặt hàng trên nền tảng tương ứng.
  - **Thành:** Trong OctoFlow, số dư được quản lý theo định danh biến thể, SKU chỉ hỗ trợ nhận diện và tra cứu; mỗi bản đăng lưu định danh kênh, biến thể nội bộ và các mã nhận diện trên nền tảng tương ứng.
- **Rút gọn** [415]: Xét lại ba bản đăng đã trình bày tại mục 2.1.1. Bản đăng A-103 sử dụng mã BLK-M với thuộc tính màu Black và kích cỡ M. Bản đăng B-217 sử dụng mã DEN-02 với thuộc tính màu Đen và kích cỡ M. Hai bản đăng có thể cùng được liên kết với biến thể AO-DEN-M khi các thuộc tính còn lại và quy cách hàng hóa đã được xác minh phù hợp.
  - **Thành:** Với ba bản đăng ở mục 2.1.1, A-103 và B-217 có thể cùng liên kết với AO-DEN-M dù khác mã, còn C-351 trùng mã DEN-02 với B-217 nhưng có cỡ L; hợp nhất C-351 với AO-DEN-M sẽ khiến đơn áo cỡ L làm giảm tồn áo cỡ M. Như vậy, độ tương đồng của tên và mã chỉ là một phần căn cứ; việc dùng chung số dư còn phụ thuộc vào các thuộc tính quyết định khả năng thay thế hàng hóa.
- **Xóa** [416]: Trong khi đó, bản đăng C-351 cũng sử dụng mã DEN-02 nhưng có kích cỡ L. Việc hợp nhất bản đăng này với AO-DEN-M sẽ khiến một giao dịch bán áo cỡ L làm giảm số lượng áo cỡ M. Số lượng tổng của nhóm sản phẩm có thể vẫn hợp lý về mặt số học trong khi số dư của từng biến thể đã sai lệch.
- **Xóa** [417]: Ví dụ trên cho thấy mức độ tương đồng của tên gọi và mã hàng chỉ cung cấp một phần căn cứ để xác định quan hệ giữa các mặt hàng. Việc dùng chung số dư còn phụ thuộc vào các thuộc tính có ý nghĩa đối với khả năng thay thế hàng hóa khi thực hiện đơn.
- **Rút gọn** [419]: Chuẩn hóa dữ liệu là quá trình chuyển các giá trị có cùng ý nghĩa về dạng biểu diễn có thể so sánh. Đối với danh mục sản phẩm đa kênh, quá trình này có thể bao gồm chuẩn hóa cách viết, màu sắc, kích cỡ và quy cách đóng gói.
  - **Thành:** Chuẩn hóa dữ liệu chuyển các giá trị cùng ý nghĩa về dạng có thể so sánh, như cách viết, màu sắc, kích cỡ và quy cách đóng gói. Black và Đen có thể được quy về cùng một nhóm màu, nhưng những khác biệt có ý nghĩa nghiệp vụ như cỡ M và L, hay sản phẩm đơn lẻ và bộ nhiều sản phẩm, vẫn phải được bảo toàn.
- **Xóa** [420]: Trong trường hợp AO-DEN-M, hai giá trị Black và Đen có thể được quy về cùng một nhóm màu. Tuy nhiên, quá trình chuẩn hóa vẫn phải bảo toàn những khác biệt có ý nghĩa nghiệp vụ, chẳng hạn sự khác nhau giữa kích cỡ M và L hoặc giữa một sản phẩm đơn lẻ và một bộ gồm nhiều sản phẩm.
- **Xóa** [421]: Mã nguồn của OctoFlow thực hiện chuẩn hóa thông tin nguồn thông qua hàm NormalizeSnapshot() và đối chiếu các thành viên trong nhóm thông qua hàm CompareGroup(). Quá trình kiểm tra xem xét những thuộc tính cần thiết, mức độ tin cậy của thông tin và các mâu thuẫn giữa những mặt hàng được đề nghị liên kết.
- **Rút gọn** [422]: Một quyết định liên kết còn phụ thuộc vào phạm vi cửa hàng, kênh, các liên kết đã tồn tại và trạng thái dữ liệu tại thời điểm xem xét. Hệ thống kiểm tra trường hợp một bản đăng đã được liên kết với biến thể khác, trường hợp nhóm có xung đột thuộc tính và trường hợp dữ liệu chưa đáp ứng điều kiện nhận diện.
  - **Thành:** Quyết định liên kết còn phụ thuộc vào phạm vi cửa hàng, kênh, liên kết đã có và trạng thái dữ liệu lúc xem xét; hệ thống kiểm tra bản đăng đã liên kết với biến thể khác, nhóm có xung đột thuộc tính và dữ liệu chưa đủ điều kiện nhận diện.
- **Rút gọn** [423]: Giả sử quản trị viên đã xem trước phương án liên kết A-103 và B-217 với AO-DEN-M. Trong thời gian chờ phê duyệt, thông tin kích cỡ trên B-217 được thay đổi hoặc bản đăng đã được liên kết với một biến thể khác. Nếu quyết định cũ vẫn được áp dụng trực tiếp, dữ liệu sau phê duyệt có thể khác với dữ liệu mà quản trị viên đã xem xét.
  - **Thành:** Nếu trong lúc chờ phê duyệt, cỡ trên B-217 bị sửa hoặc bản đăng đã liên kết với biến thể khác, quyết định cũ không còn khớp với dữ liệu đã xem xét. Vì vậy, bước phê duyệt kiểm tra lại phiên bản phiên làm việc, phiên bản quyết định, người thực hiện, tập quyết định được chọn và dấu vân tay bằng chứng lúc xem trước, rồi yêu cầu xem xét lại nếu bằng chứng không còn phù hợp.
- **Xóa** [424]: Để hạn chế rủi ro này, quy trình phê duyệt kiểm tra lại phiên bản phiên làm việc, phiên bản quyết định, người thực hiện, tập quyết định được lựa chọn và dấu vân tay của bằng chứng đã sử dụng khi xem trước. Trường hợp dữ liệu thay đổi khiến bằng chứng không còn phù hợp, hệ thống yêu cầu thực hiện lại quá trình xem xét. Quyền phê duyệt liên kết thuộc phạm vi quản trị viên.
- **Rút gọn** [426]: Đơn hàng từ các nền tảng bên ngoài có thể được tiếp nhận thông qua thông báo tự động (Webhook) hoặc thông qua tiến trình truy vấn định kỳ (Polling). Hai phương thức này có thể cung cấp thông tin về cùng một đơn hàng tại những thời điểm khác nhau.
  - **Thành:** Đơn hàng từ các nền tảng bên ngoài có thể được tiếp nhận qua thông báo tự động (Webhook) hoặc tiến trình truy vấn định kỳ (Polling), và hai phương thức này có thể cung cấp thông tin về cùng một đơn tại những thời điểm khác nhau.
- **Rút gọn** [435]: Trước khi tạo đơn tại Core, mỗi dòng hàng được đối chiếu với bản đăng và biến thể tương ứng. Hệ thống kiểm tra nguồn kết nối, các mã nhận diện bên ngoài, trạng thái liên kết, tình trạng hoạt động của sản phẩm và khả năng xử lý biến thể.
  - **Thành:** Trước khi tạo đơn tại Core, mỗi dòng hàng được đối chiếu với bản đăng và biến thể theo nguồn kết nối, mã bên ngoài, trạng thái liên kết và tình trạng sản phẩm. Khi SKU bên ngoài khác SKU nội bộ, hệ thống xét thêm mã sản phẩm, mã biến thể bên ngoài và điều kiện xác minh liên kết, thay vì dùng thẳng chuỗi SKU chưa kiểm chứng để cập nhật sổ kho.
- **Xóa** [436]: Đối với những bản đăng sử dụng SKU bên ngoài khác với SKU nội bộ, quá trình đối chiếu còn xem xét mã sản phẩm, mã biến thể bên ngoài và các điều kiện xác minh liên kết. Điều này hạn chế việc sử dụng trực tiếp một chuỗi SKU chưa được kiểm chứng để cập nhật sổ kho.
- **Rút gọn** [437]: Nếu một dòng hàng chưa xác định được biến thể tương ứng, sự kiện có thể được đưa vào trạng thái cách ly (quarantined) để xử lý sau. Cơ chế này cũng được áp dụng đối với một số trường hợp thông tin tiến độ, thanh toán hoặc hủy đơn đến trước thông tin tạo đơn.
  - **Thành:** Dòng hàng chưa xác định được biến thể có thể khiến sự kiện bị đưa vào trạng thái cách ly (quarantined) để xử lý sau; cơ chế này cũng áp dụng cho một số thông tin tiến độ, thanh toán hoặc hủy đơn đến trước thông tin tạo đơn.
- **Rút gọn** [439]: Một đơn hàng được quản lý đồng thời qua nhiều nhóm trạng thái. Mỗi nhóm phản ánh một khía cạnh riêng trong quá trình giao dịch giữa cửa hàng, khách hàng và nền tảng bán hàng.
  - **Thành:** Một đơn hàng được quản lý qua nhiều nhóm trạng thái, mỗi nhóm phản ánh một khía cạnh của giao dịch. Trạng thái tiếp nhận cho biết sự kiện từ kênh đã được xử lý, bị từ chối, đang cách ly hay có xung đột, tức dữ liệu nguồn có dùng được trong hệ thống trung tâm hay không.
- **Xóa** [440]: Trạng thái tiếp nhận phản ánh kết quả xử lý thông tin từ kênh. Một sự kiện có thể đã được xử lý, bị từ chối, đang được cách ly hoặc có xung đột. Trạng thái này cho biết khả năng sử dụng dữ liệu nguồn trong hệ thống trung tâm.
- **Rút gọn** [445]: Trong luồng tạo đơn bán mới của hệ thống, việc giữ và chuyển hàng thành hàng đã bán được thực hiện trong giao dịch tạo đơn. Vì vậy, khi một đơn đã bán thành công chuyển từ placed sang confirmed, hệ thống không tiếp tục trừ số lượng của đơn đó một lần nữa. Các bước đóng gói và giao hàng tiếp theo cập nhật tiến trình thực hiện đơn.
  - **Thành:** Vì việc giữ và chuyển hàng thành hàng đã bán diễn ra trong giao dịch tạo đơn, khi đơn chuyển từ placed sang confirmed, hệ thống không trừ kho thêm lần nữa; các bước đóng gói và giao hàng chỉ cập nhật tiến trình thực hiện đơn.
- **Rút gọn** [446]: Trạng thái thanh toán được theo dõi riêng thông qua thông tin thanh toán của đơn hàng và các bằng chứng thanh toán liên quan. Một giao dịch có thể đã được ghi nhận bán trong khi khách hàng chưa hoàn tất thanh toán, chẳng hạn trường hợp thanh toán khi nhận hàng.
  - **Thành:** Trạng thái thanh toán được theo dõi riêng, vì một giao dịch có thể đã ghi nhận bán khi khách chưa thanh toán, chẳng hạn thanh toán khi nhận hàng. Khi ghi nhận thanh toán, hệ thống kiểm tra trạng thái thanh toán, tình trạng hủy và nguồn đơn, gắn bằng chứng từ kênh với đơn đã có hoặc giữ lại để đối chiếu sau; các thao tác này không tạo thêm lần xuất kho.
- **Xóa** [447]: Trong luồng xác nhận thanh toán thủ công, hệ thống kiểm tra trạng thái thanh toán hiện tại, tình trạng hủy đơn và điều kiện nguồn đơn trước khi cập nhật. Đối với thông tin thanh toán nhận từ kênh, hệ thống gắn bằng chứng với đơn đã tồn tại. Nếu chưa tìm thấy đơn tương ứng, thông tin có thể được giữ lại để đối chiếu sau. Các thao tác ghi nhận thanh toán này không tạo thêm một lần xuất kho.
- **Xóa** [448]: Đối với thông báo về tiến độ giao hàng, hệ thống còn xem xét thời điểm cập nhật tại nguồn. Một thông báo cũ đến sau thông báo mới có thể được giữ lại trong lịch sử tiếp nhận mà không làm thay đổi tiến trình nghiệp vụ đã được xác nhận.
- **Rút gọn** [450]: Hủy đơn và trả hàng đều có thể dẫn đến việc tăng số lượng tồn kho. Tuy nhiên, thời điểm phát sinh và điều kiện ghi nhận số lượng được hoàn lại của hai nghiệp vụ này có sự khác biệt.
  - **Thành:** Hủy đơn và trả hàng đều có thể làm tăng tồn kho, nhưng khác nhau về thời điểm phát sinh và điều kiện ghi nhận số lượng được hoàn lại.
- **Rút gọn** [451]: Đối với đơn chưa gửi hàng, việc hủy đơn hợp lệ cho phép hoàn lại số lượng đã bán vào kho. Trong OctoFlow, mô hình chuyển trạng thái cho phép hủy từ các trạng thái placed, confirmed và packed. Khi đơn đã chuyển sang shipped hoặc delivered, thao tác hủy theo luồng này không còn được chấp nhận.
  - **Thành:** Với đơn chưa gửi hàng, việc hủy hợp lệ cho phép hoàn lại số lượng đã bán vào kho; mô hình trạng thái của OctoFlow cho phép hủy từ placed, confirmed và packed, nhưng không chấp nhận hủy theo luồng này khi đơn đã ở shipped hoặc delivered.
- **Rút gọn** [452]: Đối với đơn từ nền tảng bên ngoài, hệ thống còn kiểm tra bằng chứng hủy tại nguồn và các thông tin thực hiện giao hàng có liên quan. Nếu trạng thái vận chuyểnđang xử lý, có xung đột hoặc đã hoàn tất trên kênh thuộc phạm vi kiểm tra, việc tự động hoàn lại số lượng vào kho có thể bị ngăn chặn.
  - **Thành:** Với đơn từ nền tảng bên ngoài, hệ thống còn kiểm tra bằng chứng hủy tại nguồn; nếu vận chuyển trên kênh đang xử lý, có xung đột hoặc đã hoàn tất, việc tự động hoàn lại số lượng vào kho có thể bị ngăn chặn.
- **Rút gọn** [453]: Khi hủy đơn thành công, số lượng các dòng hàng được tổng hợp theo biến thể và cộng lại vào số lượng hiện có. Việc chuyển trạng thái đơn, cập nhật kho và ghi nhận biến động được thực hiện trong cùng giao dịch. Đối với đơn bán tại POS sử dụng hạn mức riêng, việc khôi phục quyền bán còn phụ thuộc vào hạn mức đã sử dụng, phần còn có thể khôi phục và tình trạng phân bổ hiện tại.
  - **Thành:** Khi hủy thành công, số lượng các dòng hàng được cộng lại vào số lượng hiện có theo biến thể, trong cùng giao dịch với việc chuyển trạng thái đơn và ghi biến động; với đơn POS dùng hạn mức riêng, việc khôi phục quyền bán còn tùy hạn mức đã dùng và tình trạng phân bổ.
- **Rút gọn** [454]: Đối với hàng đã giao cho khách, việc tiếp nhận yêu cầu trả hàng chưa đủ căn cứ để tăng tồn khả dụng. Hàng hóa có thể chưa được gửi về, được gửi về thiếu số lượng hoặc bị hư hỏng trong quá trình sử dụng và vận chuyển.
  - **Thành:** Với hàng đã giao, việc tiếp nhận yêu cầu trả hàng chưa đủ căn cứ để tăng tồn khả dụng, vì hàng có thể chưa được gửi về, về thiếu số lượng hoặc bị hư hỏng.
- **Rút gọn** [455]: Quy trình trả hàng trong OctoFlow phân biệt ba nghiệp vụ chính.
  - **Thành:** Quy trình trả hàng gồm ba nghiệp vụ: tạo yêu cầu trả, trong đó hệ thống kiểm tra đơn đã giao và số lượng còn được trả trên từng dòng; tiếp nhận hàng trả, ghi số lượng thực nhận so với số yêu cầu; kiểm tra hàng trả, xác định số lượng đủ điều kiện bán lại và ghi tình trạng phần không đạt.
- **Xóa** [456]: 1.Tạo yêu cầu trả hàng. Hệ thống kiểm tra đơn đã giao và số lượng còn được phép yêu cầu trả trên từng dòng hàng.
- **Xóa** [457]: 2.Tiếp nhận hàng trả. Hệ thống ghi nhận số lượng thực tế đã nhận, đối chiếu với số lượng khách hàng yêu cầu trả.
- **Xóa** [458]: 3.Kiểm tra hàng trả. Người có trách nhiệm xác định số lượng đáp ứng điều kiện tiếp tục bán và ghi nhận tình trạng của phần hàng không đủ điều kiện.
- **Xóa** [465]: Trong mã nguồn, hàm ReceiveReturnWithInput() ghi nhận số lượng hàng đã nhận. Hàm InspectReturn() thực hiện kiểm tra số lượng có thể bán, yêu cầu ghi chú tình trạng khi số lượng đạt điều kiện thấp hơn số lượng thực nhận và cập nhật kho theo phần hàng đủ điều kiện.
- **Xóa** [466]: Việc tách riêng các trạng thái tiếp nhận đơn, thanh toán, thực hiện đơn và trả hàng giúp xác định chính xác thời điểm phát sinh biến động kho. Đây cũng là cơ sở để truy ngược một thay đổi số dư đến nghiệp vụ đã tạo ra thay đổi đó.

## 3.3. Cách kiểm tra số liệu phần mềm

- **Rút gọn** [468]: Việc đánh giá một hệ thống quản lý tồn kho đa kênh cần dựa trên khả năng đối chiếu kết quả nghiệp vụ giữa các thành phần liên quan. Một yêu cầu được máy chủ tiếp nhận thành công chưa đủ để chứng minh số dư đã được cập nhật chính xác. Tương tự, một công việc đồng bộ hoàn tất chưa đủ để xác định số lượng đang được công bố trên kênh đã phù hợp với trạng thái mới nhất của kho.
  - **Thành:** Yêu cầu được máy chủ tiếp nhận chưa chứng minh số dư đã cập nhật đúng, và công việc đồng bộ hoàn tất chưa chứng minh số lượng trên kênh đã khớp trạng thái mới nhất của kho. Vì vậy, các phép kiểm tra được xây dựng theo năm đối tượng gồm lệnh gửi lại, số dư tồn kho, đơn hàng bên ngoài, số lượng công bố và độ trễ đồng bộ, mỗi đối tượng có đơn vị quan sát, nguồn bằng chứng và điều kiện tính riêng (xem Bảng 3.1).
- **Xóa** [469]: Trong phạm vi đề tài, các phép kiểm tra được xây dựng theo năm đối tượng gồm lệnh gửi lại, số dư tồn kho, đơn hàng bên ngoài, số lượng công bố và độ trễ đồng bộ. Mỗi đối tượng được xác định theo đơn vị quan sát, nguồn bằng chứng và điều kiện tính toán riêng.
- **Xóa** [472]: Phép đo gắn với một cửa sổ quan sát, một định danh giao dịch và phiên bản tồn cụ thể. Một yêu cầu phát lại chỉ hợp lệ nếu không tạo thêm lần trừ kho. Đối với đơn ngoài, mẫu số là số đơn kênh đã tiếp nhận. Nếu mẫu số bằng không, tỷ lệ không xác định. Đích chưa được đọc lại được thống kê riêng, kể cả khi tác vụ đã báo thành công.

## CHƯƠNG 4. PHƯƠNG PHÁP NGHIÊN CỨU

- **Rút gọn** [476]: Trên cơ sở bài toán quản lý bán hàng đa kênh đã trình bày trong Chương 1, kết quả khảo sát quy trình nghiệp vụ và các nền tảng bán hàng trong Chương 2, cùng những cơ sở lý thuyết về quản lý tồn kho và tính nhất quán dữ liệu trong Chương 3, chương này trình bày phương pháp phân tích, thiết kế, hiện thực và kiểm chứng hệ thống OctoFlow.
  - **Thành:** Dựa trên bài toán ở Chương 1, kết quả khảo sát ở Chương 2 và cơ sở lý thuyết ở Chương 3, chương này trình bày cách phân tích, thiết kế, hiện thực và kiểm chứng OctoFlow. Đề tài kết hợp nghiên cứu tình huống với phân tích và thiết kế hệ thống thông tin, lấy một biến thể sản phẩm làm đơn vị phân tích từ lúc nhập kho đến xử lý sau bán; các tình huống kiểm thử bám theo ba câu hỏi A1, A2 và A3 tại Bảng 1.1.
- **Xóa** [477]: Đề tài áp dụng phương pháp nghiên cứu tình huống kết hợp với phân tích và thiết kế hệ thống thông tin. Đơn vị phân tích được lựa chọn là một biến thể sản phẩm trong suốt quá trình tiếp nhận vào kho, liên kết với bản đăng trên các kênh, phát sinh đơn hàng, cập nhật số dư và xử lý những thay đổi sau bán.
- **Xóa** [478]: Quá trình nghiên cứu phần mềm được tổ chức thành bốn bước chính.
- **Xóa** [479]: –Phân tích yêu cầu. Xác định tác nhân, phạm vi chức năng, quyền hạn và những tình huống có thể ảnh hưởng đến tính chính xác của dữ liệu.
- **Xóa** [480]: –Thiết kế hệ thống. Xác định kiến trúc ứng dụng, mô hình dữ liệu, hợp đồng giao tiếp và ranh giới xử lý giao dịch.
- **Xóa** [481]: –Hiện thực nghiệp vụ. Xây dựng các mô-đun quản lý sản phẩm, tồn kho, bán hàng, tích hợp kênh, đồng bộ và xử lý sau bán.
- **Xóa** [482]: –Kiểm chứng phần mềm. Xây dựng các tình huống kiểm thử dựa trên yêu cầu nghiệp vụ, quan sát trạng thái dữ liệu trước và sau xử lý, đối chiếu kết quả với tiêu chí chấp nhận.
- **Xóa** [483]: Các phương pháp được trình bày trong chương này tập trung vào ba câu hỏi nghiên cứu A1, A2 và A3 đã xác định tại Bảng 1.1. Những tình huống kiểm thử được xây dựng nhằm đánh giá khả năng xử lý giao dịch đồng thời, nhận diện đúng biến thể giữa các kênh và duy trì giới hạn quyền bán trong quá trình đồng bộ.

## 4.1.1. Tác nhân và yêu cầu chức năng

- **Rút gọn** [487]: OctoFlow được xây dựng để hỗ trợ người bán quản lý hoạt động kinh doanh trên nhiều kênh thông qua một hệ thống quản lý tập trung. Trong phạm vi đề tài, hệ thống phục vụ một cửa hàng với một kho logic, có khả năng quản lý nhiều biến thể sản phẩm và nhiều kết nối kênh bán hàng.
  - **Thành:** Trong phạm vi một cửa hàng và một kho logic, Core quản lý danh mục nội bộ, số dư, lượt giữ hàng, đơn hàng và các thay đổi phát sinh, còn nền tảng bên ngoài tiếp tục quản lý gian hàng, bản đăng và giao dịch của mình. Ứng dụng Seller cung cấp giao diện, máy chủ Core xác thực và kiểm tra điều kiện nghiệp vụ, các bộ kết nối trao đổi dữ liệu theo quyền được cấu hình; nhờ đó, thao tác hoàn tất trong một giao dịch nội bộ được tách khỏi thao tác phải chờ hệ thống bên ngoài.
- **Xóa** [488]: Hệ thống trung tâm chịu trách nhiệm quản lý danh mục sản phẩm nội bộ, số dư tồn kho, lượt giữ hàng, đơn hàng và những thay đổi phát sinh từ các nghiệp vụ này. Các nền tảng bán hàng bên ngoài tiếp tục quản lý thông tin gian hàng, bản đăng và những giao dịch phát sinh trên nền tảng tương ứng.
- **Xóa** [489]: Ứng dụng Seller cung cấp giao diện cho người sử dụng thực hiện các thao tác quản lý. Máy chủ Core tiếp nhận yêu cầu, xác thực người sử dụng, kiểm tra điều kiện nghiệp vụ và cập nhật dữ liệu. Các bộ kết nối đảm nhiệm việc trao đổi thông tin giữa Core với các nền tảng bên ngoài theo khả năng và quyền hạn được cấu hình.
- **Xóa** [490]: Việc xác định rõ phạm vi xử lý của từng thành phần cho phép phân biệt những thao tác có thể được hoàn tất trong một giao dịch cơ sở dữ liệu nội bộ với những thao tác cần chờ kết quả từ hệ thống bên ngoài.
- **Rút gọn** [492]: Qua phân tích yêu cầu và đối chiếu với cơ chế phân quyền trong mã nguồn, các tác nhân tham gia hệ thống được xác định như sau.
  - **Thành:** Các tác nhân được xác định từ phân tích yêu cầu và cơ chế phân quyền trong mã nguồn như sau.
- **Xóa** [493]: Quản trị viên (Admin)
- **Rút gọn** [494]: Quản trị viên có quyền thực hiện các nghiệp vụ quản lý cửa hàng, cấu hình kết nối kênh bán, tạo và chỉnh sửa sản phẩm, điều chỉnh tồn kho, phê duyệt liên kết biến thể, thực thi phương án phân bổ và xử lý những sự cố đồng bộ thuộc phạm vi được cấp quyền.
  - **Thành:** Quản trị viên (Admin) quản lý cửa hàng, cấu hình kết nối kênh, quản lý sản phẩm, điều chỉnh tồn kho, phê duyệt liên kết biến thể, thực thi phương án phân bổ và xử lý sự cố đồng bộ; các thao tác làm thay đổi số lượng công bố hoặc quan hệ giữa dữ liệu nội bộ và dữ liệu kênh chỉ thuộc vai trò này. Nhân viên (Staff) làm nghiệp vụ hằng ngày như tra cứu sản phẩm, nhận hàng, kiểm tra tồn, giữ hàng, bán tại quầy, xử lý đơn và nhận hàng trả, và được xem thông tin đồng bộ, phương án phân bổ trong phạm vi được cấp.
- **Xóa** [495]: Một số thao tác có khả năng làm thay đổi số lượng hàng được công bố hoặc ảnh hưởng đến quan hệ giữa dữ liệu nội bộ và dữ liệu trên kênh được giới hạn cho vai trò quản trị viên.
- **Xóa** [496]: Nhân viên (Staff)
- **Xóa** [497]: Nhân viên thực hiện các nghiệp vụ vận hành hằng ngày như tra cứu sản phẩm, nhận hàng, kiểm tra tồn kho, giữ hàng, bán tại quầy, xử lý đơn hàng và tiếp nhận hàng trả.
- **Xóa** [498]: Nhân viên cũng có thể xem những thông tin đồng bộ và phương án phân bổ được cấp quyền truy cập. Tuy nhiên, các thao tác điều chỉnh trực tiếp số dư, phê duyệt liên kết hoặc thực thi phân bổ thuộc quyền quản trị viên.
- **Xóa** [499]: Người mua
- **Rút gọn** [500]: Người mua là tác nhân phát sinh nhu cầu mua hàng tại quầy hoặc trên nền tảng thương mại điện tử. Đối với giao dịch trực tuyến, người mua tương tác trực tiếp với nền tảng bán hàng. Thông tin đơn hàng sau đó được chuyển đến OctoFlow thông qua cơ chế tích hợp tương ứng.
  - **Thành:** Người mua là tác nhân gián tiếp, mua tại quầy hoặc trên nền tảng thương mại điện tử; đơn trực tuyến đến OctoFlow qua cơ chế tích hợp. Các nền tảng bên ngoài (Shopify, WooCommerce, Lazada, Tiki) cung cấp sản phẩm, bản đăng, đơn hàng và thay đổi liên quan đến tồn kho qua giao diện kết nối; mức xác minh từng kênh nêu tại mục 2.2. Tác vụ xử lý nền là thành phần nội bộ chạy theo cấu hình máy chủ, xử lý lượt giữ hết hạn, tiếp nhận đơn từ kênh, phân phối sự kiện đồng bộ, kiểm tra sai lệch và tiếp tục các quy trình đang thực hiện.
- **Xóa** [501]: Trong phạm vi hệ thống Seller, người mua được xem là tác nhân gián tiếp.
- **Xóa** [502]: Nền tảng bán hàng bên ngoài
- **Xóa** [503]: Các nền tảng bán hàng cung cấp dữ liệu sản phẩm, bản đăng, đơn hàng và những thay đổi có liên quan đến tồn kho. Hệ thống trao đổi dữ liệu với từng nền tảng thông qua giao diện kết nối được hỗ trợ.
- **Xóa** [504]: Phạm vi các bộ kết nối được khảo sát gồm Shopify, WooCommerce, Lazada và Tiki. Mức độ hoàn thiện và bằng chứng kiểm chứng của mỗi kênh được phân biệt tại mục 2.2.
- **Xóa** [505]: Tác vụ xử lý nền
- **Xóa** [506]: Tác vụ xử lý nền thực hiện những công việc không yêu cầu người sử dụng trực tiếp thao tác tại từng thời điểm, bao gồm xử lý lượt giữ hết hạn, tiếp nhận đơn từ kênh, phân phối sự kiện đồng bộ, kiểm tra sai lệch và tiếp tục những quy trình đang thực hiện.
- **Xóa** [507]: Các tác vụ này thuộc thành phần nội bộ của hệ thống và hoạt động theo cấu hình máy chủ.
- **Rút gọn** [511]: Hình 4.1 thể hiện mối quan hệ giữa các tác nhân và 12 nhóm chức năng chính. Quyền nghiệp vụ chung trong hình là cách biểu diễn tập thao tác mà cả hai vai trò có thể thực hiện. Khi xử lý yêu cầu, máy chủ vẫn kiểm tra quyền của người sử dụng tại từng API cụ thể.
  - **Thành:** Hình 4.1 thể hiện quan hệ giữa các tác nhân và 12 nhóm chức năng chính; quyền nghiệp vụ chung trong hình là tập thao tác cả hai vai trò đều làm được, còn máy chủ vẫn kiểm tra quyền tại từng API.
- **Rút gọn** [515]: Mỗi ca sử dụng gắn với một tác nhân và một kết quả có thể kiểm tra. Chẳng hạn, khi phản hồi tạo đơn tại quầy bị mất, việc gửi lại cùng yêu cầu phải trả về giao dịch đã ghi nhận mà không trừ kho thêm lần nữa. Phụ lục B trình bày tiền điều kiện, luồng xử lý và ngoại lệ của từng ca.
  - **Thành:** Mỗi ca sử dụng gắn với một tác nhân và một kết quả có thể kiểm tra; tiền điều kiện, luồng xử lý và ngoại lệ của từng ca được trình bày ở Phụ lục B.
- **Xóa** [519]: Quyền truy cập trong bảng được xác định ở mức nhóm chức năng. Một thao tác cụ thể còn phụ thuộc vào trạng thái tài nguyên, phạm vi cửa hàng, cấu hình kết nối và trạng thái của quy trình đang xử lý.

## 4.1.2. Yêu cầu phi chức năng và phép thử chấp nhận

- **Rút gọn** [521]: Đề tài kiểm tra quyền tại máy chủ, tính toàn vẹn của số dư và khả năng khôi phục sau lỗi. Kết quả được đối chiếu với tác động quan sát được trên đơn, kho và kênh đích. Phụ lục B mô tả các điều kiện thử tương ứng.
  - **Thành:** Đề tài kiểm tra quyền tại máy chủ, tính toàn vẹn của số dư và khả năng khôi phục sau lỗi, đối chiếu với tác động quan sát được trên đơn, kho và kênh đích; điều kiện thử tương ứng được mô tả ở Phụ lục B.
- **Xóa** [522]: Ma trận kiểm thử chấp nhận
- **Rút gọn** [525]: Đối với các yêu cầu liên quan đến hiệu năng, đề tài sử dụng phương pháp đo tại mục 3.3. Các ngưỡng chấp nhận về độ trễ và tải cần được xác định trước khi tiến hành đo chính thức. Những giá trị quan sát được từ một lần chạy chỉ có ý nghĩa trong phạm vi môi trường và điều kiện tương ứng.
  - **Thành:** Đối với các yêu cầu liên quan đến hiệu năng, đề tài sử dụng phương pháp đo tại mục 3.3; ngưỡng chấp nhận về độ trễ và tải cần được xác định trước khi tiến hành đo chính thức.

## 4.2.1. Góc nhìn logic và triển khai

- **Rút gọn** [529]: OctoFlow được tổ chức theo kiến trúc ứng dụng khách và máy chủ, trong đó phần giao diện, xử lý nghiệp vụ và lưu trữ dữ liệu được phân chia theo trách nhiệm.
  - **Thành:** OctoFlow được tổ chức theo kiến trúc ứng dụng khách và máy chủ, trong đó giao diện, xử lý nghiệp vụ và lưu trữ dữ liệu được phân chia theo trách nhiệm.
- **Rút gọn** [531]: Phía máy chủ sử dụng ngôn ngữ Go. Các yêu cầu HTTP được tiếp nhận thông qua bộ định tuyến chi và chuyển đến mô-đun nghiệp vụ tương ứng. PostgreSQL được sử dụng để lưu trữ dữ liệu quan hệ, quản lý giao dịch và thực thi những ràng buộc dữ liệu.
  - **Thành:** Phía máy chủ sử dụng Go: bộ định tuyến chi tiếp nhận yêu cầu HTTP và chuyển đến mô-đun nghiệp vụ tương ứng, còn PostgreSQL lưu trữ dữ liệu quan hệ, quản lý giao dịch và thực thi các ràng buộc dữ liệu.
- **Rút gọn** [532]: Các mô-đun nghiệp vụ và tiến trình xử lý nền được khởi tạo trong chương trình máy chủ Go. Cách tổ chức này có đặc điểm của kiến trúc nguyên khối mô-đun (Modular Monolith), với các nhóm nghiệp vụ được phân tách trong mã nguồn nhưng cùng được triển khai trong tiến trình máy chủ (xem Hình 4.2).
  - **Thành:** Các mô-đun nghiệp vụ và tiến trình nền được khởi tạo trong cùng chương trình máy chủ Go, theo kiến trúc nguyên khối mô-đun (Modular Monolith): các nhóm nghiệp vụ tách biệt trong mã nguồn nhưng chạy chung một tiến trình (xem Hình 4.2).
- **Rút gọn** [535]: Các mô-đun dùng chung cơ sở dữ liệu nhưng đảm nhiệm các bước khác nhau. Dịch vụ đơn hàng ghi biến động kho, còn tiến trình nền đưa thay đổi tới kênh. Phụ lục C đối chiếu trách nhiệm từng thành phần với lược đồ và truy vấn liên quan.
  - **Thành:** Các mô-đun dùng chung cơ sở dữ liệu nhưng đảm nhiệm các bước khác nhau: dịch vụ đơn hàng ghi biến động kho, còn tiến trình nền đưa thay đổi tới kênh. Phụ lục C đối chiếu trách nhiệm từng thành phần với lược đồ và truy vấn liên quan.
- **Rút gọn** [540]: Dịch vụ db sử dụng PostgreSQL 17 và lưu dữ liệu vận hành của Core. Dịch vụ migrate thực hiện cập nhật lược đồ cơ sở dữ liệu trước khi ứng dụng API được khởi động theo quan hệ phụ thuộc đã khai báo.
  - **Thành:** Dịch vụ db dùng PostgreSQL 17 để lưu dữ liệu của Core; dịch vụ migrate cập nhật lược đồ trước khi dịch vụ api khởi động, còn Nginx cung cấp giao diện người bán và chuyển tiếp yêu cầu đến máy chủ Go.
- **Xóa** [541]: Dịch vụ api chờ cơ sở dữ liệu đáp ứng điều kiện kiểm tra và quá trình migration hoàn tất thành công. Dịch vụ Nginx phụ thuộc vào trạng thái sẵn sàng của API. Docker Compose hỗ trợ các điều kiện khởi động riêng cho dịch vụ đã sẵn sàng và tác vụ đã hoàn thành thành công (Docker Inc., n.d.-a).
- **Xóa** [542]: Nginx đảm nhiệm việc cung cấp tài nguyên giao diện người bán và chuyển tiếp các yêu cầu đến máy chủ Go. Đối với đường dẫn nhận sự kiện thời gian thực, cấu hình Nginx tắt cơ chế đệm phản hồi để hỗ trợ truyền dữ liệu liên tục. Khi tắt bộ đệm, Nginx chuyển tiếp dữ liệu tới máy khách ngay khi nhận được từ máy chủ phía sau (NGINX, n.d.).
- **Xóa** [543]: Dịch vụ dbtools thuộc nhóm cấu hình tools. Bộ dịch vụ phục vụ cửa hàng WooCommerce gồm wordpress, woocommerce-db và công cụ wordpress-cli. Tại phiên bản Compose được khảo sát, wordpress và woocommerce-db được khai báo trực tiếp, còn wordpress-cli thuộc nhóm woocommerce-tools. Việc sử dụng chức năng kết nối WooCommerce trong Core tiếp tục phụ thuộc vào cấu hình tích hợp. Trong Docker Compose, cấu hình profile cho phép lựa chọn nhóm dịch vụ cần khởi chạy (Docker Inc., n.d.-b).
- **Rút gọn** [544]: Cấu trúc triển khai này tạo điều kiện xây dựng môi trường phát triển có cơ sở dữ liệu riêng cho Core và cửa hàng WooCommerce. Sơ đồ thể hiện cấu hình có trong dự án, chưa đại diện cho một hạ tầng đã vận hành thương mại.
  - **Thành:** Sơ đồ thể hiện cấu hình môi trường phát triển có trong dự án, chưa đại diện cho một hạ tầng đã vận hành thương mại.

## 4.2.2. Đối chiếu bộ định tuyến, đặc tả và ứng dụng gọi API

- **Xóa** [546]: Phương pháp kiểm kê API
- **Rút gọn** [548]: Đơn vị kiểm kê là một cặp phương thức HTTP và đường dẫn. Cách xác định này cho phép phân biệt các thao tác sử dụng cùng một đường dẫn nhưng khác phương thức, chẳng hạn thao tác đọc và cập nhật tài nguyên.
  - **Thành:** Đơn vị kiểm kê là một cặp phương thức HTTP và đường dẫn đã chuẩn hóa, để phân biệt các thao tác cùng đường dẫn nhưng khác phương thức. So sánh tập cặp của bộ định tuyến với tập cặp của đặc tả OpenAPI cho biết phần chung, phần chỉ có trong bộ định tuyến và tỷ lệ bao phủ của đặc tả.
- **Xóa** [549]: Gọi  là tập các cặp phương thức và đường dẫn có thể được đăng ký trong bộ định tuyến,  là tập các cặp được khai báo trong đặc tả OpenAPI.
- **Xóa** [550]: (4.1)
- **Xóa** [551]: Trong đó  là phương thức HTTP,  là đường dẫn đã chuẩn hóa và  là số cặp duy nhất.
- **Xóa** [552]: Tập các API có mặt trong cả hai nguồn được xác định bằng
- **Xóa** [553]: (4.2)
- **Xóa** [554]: Tập các API chỉ có trong bộ định tuyến được xác định bằng
- **Xóa** [555]: (4.3)
- **Xóa** [556]: Trong quá trình kiểm kê, những đường dẫn được khai báo bằng biến cơ sở được ghép thành đường dẫn đầy đủ. Biểu thức lựa chọn inventory|checkpoints tạidòng 201 của router.go được khai triển thành hai trường hợp. Bốn thao tác resume, retry, cancel và remove tại dòng 248–249 được khai triển thành bốn đường dẫn riêng.
- **Xóa** [557]: Những lời gọi truy xuất thông tin HTTP như Header.Get được loại khỏi tập thao tác đăng ký API.
- **Rút gọn** [558]: Phạm vi kiểm kê gồm các đường dẫn dùng chung và các đường dẫn riêng cho Shopify, WooCommerce, Lazada và Tiki. Cùng một bộ lọc được áp dụng cho mã định tuyến và đặc tả OpenAPI tại phiên bản 7c6c3a75 (xem Bảng 4.4).
  - **Thành:** Phạm vi kiểm kê gồm các đường dẫn dùng chung và các đường dẫn riêng cho bốn kênh; đường dẫn khai báo bằng biến cơ sở được ghép thành đường dẫn đầy đủ, và cùng một bộ lọc được áp dụng cho mã định tuyến và đặc tả OpenAPI (xem Bảng 4.4).
- **Xóa** [561]: Tỷ lệ bao phủ về phương thức và đường dẫn của đặc tả OpenAPI đối với các API trong phạm vi khảo sát là
- **Xóa** [562]: (4.4)
- **Xóa** [563]: Trong phạm vi 252 API sản phẩm, tỷ lệ tương ứng là
- **Xóa** [564]: (4.5)
- **Rút gọn** [565]: Trong 32 cặp chưa được mô tả trong OpenAPI, 28 cặp thuộc nhóm tích hợp Lazada và 4 cặp thuộc nhóm tích hợp Tiki.
  - **Thành:** Như vậy, đặc tả OpenAPI mô tả 234 trên 266 cặp thuộc phạm vi khảo sát và 220 trên 252 cặp thuộc phạm vi phần mềm. Trong 32 cặp chưa được mô tả trong OpenAPI, 28 cặp thuộc nhóm tích hợp Lazada và 4 cặp thuộc nhóm tích hợp Tiki.
- **Rút gọn** [566]: Các tỷ lệ trên phản ánh mức độ trùng khớp về phương thức và đường dẫn tại thời điểm khảo sát. Để xác định mức độ tương thích đầy đủ, quá trình kiểm thử còn phải xem xét cấu trúc yêu cầu, dữ liệu phản hồi, mã lỗi, phân quyền và điều kiện kích hoạt từng chức năng.
  - **Thành:** Các tỷ lệ này chỉ phản ánh mức trùng khớp về phương thức và đường dẫn; tương thích đầy đủ còn đòi hỏi kiểm tra cấu trúc yêu cầu, phản hồi, mã lỗi, phân quyền và điều kiện kích hoạt từng chức năng.

## 4.3.1. Mô hình dữ liệu

- **Rút gọn** [571]: Mô hình dữ liệu của hệ thống được xây dựng dựa trên những nguyên tắc sau.
  - **Thành:** Mô hình dữ liệu tuân theo các nguyên tắc: mỗi biến thể có định danh nội bộ và số dư riêng; một sản phẩm gồm nhiều biến thể; nhiều bản đăng có thể liên kết với một biến thể; mọi thay đổi số dư truy ngược được đến nghiệp vụ phát sinh; định danh đơn bên ngoài gắn với phạm vi nguồn; sự kiện đồng bộ, công việc phân phối và lịch sử thử lại được quản lý riêng; quyền bán từng kênh được kiểm soát theo phiên bản phương án phân bổ. Các nguyên tắc này được hiện thực qua khóa chính, khóa ngoại, ràng buộc duy nhất, điều kiện kiểm tra và quy tắc trong dịch vụ nghiệp vụ.
- **Xóa** [572]: –Mỗi biến thể sản phẩm có định danh nội bộ và số dư tồn kho riêng.
- **Xóa** [573]: –Một sản phẩm có thể gồm nhiều biến thể khác nhau.
- **Xóa** [574]: –Các bản đăng trên nhiều kênh có thể cùng liên kết với một biến thể nội bộ.
- **Xóa** [575]: –Những thay đổi về số dư phải được truy ngược đến nghiệp vụ phát sinh.
- **Xóa** [576]: –Định danh đơn bên ngoài phải được gắn với phạm vi nguồn dữ liệu.
- **Xóa** [577]: –Sự kiện đồng bộ, công việc phân phối và lịch sử thử lại được quản lý riêng.
- **Xóa** [578]: –Quyền bán tại từng kênh được kiểm soát theo phiên bản phương án phân bổ.
- **Xóa** [579]: Các nguyên tắc này được hiện thực thông qua khóa chính, khóa ngoại, ràng buộc duy nhất, điều kiện kiểm tra dữ liệu và các quy tắc trong dịch vụ nghiệp vụ.
- **Rút gọn** [583]: Hình 4.4 tập trung vào những quan hệ cần thiết để giải thích quá trình bán hàng và đồng bộ tồn kho. Các bảng chuyên biệt phục vụ xác thực, giá, nhập hàng, lịch sử thanh toán, phân bổ và chuyển giao được phân tích theo nhóm nghiệp vụ tương ứng.
  - **Thành:** Hình 4.4 chỉ thể hiện những quan hệ cần thiết để giải thích quá trình bán hàng và đồng bộ tồn kho; các bảng chuyên biệt được phân tích theo nhóm nghiệp vụ tương ứng.
- **Rút gọn** [584]: Khi truy vết một dòng hàng, mã biến thể nối dòng đơn với số dư kho. Tài khoản kênh và định danh bản đăng xác định đích đồng bộ. Việc tra cứu lịch sử phảigiữ cả hai nhóm khóa để tránh đối chiếu nhầm hai gian hàng cùng sử dụng một SKU. Quan hệ giữa các bảng và các ràng buộc tương ứng được mô tả trong Phụ lục C.
  - **Thành:** Khi truy vết một dòng hàng, mã biến thể nối dòng đơn với số dư kho, còn tài khoản kênh và định danh bản đăng xác định đích đồng bộ; phải giữ cả hai nhóm khóa để không nhầm hai gian hàng cùng dùng một SKU. Quan hệ và ràng buộc giữa các bảng được mô tả trong Phụ lục C.

## 4.3.2. Ghi nhận đơn hàng tại quầy và từ nền tảng bên ngoài

- **Rút gọn** [594]: Trong quá trình xử lý, dịch vụ tạo đơn sử dụng LockBalances để khóa các số dư theo thứ tự định danh biến thể. Sau đó, hệ thống kiểm tra số lượng cần bán và hạn mức POS cho toàn bộ giỏ.
  - **Thành:** Dịch vụ tạo đơn khóa các số dư theo thứ tự định danh biến thể, kiểm tra số lượng cần bán và hạn mức POS cho toàn bộ giỏ, rồi thực hiện giữ và xác nhận bán từng dòng trong cùng giao dịch với việc ghi đơn, cập nhật hạn mức và ghi nhận sự kiện liên quan.
- **Xóa** [595]: Khi những điều kiện này được đáp ứng, hệ thống thực hiện Hold và Sell đối với từng dòng. Các thao tác được thực hiện trong cùng giao dịch với việc ghi đơn, cập nhật hạn mức và ghi nhận sự kiện liên quan.
- **Xóa** [596]: Đối với một giao dịch bán mới có số lượng , khi không có thay đổi khác trong cùng phạm vi quan sát, kết quả cuối cùng là
- **Xóa** [597]: (4.7)
- **Rút gọn** [598]: Trường hợp phát sinh lỗi trước khi giao dịch hoàn tất, những thay đổi chưa được ghi nhận chính thức sẽ được hoàn tác.
  - **Thành:** Kết quả của một giao dịch bán mới tuân theo biểu thức (3.12); trường hợp phát sinh lỗi trước khi giao dịch hoàn tất, những thay đổi chưa được ghi nhận chính thức sẽ được hoàn tác.
- **Rút gọn** [600]: Một khó khăn trong xử lý giao dịch trực tuyến là máy khách có thể không nhận được phản hồi mặc dù giao dịch đã hoàn tất tại máy chủ.
  - **Thành:** Máy khách có thể không nhận được phản hồi dù giao dịch đã hoàn tất tại máy chủ. Vì vậy, Seller lưu lần bán đang chờ trước khi gửi; khi thực hiện lại, ứng dụng dùng khóa và nội dung đã lưu, và máy chủ trả kết quả cũ nếu giao dịch đã tồn tại với nội dung phù hợp.
- **Xóa** [601]: Ứng dụng Seller lưu thông tin lần bán đang chờ trước khi gửi yêu cầu. Nếu kết quả chưa được xác định, trạng thái giao dịch được duy trì để phục hồi.
- **Xóa** [602]: Khi thực hiện lại thao tác, ứng dụng sử dụng khóa và nội dung đã lưu. Dịch vụ phía máy chủ đối chiếu thông tin với bản ghi lệnh đã xử lý. Nếu giao dịch tồn tại và nội dung phù hợp, kết quả đã lưu được trả về cho thiết bị.
- **Rút gọn** [603]: Đối với một giao dịch bán thành công được gửi lại, tiêu chí kiểm chứng được xác định bằng
  - **Thành:** Với một giao dịch bán thành công được gửi lại, tiêu chí kiểm chứng là chỉ có một đơn phát sinh từ lần bán đó, định danh đơn nhận được sau khi gửi lại trùng với đơn ban đầu và tồn kho chỉ giảm ròng một lần, như tiêu chí chống lặp tại Bảng 4.3.
- **Xóa** [604]: (4.8)
- **Xóa** [605]: (4.9)
- **Xóa** [606]: (4.10)
- **Xóa** [607]: Trong đó  là số đơn phát sinh từ cùng một lần bán và  là định danh đơn nhận được sau khi gửi lại yêu cầu.
- **Rút gọn** [608]: Đối với bước thanh toán, khi phục hồi một giao dịch chưa rõ kết quả, giao diện đọc trạng thái hiện tại của đơn trước khi quyết định có cần tiếp tục gửi xác nhận thanh toán hay không.
  - **Thành:** Với bước thanh toán, khi phục hồi một giao dịch chưa rõ kết quả, giao diện đọc trạng thái hiện tại của đơn trước khi quyết định có cần gửi tiếp xác nhận thanh toán hay không.
- **Rút gọn** [610]: Khác với đơn POS được khởi tạo trực tiếp tại Seller, đơn trên nền tảng thương mại điện tử có thể đã được kênh tiếp nhận trước khi Core nhận được thông tin.
  - **Thành:** Khác với đơn POS khởi tạo tại Seller, đơn trên nền tảng thương mại điện tử có thể đã được kênh nhận trước khi Core có thông tin, nên quá trình tiếp nhận phải đồng thời xác minh nguồn, xử lý thông báo lặp và xác định đúng biến thể nội bộ (xem Hình 4.6).
- **Xóa** [611]: Quá trình tiếp nhận cần giải quyết đồng thời ba vấn đề gồm xác minh nguồn, xử lý thông báo lặp và xác định đúng biến thể nội bộ (xem Hình 4.6).
- **Rút gọn** [614]: Sau khi nhận dữ liệu, bộ kết nối chuyển thông tin sang cấu trúc đơn hàng chuẩn của Core. Hệ thống kiểm tra cửa hàng, kênh, mã đơn bên ngoài và mã sự kiện.
  - **Thành:** Bộ kết nối chuyển dữ liệu sang cấu trúc đơn chuẩn của Core; hệ thống kiểm tra cửa hàng, kênh, mã đơn bên ngoài và mã sự kiện, đối chiếu dòng hàng với bản đăng thuộc nguồn tương ứng, rồi dùng chung quy trình bán hàng nội bộ để giữ thống nhất quy tắc tồn kho giữa đơn tại quầy và đơn từ kênh.
- **Xóa** [615]: Các dòng hàng được đối chiếu với bản đăng thuộc nguồn tương ứng. Khi toàn bộ dòng hàng đã được xác định, dịch vụ tiếp nhận có thể sử dụng quy trình bán hàng nội bộ với thông tin định danh nguồn của đơn.
- **Xóa** [616]: Việc sử dụng chung cơ chế cập nhật số dư giúp duy trì các quy tắc tồn kho giữa đơn tại quầy và đơn được tiếp nhận từ những nền tảng khác nhau.

## 4.3.3. Đồng bộ, phục hồi và hạn mức

- **Rút gọn** [621]: Tiến trình Dispatcher thực hiện những bước sau.
  - **Thành:** Tiến trình Dispatcher tìm sự kiện đến hạn, nhận một nhóm sự kiện kèm thời hạn chiếm quyền xử lý, đọc trạng thái biến thể và các bản đăng liên quan, đối chiếu phiên bản kho với phiên bản phân bổ, tạo hoặc tiếp tục công việc đồng bộ cho từng kênh, chuyển yêu cầu đến bộ kết nối, lưu kết quả và bằng chứng từng lần thực hiện, rồi xác định trạng thái tiếp theo của sự kiện.
- **Xóa** [622]: 1.Tìm các sự kiện đến thời điểm xử lý.
- **Xóa** [623]: 2.Tiếp nhận một nhóm sự kiện và thiết lập thời hạn chiếm quyền xử lý.
- **Xóa** [624]: 3.Đọc trạng thái biến thể và các bản đăng liên quan.
- **Xóa** [625]: 4.Đối chiếu phiên bản kho với phiên bản phương án phân bổ.
- **Xóa** [626]: 5.Tạo hoặc tiếp tục công việc đồng bộ theo từng kênh.
- **Xóa** [627]: 6.Chuyển yêu cầu đến bộ kết nối.
- **Xóa** [628]: 7.Lưu kết quả và bằng chứng của từng lần thực hiện.
- **Xóa** [629]: 8.Xác định trạng thái tiếp theo của sự kiện.
- **Xóa** [630]: Phương thức này sử dụng FOR UPDATE SKIP LOCKED để phân phối công việc giữa các tiến trình có khả năng cùng khai thác hàng đợi. Việc thiết lập thời hạn xử lý giúp sự kiện có thể được tiếp nhận lại khi tiến trình trước đó bị gián đoạn (PostgreSQL Global Development Group, n.d.-f).
- **Rút gọn** [632]: Trong phương thức đồng bộ định kỳ, tiến trình Poller truy vấn những bản đăng cần được xem xét tại mỗi chu kỳ.
  - **Thành:** Trong đồng bộ định kỳ, tiến trình Poller truy vấn các bản đăng cần xem xét ở mỗi chu kỳ, lấy số dư, mục tiêu phân bổ và phiên bản đã gửi, rồi chuyển số lượng mục tiêu đến bộ kết nối khi có thay đổi.
- **Xóa** [633]: Đối với từng bản đăng, hệ thống lấy thông tin số dư, mục tiêu phân bổ và phiên bản đã gửi. Khi có thay đổi cần xử lý, tiến trình xác định số lượng mục tiêu và chuyển yêu cầu đến bộ kết nối phù hợp.
- **Rút gọn** [634]: Sự khác biệt cơ bản giữa hai phương thức được thể hiện ở nguồn kích hoạt công việc. Phương thức theo sự kiện khai thác các bản ghi thay đổi được lưu tronghàng đợi, trong khi phương thức định kỳ lựa chọn những bản đăng cần được cập nhật thông qua truy vấn tại mỗi chu kỳ.
  - **Thành:** Khác biệt cơ bản nằm ở nguồn kích hoạt: phương thức theo sự kiện dùng các bản ghi thay đổi trong hàng đợi, còn phương thức định kỳ chọn bản đăng cần cập nhật bằng truy vấn ở mỗi chu kỳ.
- **Rút gọn** [635]: Theo chương trình khởi tạo máy chủ, chế độ eda sử dụng Dispatcher khi chu kỳ tương ứng lớn hơn 0. Chế độ polling sử dụng Poller. Chế độ disabled tắt luồng phân phối tồn tự động theo hai phương thức này.
  - **Thành:** Cấu hình máy chủ chọn chế độ theo sự kiện (Dispatcher), chế độ định kỳ (Poller) hoặc tắt luồng phân phối tồn tự động.
- **Rút gọn** [637]: Mỗi biến động kho có thể làm thay đổi phiên bản dữ liệu. Bên cạnh đó, một thay đổi trong chính sách phân bổ có thể làm thay đổi số lượng mục tiêu ngay cả khi số dư vật lý không thay đổi.
  - **Thành:** Phiên bản dữ liệu đổi theo mỗi biến động kho, còn mục tiêu có thể đổi theo chính sách phân bổ dù số dư vật lý giữ nguyên. Vì vậy, quá trình đồng bộ xét đồng thời phiên bản số dư, phiên bản phân bổ và mục tiêu của bản đăng; công việc không còn khớp phiên bản hoặc mục tiêu hợp lệ được chuyển sang trạng thái superseded (mục 3.1.2).
- **Xóa** [638]: Vì vậy, quá trình đồng bộ cần xem xét đồng thời phiên bản số dư kho, phiên bản phân bổ và số lượng mục tiêu của bản đăng.
- **Xóa** [639]: Giả sử bản đăng A-103 có mục tiêu 5 chiếc ở phiên bản 10. Sau một giao dịch bán mới, mục tiêu thay đổi thành 3 chiếc ở phiên bản 11.
- **Xóa** [640]: Nếu phiên bản 11 được gửi thành công trước khi phiên bản 10 hoàn tất, công việc cũ cần được nhận diện để tránh ghi đè số lượng đã cập nhật. Trong mã nguồn, một công việc không còn tương ứng với phiên bản hoặc mục tiêu hợp lệ có thể được chuyển sang trạng thái superseded.
- **Rút gọn** [642]: Quá trình gửi dữ liệu ra hệ thống bên ngoài có thể gặp nhiều loại sự cố. Mỗi loại sự cố cần được xử lý dựa trên khả năng tiếp tục thực hiện và mức độ xác định của kết quả trước đó (xem Bảng 4.5).
  - **Thành:** Quá trình gửi dữ liệu ra hệ thống bên ngoài có thể gặp nhiều loại sự cố; mỗi loại được xử lý dựa trên khả năng tiếp tục thực hiện và mức độ xác định của kết quả trước đó (xem Bảng 4.5).
- **Rút gọn** [645]: Trong quá trình xử lý nhiều đích, hệ thống ghi nhận kết quả riêng của từng công việc. Lỗi tại một bản đăng có thể được lưu lại để tiếp tục xử lý trong khi những bản đăng khác được kiểm tra độc lập.
  - **Thành:** Kết quả được ghi riêng cho từng công việc, nên lỗi tại một bản đăng không ngăn việc kiểm tra các bản đăng khác; trạng thái của sự kiện tổng hợp được xác định sau khi xét các công việc liên quan.
- **Xóa** [646]: Trạng thái của sự kiện tổng hợp được xác định sau khi xem xét các công việc liên quan. Các trường hợp còn có khả năng thử lại, bị từ chối hoặc đã hoàn tất được xử lý theo những nhánh riêng.
- **Rút gọn** [648]: Đối soát là quá trình kiểm tra sự phù hợp giữa số lượng mục tiêu tại Core và số lượng quan sát trên nền tảng bên ngoài.
  - **Thành:** Đối soát kiểm tra sự phù hợp giữa mục tiêu tại Core và số lượng quan sát trên kênh: với mỗi bản đăng, hệ thống đọc trạng thái hiện tại, so với mục tiêu và kiểm tra điều kiện về quyền ghi, đơn đang chờ tiếp nhận và phương án phân bổ.
- **Xóa** [649]: Đối với một bản đăng, hệ thống thực hiện đọc trạng thái hiện tại của kênh, so sánh với mục tiêu và kiểm tra điều kiện liên quan đến quyền ghi, đơn đang chờ tiếp nhận và phương án phân bổ.
- **Rút gọn** [650]: Một trường hợp cần được xem xét thận trọng là số tồn trên kênh giảm trước khi Core nhận được đơn tương ứng. Nếu hệ thống lập tức ghi tăng trở lại theo số lượng cũ, phần hàng vừa được khách hàng mua có thể tiếp tục được chào bán.
  - **Thành:** Cần thận trọng khi số tồn trên kênh giảm trước khi Core nhận được đơn tương ứng: ghi tăng lại ngay theo số cũ có thể khiến phần hàng khách vừa mua tiếp tục được chào bán, nên trường hợp có đơn liên quan đang chờ xử lý hoặc chưa rõ nguyên nhân giảm tồn có thể được trì hoãn.
- **Xóa** [651]: Trong reconciler.go, những trường hợp có đơn liên quan đang chờ xử lý hoặc chưa đủ căn cứ xác định nguyên nhân giảm tồn có thể được trì hoãn. Việc sửa sai lệch còn phụ thuộc vào khả năng ghi của bộ kết nối và chính sách được cấu hình.
- **Rút gọn** [652]: Đối soát định kỳ được kích hoạt bằng cấu hình riêng và giới hạn ngoài môi trường production tại phiên bản chương trình được khảo sát. Đối soát theo yêu cầu của quản trị viên được kiểm tra theo khả năng cung cấp dịch vụ và quyền xử lý tương ứng.
  - **Thành:** Đối soát định kỳ được bật bằng cấu hình riêng và chỉ chạy ngoài môi trường production ở phiên bản chương trình được khảo sát.
- **Rút gọn** [654]: Xét tình huống độc lập trong đó cửa hàng còn 2 chiếc áo AO-DEN-M khả dụng cho hai kênh trực tuyến.
  - **Thành:** Xét tình huống độc lập: còn 2 chiếc AO-DEN-M khả dụng cho hai kênh trực tuyến, A đã dùng hết hạn mức, B còn được bán 2 chiếc, và người bán muốn chuyển một phần quyền bán từ B sang A để cả hai kênh cùng nhận được đơn (xem Bảng 4.6).
- **Xóa** [655]: Kênh A đã sử dụng hết hạn mức được cấp. Kênh B còn được phép bán 2 chiếc. Người bán muốn chuyển một phần quyền bán từ B sang A để cả hai kênh cùng có khả năng tiếp nhận đơn (xem Bảng 4.6).
- **Rút gọn** [659]: Nếu kênh A được tăng trước khi kênh B giảm, tổng hạn mức tạm thời sẽ là 3 chiếc, vượt quá ngân sách 2 chiếc. Do đó, thứ tự thực thi đóng vai trò trực tiếp trong việc kiểm soát nguy cơ nhận vượt mức phân bổ (xem Hình 4.7).
  - **Thành:** Nếu tăng A trước khi B giảm, tổng hạn mức tạm thời là 3 chiếc, vượt ngân sách 2 chiếc; vì vậy, thứ tự thực thi quyết định trực tiếp nguy cơ nhận vượt mức phân bổ (xem Hình 4.7).
- **Rút gọn** [662]: Trong mã nguồn, phương án phân bổ được thực hiện qua các giai đoạn chính (xem Bảng 4.7).
  - **Thành:** Phương án phân bổ được thực thi qua các giai đoạn kiểm tra điều kiện và phiên bản, thực hiện các bước giảm hạn mức, xác minh kết quả giảm tại nguồn, thực hiện các bước tăng đủ điều kiện, xác minh kết quả tăng, đối chiếu cuối cùng và hoàn tất phương án đã được xác minh.
- **Xóa** [663]: Bảng 4.7: Các giai đoạn của quá trình điều chuyển hạn mức
- **Xóa** [664]: Giai đoạn | Ý nghĩa || checking_conditions | Kiểm tra điều kiện thực thi và phiên bản. || decreasing | Thực hiện những bước giảm hạn mức. || verifying_decreases | Xác minh kết quả giảm tại nguồn. || increasing | Thực hiện những bước tăng đủ điều kiện. || verifying_increases | Xác minh kết quả tăng. || final_verification | Đối chiếu cuối cùng của phương án. || completed | Hoàn tất phương án đã được xác minh.
- **Rút gọn** [666]: Giả sử hệ thống đã gửi yêu cầu giảm số lượng trên kênh B từ 2 xuống 1 nhưng không nhận được phản hồi.
  - **Thành:** Giả sử yêu cầu giảm số lượng trên B từ 2 xuống 1 không nhận được phản hồi: B có thể đã giảm nhưng phản hồi bị mất, hoặc chưa thực hiện. Tăng A lúc này có thể làm tổng quyền bán vượt ngân sách, còn gửi lại một lệnh điều chỉnh theo chênh lệch khi chưa kiểm tra có thể làm B bị giảm thêm.
- **Xóa** [667]: Tại thời điểm đó, có thể xảy ra hai trường hợp. Kênh B đã thực hiện thay đổi nhưng phản hồi bị mất, hoặc thao tác chưa được kênh B thực hiện.
- **Xóa** [668]: Nếu Core tiếp tục tăng hạn mức của A trong khi B chưa thực hiện giảm, tổng quyền bán có nguy cơ vượt ngân sách. Nếu Core thực hiện lại một thao tác điều chỉnh theo chênh lệch mà chưa kiểm tra kết quả trước, số lượng tại B có thể bị giảm thêm.
- **Rút gọn** [669]: Phương pháp xử lý được lựa chọn là duy trì trạng thái chờ xác minh, đọc lại số lượng tại B và kiểm tra các thay đổi có thể phát sinh trong khoảng thời gian chờ.
  - **Thành:** Vì vậy, bước giảm được giữ ở trạng thái chờ xác minh và Core đọc lại số lượng tại B, đồng thời kiểm tra thay đổi phát sinh trong lúc chờ. Khi số quan sát khớp mục tiêu và điều kiện của phương án vẫn hợp lệ, hệ thống mới chuyển sang giai đoạn tiếp theo; nếu có đơn mới, số dư hoặc quyền ghi thay đổi, phương án được đánh giá lại.
- **Xóa** [670]: Khi số lượng quan sát phù hợp với mục tiêu và những điều kiện của phương án vẫn hợp lệ, hệ thống có thể chuyển sang giai đoạn tiếp theo. Trường hợp xuất hiện đơn hàng mới, thay đổi số dư hoặc thay đổi quyền ghi, phương án cần được đánh giá lại.
- **Xóa** [671]: Cơ chế này giúp kiểm soát thứ tự thực hiện các thao tác phân bổ trong môi trường có nhiều hệ thống độc lập. Tính nguyên tử của giao dịch PostgreSQL tại Core không tạo ra một giao dịch phân tán nguyên tử bao trùm các nền tảng bên ngoài.
- **Rút gọn** [672]: Phép thử đặt các giao dịch vào cùng điều kiện ban đầu rồi đối chiếu phiên bản, lượng tồn và kết quả đọc lại tại từng đích. Khi mất phản hồi, phải xác minh thay đổi trước khi tăng hạn mức ở kênh nhận. Phụ lục D trình bày quy trình thu thập chứng cứ.
  - **Thành:** Phép thử đặt các giao dịch vào cùng điều kiện ban đầu rồi đối chiếu phiên bản, lượng tồn và kết quả đọc lại tại từng đích; quy trình thu thập chứng cứ được trình bày ở Phụ lục D.

## 4.4.1. Duyệt nguồn trước khi dùng chung tồn

- **Rút gọn** [676]: Một cửa hàng có thể đã đăng bán cùng một sản phẩm trên nhiều nền tảng trước khi sử dụng hệ thống quản lý tập trung. Danh mục trên từng nền tảng có thể được tạo tại những thời điểm khác nhau và sử dụng các quy tắc đặt tên riêng.
  - **Thành:** Một cửa hàng có thể đã đăng cùng sản phẩm trên nhiều nền tảng với cách đặt tên riêng. Tạo một biến thể nội bộ cho mỗi bản đăng sẽ tách một mặt hàng thành nhiều số dư, còn liên kết theo một thuộc tính duy nhất có thể gộp các mặt hàng khác nhau. Vì vậy, đề tài chọn quy trình tiếp nhận theo phiên: dữ liệu nguồn được lưu lại để đối chiếu và quản trị viên kiểm tra trước khi duyệt quan hệ giữa các biến thể.
- **Xóa** [677]: Nếu hệ thống tiếp nhận trực tiếp các bản đăng và tạo một biến thể nội bộ cho mỗi bản, cùng một mặt hàng có thể bị phân tách thành nhiều số dư. Ngược lại, việc liên kết dựa trên một thuộc tính duy nhất có thể khiến những mặt hàng khác nhau bị gộp vào cùng một số dư.
- **Xóa** [678]: Đề tài lựa chọn quy trình tiếp nhận theo phiên, trong đó dữ liệu nguồn được lưu lại để đối chiếu và người quản trị có thể kiểm tra trước khi phê duyệt quan hệ giữa các biến thể.
- **Rút gọn** [680]: Những thông tin được xem xét trong quá trình liên kết gồm
  - **Thành:** Quá trình liên kết xem xét cửa hàng và tài khoản kênh, định danh sản phẩm và biến thể bên ngoài, SKU của người bán, tên sản phẩm và biến thể, màu, cỡ, quy cách đóng gói, trạng thái hoạt động, liên kết đã có, phiên bản nguồn và thời điểm quan sát. Giữ lại thông tin nguồn cho biết quyết định liên kết đã dựa trên trạng thái nào của dữ liệu.
- **Xóa** [681]: –Cửa hàng và tài khoản kênh.
- **Xóa** [682]: –Định danh sản phẩm bên ngoài.
- **Xóa** [683]: –Định danh biến thể bên ngoài.
- **Xóa** [684]: –Mã SKU của người bán.
- **Xóa** [685]: –Tên sản phẩm và tên biến thể.
- **Xóa** [686]: –Màu sắc, kích cỡ và quy cách đóng gói.
- **Xóa** [687]: –Trạng thái hoạt động.
- **Xóa** [688]: –Liên kết đã tồn tại.
- **Xóa** [689]: –Phiên bản nguồn và thời điểm quan sát.
- **Xóa** [690]: Việc giữ lại thông tin nguồn cho phép xác định một quyết định liên kết đã được đưa ra dựa trên trạng thái nào của dữ liệu.
- **Rút gọn** [692]: Xét lại dữ liệu minh họa của Chương 2.
  - **Thành:** Với ba bản đăng ở Bảng 2.1, hệ thống chuẩn hóa thuộc tính rồi kiểm tra các thông tin quyết định khả năng thay thế sản phẩm: A và B được liên kết với AO-DEN-M sau khi xác minh màu, cỡ, kiểu sản phẩm và quy cách, còn C bị tách khỏi nhóm cỡ M vì khác cỡ dù trùng mã người bán với B.
- **Xóa** [693]: Bảng 4.8: Đối chiếu biến thể giữa các bản đăng
- **Xóa** [694]: Kênh | SKU trên kênh | Bản đăng | Màu | Cỡ | Quyết định || A | BLK-M | A-103 | Black | M | Liên kết với AO-DEN-M. || B | DEN-02 | B-217 | Đen | M | Liên kết với AO-DEN-M. || C | DEN-02 | C-351 | Đen | L | Tách khỏi nhóm kích cỡ M.
- **Xóa** [695]: Số liệu giả định dùng để minh họa quy tắc đối chiếu thuộc tính.
- **Xóa** [696]: Hệ thống chuẩn hóa cách biểu diễn thuộc tính và kiểm tra những thông tin có ý nghĩa đối với khả năng thay thế sản phẩm.
- **Xóa** [697]: Hai dòng A và B có thể được liên kết sau khi đã xác minh màu sắc, kích cỡ, kiểu sản phẩm và quy cách. Dòng C được tách riêng do khác kích cỡ, mặc dù mã người bán trùng với dòng B.
- **Rút gọn** [702]: Quy trình được tổ chức thành những bước có thể kiểm tra độc lập. Mỗi bước sử dụng kết quả của bước trước cùng phiên bản dữ liệu tương ứng.
  - **Thành:** Quy trình gồm các bước có thể kiểm tra độc lập, mỗi bước dùng kết quả và phiên bản dữ liệu của bước trước. Khi quyết định được duyệt, hệ thống lưu bằng chứng lựa chọn của quản trị viên và kiểm tra lại dữ liệu nguồn trước khi ghi danh mục.
- **Xóa** [703]: Khi quyết định được phê duyệt, hệ thống lưu bằng chứng về lựa chọn của người quản trị. Quá trình ghi danh mục tiếp tục thực hiện kiểm tra lại dữ liệu nguồn để hạn chế việc áp dụng một quyết định dựa trên thông tin đã thay đổi.
- **Rút gọn** [704]: Đối với một liên kết mới được tạo trong quy trình ghi danh mục, mã nguồn tạo bản đăng với trạng thái chưa tham gia phân bổ. Trong phạm vi được kiểm soát, quyền nhận diện có thể được lưu ở trạng thái IDENTITY_APPROVED.
  - **Thành:** Liên kết mới được tạo trong bước ghi danh mục chưa tham gia phân bổ và có thể chỉ được ghi nhận ở trạng thái đã duyệt nhận diện; quyền vận hành và tham gia phân bổ được cấp ở quy trình chuyển giao tương ứng.
- **Xóa** [705]: Việc chuyển sang trạng thái có quyền vận hành và tham gia phân bổ được thực hiện ở quy trình chuyển giao tương ứng.
- **Rút gọn** [706]: Trước khi chuyển quyền vận hành, người bán cần kiểm tra các liên kết chưa duyệt và những đơn còn liên quan. Đọc được danh mục chỉ xác nhận nguồn dữ liệu. Quyền ghi tồn được kiểm tra riêng như trình bày ở Phụ lục D.
  - **Thành:** Trước khi chuyển quyền vận hành, người bán cần kiểm tra các liên kết chưa duyệt và những đơn còn liên quan; quyền ghi tồn được kiểm tra riêng như trình bày ở Phụ lục D.

## 4.4.2. Phân bổ theo quy tắc và kiểm tra hàng trả

- **Rút gọn** [714]: Việc duy trì thông tin về phần hàng chưa được cấp cho phép người bán chủ động giữ lại một lượng hàng trước khi phân phối sang các kênh.
  - **Thành:** Phần ngân sách chưa được cấp cho phép người bán chủ động giữ lại một lượng hàng trước khi phân phối sang các kênh.

## CHƯƠNG 5. PHÂN TÍCH DỮ LIỆU

- **Rút gọn** [720]: Chương này trình bày kết quả phân tích dữ liệu thực nghiệm của hệ thống OctoFlow dựa trên phương pháp nghiên cứu và các tiêu chí đánh giá đã xác định trong Chương 3 và Chương 4. Nội dung tập trung vào khả năng bảo toàn số lượng tồn kho, xử lý giao dịch đồng thời, tiếp nhận đơn hàng từ nhiều nguồn, đồng bộ số lượng giữa các kênh và phục hồi khi xảy ra sự cố.
  - **Thành:** Chương này trình bày kết quả thực nghiệm của OctoFlow theo các tiêu chí ở Chương 3 và Chương 4, dựa trên nhật ký giao dịch, trạng thái tồn kho tại Core, lịch sử cập nhật trên từng kênh, kết quả kiểm thử tích hợp và các biên bản xác minh. Phân tích tách ba thời điểm: kênh tiếp nhận đơn, Core xác nhận giao dịch và số lượng mới được xác minh tại từng kênh.
- **Xóa** [721]: Dữ liệu được sử dụng bao gồm nhật ký giao dịch, trạng thái tồn kho tại hệ thống trung tâm, lịch sử cập nhật số lượng trên từng kênh, kết quả kiểm thử tích hợp và các biên bản xác minh chức năng đã được lưu trữ trong dự án.
- **Xóa** [722]: Quá trình phân tích phân biệt ba thời điểm có ý nghĩa nghiệp vụ khác nhau, gồm thời điểm kênh bán tiếp nhận đơn hàng, thời điểm hệ thống trung tâm xác nhận giao dịch và thời điểm số lượng tồn kho mới được xác minh tại từng kênh. Việc phân biệt các thời điểm này giúp đánh giá chính xác khả năng kiểm soát tồn kho và nhận diện những khoảng thời gian có nguy cơ phát sinh sai lệch.

## 5.1. Kết quả kiểm tra hệ thống

- **Xóa** [725]: Môi trường thực nghiệm
- **Rút gọn** [726]: Bộ dữ liệu thực nghiệm chính được thu thập từ các lần chạy ngày 20/10/2026 theo múi giờ UTC, tương ứng với ngày 21/10/2026 theo giờ Việt Nam. Các lần chạy được thực hiện trên cơ sở dữ liệu PostgreSQL cục bộ và sử dụng bộ mô phỏng kênh bán hàng của hệ thống.
  - **Thành:** Bộ dữ liệu chính gồm các lần chạy ngày 20/10/2026 (UTC), tức ngày 21/10/2026 theo giờ Việt Nam, trên PostgreSQL cục bộ với bộ mô phỏng kênh bán. Mỗi lần chạy dùng một lược đồ cơ sở dữ liệu riêng, khởi tạo trước kịch bản và loại bỏ sau khi kết thúc; thông số môi trường được tổng hợp tại Bảng 5.1.
- **Xóa** [727]: Mỗi lần thực nghiệm sử dụng một lược đồ cơ sở dữ liệu riêng biệt. Dữ liệu được khởi tạo trước khi thực hiện kịch bản và lược đồ được loại bỏ sau khi kết thúc. Phương pháp này giúp hạn chế ảnh hưởng giữa các lần chạy và bảo vệ dữ liệu đang được sử dụng trong môi trường phát triển.
- **Xóa** [728]: Các thông số môi trường được tổng hợp như sau.
- **Rút gọn** [731]: Đối chiếu lịch sử Git cho thấy các tệp mô tả chương trình thực nghiệm và bộ kết quả được đưa vào kho mã nguồn tại phiên bản b2cf4ea3. Trong khi đó, các tệp manifest.json ghi nhận mốc 610b1b46. Vì vậy, chương này sử dụng mốc phiên bản trong hồ sơ để xác định xuất xứ dữ liệu và sử dụng mã chương trình được lưu sau đó để giải thích cách tổ chức thí nghiệm.
  - **Thành:** Các tệp kết quả ghi mốc phiên bản 610b1b46, được dùng để xác định xuất xứ dữ liệu; vì hệ thống đã tiếp tục phát triển, kết quả lịch sử này cần được phân biệt với kết quả kiểm thử lại trên phiên bản hiện hành.
- **Xóa** [732]: Các số liệu phản ánh kết quả tại thời điểm thực nghiệm. Phiên bản mã nguồn được rà soát khi biên soạn báo cáo là 7c6c3a75. Do hệ thống đã tiếp tục phát triển, kết quả thực nghiệm lịch sử cần được phân biệt với kết quả kiểm thử lại trên phiên bản hiện hành.
- **Rút gọn** [738]: Kết quả ban đầu cho thấy việc đánh giá hệ thống thông qua số lượng đơn hàng được xác nhận chưa phản ánh đầy đủ trạng thái đồng bộ. Một giao dịch có thể đã hoàn tất tại Core trong khi một hoặc nhiều kênh vẫn đang sử dụng số lượng tồn kho trước giao dịch.
  - **Thành:** Số đơn được xác nhận chưa phản ánh đủ trạng thái đồng bộ, vì giao dịch có thể đã hoàn tất tại Core trong khi kênh vẫn dùng số tồn trước giao dịch; do đó, các kịch bản được phân tích theo cả kết quả xử lý đơn và diễn biến số lượng tại từng đích.
- **Xóa** [739]: Do đó, các kịch bản được phân tích theo cả kết quả xử lý đơn và diễn biến số lượng tại từng đích.
- **Xóa** [741]: Mục tiêu thực nghiệm
- **Rút gọn** [742]: Trong hoạt động bán hàng đa kênh, nhiều khách hàng có thể đồng thời đặt mua cùng một biến thể sản phẩm. Khi số lượng hàng còn lại thấp hơn tổng số lượng được yêu cầu, hệ thống phải xác định những giao dịch có thể được xác nhận và từ chối các giao dịch vượt quá khả năng cung ứng.
  - **Thành:** Kịch bản contention kiểm tra trường hợp số hàng còn lại thấp hơn tổng số yêu cầu, trên hai biến thể độc lập với mỗi yêu cầu một đơn vị: SHOE-001-BLK-41 có tồn ban đầu 3 và nhận 4 yêu cầu đồng thời; SHOE-001-BLK-42 có tồn ban đầu 1 và nhận 6 yêu cầu đồng thời.
- **Xóa** [743]: Kịch bản contention kiểm tra hai trường hợp cạnh tranh trên hai biến thể sản phẩm độc lập. Mỗi yêu cầu bán hàng có số lượng bằng một đơn vị.
- **Xóa** [744]: –Biến thể SHOE-001-BLK-41 có số lượng tồn ban đầu bằng 3 và nhận 4 yêu cầu đồng thời.
- **Xóa** [745]: –Biến thể SHOE-001-BLK-42 có số lượng tồn ban đầu bằng 1 và nhận 6 yêu cầu đồng thời.
- **Xóa** [746]: Các điều kiện ban đầu được xác định từ hàm runContention trong chương trình thực nghiệm và tài liệu mô tả kịch bản.
- **Xóa** [747]: Kết quả thực nghiệm
- **Xóa** [758]: Đánh giá
- **Xóa** [759]: Trong trường hợp có sáu yêu cầu đồng thời cạnh tranh đơn vị hàng cuối cùng, chỉ một giao dịch được xác nhận. Năm giao dịch còn lại nhận kết quả insufficient_stock.
- **Rút gọn** [760]: Kết quả phù hợp với cơ chế kiểm tra và cập nhật số dư trong giao dịch cơ sở dữ liệu đã trình bày ở Chương 3. Khi giao dịch đầu tiên sử dụng đơn vị hàng cuối cùng, những giao dịch tiếp theo phải xét số dư đã thay đổi trước khi đưa ra quyết định.
  - **Thành:** Kết quả phù hợp với cơ chế kiểm tra và cập nhật số dư trong giao dịch ở Chương 3: giao dịch sau phải xét số dư đã bị giao dịch trước thay đổi. Tỷ lệ từ chối 60% bắt nguồn từ việc số yêu cầu lớn hơn số hàng có thể cung ứng, nên việc từ chối sáu yêu cầu phù hợp với mục tiêu bảo toàn tồn kho.
- **Xóa** [761]: Tỷ lệ từ chối 60% trong kịch bản này xuất phát từ điều kiện số lượng yêu cầu lớn hơn số lượng hàng có thể cung ứng. Xét theo mục tiêu bảo toàn tồn kho, việc từ chối sáu yêu cầu là kết quả phù hợp với dữ liệu đầu vào.
- **Rút gọn** [762]: Hồ sơ kiểm thử cơ sở ngày 20/10/2026 còn ghi nhận trường hợp phát lại lệnh xác nhận không làm giảm tồn kho lần thứ hai. Kết quả này bổ sung bằng chứng cho khả năng kiểm soát giao dịch lặp trong phạm vi kiểm thử được thực hiện.
  - **Thành:** Hồ sơ kiểm thử cơ sở ngày 20/10/2026 còn ghi nhận việc phát lại lệnh xác nhận không làm giảm tồn kho lần thứ hai.
- **Rút gọn** [763]: Tuy nhiên, số lượng giao dịch trong kịch bản cạnh tranh còn hạn chế. Kết quả chưa đủ để đánh giá năng lực xử lý khi số lượng người dùng đồng thời tăng lên hàng trăm hoặc hàng nghìn yêu cầu.
  - **Thành:** Tuy nhiên, số giao dịch trong kịch bản còn ít, chưa đủ để đánh giá năng lực xử lý khi số yêu cầu đồng thời tăng lên hàng trăm hoặc hàng nghìn.
- **Xóa** [765]: Điều kiện thực nghiệm
- **Rút gọn** [766]: Kịch bản stale-channel mô phỏng tình huống một giao dịch tại cửa hàng làm giảm đáng kể lượng hàng thực tế trong khi kênh bán trực tuyến chưa nhận được thông tin cập nhật.
  - **Thành:** Kịch bản stale-channel mô phỏng một giao dịch tại cửa hàng làm giảm mạnh lượng hàng khi kênh trực tuyến chưa được cập nhật: SHOE-001-BLK-41 ban đầu có 20 đơn vị, mỗi kênh được cấp 10, rồi một giao dịch tại quầy bán 18 đơn vị và được Core xác nhận trước khi số mới đến các kênh.
- **Xóa** [767]: Ban đầu, biến thể SHOE-001-BLK-41 có 20 đơn vị hàng. Hai kênh bán được phân bổ số lượng bằng nhau, mỗi kênh 10 đơn vị.
- **Xóa** [768]: Sau đó, một giao dịch tại quầy bán trực tiếp 18 đơn vị. Giao dịch được Core xác nhận trước khi quá trình cập nhật số lượng đến các kênh được thực hiện.
- **Xóa** [774]: Kết quả xử lý các đơn hàng
- **Xóa** [778]: Kết quả trong tệp summary.json ghi nhận ba giao dịch được Core xác nhận. Khi phân tách theo nguồn phát sinh, ba giao dịch này gồm một giao dịch tại quầy và hai đơn hàng trực tuyến.
- **Xóa** [779]: Cả mười đơn hàng trực tuyến đều có trường channel_accepted bằng true. Trong đó, tám đơn có trạng thái xử lý tại Core là insufficient_stock.
- **Xóa** [784]: Diễn biến số lượng tồn kho
- **Xóa** [787]: Đánh giá
- **Rút gọn** [788]: Kết quả cho thấy hai đặc tính có thể đồng thời tồn tại trong hệ thống bán hàng đa kênh.
  - **Thành:** Bảng 5.5 cho thấy hai đặc tính cùng tồn tại. Thứ nhất, Core vẫn bảo toàn tồn kho: tổng số hàng được xác nhận bằng 20 đơn vị, đúng bằng tồn ban đầu, và số dư cuối bằng 0. Thứ hai, kênh vẫn có thể nhận đơn vượt khả năng cung ứng trong lúc thông tin tồn kho chưa được cập nhật.
- **Xóa** [789]: Thứ nhất, cơ sở dữ liệu trung tâm vẫn bảo toàn số lượng tồn kho. Tổng số lượng hàng được Core xác nhận bằng 20 đơn vị, đúng bằng số lượng hàng ban đầu. Số dư cuối cùng bằng 0.
- **Xóa** [790]: Thứ hai, kênh bán vẫn có khả năng tiếp nhận đơn vượt số lượng cung ứng thực tế trong khoảng thời gian thông tin tồn kho chưa được cập nhật.
- **Rút gọn** [791]: Điều này có ý nghĩa quan trọng đối với nghiệp vụ của người bán. Mặc dù hệ thống trung tâm có thể ngăn số dư âm, người bán vẫn có thể phải liên hệ khách hàng, điều chỉnh đơn, chờ bổ sung hàng hoặc thực hiện hủy đơn đối với những giao dịch đã được nền tảng bên ngoài tiếp nhận.
  - **Thành:** Dù Core ngăn được số dư âm, người bán vẫn có thể phải liên hệ khách, điều chỉnh, chờ bổ sung hàng hoặc hủy những đơn mà nền tảng bên ngoài đã nhận; vì vậy, cần kết hợp quản lý số dư tập trung với phân bổ quyền bán, kiểm soát phiên bản và đối soát định kỳ.
- **Xóa** [792]: Tình huống này cũng giải thích nguyên nhân cần kết hợp cơ chế quản lý số dư tập trung với việc phân bổ quyền bán, kiểm soát phiên bản và đối soát định kỳ.
- **Rút gọn** [793]: Tỷ lệ 80% phản ánh một kịch bản chủ động tạo ra tình trạng tồn kho cũ. Giá trị này không đại diện cho tỷ lệ thiếu hàng trong hoạt động kinh doanh thực tế.
  - **Thành:** Tỷ lệ 80% chỉ phản ánh một kịch bản chủ động tạo tình trạng tồn kho cũ, không đại diện cho tỷ lệ thiếu hàng trong hoạt động kinh doanh thực tế.
- **Rút gọn** [794]: Để phân biệt sai lệch nhất thời với lỗi không khôi phục được, từng lần cập nhật được ghép với phiên bản nguồn và kết quả tại đích. Phụ lục E trình bày diễn biến ở hai kênh, trường hợp thử lại sau lỗi và phân bố thời gian xử lý theo từng bộ tải. Thời gian ra quyết định tại Core không đại diện cho thời gian chờ đến khi kênh hiển thị đúng tồn.
  - **Thành:** Phụ lục E trình bày diễn biến ở hai kênh, trường hợp thử lại sau lỗi và phân bố thời gian xử lý theo từng bộ tải, trong đó mỗi lần cập nhật được ghép với phiên bản nguồn và kết quả tại đích.
- **Rút gọn** [796]: Một trong những yêu cầu quan trọng nhất của hệ thống là duy trì tính hợp lệ của số dư tồn kho trong quá trình xử lý các nghiệp vụ.
  - **Thành:** Để kiểm tra tính hợp lệ của số dư trong quá trình xử lý nghiệp vụ, từng bản ghi trạng thái tồn kho được đối chiếu với các ràng buộc đã xác định trong Chương 3:
- **Xóa** [797]: Dựa trên các điều kiện đã xác định trong Chương 3, từng bản ghi trạng thái tồn kho được kiểm tra với các ràng buộc:
- **Rút gọn** [807]: Trong phạm vi 627 bản ghi được kiểm tra, chưa phát hiện trường hợp số dư âm hoặc trường hợp tồn khả dụng không phù hợp với các thành phần cấu thành.
  - **Thành:** Trong 627 bản ghi được kiểm tra, chưa phát hiện số dư âm hoặc tồn khả dụng không khớp các thành phần cấu thành, cho thấy cơ chế kiểm soát số dư tại Core hoạt động phù hợp trong các kịch bản đã quan sát.
- **Xóa** [808]: Kết quả này hỗ trợ nhận định rằng các cơ chế kiểm soát số dư tại Core hoạt động phù hợp trong những kịch bản đã quan sát.
- **Rút gọn** [809]: Tuy nhiên, dữ liệu được thu thập theo từng thời điểm. Những biến động xảy ra giữa hai lần lấy trạng thái có thể không xuất hiện trong tập dữ liệu. Vì vậy, kết quả cần được kết hợp với kiểm thử giao dịch đồng thời, kiểm tra ràng buộc cơ sở dữ liệu và phân tích lịch sử biến động kho để đánh giá toàn diện hơn.
  - **Thành:** Tuy nhiên, dữ liệu được lấy theo từng thời điểm nên có thể không ghi nhận những biến động xảy ra giữa hai lần lấy trạng thái.

## 5.2. Đối soát từ đơn đến từng kênh

- **Rút gọn** [812]: Kết quả tại mục 5.1 cho thấy một giao dịch được xác nhận tại hệ thống trung tâm có thể dẫn đến nhiều lần xử lý trên các kênh khác nhau. Để đánh giá đầy đủ một giao dịch, cần xác định mối liên hệ giữa yêu cầu ban đầu, đơn hàng, biến thể sản phẩm, phiên bản tồn kho và kết quả cập nhật tại từng đích.
  - **Thành:** Kết quả tại mục 5.1 cho thấy một giao dịch được Core xác nhận có thể dẫn đến nhiều lần xử lý trên các kênh, nên cần nối yêu cầu ban đầu, đơn hàng, biến thể, phiên bản tồn kho và kết quả cập nhật tại từng đích.
- **Rút gọn** [816]: Mỗi giai đoạn có một phạm vi xác minh riêng. Một phản hồi thành công tại bước tiếp nhận chỉ xác nhận yêu cầu đã được xử lý đến điểm tương ứng. Để xác định toàn bộ quá trình đã hoàn thành, cần kiểm tra kết quả tại những bước tiếp theo.
  - **Thành:** Mỗi giai đoạn có một phạm vi xác minh riêng, nhờ đó phân biệt được giao dịch chưa được ghi nhận, giao dịch đã hoàn tất tại Core nhưng chưa cập nhật đến kênh và giao dịch đã được xác minh đầy đủ tại các đích.
- **Xóa** [817]: Cách tổ chức này giúp phân biệt giao dịch chưa được ghi nhận, giao dịch đã hoàn tất tại Core nhưng chưa cập nhật đến kênh và giao dịch đã được xác minh đầy đủ tại các đích.
- **Rút gọn** [818]: Trong giao dịch từ A sang B, mốc Core hoàn tất quyết định được đối chiếu với mốc kết thúc lần xử lý tại B. Khoảng thời gian này chỉ mô tả các sự kiện có trong nhật ký. Phụ lục E trình bày khóa ghép và thứ tự thời gian của giao dịch.
  - **Thành:** Trong giao dịch từ A sang B, mốc Core hoàn tất quyết định được đối chiếu với mốc kết thúc lần xử lý tại B; khóa ghép và thứ tự thời gian của giao dịch được trình bày ở Phụ lục E.
- **Rút gọn** [823]: Trong 142 bản ghi có trạng thái thành công, ba trường số lượng gồm target_quantity, pushed_quantity và reported_quantity đều có giá trị bằng nhau.
  - **Thành:** Trong 142 bản ghi có trạng thái thành công, số lượng mục tiêu, số lượng đã gửi và số lượng được kênh báo lại đều bằng nhau.
- **Xóa** [826]: Kết quả cho thấy tính nhất quán giữa số lượng mục tiêu, số lượng gửi và số lượng phản hồi trong nhóm bản ghi thành công của môi trường mô phỏng.
- **Rút gọn** [827]: Có 21 bản ghi mang trạng thái skipped. Những bản ghi này cần được phân biệt với lỗi đồng bộ vì một lần kiểm tra có thể kết thúc mà không phát sinh yêu cầu ghi mới.
  - **Thành:** Có 21 bản ghi skipped, cần được phân biệt với lỗi đồng bộ vì một lần kiểm tra có thể kết thúc mà không cần ghi mới; bản ghi failed duy nhất thuộc kịch bản tạo lỗi có chủ đích và đã có lần xử lý tiếp theo thành công.
- **Xóa** [828]: Một bản ghi mang trạng thái failed thuộc kịch bản tạo lỗi có chủ đích và đã có lần xử lý tiếp theo thành công.
- **Rút gọn** [829]: Tỷ lệ 100% tại biểu thức (5.12) chỉ sử dụng mẫu gồm các bản ghi thành công. Việc đánh giá tỷ lệ đích thực sự đồng bộ hoàn tất trên toàn bộ hệ thống còn phải xét những đích chưa được xử lý, bị chặn, chưa xác minh hoặc thiếu bằng chứng đọc lại.
  - **Thành:** Tỷ lệ 100% tại biểu thức (5.12) chỉ sử dụng mẫu gồm các bản ghi thành công; tỷ lệ đích thực sự đồng bộ hoàn tất còn phải xét những đích chưa được xử lý, bị chặn, chưa xác minh hoặc thiếu bằng chứng đọc lại.
- **Rút gọn** [831]: Bên cạnh cơ chế đồng bộ khi có biến động tại Core, hệ thống còn có cơ chế đối soát định kỳ nhằm phát hiện những trường hợp số lượng thực tế tại kênh khác với mục tiêu đã xác định.
  - **Thành:** Ngoài đồng bộ khi có biến động tại Core, cơ chế đối soát định kỳ phát hiện trường hợp số lượng tại kênh khác mục tiêu. Biên bản ngày 24/10/2026 ghi nhận thực nghiệm với PostgreSQL, bộ mô phỏng và chu kỳ đối soát một giây; kết quả một trường hợp kiểm tra được trình bày tại Bảng 5.9.
- **Xóa** [832]: Theo biên bản kiểm tra ngày 24/10/2026 trên nhánh feat/periodic-inventory-reconciliation, hệ thống được thực nghiệm với PostgreSQL, bộ mô phỏng và chu kỳ đối soát một giây.
- **Xóa** [833]: Kết quả của một trường hợp kiểm tra được ghi nhận như sau (xem Bảng 5.9).
- **Xóa** [836]: Sai lệch trước khi thực hiện đối soát là:
- **Xóa** [837]: (5.13)
- **Xóa** [838]: Sau khi thực hiện đối soát:
- **Xóa** [839]: (5.14)
- **Xóa** [840]: Mức giảm sai lệch tuyệt đối bằng:
- **Xóa** [841]: (5.15)
- **Rút gọn** [842]: Biên bản thực nghiệm còn ghi nhận việc kiểm tra số lượng tồn thực tế, số lượng đang giữ, tồn kho an toàn và phiên bản tại Core trước và sau quá trình đối soát. Các thành phần này được bảo toàn.
  - **Thành:** Sau đối soát, số lượng quan sát tại kênh giảm từ 4 về đúng mục tiêu 3, tức không còn sai lệch; số lượng tồn thực tế, số lượng đang giữ, tồn kho an toàn và phiên bản tại Core được bảo toàn trước và sau đối soát.
- **Rút gọn** [843]: Kết quả có ý nghĩa đối với trường hợp dữ liệu tại kênh bị thay đổi ngoài quy trình nghiệp vụ của hệ thống. Nếu chỉ chờ giao dịch mới phát sinh tại Core, sai lệch có thể tồn tại trong thời gian dài. Quá trình kiểm tra định kỳ tạo thêm cơ hội phát hiện và khắc phục sai lệch.
  - **Thành:** Kết quả có ý nghĩa khi dữ liệu tại kênh bị thay đổi ngoài quy trình nghiệp vụ của hệ thống, vì nếu chỉ chờ giao dịch mới phát sinh tại Core, sai lệch có thể tồn tại trong thời gian dài.
- **Rút gọn** [844]: Biên bản cũng ghi nhận lần chạy lại sau đó không hoàn thành do thông tin xác thực tạm thời của môi trường thử nghiệm đã hết hiệu lực. Vì vậy, kết quả hiện có xác nhận trường hợp xử lý thành công được ghi nhận trong lần chạy đầu tiên.
  - **Thành:** Lần chạy lại sau đó không hoàn thành do thông tin xác thực tạm thời của môi trường thử nghiệm đã hết hiệu lực, nên kết quả hiện có chỉ xác nhận trường hợp thành công trong lần chạy đầu tiên.
- **Rút gọn** [845]: Các kết quả theo kênh được phân loại theo thao tác đã quan sát. Đọc đúng một biến thể chưa đủ để kết luận rằng hệ thống có thể ghi tồn rồi đọc lại số lượng vừa ghi. Hồ sơ phục hồi, kiểm tra giao diện và kết quả riêng của từng kênh được trình bày trong Phụ lục F.
  - **Thành:** Kết quả theo kênh được phân loại theo thao tác đã quan sát như ở Bảng 2.2; đọc đúng một biến thể chưa đủ để kết luận hệ thống có thể ghi tồn rồi đọc lại số vừa ghi. Hồ sơ phục hồi, kiểm tra giao diện và kết quả riêng của từng kênh được trình bày trong Phụ lục F.
- **Xóa** [846]: Tổng hợp phạm vi kiểm chứng
- **Xóa** [847]: Bảng 5.10: Phạm vi kiểm chứng tích hợp từng nền tảng
- **Xóa** [848]: Kênh | Bằng chứng đã có | Phạm vi còn cần xác minh || Shopify | Đọc dữ liệu cửa hàng phát triển, kiểm tra điều kiện liên kết, từ chối webhook thiếu chữ ký. | Tiếp nhận sự kiện hợp lệ và đồng bộ tồn đầu cuối trên cấu hình đủ điều kiện. || WooCommerce | Kiểm thử tích hợp PostgreSQL và đọc dữ liệu cửa hàng. | Nhập đơn thực tế, ghi tồn và đọc lại sau ghi. || Lazada | Kiểm tra điểm nhận thông báo và nhận diện điều kiện nhiều kho. | Xác minh mô hình kho, quyền và kết quả cập nhật tồn. || Tiki | Đọc danh mục và đối chiếu bảy cặp định danh. | Tiếp nhận đơn, ghi tồn và đối soát đầu cuối. || POS | Xử lý giao dịch trực tiếp, cạnh tranh tồn kho và kiểm tra nghiệp vụ bán tại quầy. | Kiểm tra đồng thời với các kênh ngoài trong cùng môi trường nghiệm thu. || Simulator | Tiếp nhận đơn, đồng bộ, tạo lỗi, thử lại và đối soát. | Đánh giá sự khác biệt giữa mô phỏng và điều kiện thực tế của từng nền tảng.
- **Rút gọn** [851]: Kết quả thực nghiệm giao dịch đồng thời cho thấy số lượng hàng được xác nhận phù hợp với số lượng tồn ban đầu. Trong 627 bản ghi số dư được quan sát, chưa phát hiện trường hợp vi phạm điều kiện tồn kho.
  - **Thành:** Trong kịch bản giao dịch đồng thời, số hàng được xác nhận khớp với tồn ban đầu, và trong 627 bản ghi số dư chưa phát hiện vi phạm điều kiện tồn kho. Việc phát lại yêu cầu xác nhận không làm giảm số dư lần thứ hai, còn đối soát định kỳ đưa số lượng tại kênh từ 4 về đúng mục tiêu 3.
- **Xóa** [852]: Hồ sơ kiểm thử cơ sở còn ghi nhận việc phát lại yêu cầu xác nhận không làm giảm số dư lần thứ hai. Hồ sơ đối soát định kỳ cho thấy hệ thống có khả năng phát hiện và điều chỉnh số lượng tại kênh từ 4 về đúng mục tiêu bằng 3.
- **Rút gọn** [853]: Tuy nhiên, kịch bản sử dụng tồn kho cũ ghi nhận tám đơn đã được kênh tiếp nhận nhưng không đủ hàng tại Core. Kết quả này xác định giới hạn của việc chỉ kiểm soát số dư tại hệ thống trung tâm.
  - **Thành:** Tuy nhiên, kịch bản tồn cũ ghi nhận tám đơn kênh đã nhận nhưng Core không đủ hàng. Như vậy, với A1, bằng chứng hiện có hỗ trợ khả năng bảo toàn số dư, kiểm soát một số trường hợp giao dịch lặp và phát hiện sai lệch tại đích trong môi trường thử nghiệm, nhưng nguy cơ nhận đơn vượt khả năng cung ứng vẫn còn khi số lượng giữa các hệ thống chưa được cập nhật kịp.
- **Xóa** [854]: Đối với câu hỏi A1, các bằng chứng hiện có hỗ trợ khả năng bảo toàn số dư, kiểm soát một số trường hợp giao dịch lặp và phát hiện sai lệch tại đích trong môi trường thử nghiệm. Nguy cơ tiếp nhận đơn vượt khả năng cung ứng vẫn tồn tại khi thông tin số lượng giữa các hệ thống chưa được cập nhật kịp thời.
- **Rút gọn** [856]: Quá trình kiểm tra danh mục Tiki ghi nhận bảy cặp định danh phù hợp với dữ liệu API. Trường hợp sản phẩm nháp cũng cho thấy sự cần thiết của việc kiểm tra trạng thái công bố trước khi đưa dữ liệu vào danh mục vận hành.
  - **Thành:** Quá trình kiểm tra danh mục Tiki ghi nhận bảy cặp định danh phù hợp với dữ liệu API, còn trường hợp sản phẩm nháp cho thấy cần kiểm tra trạng thái công bố trước khi đưa dữ liệu vào danh mục vận hành.
- **Rút gọn** [858]: Đối với tình huống AO-DEN-M tại Chương 1, việc hai kênh cùng sử dụng mô tả màu đen và kích thước M có thể hỗ trợ quá trình đối chiếu. Tuy nhiên, quyết định dùng chung số dư còn phải xét tài khoản người bán, định danh biến thể, trạng thái bản đăng và kết quả duyệt liên kết.
  - **Thành:** Với AO-DEN-M ở Chương 1, việc hai kênh cùng mô tả màu đen và cỡ M chỉ hỗ trợ đối chiếu; quyết định dùng chung số dư còn phải xét tài khoản người bán, định danh biến thể, trạng thái bản đăng và kết quả duyệt, và cỡ L phải được tách khỏi cỡ M dù mô tả hoặc mã có phần tương đồng.
- **Xóa** [859]: Biến thể màu đen kích thước L phải được phân biệt với kích thước M ngay cả khi một số thành phần mô tả hoặc mã nguồn có sự tương đồng.
- **Rút gọn** [860]: Kết quả hiện có hỗ trợ tính cần thiết của quy trình kiểm tra định danh. Việc đánh giá mức độ chính xác trên danh mục lớn, nhiều ngành hàng và nhiều tài khoản vẫn cần tập dữ liệu kiểm chứng rộng hơn.
  - **Thành:** Kết quả hiện có cho thấy quy trình kiểm tra định danh là cần thiết; mức độ chính xác trên danh mục lớn, nhiều ngành hàng và nhiều tài khoản vẫn cần được đánh giá trên tập dữ liệu kiểm chứng rộng hơn.
- **Rút gọn** [862]: Kịch bản failure-recovery ghi nhận khả năng thử lại khi một lần gửi cập nhật thất bại. Hồ sơ nghiệm thu giai đoạn 03 bổ sung bằng chứng về việc phục hồi sau khi tiến trình bị gián đoạn tại thời điểm bộ mô phỏng đã tiếp nhận yêu cầu ghi.
  - **Thành:** Kịch bản failure-recovery ghi nhận khả năng thử lại khi một lần gửi cập nhật thất bại; hồ sơ nghiệm thu giai đoạn 03 bổ sung bằng chứng phục hồi khi tiến trình bị gián đoạn lúc bộ mô phỏng đã nhận yêu cầu ghi.
- **Rút gọn** [863]: Theo cơ chế thực thi kế hoạch phân bổ, bộ điều phối cần xác minh các bước giảm hạn mức trước khi thực hiện bước tăng tương ứng. Hàm verifyDirection được sử dụng trong các giai đoạn xác minh này.
  - **Thành:** Bộ điều phối xác minh các bước giảm hạn mức trước khi thực hiện bước tăng tương ứng; vì vậy, khi phản hồi của lệnh giảm tại B bị mất, A chỉ được cấp thêm sau khi số lượng tại B đã được kiểm tra và xác nhận phù hợp với kế hoạch.
- **Xóa** [864]: Đối với trường hợp chuyển một đơn vị quyền bán từ kênh B sang kênh A, nếu phản hồi của yêu cầu giảm tại B bị mất, việc cấp thêm cho A chỉ có thể được thực hiện sau khi số lượng tại B được kiểm tra và xác nhận phù hợp với kế hoạch.
- **Rút gọn** [865]: Các bằng chứng hiện tại hỗ trợ cơ chế xử lý lỗi và phục hồi trong môi trường mô phỏng. Trường hợp điều chuyển đầy đủ giữa hai tài khoản nền tảng thực tế với lỗi mất phản hồi có chủ đích vẫn cần được kiểm chứng riêng.
  - **Thành:** Các bằng chứng hiện tại hỗ trợ cơ chế xử lý lỗi và phục hồi trong môi trường mô phỏng; trường hợp điều chuyển đầy đủ giữa hai tài khoản nền tảng thực với lỗi mất phản hồi có chủ đích vẫn cần được kiểm chứng riêng.
- **Rút gọn** [866]: Để mở rộng phạm vi kết luận, mỗi lần chạy cần lưu định danh đơn, phiên bản tồn, yêu cầu ghi và bằng chứng đọc lại tại cùng một đích. Các điều kiện thu thập bổ sung được nêu ở Phụ lục F.
  - **Thành:** Để mở rộng phạm vi kết luận, mỗi lần chạy cần lưu định danh đơn, phiên bản tồn, yêu cầu ghi và bằng chứng đọc lại tại cùng một đích; các điều kiện thu thập bổ sung được nêu ở Phụ lục F.

## 6.1. Trả lời mục tiêu

- **Rút gọn** [870]: Đề tài đã xây dựng hệ thống OctoFlow nhằm hỗ trợ người bán quản lý sản phẩm, đơn hàng và tồn kho trên nhiều kênh bán hàng thông qua một nguồn dữ liệu trung tâm. Trong phạm vi một cửa hàng và một kho logic, hệ thống tổ chức các nghiệp vụ theo biến thể sản phẩm, từ tiếp nhận danh mục, nhập hàng, bán tại quầy, tiếp nhận đơn hàng bên ngoài đến phân bổ và đối soát số lượng tại từng kênh.
  - **Thành:** Đề tài đã xây dựng OctoFlow để hỗ trợ người bán quản lý sản phẩm, đơn hàng và tồn kho trên nhiều kênh qua một nguồn dữ liệu trung tâm, trong phạm vi một cửa hàng và một kho logic. Để người bán biết sản phẩm đã bán thuộc biến thể nào, còn bao nhiêu hàng có thể cung cấp và từng kênh đã cập nhật đến đâu, hệ thống liên kết ba quá trình: xác nhận danh tính sản phẩm, ghi nhận biến động tồn kho và kiểm soát số lượng được phép bán.
- **Xóa** [871]: Mục tiêu tổng quát của đề tài là giúp người bán xác định được sản phẩm đã bán thuộc biến thể nào, số lượng hàng còn có thể cung cấp và tình trạng cập nhật của từng kênh. Để thực hiện mục tiêu này, hệ thống liên kết ba quá trình nghiệp vụ gồm xác nhận danh tính sản phẩm, ghi nhận biến động tồn kho và kiểm soát số lượng được phép bán.
- **Rút gọn** [872]: Kết quả phân tích tại Chương 5 cho thấy mỗi quá trình cần được đánh giá bằng những bằng chứng riêng. Một đơn hàng được ghi nhận thành công tại cơ sở dữ liệu trung tâm chưa đủ để xác nhận toàn bộ nền tảng bên ngoài đã phản ánh số lượng mới. Tương tự, việc đọc được thông tin sản phẩm từ một gian hàng mới chỉ cung cấp một phần dữ liệu cần thiết để quyết định các mặt hàng có thể sử dụng chung tồn kho hay không.
  - **Thành:** Chương 5 cho thấy mỗi quá trình cần bằng chứng riêng: đơn được ghi nhận tại Core chưa xác nhận các nền tảng bên ngoài đã phản ánh số mới, và đọc được danh mục của một gian hàng chỉ là một phần dữ liệu cần để quyết định dùng chung tồn kho.
- **Xóa** [880]: Mặc dù đã xây dựng được các thành phần nghiệp vụ cốt lõi và thực hiện nhiều kịch bản kiểm tra, đề tài vẫn còn một số hạn chế.
- **Rút gọn** [881]: Thứ nhất, phạm vi quản lý kho còn giới hạn. Hệ thống hiện được nghiên cứu trong phạm vi một cửa hàng và một kho logic. Những trường hợp quản lý nhiều kho vật lý, điều chuyển hàng giữa các chi nhánh và lựa chọn địa điểm giao hàng chưa được đánh giá đầy đủ.
  - **Thành:** Thứ nhất, hệ thống mới được nghiên cứu trong phạm vi một cửa hàng và một kho logic; những trường hợp quản lý nhiều kho vật lý, điều chuyển hàng giữa các chi nhánh và lựa chọn địa điểm giao hàng chưa được đánh giá đầy đủ.
- **Rút gọn** [882]: Thứ hai, dữ liệu thực nghiệm chủ yếu được thu thập trong môi trường mô phỏng. Những kết quả này hỗ trợ việc kiểm tra cơ chế xử lý nghiệp vụ và tính nhất quán của dữ liệu. Các đặc điểm của môi trường thực tế như độ trễ mạng, giới hạn truy cập API, thay đổi quyền và sự khác biệt giữa các nền tảng vẫn có thể ảnh hưởng đến kết quả vận hành.
  - **Thành:** Thứ hai, dữ liệu thực nghiệm chủ yếu đến từ môi trường mô phỏng; kết quả hỗ trợ kiểm tra cơ chế nghiệp vụ và tính nhất quán dữ liệu, nhưng độ trễ mạng, giới hạn truy cập API, thay đổi quyền và khác biệt giữa các nền tảng thực vẫn có thể ảnh hưởng đến kết quả vận hành.
- **Rút gọn** [883]: Thứ ba, mức độ xác minh giữa các kênh chưa đồng đều. Một số bộ kết nối đã có bằng chứng truy vấn dữ liệu thực tế, trong khi những nghiệp vụ ghi tồn, tiếp nhận đơn và đọc lại sau ghi còn phụ thuộc vào tài khoản, quyền truy cập và điều kiện thử nghiệm.
  - **Thành:** Thứ ba, mức độ xác minh giữa các kênh chưa đồng đều: một số bộ kết nối đã có bằng chứng truy vấn dữ liệu thực tế, trong khi ghi tồn, tiếp nhận đơn và đọc lại sau ghi còn phụ thuộc vào tài khoản, quyền truy cập và điều kiện thử nghiệm.
- **Rút gọn** [884]: Thứ tư, kết quả đánh giá hiệu năng chưa đủ để xác định phương án đồng bộ tối ưu. Các bộ dữ liệu hiện có được thu thập ở những giai đoạn phát triển khác nhau, chưa hình thành đầy đủ phép so sánh giữa cơ chế đồng bộ theo sự kiện và đồng bộ định kỳ với cùng điều kiện vận hành.
  - **Thành:** Thứ tư, kết quả đánh giá hiệu năng chưa đủ để xác định phương án đồng bộ tối ưu, vì các bộ dữ liệu được thu thập ở những giai đoạn phát triển khác nhau và chưa so sánh đồng bộ theo sự kiện với đồng bộ định kỳ trong cùng điều kiện vận hành.
- **Rút gọn** [885]: Thứ năm, phạm vi kiểm thử trên thiết bị di động còn hạn chế. Một số kịch bản giao diện đã được kiểm tra trên trình duyệt với nhiều kích thước màn hình. Hồ sơ kiểm tra Android còn ghi nhận trở ngại về môi trường xây dựng ứng dụng.
  - **Thành:** Thứ năm, phạm vi kiểm thử trên thiết bị di động còn hạn chế: một số kịch bản giao diện mới được kiểm tra trên trình duyệt với nhiều kích thước màn hình, và hồ sơ kiểm tra Android còn ghi nhận trở ngại về môi trường xây dựng ứng dụng.
- **Xóa** [886]: Những hạn chế trên là căn cứ để xác định thứ tự ưu tiên phát triển hệ thống trong giai đoạn tiếp theo.

## 6.2. Hướng phát triển theo ưu tiên

- **Rút gọn** [888]: Trên cơ sở những kết quả đạt được và giới hạn đã xác định, hướng phát triển tiếp theo của OctoFlow được sắp xếp theo mức độ ảnh hưởng đến tính chính xác của dữ liệu và khả năng vận hành thực tế.
  - **Thành:** Hướng phát triển của OctoFlow được sắp theo mức ảnh hưởng đến tính chính xác của dữ liệu và khả năng vận hành thực tế, gồm ba nhóm ưu tiên: hoàn thiện bằng chứng nghiệp vụ, nâng cao khả năng phục hồi và mở rộng phạm vi sử dụng có kiểm soát.
- **Xóa** [889]: Ba nhóm ưu tiên tập trung vào hoàn thiện bằng chứng nghiệp vụ, nâng cao khả năng phục hồi và mở rộng phạm vi sử dụng có kiểm soát.

## Vòng sửa 2 (21/12/2026) – theo quy định QĐ 2284/2020

Không cắt câu nào của nội dung chính. Chỉ bỏ hoặc đổi những chỗ sau:

**1. Bỏ 6 mục trong Danh mục chữ viết tắt** (không còn dùng trong báo cáo):

- ATS – Available to Sell (Số lượng khả dụng để bán)
- JSON – JavaScript Object Notation (Định dạng trao đổi dữ liệu JavaScript)
- JSONL – JSON Lines (Định dạng lưu một bản ghi JSON trên mỗi dòng)
- REST – Representational State Transfer (Kiểu kiến trúc trao đổi trạng thái qua biểu diễn tài nguyên)
- SRS – Software Requirements Specification (Đặc tả yêu cầu phần mềm)
- UC – Use Case (Ca sử dụng)

**2. Bỏ chữ ký đánh máy bằng font viết tay** ở Lời cảm ơn và Lời cam đoan: "Hoàng", "Huy" (để trống cho ký tay; dòng "(Mẫu chữ ký để duyệt)" đổi thành "(Ký tên và ghi rõ họ tên)").

**3. Đổi tên gọi, không đổi nội dung:** Hình 1.1 → Bảng 1.1 (Bảng 1.1 cũ → 1.2); Hình 2.1 → Bảng 2.2 (Bảng 2.2, 2.3 cũ → 2.3, 2.4); mục 6.2 ↔ 6.3 đổi chỗ (6.2 giờ là "Kết luận phần AI"); câu "Hướng phát triển. Ưu tiên thứ nhất…" đổi đầu câu thành "Đối với phần AI, ưu tiên thứ nhất…" và dời vào mục 6.3.

**4. Nới cột chữ ở Bảng 5.10, 5.11, 5.12** cho bớt xuống dòng (số liệu giữ nguyên).



# Rút từ 115 trang xuống 82 trang (27/12/2026)

Yêu cầu: tối đa 80–85 trang, mọi trang cùng lề, gọi chức năng AI bằng tên. Bản 115 trang đầy đủ nằm ở commit `50e1eb92`, tệp `docs/bao-cao/Bao-cao-tot-nghiep-rut-gon.docx`. Số bảng, hình và mục dưới đây theo bản 115 trang.

**Bảng và hình bỏ khỏi phần chính.** Số liệu cần cho kết luận đã chuyển thành câu văn trong cùng mục.

- Bảng 4.2: Phân quyền của quản trị viên và nhân viên
- Bảng 4.4: Đối chiếu bộ định tuyến với đặc tả OpenAPI
- Bảng 4.5: Phân loại lỗi và cách phục hồi đồng bộ
- Bảng 4.6: Minh họa điều chuyển hạn mức giữa hai kênh
- Bảng 5.1: Môi trường thực nghiệm và thông tin phiên bản
- Bảng 5.2: Một số kết quả từ bộ hồ sơ thực nghiệm
- Bảng 5.3: Kết quả giao dịch đồng thời theo từng SKU
- Bảng 5.4: Đơn hàng trong kịch bản kênh sử dụng số tồn cũ
- Bảng 5.5: Diễn biến tồn kho tại Core và kênh B
- Bảng 5.7: Phiếu thu thập minh chứng phần mềm
- Bảng 5.8: Trạng thái các lần đồng bộ theo kịch bản
- Bảng 5.9: Kết quả phát hiện và xử lý sai lệch tồn kho
- Bảng 5.14: Đối soát tồn trên hai kênh giả lập ngày 21/12/2026

**Bảng và hình của phụ lục A, B, C cũ**, nay nằm ở [phụ lục chi tiết](../ai/PHU_LUC_CHI_TIET.pdf). Phụ lục A cũ là phần I, B là phần II, C là phần III.

- Hình A.1: Dự báo 24 giờ và lịch sử bán của HM-768931-BLACK
- Hình A.2: Đề xuất chuyển từ tồn chung sang chia riêng
- Hình A.4: Xác nhận cấp một chiếc cho mỗi kênh giả lập
- Hình A.5: HM-768931-BLACK sau khi áp dụng chế độ chia riêng
- Hình A.6: Xác nhận dùng chung 29 chiếc của HM-768931-WHITE
- Hình A.7: HM-768931-WHITE sau khi chuyển sang tồn chung
- Bảng A.1: Đối soát tồn của hai SKU trên hai kênh ngày 23/12/2026
- Hình A.8: HM-356289-BLACK chưa đủ bảy ngày lịch sử để dự báo
- Hình A.9: Giữ nguyên trạng thái khi SKU chưa có kênh tham gia
- Bảng B.1: Bốn đợt đánh giá cuốn chiếu trên H&M năm 2020
- Bảng B.2: Ảnh hưởng của số đặc trưng đến dự báo của LightGBM
- Bảng B.3: Sai số lượng bán và chất lượng dự báo xác suất trong 224 ngày
- Bảng B.4: Kết quả phát lại 31.788.324 yêu cầu trên hai kênh H&M
- Bảng B.6: Điểm thiệt hại theo hệ số quyết định khi r = 3
- Hình B.1: Điểm của LightGBM trên tám đợt chọn hệ số khi r = 3
- Hình B.2: Chênh lệch điểm giữa LightGBM và Mean7 theo tỷ lệ chi phí
- Bảng C.1: Đối chiếu yêu cầu với ca kiểm thử tự động
- Bảng C.2: Kết quả chạy bộ kiểm thử ngày 27/12/2026
- Bảng C.3: Các nhóm bảng chính trong cơ sở dữ liệu
- Bảng C.4: Trạng thái của các đối tượng nghiệp vụ

**Phần chữ rút gọn.** Mục 2.3.1 được gộp vào 2.3, mục 2.3.2 thành 2.4. Biểu thức (4.2) và mười tài liệu tham khảo về công cụ (Docker, Ionic, NGINX, OpenAPI, React, Vite, WHATWG, hai trang PostgreSQL) được bỏ. Các đoạn mô tả cấu hình, đường dẫn API và câu lặp giữa các mục được viết ngắn lại.

**Phần giữ nguyên.** Mọi giới hạn của nghiên cứu, kết quả bất lợi (tính quầy kém hơn 2,8% ở độ trễ 300 giây, chênh lệch 271 điểm chưa có ý nghĩa thống kê, trung bình bảy ngày không làm trơn đạt 65,07%) và kết quả kiểm thử ngày 27/12.
