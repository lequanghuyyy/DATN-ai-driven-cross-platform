import { PageTitle } from '../../../components/common/PageTitle';
import type { AISectionTab } from './AISectionTabs';

const headings: Partial<Record<AISectionTab, { title: string; description: string }>> = {
  'stock-mode': { title: 'Cách bán của từng sản phẩm', description: 'Tồn chung: mọi kênh cùng bán từ một số hàng. Chia riêng: mỗi kênh có phần của mình.' },
  allocation: { title: 'Chia hàng giữa các kênh', description: 'Chọn một sản phẩm để xem mỗi kênh nên giữ bao nhiêu. Xem gợi ý không làm thay đổi tồn kho.' },
  'listing-review': { title: 'Đối chiếu sản phẩm', description: 'Ghép sản phẩm giống nhau giữa các kênh về một danh mục. Bạn xác nhận trước khi nhập sản phẩm.' },
  'sync-health': { title: 'Theo dõi đồng bộ', description: 'Kênh nào đang nhận số tồn chậm hoặc báo lỗi.' },
};

/** The rule that frames every AI screen is said here once: the AI advises, and acts alone only when an administrator allows it. */
export function AIHeader({ section }: { section: AISectionTab }) {
  const heading = headings[section] ?? { title: 'Trợ lý AI', description: 'AI dự báo số bán và gợi ý cách bán trên từng kênh. AI chỉ tự áp dụng khi bạn bật.' };
  return <PageTitle title={heading.title} description={heading.description} />;
}
