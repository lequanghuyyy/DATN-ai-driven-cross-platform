import { Card } from '../../../components/ui/Card';

/**
 * What the system really does when the AI part has a problem. Every line below is behaviour that is implemented and
 * covered by a test; none of it is an illustration. If a line stops being true, the test that backs it fails.
 */
const cases = [
  {
    title: 'Dịch vụ dự báo không chạy',
    detail: 'Màn hình báo "chưa có dự báo" và chỉ hiện số đã bán thật. Hệ thống không đưa ra con số thay thế.',
    result: 'Không có số dự báo',
  },
  {
    title: 'Dự báo trả về số vô lý',
    detail: 'Số âm, quá cao so với lịch sử bán, hoặc của sản phẩm không có thật sẽ bị loại và nói rõ lý do.',
    result: 'Chỉ giữ kết quả hợp lệ',
  },
  {
    title: 'Sản phẩm mới, ít lịch sử bán',
    detail: 'Từ 14 đến 55 ngày bán thì dùng SES dự phòng với khoảng dự báo rộng. Dưới 14 ngày thì không dự báo.',
    result: 'Ghi nhãn "dự phòng" hoặc bỏ qua',
  },
  {
    title: 'Chọn LSTM nhưng dịch vụ chưa nạp trọng số',
    detail: 'Lựa chọn bị khoá kèm lý do. Nếu mất trọng số sau khi đã chọn thì dự báo báo lỗi, không tự đổi sang cách khác.',
    result: 'Báo lỗi rõ ràng',
  },
  {
    title: 'Một kênh đang lỗi hoặc mất kết nối',
    detail: 'Kênh đó không được chia hàng; phần hàng dồn cho các kênh còn lại.',
    result: 'Loại khỏi đề xuất',
  },
  {
    title: 'Chưa có dự báo gần đây',
    detail: 'Đề xuất chia hàng dùng số bán thực tế thay cho dự báo và ghi rõ điều đó.',
    result: 'Nêu rõ nguồn số liệu',
  },
] as const;

export function AIFailureStates() {
  return (
    <section className="grid gap-5">
      <header className="grid gap-1">
        <h2 className="font-display text-xl font-bold text-on-surface">Khi AI gặp sự cố, hệ thống làm gì?</h2>
        <p className="font-body text-body-sm text-graphite">Nguyên tắc chung: gặp sự cố thì nói rõ, không đoán bừa và không thay âm thầm bằng một con số khác.</p>
      </header>
      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
        {cases.map((state) => (
          <Card key={state.title} variant="muted" className="grid content-start gap-3">
            <span className="material-symbols-outlined text-xl text-graphite" aria-hidden="true">warning</span>
            <h3 className="font-display text-base font-bold text-on-surface">{state.title}</h3>
            <p className="font-body text-caption leading-5 text-graphite">{state.detail}</p>
            <strong className="mt-auto border-t border-outline-variant/50 pt-3 font-body text-caption text-on-surface">{state.result}</strong>
          </Card>
        ))}
      </div>
      <Card className="flex flex-col justify-between gap-4 bg-carbon text-pure-white md:flex-row md:items-center">
        <div>
          <h2 className="font-display text-lg font-bold">AI không tự thay đổi tồn kho</h2>
          <p className="mt-1 font-body text-body-sm text-pure-white/65">Dù AI chạy tốt hay lỗi, số lượng tồn kho vẫn giữ nguyên. Chỉ người dùng có quyền mới đổi được, qua bản xem trước và nút thực thi.</p>
        </div>
      </Card>
    </section>
  );
}
