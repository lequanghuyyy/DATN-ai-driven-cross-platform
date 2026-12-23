import { reasonLabels } from './listing-review.adapter';
import { reviewProductStyles as styles } from './review-product.styles';

export function ReviewProductNotices({ reasons, open = false }: { reasons: string[]; open?: boolean }) {
  const notices = [...new Set(reasons.map((code) =>
    reasonLabels[code] ?? 'Cần xem lại thông tin sản phẩm trước khi xác nhận.',
  ))];
  if (!notices.length) return null;
  return (
    <details className={styles.notices} open={open}>
      <summary className={styles.summary}>Thông tin cần kiểm tra ({notices.length})</summary>
      <ul className={styles.reasons}>
        {notices.map((notice) => <li key={notice}>{notice}</li>)}
      </ul>
    </details>
  );
}
