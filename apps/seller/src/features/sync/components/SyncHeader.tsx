import { PageIntroFrame } from '../../../components/common/PageIntroFrame';

export function SyncHeader() {
  return <PageIntroFrame>
    <div className="max-w-3xl min-w-0">
      <p className="mb-3 font-body text-caption font-semibold uppercase tracking-[0.14em] text-channel-accent">Quản lý tồn kho</p>
      <h1 className="font-display text-2xl font-bold leading-none tracking-[-0.045em] text-on-surface sm:text-3xl lg:text-headline-md">Đồng bộ kênh bán</h1>
      <p className="mt-4 font-body text-base leading-7 text-on-surface-variant">Theo dõi kết nối và hoạt động đồng bộ của các kênh tại một nơi, bao gồm trạng thái và giới hạn của Tiki.</p>
    </div>
  </PageIntroFrame>;
}
