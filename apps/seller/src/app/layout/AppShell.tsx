import { useState, type ReactNode } from 'react';
import type { Route } from '../routes';
import { href, navigate } from '../routes';

const navigation = [
  { name: 'dashboard', label: 'Tổng quan', icon: '◈' },
  { name: 'products', label: 'Sản phẩm', icon: '▦' },
  { name: 'inventory', label: 'Kho', icon: '▤' },
  { name: 'orders', label: 'Đơn hàng', icon: '⌁' },
  { name: 'channels', label: 'Kênh bán', icon: '⇄' },
  { name: 'ai', label: 'AI', icon: '◇' },
] as const;

function active(route: Route, name: string) {
  return route.name === name || (name === 'products' && route.name === 'product-detail') || (name === 'orders' && route.name === 'order-detail') || (name === 'channels' && route.name === 'channel-detail') || (name === 'ai' && route.name === 'ai-detail');
}

export function AppShell({ route, children }: { route: Route; children: ReactNode }) {
  const [moreOpen, setMoreOpen] = useState(false);
  const go = (path: string) => { setMoreOpen(false); navigate(path); };
  return <div className="app-shell"><aside className="sidebar" aria-label="Điều hướng Seller App"><button className="brand" type="button" onClick={() => go('/')}><span className="brand-mark">D</span><span>DATT <small>SELLER CONSOLE</small></span></button><p className="nav-label">KHÔNG GIAN LÀM VIỆC</p><nav>{navigation.map(item => <button aria-label={item.label} className={`nav-item ${active(route, item.name) ? 'active' : ''}`} key={item.name} type="button" onClick={() => go(href({ name: item.name }))}><span>{item.icon}</span>{item.label}</button>)}</nav><div className="sidebar-note"><span className="dot" /> Skeleton · 25/09/2026<p>React / Capacitor + Go<br />Một frontend dùng chung.</p></div></aside><main><header className="topbar"><span>WORKSPACE / {navigation.find(item => active(route, item.name))?.label ?? 'NOT FOUND'}</span><span className="platform">Responsive WebView UI</span></header>{children}</main><nav className="mobile-nav" aria-label="Điều hướng nhanh">{navigation.slice(0, 4).map(item => <button aria-label={item.label} className={active(route, item.name) ? 'active' : ''} key={item.name} type="button" onClick={() => go(href({ name: item.name }))}><span>{item.icon}</span>{item.label}</button>)}<div className="mobile-more"><button aria-label="Thêm" className={active(route, 'channels') || active(route, 'ai') ? 'active' : ''} type="button" aria-expanded={moreOpen} onClick={() => setMoreOpen(open => !open)}><span>···</span>Thêm</button>{moreOpen && <div className="more-menu"><button aria-label="Kênh bán" type="button" onClick={() => go('/channels')}>Kênh bán</button><button aria-label="AI" type="button" onClick={() => go('/ai')}>AI</button></div>}</div></nav></div>;
}
