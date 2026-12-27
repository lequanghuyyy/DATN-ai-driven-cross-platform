export function tikiPublicationFailureMessage(code: string) {
  const messages: Record<string, string> = {
    TIKI_VARIANT_COUNT_UNSUPPORTED: 'Mỗi yêu cầu Tiki hỗ trợ từ 1 đến 50 SKU đang hoạt động.',
    TIKI_VARIANT_SKU_INVALID: 'Các biến thể cần SKU riêng, không trùng và không để trống.',
    TIKI_VARIANT_OPTIONS_REQUIRED: 'Bổ sung màu hoặc kích cỡ cho từng SKU trong Thông tin sản phẩm.',
    TIKI_OPTION_ATTRIBUTE_UNSUPPORTED: 'Phân loại Tiki hỗ trợ màu và kích cỡ đang lưu của SKU.',
    TIKI_VARIANT_OPTION_VALUE_REQUIRED: 'Mỗi SKU cần đủ giá trị màu/kích cỡ dùng để phân loại.',
    TIKI_VARIANT_OPTIONS_DUPLICATE: 'Các SKU cần có tổ hợp màu và kích cỡ khác nhau.',
    TIKI_CATEGORY_OPTIONS_UNSUPPORTED: 'Danh mục Tiki chưa có phân loại màu/kích cỡ phù hợp. Hãy chọn danh mục khác.',
    TIKI_SELLER_SKU_ALREADY_EXISTS: 'Ít nhất một SKU đã tồn tại trên Tiki. Kiểm tra liên kết trong thẻ Đối chiếu sản phẩm trước khi tạo sản phẩm.',
    TIKI_MEDIA_IMAGE_INVALID: 'Không thể chuẩn bị hoặc tự resize ảnh cho Tiki. Hãy thêm ảnh JPG/PNG hợp lệ khác.',
    TIKI_VARIANT_MEDIA_REQUIRED: 'Một màu chưa có ảnh để gửi Tiki. Thêm ảnh cho màu đó trước khi gửi lại.',
    TIKI_REQUEST_REJECTED: 'Tiki đã từ chối yêu cầu sau khi tiếp nhận. Xem lý do từ Tiki để xử lý trước khi gửi lại.',
    TIKI_REQUEST_DELETED: 'Yêu cầu đã bị xóa trên Tiki. Kiểm tra lịch sử trước khi gửi lại.',
    TIKI_BRAND_DOCUMENT_REQUIRED: 'Thương hiệu đã chọn yêu cầu chứng từ. Hãy bổ sung chứng từ thương hiệu trước khi gửi lại Tiki.',
    TIKI_BRAND_NOT_ACTIVE: 'Thương hiệu đã chọn đang ngừng hoạt động trên Tiki.',
    TIKI_BRAND_NOT_VERIFIED: 'Chưa xác minh được thương hiệu trong danh sách đang hoạt động của Tiki. Kiểm tra lại lựa chọn thương hiệu.',
    TIKI_BRAND_ATTRIBUTE_REQUIRED: 'Hãy chọn đúng thương hiệu từ danh sách Tiki để lưu đủ tên và mã thương hiệu.',
    TIKI_SHIPPING_WEIGHT_OUT_OF_RANGE: 'Trọng lượng vận chuyển phải từ 0,001 đến 10 kg. Kiểm tra kích thước và cân nặng sau đóng gói.',
    TIKI_MEASURE_REQUIRED: 'Điền đủ ba kích thước theo cm và trọng lượng theo kg.',
    TIKI_REQUIRED_ATTRIBUTE_MISSING: 'Thiếu thuộc tính bắt buộc của danh mục Tiki. Kiểm tra dài, rộng, cao, trọng lượng và các ô có dấu * trước khi gửi lại.',
    TIKI_WARRANTY_SELECTION_REQUIRED: 'Chọn Có hoặc Không ở mục “Sản phẩm có được bảo hành không?” trước khi gửi Tiki.',
    TIKI_ATTRIBUTE_VALUE_UNVERIFIED: 'Giá trị thuộc tính chưa khớp danh sách Tiki. Hãy chọn một mục trong danh sách thay vì chỉ nhập tên.',
    TIKI_CREATE_OUTCOME_UNKNOWN: 'Chưa xác minh được kết quả lần gửi trước. Bấm Kiểm tra điều kiện, xác nhận rồi tạo lại bản nháp; hệ thống sẽ đối soát với Tiki trước khi gửi.',
    TIKI_CREATE_RECONCILIATION_PENDING: 'Tiki còn yêu cầu chưa xác định xong. Kiểm tra điều kiện và thử lại sau khi trạng thái Tiki được cập nhật.',
    TIKI_SELLER_SKU_ALREADY_REQUESTED: 'Tiki đã có yêu cầu tạo cho SKU này. Cần theo dõi yêu cầu đã có.',
    TIKI_CREATE_BRAND_REJECTED: 'Tiki từ chối thông tin thương hiệu. Kiểm tra thương hiệu thực tế của sản phẩm, quyền kinh doanh và chứng từ thương hiệu.',
    TIKI_CREATE_SKU_REJECTED: 'Tiki từ chối SKU. Kiểm tra SKU và yêu cầu đã có trước khi gửi lại.',
    TIKI_CREATE_IMAGE_REJECTED: 'Tiki từ chối ảnh sản phẩm. Kiểm tra ảnh trong Thông tin sản phẩm.',
    TIKI_CREATE_MEDIA_REJECTED: 'Tiki từ chối ảnh hoặc tài liệu được gửi.',
    TIKI_CREATE_CERTIFICATE_REJECTED: 'Tiki từ chối chứng từ. Kiểm tra giấy tờ theo danh mục và thương hiệu.',
    TIKI_CREATE_DOCUMENT_REJECTED: 'Tiki từ chối chứng từ. Kiểm tra giấy tờ theo danh mục và thương hiệu.',
    TIKI_CREATE_CATEGORY_REJECTED: 'Tiki từ chối danh mục đã chọn. Kiểm tra lại danh mục sản phẩm.',
    TIKI_CREATE_ATTRIBUTE_REJECTED: 'Tiki từ chối thuộc tính sản phẩm. Kiểm tra thông tin theo danh mục.',
    TIKI_HTTP_400: 'Tiki từ chối dữ liệu gửi lên. Cần kiểm tra lại thông tin sản phẩm.',
    TIKI_HTTP_401: 'Tiki từ chối xác thực. Cần xác minh lại kết nối gian hàng.',
    TIKI_HTTP_403: 'Ứng dụng chưa được Tiki cho phép thực hiện thao tác tạo sản phẩm.',
    TIKI_HTTP_404: 'Tiki không tìm thấy tài nguyên cần dùng để tạo sản phẩm.',
    TIKI_HTTP_422: 'Tiki từ chối một hoặc nhiều giá trị trong thông tin sản phẩm.',
  };
  return messages[code] ?? 'Tiki chưa xác nhận lần gửi này. Xem mã lỗi và lịch sử để xác định nguyên nhân.';
}

export function tikiRejectionMessage(reason: string): string {
  if (/is_warranty_applied/i.test(reason)) return 'Tiki chưa nhận được lựa chọn bảo hành hợp lệ. Chọn Có hoặc Không ở mục “Sản phẩm có được bảo hành không?”, sau đó kiểm tra điều kiện và gửi lại bản nháp.';
  if (/\borigin\s*:/i.test(reason)) return 'Thông tin xuất xứ chưa được Tiki chấp nhận. Chọn lại xuất xứ từ danh sách Tiki, sau đó kiểm tra điều kiện trước khi gửi lại.';
  if (/\bbrand\s*:/i.test(reason)) return 'Thông tin thương hiệu chưa được Tiki chấp nhận. Kiểm tra lại thương hiệu và chứng từ được yêu cầu trước khi gửi lại.';
  if (/\[[a-zA-Z0-9_]+\s*:/.test(reason)) return 'Một số thông tin sản phẩm chưa được Tiki chấp nhận. Kiểm tra các mục có dấu * và chọn giá trị từ danh sách Tiki trước khi gửi lại.';
  return reason;
}
