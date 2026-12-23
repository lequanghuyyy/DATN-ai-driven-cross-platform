import { ReviewError, type ListingReviewPort, type ReviewPage, type SessionRef } from './listing-review.types';
import { createListingReviewPort, loadAuthorizedReviewShops } from './listing-review.http';

// Effective permissions come from the reviewed shop directory; never infer them from browser role.
export const listingReviewPort: ListingReviewPort = createListingReviewPort(
  loadAuthorizedReviewShops,
  import.meta.env.VITE_AI03_CATALOG_GROUPING === 'true',
);
export const HIGH_RECOMMENDATIONS_ENABLED = false;

export function vietnamWindow(from: string, to: string, now = Date.now()) {
  const pattern = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}$/;
  const parse = (value: string) => {
    if (!pattern.test(value)) throw new Error('Chọn đầy đủ ngày và giờ.');
    const time = Date.parse(`${value}:00+07:00`);
    if (!Number.isFinite(time) || new Date(time + 7 * 3600000).toISOString().slice(0, 16) !== value) {
      throw new Error('Ngày hoặc giờ không hợp lệ.');
    }
    return time;
  };
  const start = parse(from);
  const end = parse(to);
  if (
    start < Date.parse('2000-01-01T00:00:00Z') ||
    end <= start ||
    end - start > 366 * 86400000 ||
    end > now + 300000
  ) {
    throw new Error('Khoảng đọc phải tăng dần, tối đa 366 ngày, từ năm 2000 và không ở tương lai.');
  }
  return {
    ordersFrom: new Date(start).toISOString(),
    ordersTo: new Date(end).toISOString(),
  };
}
export const vietnamTime = (value: string) => {
  const time = new Date(value);
  return Number.isFinite(time.getTime())
    ? new Intl.DateTimeFormat('vi-VN', {
        timeZone: 'Asia/Ho_Chi_Minh',
        dateStyle: 'short',
        timeStyle: 'short',
      }).format(time)
    : 'Chưa rõ';
};
export function assertPage(ref: SessionRef, page: ReviewPage): ReviewPage {
  if (
    page.sessionId !== ref.sessionId ||
    page.revision !== ref.revision ||
    (ref.reviewRevision !== undefined && page.reviewRevision !== ref.reviewRevision)
  )
    throw new ReviewError('stale');
  return page;
}
export function safeImagePath(path: string | null) {
  // Deny source URLs, protocol-relative URLs, traversal, query strings and arbitrary routes.
  return path && /^\/assets\/[a-zA-Z0-9_-]+\.(png|jpg|webp)$/.test(path) ? path : null;
}
export const reviewLabels = {
  suggested: 'Đề xuất gộp',
  possible: 'Có thể đã có',
  linked: 'Đã liên kết',
  approved: 'Đã duyệt kế hoạch',
  review: 'Cần kiểm tra',
  conflict: 'Xung đột',
  no_match: 'Chưa có ứng viên',
  skipped: 'Đã bỏ qua',
};
export const reasonLabels: Record<string, string> = {
  SOURCE_MEDIA_REMAINS_STAGED: 'Ảnh từ kênh bán chưa được nhập vào danh mục.',
  ACTIVATION_REQUIRES_SEPARATE_APPROVAL: 'Cần xác nhận riêng để bật đồng bộ.',
  STOCK_UNKNOWN: 'Chưa xác định được tồn trên kênh.',
  NON_CORE_OR_UNVERIFIED_WAREHOUSE: 'Chưa xác minh được kho tương ứng trong OctoFlow.',
  LISTING_DRAFT: 'Bản đăng đang ở dạng nháp.',
  EXTERNAL_SKU_MISSING: 'Bản đăng trên kênh chưa có mã SKU.',
  LISTING_NOT_ACTIVE: 'Bản đăng chưa hoạt động trên kênh.',
  PRICE_UNKNOWN: 'Chưa xác định được giá bán.',
  STOCK_NOT_MANAGED: 'Kênh chưa theo dõi tồn của bản đăng này.',
  SOURCE_NOT_ACTIVE: 'Bản đăng chưa hoạt động trên kênh.',
  DRAFT_READ_UNVERIFIED: 'Chưa xác minh được thông tin bản nháp trên kênh.',
  SOURCE_INVENTORY_IDENTITY_MISSING: 'Chưa xác định được kho tương ứng trên kênh.',
  SOURCE_TIKI_SKU_UNVERIFIED: 'Chưa xác minh được mã trên Tiki.',
  EXISTING_MAPPING_PRESERVED: 'Giữ nguyên liên kết hiện có.',
  EXISTING_MAPPING_CONFLICT: 'Mã hoặc bản đăng trên kênh đang liên kết với biến thể khác.',
  EXTERNAL_IDENTITY_ALREADY_LINKED: 'Bản đăng này đã được liên kết. Hãy kiểm tra lại biến thể.',
  CORE_SKU_ALREADY_EXISTS: 'Mã này đã có trong OctoFlow. Chọn mã khác hoặc liên kết với sản phẩm có sẵn.',
  CORE_GTIN_ALREADY_EXISTS: 'Mã vạch này đã có trong OctoFlow.',
  DUPLICATE_CORE_IDENTITY_IN_BATCH: 'Có mã sản phẩm trùng trong các nhóm đã chọn.',
  DUPLICATE_EXTERNAL_IDENTITY_IN_BATCH: 'Một bản đăng đang được ghép nhiều lần.',
  EXTERNAL_IDENTITY_NOT_REPRESENTABLE: 'Kiểm tra mã sản phẩm và biến thể trên kênh.',
  CORE_PRICE_NOT_REPRESENTABLE: 'Cần kiểm tra lại giá bán và tiền tệ.',
  CORE_METADATA_NOT_REPRESENTABLE: 'Cần kiểm tra lại thông tin sản phẩm trước khi nhập.',
  CORE_FAMILY_NOT_REPRESENTABLE: 'Các biến thể chưa thể nhập chung một sản phẩm.',
  FAMILY_MEMBER_BLOCKED: 'Một biến thể trong nhóm cần được kiểm tra lại.',
  FAMILY_METADATA_CONFLICT: 'Thông tin chung của các biến thể chưa khớp.',
  SKIPPED_UNLABELED: 'Bỏ qua bản đăng chưa phân loại.',
  LISTING_KIND_UNVERIFIED: 'Cần xác nhận đây là một biến thể bán lẻ hay một bộ sản phẩm.',
  REQUIRED_COLOR_MISSING: 'Chưa có màu sắc để đối chiếu.',
  REQUIRED_SIZE_MISSING: 'Chưa có kích cỡ để đối chiếu.',
  REQUIRED_PACK_MISSING: 'Chưa có quy cách đóng gói để đối chiếu.',
  SELLER_CONFIRMATION_REQUIRED: 'Người bán cần kiểm tra và xác nhận sản phẩm tương ứng.',
  MANUAL_REQUIRED: 'Cần đối chiếu thông tin sản phẩm trước khi chọn.',
  NO_AUTOMATIC_CREATE: 'Chỉ tạo sản phẩm mới sau khi bạn xác nhận.',
  AI_UNAVAILABLE: 'Chưa lấy được gợi ý AI; bạn vẫn có thể tìm và chọn sản phẩm thủ công.',
  SIZE_CONFLICT: 'Khác kích cỡ — chặn ghép',
  COLOR_CONFLICT: 'Khác màu — chặn ghép',
  MISSING_SIZE: 'Thiếu kích cỡ cần xác minh',
  HUMAN_REVIEW_REQUIRED: 'Cần người bán xác nhận',
  MAPPING_SCHEMA_LIMIT: 'Nháp, mã trống hoặc trùng kênh chưa đủ điều kiện liên kết',
  ADAPTER_NOT_READY: 'Bộ đọc kênh chưa sẵn sàng',
  TIKI_SINGLE_SHOP_REQUIRED: 'Tiki cần xác minh duy nhất một shop; liên hệ quản trị viên',
  PARTIAL_COVERAGE: 'Chưa đọc đủ dữ liệu',
  GENERATION_CHANGED: 'Kết nối đã thay đổi, cần quét lại',
  GTIN_CONFLICT: 'GTIN có nguồn tin cậy khác nhau — chặn ghép',
  INVALID_GTIN: 'GTIN không hợp lệ, cần kiểm tra checksum và nguồn',
  BRAND_CONFLICT: 'Khác thương hiệu — chặn ghép',
  MODEL_CONFLICT: 'Khác model — chặn ghép',
  PACK_CONFLICT: 'Khác quy cách đóng gói — chặn ghép',
  PRIOR_LINK_REQUIRES_VERIFICATION: 'Chứng cứ của liên kết trước đã thay đổi, cần kiểm tra lại',
};
export const reasonText = (code: string) => reasonLabels[code] ?? (/^[A-Z][A-Z0-9_:-]+$/.test(code) ? 'Chưa thể hoàn tất. Vui lòng kiểm tra lại hoặc thử tải lại.' : code);

export function sourceStatusLabel(status: string) {
  return ({QUEUED:'Đang chờ',RUNNING:'Đang quét',DONE:'Đã quét xong',BLOCKED:'Cần kiểm tra',PAUSED:'Tạm dừng',CANCELLED:'Đã hủy'} as Record<string,string>)[status] ?? 'Đang cập nhật';
}
export function listingStatusLabel(status: string) {
  return ({active:'Đang bán',ACTIVE:'Đang bán',publish:'Đang bán',draft:'Bản nháp',DRAFT:'Bản nháp',drafted:'Bản nháp',inactive:'Ngừng bán',archived:'Đã lưu trữ',ARCHIVED:'Đã lưu trữ',pending:'Chờ duyệt'} as Record<string,string>)[status] ?? 'Cần kiểm tra trên kênh bán';
}
export function orderReadError(code?: string) {
  if (!code) return '';
  if (/PERMISSION|SCOPE|DENIED|FORBIDDEN/.test(code)) return 'Tài khoản kênh chưa có quyền đọc đơn. Kiểm tra quyền kết nối rồi thử lại.';
  if (/THROTTL|RATE|LIMIT/.test(code)) return 'Kênh bán đang giới hạn lượt đọc. Vui lòng thử lại sau.';
  if (/IDENTITY|CHANGED|STALE/.test(code)) return 'Chưa xác minh được đúng sản phẩm hoặc kết nối đã thay đổi. Tải lại sản phẩm rồi kiểm tra lại.';
  return 'Chưa đọc đủ đơn từ kênh bán. Bạn có thể thử lại sau.';
}
