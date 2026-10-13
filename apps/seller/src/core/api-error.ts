export interface ApiError {
  code: string;
  message: string;
  details?: Record<string, unknown>;
  request_id: string;
}

export interface ErrorPresentation {
  title: string;
  detail: string;
  requestId?: string;
}

function record(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

export class ApiRequestError extends Error {
  readonly code: string;
  readonly details?: Record<string, unknown>;
  readonly requestId: string;
  /**
   * The HTTP status the server answered with.
   *
   * It is the difference between "the server is down" and "the server answered, and the
   * answer is that this record does not exist". A screen that falls back to prototype data
   * must treat those two differently: a fallback after a 404 would put a DIFFERENT order on
   * screen under the id that was asked for, and nothing on that screen would say so.
   *
   * Zero when the error was constructed without a response — a hand-built one in a test, for
   * instance — and callers must treat zero as "unknown", never as success.
   */
  readonly status: number;

  constructor(error: ApiError, status = 0) {
    super(error.message);
    this.name = 'ApiRequestError';
    this.code = error.code;
    this.details = error.details;
    this.requestId = error.request_id;
    this.status = status;
  }

  /** True when the server answered and the answer was that the request cannot be served as asked. */
  get isClientError(): boolean {
    return this.status >= 400 && this.status < 500;
  }
}

export function parseApiError(value: unknown): ApiError {
  if (!record(value) || !record(value.error) || typeof value.error.code !== 'string' || typeof value.error.message !== 'string' || typeof value.error.request_id !== 'string' || (value.error.details !== undefined && !record(value.error.details))) {
    throw new Error('Phản hồi lỗi API không đúng định dạng.');
  }
  return value.error as unknown as ApiError;
}

export function presentApiError(error: unknown): ErrorPresentation {
  if (!(error instanceof ApiRequestError)) {
    return { title: 'Không thể tải dữ liệu', detail: 'Không thể kết nối API. Hãy kiểm tra kết nối rồi thử lại.' };
  }
  const presentations: Record<string, Omit<ErrorPresentation, 'requestId'>> = {
    UNAUTHORIZED: { title: 'Cần đăng nhập', detail: 'Phiên làm việc đã hết hạn hoặc chưa được xác thực.' },
    UNAUTHENTICATED: { title: 'Cần đăng nhập', detail: 'Phiên làm việc đã hết hạn hoặc chưa được xác thực.' },
    SESSION_EXPIRED: { title: 'Phiên đã hết hạn', detail: 'Đăng nhập lại để tiếp tục.' },
    AUTH_UNAVAILABLE: { title: 'Dịch vụ xác thực tạm thời không khả dụng', detail: 'Phiên của bạn chưa bị đăng xuất. Hãy kiểm tra kết nối và thử lại.' },
    INVALID_CREDENTIALS: { title: 'Đăng nhập không thành công', detail: 'Thông tin đăng nhập không hợp lệ.' },
    FORBIDDEN: { title: 'Không có quyền thực hiện', detail: 'Tài khoản hiện tại không có quyền thực hiện thao tác này.' },
    CSRF_INVALID: { title: 'Yêu cầu bảo mật bị từ chối', detail: 'Phiên bảo vệ biểu mẫu không hợp lệ. Tải lại trang rồi thử lại.' },
    VALIDATION_ERROR: { title: 'Dữ liệu chưa hợp lệ', detail: 'Kiểm tra lại các trường đã nhập rồi thử lại.' },
    INVALID_SKU: { title: 'SKU chưa hợp lệ', detail: 'Dùng canonical SKU gồm chữ hoa, số, chấm, gạch nối hoặc gạch dưới.' },
    SKU_NOT_FOUND: { title: 'Không tìm thấy SKU', detail: 'SKU không tồn tại. Kiểm tra lại mã rồi thử lại.' },
    ORDER_NOT_FOUND: { title: 'Không tìm thấy đơn hàng', detail: 'Đơn hàng không tồn tại hoặc không còn khả dụng.' },
    PRODUCT_NOT_FOUND: { title: 'Không tìm thấy sản phẩm', detail: 'Sản phẩm không tồn tại hoặc không còn khả dụng.' },
    STATE_CONFLICT: { title: 'Dữ liệu đã thay đổi', detail: 'Mã đã tồn tại hoặc trạng thái hiện tại không cho phép thao tác này. Hãy tải lại rồi thử lại.' },
    IDEMPOTENCY_CONFLICT: { title: 'Yêu cầu trùng khác nội dung', detail: 'Cùng khóa idempotency nhưng giỏ hàng khác. Tải lại đơn cũ trước khi bán tiếp để không bán hai lần.' },
    // Distinct from IDEMPOTENCY_CONFLICT on purpose: here the KEY is fine and the RECEIPT NUMBER
    // is taken, so the fix is to mint a new reference, not to reload an order. Telling a cashier
    // to reload after a number collision sends them to a page that will not explain anything.
    DUPLICATE_REFERENCE: { title: 'Số hoá đơn đã tồn tại', detail: 'Số hoá đơn này đã thuộc về đơn khác. In lại với số mới rồi bán tiếp; đơn cũ không bị ảnh hưởng.' },
    INSUFFICIENT_BUFFER: { title: 'Không thể giảm tồn kho', detail: 'Mức giảm sẽ đưa tồn xuống dưới số đang giữ chỗ hoặc dưới ngưỡng an toàn.' },
    PRODUCTS_UNAVAILABLE: { title: 'Danh mục tạm thời không khả dụng', detail: 'Backend chưa thể đọc danh mục. Hãy thử lại sau.' },
    PRODUCTS_INCONSISTENT: { title: 'Danh mục cần đối soát', detail: 'Backend phát hiện dữ liệu danh mục không nhất quán.' },
    ORDERS_UNAVAILABLE: { title: 'Đơn hàng tạm thời không khả dụng', detail: 'Backend chưa thể đọc đơn hàng. Hãy thử lại sau.' },
    ORDERS_INCONSISTENT: { title: 'Đơn hàng cần đối soát', detail: 'Backend phát hiện dữ liệu đơn hàng không nhất quán.' },
    INSUFFICIENT_STOCK: { title: 'Không đủ tồn kho', detail: 'Backend từ chối thao tác vì tồn khả dụng không đủ. Hãy đọc lại snapshot.' },
    INVENTORY_UNAVAILABLE: { title: 'Kho tạm thời không khả dụng', detail: 'Backend chưa thể đọc tồn kho. Hãy thử lại sau.' },
    INVENTORY_INCONSISTENT: { title: 'Tồn kho cần đối soát', detail: 'Backend phát hiện dữ liệu tồn không nhất quán; không hiển thị số lượng thay thế.' },
    INTERNAL_ERROR: { title: 'Máy chủ gặp sự cố', detail: 'Thử lại sau. Nếu lỗi tiếp diễn, gửi request ID cho bộ phận hỗ trợ.' },
  };
  const presentation = presentations[error.code] ?? { title: 'Không thể tải dữ liệu', detail: 'API trả về lỗi chưa được hỗ trợ.' };
  return { ...presentation, requestId: error.requestId };
}
