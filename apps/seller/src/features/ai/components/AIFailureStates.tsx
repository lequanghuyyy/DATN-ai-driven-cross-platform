/**
 * What the system really does when the AI part has a problem. Every line below is behaviour that is implemented and
 * covered by a test; none of it is an illustration. If a line stops being true, the test that backs it fails.
 */
const cases = [
  {
    icon: 'cloud_off',
    title: 'Dịch vụ dự báo không chạy',
    detail: 'Không đưa ra con số thay thế; chỉ hiện số đã bán thật.',
    result: 'Báo "chưa có dự báo"',
  },
  {
    icon: 'rule',
    title: 'Dự báo ra số vô lý',
    detail: 'Số âm, cao bất thường hoặc của sản phẩm không có thật bị loại, kèm lý do.',
    result: 'Chỉ giữ số hợp lệ',
  },
  {
    icon: 'fiber_new',
    title: 'Sản phẩm mới, ít lịch sử bán',
    detail: 'Từ 14 đến 55 ngày bán: dùng cách dự phòng với khoảng rộng. Dưới 14 ngày: không dự báo.',
    result: 'Ghi "dự phòng" hoặc bỏ qua',
  },
  {
    icon: 'memory',
    title: 'Chọn LSTM nhưng mô hình chưa nạp',
    detail: 'Lựa chọn bị khoá kèm lý do. Nếu mất mô hình sau khi đã chọn thì báo lỗi, không tự đổi cách khác.',
    result: 'Báo lỗi rõ ràng',
  },
  {
    icon: 'link_off',
    title: 'Một kênh lỗi hoặc mất kết nối',
    detail: 'Kênh đó không được chia hàng; phần hàng dồn cho các kênh còn lại.',
    result: 'Bỏ kênh khỏi đề xuất',
  },
  {
    icon: 'history',
    title: 'Chưa có dự báo gần đây',
    detail: 'Đề xuất chia hàng dùng số bán thực tế thay cho dự báo và ghi rõ điều đó.',
    result: 'Nói rõ nguồn số liệu',
  },
] as const;

export function AIFailureStates() {
  return (
    <section aria-labelledby="ai-failures-title" className="grid gap-3">
      <header className="grid gap-1">
        <h2 id="ai-failures-title" className="font-display text-lg font-bold text-on-surface">Khi AI gặp sự cố, hệ thống làm gì?</h2>
        <p className="font-body text-caption text-graphite">Nguyên tắc chung: có sự cố thì nói rõ, không đoán bừa và không âm thầm thay bằng một con số khác.</p>
      </header>
      <ul className="grid gap-px overflow-hidden rounded-card border border-outline-variant bg-outline-variant sm:grid-cols-2 xl:grid-cols-3">
        {cases.map((state) => (
          <li key={state.title} className="flex gap-3 bg-pure-white p-4">
            <span className="material-symbols-outlined mt-0.5 text-lg text-graphite" aria-hidden="true">{state.icon}</span>
            <div className="grid min-w-0 content-start gap-1">
              <h3 className="font-body text-body-sm font-bold text-on-surface">{state.title}</h3>
              <p className="font-body text-caption leading-5 text-graphite">{state.detail}</p>
              <p className="font-body text-caption font-semibold text-on-surface-variant">→ {state.result}</p>
            </div>
          </li>
        ))}
      </ul>
      <div className="flex items-start gap-2 font-body text-caption text-graphite">
        <span className="material-symbols-outlined text-base" aria-hidden="true">verified_user</span>
        <p>
          <strong className="text-on-surface">AI không tự sửa số tồn trong kho.</strong>{' '}
          Dù AI chạy tốt hay lỗi, số hàng trong kho giữ nguyên. Cách đưa hàng lên kênh chỉ đổi khi người có quyền bấm áp dụng;
          riêng mục "Chế độ tồn kho" có lựa chọn tự áp dụng mỗi sáng, và chỉ chạy khi bạn bật.
        </p>
      </div>
    </section>
  );
}
