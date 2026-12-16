import { PageIntroFrame } from '../../../components/common/PageIntroFrame';

export function AIHeader({ catalog = false }: { catalog?: boolean }) {
  return (
    <PageIntroFrame>
      <div className="min-w-0">
        <p className="mb-1 font-body text-caption font-bold uppercase tracking-[0.14em] text-channel-accent">Hỗ trợ ra quyết định</p>
        <h1 className="whitespace-nowrap font-display text-2xl sm:text-3xl lg:text-headline-md font-bold tracking-tight text-on-surface">Trợ lý AI</h1>
        <p className="mt-3 max-w-3xl font-body text-body-sm leading-6 text-on-surface-variant">{catalog ? 'Tập hợp sản phẩm từ các kênh bán về một danh mục. Xem gợi ý đối chiếu và xác nhận sản phẩm trước khi nhập vào OctoFlow.' : 'Dự báo bán hàng, gợi ý chia hàng giữa các kênh và theo dõi việc đồng bộ tồn. AI chỉ gợi ý; mọi thay đổi tồn kho vẫn do bạn quyết định.'}</p>
      </div>
    </PageIntroFrame>
  );
}
