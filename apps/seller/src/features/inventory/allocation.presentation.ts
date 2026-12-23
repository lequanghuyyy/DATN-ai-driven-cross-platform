import type {
  AllocationDirection,
  AllocationExecutionPhase,
  AllocationPlanItem,
  AllocationPlanPreview,
  AllocationPlanStatus,
  AllocationStepStatus,
} from '../../api/allocations';

export type StatusTone = 'neutral' | 'success' | 'warning' | 'danger';

const planStatusLabels: Record<string, string> = {
  projected: 'Kế hoạch dự kiến',
  applying: 'Đang áp dụng',
  paused: 'Tạm dừng',
  blocked: 'Bị chặn',
  completed: 'Hoàn tất',
  superseded: 'Đã bị thay thế',
};

export function allocationPlanStatusLabel(status: AllocationPlanStatus): string {
  return planStatusLabels[status] ?? 'Đang cập nhật';
}

export function allocationPlanStatusTone(status: AllocationPlanStatus): StatusTone {
  if (status === 'completed') return 'success';
  if (status === 'blocked') return 'danger';
  if (status === 'paused' || status === 'applying' || status === 'projected') return 'warning';
  return 'neutral';
}

const phaseLabels: Record<string, string> = {
  checking_conditions: 'Đang đọc lại tồn từng kênh',
  decreasing: 'Đang giảm lượng hàng phân bổ',
  verifying_decreases: 'Đang xác minh phần đã giảm',
  increasing: 'Đang tăng lượng hàng phân bổ',
  verifying_increases: 'Đang xác minh phần đã tăng',
  final_verification: 'Đang xác minh lần cuối',
  completed: 'Đã hoàn tất',
  paused_data_changed: 'Tạm dừng vì dữ liệu đã thay đổi',
  blocked: 'Đã bị chặn',
};

export function allocationPhaseLabel(phase: AllocationExecutionPhase): string {
  return phaseLabels[phase] ?? 'Đang cập nhật tiến trình';
}

const stepStatusLabels: Record<string, string> = {
  pending: 'Chờ xử lý',
  in_progress: 'Đang cập nhật',
  awaiting_verification: 'Đang kiểm tra kết quả',
  verified: 'Đã xác minh',
  superseded: 'Đã bị thay thế',
};

export function allocationStepStatusLabel(status: AllocationStepStatus): string {
  return stepStatusLabels[status] ?? 'Đang cập nhật';
}

export function allocationStepStatusTone(status: AllocationStepStatus): StatusTone {
  if (status === 'verified') return 'success';
  if (status === 'superseded') return 'neutral';
  if (status === 'awaiting_verification') return 'warning';
  return 'warning';
}

const directionLabels: Record<string, string> = {
  decrease: 'Giảm',
  increase: 'Tăng',
  unchanged: 'Không đổi',
};

export function allocationDirectionLabel(direction: AllocationDirection): string {
  return directionLabels[direction] ?? 'Không đổi';
}

const issueMessages: Record<string, string> = {
  CORE_BALANCE_MISSING: 'Chưa có tồn kho Core cho SKU này.',
  CORE_BALANCE_INVALID: 'Số liệu tồn kho Core không hợp lệ.',
  CORE_VARIANT_INACTIVE: 'Sản phẩm hoặc biến thể đang ngừng bán.',
  CHANNEL_UNAVAILABLE: 'Kết nối kênh chưa sẵn sàng.',
  MAPPING_INVALID: 'Listing chưa có mapping hợp lệ và đã xác minh.',
  TRACKING_NOT_READY: 'Listing chưa bật theo dõi tồn kho.',
  PUBLICATION_NOT_READY: 'Listing chưa được đăng bán.',
  INVENTORY_WRITE_DISABLED: 'Kênh chưa cho phép ghi tồn từ Core.',
  LAZADA_SELLER_NOT_VERIFIED: 'Lazada chặn API đọc đơn (SellerNotVerified). Seller Center có thể vẫn hiện listing và tồn, nhưng API seller đang báo gian hàng ACTIVE và verified=false. Hoàn tất yêu cầu mở bán/xác minh trên trang chủ Seller Center rồi xem trước lại; OctoFlow tạm chặn tăng tồn khi chưa đối soát được đơn.',
  LAZADA_ORDER_POLL_NOT_READY: 'Lazada cần cập nhật lại đơn hàng trước khi tự động tăng tồn, để tránh bỏ sót số lượng đã bán. Mở kênh Lazada, kiểm tra cập nhật đơn hàng rồi làm mới phân bổ.',
  LISTING_REMOVED: 'Một listing trong kế hoạch không còn tồn tại.',
  INVALID_PHASE: 'Kế hoạch có bước thực thi không hợp lệ.',
  EMPTY_PLAN: 'Kế hoạch không còn listing nào đủ điều kiện.',
  REMOTE_READ_UNVERIFIED: 'Chưa đọc lại được tồn kho từ kênh.',
  REMOTE_IDENTITY_MISMATCH: 'Kênh trả về tồn kho của một listing khác.',
  REMOTE_QUANTITY_INVALID: 'Kênh trả về số lượng tồn không hợp lệ.',
  REMOTE_CHANGED_AFTER_PREVIEW: 'Số lượng trên kênh đã thay đổi nên chưa thể cập nhật. Hãy làm mới dữ liệu, kiểm tra đơn hàng và tồn kho, sau đó xem trước phân bổ lại.',
  REMOTE_BASELINE_UNKNOWN: 'Listing chưa có số lượng nền đã xác minh. Hãy đối soát listing trước.',
  PLAN_STALE: 'Tồn Core hoặc phiên bản phân bổ đã thay đổi. Hãy tính kế hoạch mới.',
  LISTING_MAPPING_CHANGED: 'Mapping kênh hoặc SKU bên ngoài đã thay đổi sau khi xem trước.',
  LISTING_NOT_READY: 'Mapping, trạng thái đăng bán hoặc theo dõi tồn của một listing đã thay đổi.',
  CHANNEL_UNAVAILABLE_EXECUTION: 'Kết nối kênh không còn sẵn sàng.',
  INBOUND_ORDERS_PENDING: 'Đơn đang chờ có dòng hàng thuộc SKU này chưa được Core xử lý; kế hoạch chưa thể xác nhận.',
  PLAN_LISTING_SET_CHANGED: 'Danh sách listing trong kế hoạch không còn khớp với sản phẩm.',
  LISTINGS_MISSING: 'Kế hoạch không còn listing nào được mapping.',
  QUOTA_EXCEEDS_ATS: 'Số lượng phân bổ cho các kênh vượt tồn có thể bán sau khi dành hàng cho quầy. Hãy giảm số lượng rồi xem trước lại.',
  POS_QUOTA_EXCEEDS_CORE_ATS: 'Số lượng muốn dành cho quầy vượt tồn có thể bán. Hãy nhập lại số lượng phù hợp.',
  REMOTE_CHANGED_DURING_PLAN: 'Tồn trên kênh thay đổi ngoài kế hoạch. Không tự động cấp lại.',
  INVALID_STEP_DIRECTION: 'Bước thực thi có hướng tăng/giảm không hợp lệ.',
  TARGET_WRITE_STALE: 'Phiên bản Core hoặc phiên bản phân bổ đã đổi trước khi ghi kênh.',
  REMOTE_WRITE_UNCERTAIN: 'Kênh đã đổi số lượng nhưng lần đọc lại không khớp mục tiêu.',
  CHANNEL_DEFERRED: 'Kênh đang tạm hoãn cập nhật tồn. OctoFlow sẽ thử lại khi kênh sẵn sàng.',
  CHANNEL_REFUSED: 'Kênh từ chối thay đổi tồn kho.',
  CHANNEL_SUPERSEDED: 'Yêu cầu đã bị một thay đổi mới hơn thay thế.',
  RETRY_LIMIT_REACHED: 'Đã hết số lần thử nhưng kênh chưa xác minh được số lượng mới.',
  CHANNEL_WRITE_UNVERIFIED: 'Kênh chưa xác nhận thay đổi bằng lần đọc lại.',
  RECLAIMED_STOCK_CHANGED: 'Phần tồn đã thu hồi lại thay đổi trước khi tăng quota.',
  FINAL_REMOTE_READ_UNVERIFIED: 'Chưa đọc lại được tồn kho trong lần xác minh cuối.',
  FINAL_QUANTITY_MISMATCH: 'Số lượng trên kênh không còn khớp mục tiêu sau khi áp dụng.',
  POS_REMOTE_ALLOCATION_UNVERIFIED: 'Chưa đối soát đủ tồn trên các kênh với hạn mức POS. Kiểm tra trạng thái từng kênh và tính lại kế hoạch.',
  POS_ONLINE_BUDGET_CONFLICT: 'Tổng tồn đã xác minh trên các kênh vượt hạn mức POS đã chọn. Giảm quota kênh hoặc xem trước kế hoạch mới.',
  CORE_SYNC_NOT_EXECUTABLE: 'Chưa thể tự động cập nhật tồn. Kiểm tra điều kiện của từng kênh trước khi tiếp tục.',
};

export function allocationIssueMessage(code: string): string {
  return issueMessages[code] ?? 'Cần kiểm tra thêm trong nhật ký phân bổ.';
}

/** A server `last_error` has the form `CODE: human message`. Keep both halves. */
export function allocationRuntimeError(error?: string): { code: string; message: string; detail: string } | null {
  if (!error) return null;
  const separator = error.indexOf(':');
  const code = separator === -1 ? error.trim() : error.slice(0, separator).trim();
  const detail = separator === -1 ? '' : error.slice(separator + 1).trim();
  const message = code === 'CHANNEL_DEFERRED' && detail.includes('pending order is fully imported')
    ? 'Shopify có đơn hàng chưa được xử lý xong. Hãy kiểm tra đơn hàng cần xử lý; OctoFlow sẽ tiếp tục cập nhật tồn sau đó.'
    : allocationIssueMessage(code);
  return { code, detail, message };
}

const channelLabels: Record<string, string> = {
  shopify: 'Shopify',
  woocommerce: 'WooCommerce',
  ebay: 'eBay',
  lazada: 'Lazada',
  tiki: 'Tiki',
  'hm-demo-a': 'Kênh thử A',
  'hm-demo-b': 'Kênh thử B',
};

export function channelCodeLabel(code: string): string {
  return channelLabels[code.toLocaleLowerCase('en')] ?? (code || 'Kênh bán');
}

export function allocationQuantity(value: number | null | undefined): string {
  return value === null || value === undefined ? '—' : value.toLocaleString('vi-VN');
}

export function allocationDateTime(value?: string): string {
  if (!value) return 'Chưa xác minh';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return 'Chưa xác minh';
  return new Intl.DateTimeFormat('vi-VN', {
    dateStyle: 'medium',
    timeStyle: 'short',
    timeZone: 'Asia/Ho_Chi_Minh',
  }).format(date);
}

export interface AllocationChange {
  item: AllocationPlanItem;
  amount: number;
}

export interface AllocationPreviewSummary {
  decreases: AllocationChange[];
  increases: AllocationChange[];
  unchanged: AllocationPlanItem[];
  unquantified: AllocationPlanItem[];
  reclaimed: number;
  granted: number;
  projectedTotal: number;
  exceedsAts: boolean;
  blockedItems: AllocationPlanItem[];
}

/** A plan in shared stock mode shows the whole online budget on every listing. */
export function isSharedPlan(preview: Pick<AllocationPlanPreview, 'stock_mode' | 'policy'>): boolean {
  return preview.stock_mode === 'shared' || preview.policy.type === 'shared';
}

/**
 * How much of the online budget a set of listing quantities takes. Listings that each hold their own part add up.
 * Listings in shared mode all show the same units, so the largest one is the whole commitment: adding them would report
 * 20 units promised when 10 exist.
 */
export function onlineCommitted(quantities: number[], shared: boolean): number {
  return shared ? Math.max(0, ...quantities) : quantities.reduce((total, quantity) => total + quantity, 0);
}

export function summarizeAllocationPreview(preview: AllocationPlanPreview): AllocationPreviewSummary {
  const decreases: AllocationChange[] = [];
  const increases: AllocationChange[] = [];
  const unchanged: AllocationPlanItem[] = [];
  const unquantified: AllocationPlanItem[] = [];
  const blockedItems: AllocationPlanItem[] = [];
  const projectedTotal = onlineCommitted(preview.items.filter((item) => item.will_participate).map((item) => item.proposed_quantity), isSharedPlan(preview));

  for (const item of preview.items) {
    if (item.delta === null) {
      unquantified.push(item);
    } else if (item.delta < 0) {
      decreases.push({ item, amount: Math.abs(item.delta) });
    } else if (item.delta > 0) {
      increases.push({ item, amount: item.delta });
    } else {
      unchanged.push(item);
    }
    if (!item.can_execute || item.issues.length > 0) blockedItems.push(item);
  }

  return {
    decreases,
    increases,
    unchanged,
    unquantified,
    reclaimed: decreases.reduce((total, change) => total + change.amount, 0),
    granted: increases.reduce((total, change) => total + change.amount, 0),
    projectedTotal,
    exceedsAts: projectedTotal > (preview.online_budget ?? preview.available_to_sell),
    blockedItems,
  };
}
