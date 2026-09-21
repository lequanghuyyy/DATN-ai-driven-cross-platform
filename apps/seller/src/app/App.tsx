import { useEffect, useRef, useState } from 'react';
import { Capacitor } from '@capacitor/core';
import { loadSnapshot, type Snapshot } from '../core/api';

const planned = [
  ['01', 'Sản phẩm & tồn kho', 'Variant, canonical SKU và giữ hàng nguyên tử.'],
  ['02', 'Đơn hàng & POS', 'Bán tại quầy, hủy đơn và đối chiếu tồn.'],
  ['03', 'Kết nối kênh', 'Marketplace sandbox, mapping và đồng bộ.'],
  ['04', 'Mô hình AI', 'Chọn mô hình theo tính năng, kiểm tra và lưu vết.'],
];

export function App() {
  const [snapshot, setSnapshot] = useState<Snapshot | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [checked, setChecked] = useState('');
  const active = useRef<AbortController | null>(null);

  async function refresh() {
    active.current?.abort();
    const controller = new AbortController();
    active.current = controller;
    setLoading(true); setError('');
    const timer = window.setTimeout(() => controller.abort(), 8000);
    try {
      const next = await loadSnapshot(controller.signal);
      if (active.current !== controller) return;
      setSnapshot(next);
      setChecked(new Date().toLocaleTimeString('vi-VN'));
    } catch {
      if (active.current !== controller) return;
      setSnapshot(null);
      setError('Chưa kết nối được backend. Kiểm tra Docker Compose, địa chỉ API và kết nối mạng rồi thử lại.');
    } finally {
      window.clearTimeout(timer);
      if (active.current === controller) setLoading(false);
    }
  }

  useEffect(() => {
    void refresh();
    return () => { const pending = active.current; active.current = null; pending?.abort(); };
  }, []);

  const healthy = snapshot?.live.status === 'ok' && snapshot.ready.database === 'up';
  const platform = Capacitor.getPlatform();

  return (
    <div className="shell">
      <aside className="sidebar" aria-label="Thông tin dự án">
        <a className="brand" href="#main"><span className="brand-mark">D</span><span>DATT<span className="brand-caption">SELLER CONSOLE</span></span></a>
        <div className="nav-label">KHÔNG GIAN LÀM VIỆC</div>
        <a className="nav-item active" href="#main"><span>◈</span> Nền tảng dự án</a>
        <div className="nav-item muted"><span>▦</span> Sản phẩm & tồn kho <small>Sắp làm</small></div>
        <div className="nav-item muted"><span>▤</span> Đơn hàng & POS <small>Sắp làm</small></div>
        <div className="nav-item muted"><span>⇄</span> Kênh bán hàng <small>Sắp làm</small></div>
        <div className="nav-item muted"><span>◇</span> Mô hình AI <small>Sắp làm</small></div>
        <div className="sidebar-note"><span className="dot" /> Bản nền · 21/09/2026<p>React / Capacitor + Go<br />Một repo. Một frontend dùng chung.</p></div>
        <div className="team"><span className="avatar">H</span><div>Hoàng & Huy<small>Nhóm đồ án tốt nghiệp</small></div></div>
      </aside>

      <main id="main">
        <header className="topbar"><span>WORKSPACE / NỀN TẢNG</span><span className="platform">{platform === 'web' ? 'Trình duyệt Web' : `Capacitor · ${platform}`}</span></header>
        <section className="intro">
          <div><p className="eyebrow">SELLER APP · AI-DRIVEN</p><h1>Nền tảng dự án</h1><p className="subtitle">Kiểm tra kết nối thật trước khi phát triển các luồng bán hàng.</p></div>
          <button onClick={() => void refresh()} disabled={loading} type="button">{loading ? 'Đang kiểm tra…' : 'Kiểm tra lại kết nối'}<span aria-hidden="true">↗</span></button>
        </section>

        <section className={`connection ${healthy ? 'good' : ''}`} aria-live="polite" aria-busy={loading}>
          <div className="connection-icon" aria-hidden="true">{healthy ? '✓' : '↔'}</div>
          <div><h2>{loading ? 'Đang kiểm tra hệ thống' : healthy ? 'Backend và database đã kết nối' : 'Cần kiểm tra kết nối'}</h2><p>{error || (healthy ? 'Go API trả phản hồi thật và PostgreSQL sẵn sàng nhận kết nối.' : snapshot ? 'API đang chạy, nhưng PostgreSQL chưa sẵn sàng.' : 'Chạy các dịch vụ theo README để bắt đầu.')}</p></div>
          <span className="connection-tag">{loading ? 'Đang kiểm tra' : healthy ? 'Sẵn sàng' : 'Chưa sẵn sàng'}</span>
        </section>

        <div className="stat-grid">
          <article className="stat"><div className="stat-label">GO API <span>01</span></div><strong>{loading ? 'Đang kiểm tra' : snapshot?.live.status === 'ok' ? 'Đang hoạt động' : 'Chưa xác nhận'}</strong><p>HTTP /health/live</p></article>
          <article className="stat"><div className="stat-label">POSTGRESQL <span>02</span></div><strong>{loading ? 'Đang kiểm tra' : snapshot?.ready.database === 'up' ? 'Đã kết nối' : 'Chưa sẵn sàng'}</strong><p>HTTP /health/ready · kiểm tra database</p></article>
          <article className="stat"><div className="stat-label">PHIÊN BẢN <span>03</span></div><strong className="version">{snapshot?.system.version ?? 'Chưa đọc được'}</strong><p>{checked ? `Kiểm tra gần nhất lúc ${checked}` : 'Không hiển thị dữ liệu kết nối giả'}</p></article>
        </div>

        <section className="roadmap"><div className="section-heading"><div><p className="eyebrow">PHÁT TRIỂN THEO GIAI ĐOẠN</p><h2>Phần nghiệp vụ tiếp theo</h2></div><span className="outline-tag">Chưa triển khai</span></div>
          <div className="feature-grid">{planned.map(([number, title, text]) => <article className="feature" key={number}><span className="feature-number">{number}</span><h3>{title}</h3><p>{text}</p><span className="planned">Theo kế hoạch đồ án</span></article>)}</div>
        </section>

        <div className="scope-note"><strong>Phạm vi bản nền</strong><p>Trang này xác minh hạ tầng, không phải bằng chứng đã hoàn thành Inventory Core, kết nối sàn hay AI. Chưa có đăng nhập và chưa được dùng cho dữ liệu bán hàng thật.</p></div>
        <footer><span>Đào Nguyễn Hoàng · Lê Quang Huy</span><span>Frontend dùng chung · Web / Android / iOS</span></footer>
      </main>
    </div>
  );
}
