import { useEffect, useRef, useState } from 'react';
import { Capacitor } from '@capacitor/core';
import { loadSnapshot, type Snapshot } from '../../core/api';
import { navigate } from '../../app/routes';

const areas = [
  ['Sản phẩm', 'Product, variant và canonical SKU.', '/products'],
  ['Kho', 'Tra cứu snapshot tồn do backend trả về.', '/inventory'],
  ['Đơn hàng', 'Theo dõi order mẫu ở chế độ chỉ đọc.', '/orders'],
  ['Kênh bán', 'Trạng thái kết nối và đồng bộ mẫu.', '/channels'],
  ['AI', 'Bề mặt review cho recommendation mẫu.', '/ai'],
] as const;

export function DashboardPage() {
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
      setSnapshot(next); setChecked(new Date().toLocaleTimeString('vi-VN'));
    } catch {
      if (active.current !== controller) return;
      setSnapshot(null); setError('Chưa kết nối được backend. Kiểm tra Docker Compose, địa chỉ API và kết nối mạng rồi thử lại.');
    } finally {
      window.clearTimeout(timer);
      if (active.current === controller) setLoading(false);
    }
  }
  useEffect(() => { void refresh(); return () => { const pending = active.current; active.current = null; pending?.abort(); }; }, []);
  const healthy = snapshot?.live.status === 'ok' && snapshot.ready.database === 'up';
  const platform = Capacitor.getPlatform();
  return <section className="page dashboard-page"><header className="page-header"><div><p className="eyebrow">SELLER APP · AI-DRIVEN</p><h1>Không gian bán hàng</h1><p className="page-description">Kiểm tra kết nối thật, sau đó đi vào các khu vực skeleton của Seller App.</p></div><button className="button-primary" onClick={() => void refresh()} disabled={loading} type="button">{loading ? 'Đang kiểm tra…' : 'Kiểm tra lại'} <span aria-hidden="true">↗</span></button></header>
    <section className={`connection ${healthy ? 'good' : ''}`} aria-live="polite" aria-busy={loading}><div className="connection-icon" aria-hidden="true">{healthy ? '✓' : '↔'}</div><div><h2>{loading ? 'Đang kiểm tra hệ thống' : healthy ? 'Backend và database đã kết nối' : 'Cần kiểm tra kết nối'}</h2><p>{error || (healthy ? 'Go API trả phản hồi thật và PostgreSQL sẵn sàng nhận kết nối.' : snapshot ? 'API đang chạy, nhưng PostgreSQL chưa sẵn sàng.' : 'Chạy các dịch vụ theo README để bắt đầu.')}</p></div><span className="connection-tag">{platform === 'web' ? 'Web' : `Capacitor · ${platform}`}</span></section>
    <div className="stat-grid"><article className="stat"><div className="stat-label">GO API <span>01</span></div><strong>{loading ? 'Đang kiểm tra' : snapshot?.live.status === 'ok' ? 'Đang hoạt động' : 'Chưa xác nhận'}</strong><p>HTTP /health/live</p></article><article className="stat"><div className="stat-label">POSTGRESQL <span>02</span></div><strong>{loading ? 'Đang kiểm tra' : snapshot?.ready.database === 'up' ? 'Đã kết nối' : 'Chưa sẵn sàng'}</strong><p>HTTP /health/ready</p></article><article className="stat"><div className="stat-label">PHIÊN BẢN <span>03</span></div><strong>{snapshot?.system.version ?? 'Chưa đọc được'}</strong><p>{checked ? `Kiểm tra lúc ${checked}` : 'Không hiển thị dữ liệu kết nối giả'}</p></article></div>
    <section className="area-section"><div><p className="eyebrow">SELLER APP SKELETON</p><h2>Chọn khu vực làm việc</h2></div><div className="area-grid">{areas.map(([name, description, path], index) => <button className="area-card" key={path} type="button" onClick={() => navigate(path)}><span>0{index + 1}</span><strong>{name}</strong><small>{description}</small><em>Đi tới →</em></button>)}</div></section></section>;
}
