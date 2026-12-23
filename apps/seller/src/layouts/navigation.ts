import type { Route } from '../app/routes';
import type { AuthUser } from '../features/auth/auth.api';

export type NavigationRouteName = 'dashboard' | 'products' | 'inventory' | 'receipts' | 'orders' | 'pos' | 'channels' | 'sync' | 'reports' | 'ai' | 'settings' | 'simulator';

export interface NavigationItem {
  name: NavigationRouteName;
  label: string;
  icon: string;
  /** Items next to each other with the same group are listed under one heading. */
  group?: string;
  adminOnly?: boolean;
}

export const navigationItems: readonly NavigationItem[] = [
  { name: 'dashboard', label: 'Tổng quan', icon: 'space_dashboard' },
  { name: 'ai', label: 'Trợ lý AI', icon: 'neurology' },
  { name: 'orders', label: 'Đơn hàng', icon: 'receipt_long', group: 'Bán hàng' },
  { name: 'pos', label: 'Bán tại quầy', icon: 'point_of_sale', group: 'Bán hàng' },
  { name: 'products', label: 'Sản phẩm', icon: 'inventory_2', group: 'Hàng hóa' },
  { name: 'inventory', label: 'Kho', icon: 'warehouse', group: 'Hàng hóa' },
  { name: 'receipts', label: 'Nhập hàng', icon: 'local_shipping', group: 'Hàng hóa' },
  { name: 'channels', label: 'Kênh bán', icon: 'hub', group: 'Kênh' },
  { name: 'sync', label: 'Đồng bộ', icon: 'sync_alt', group: 'Kênh' },
  { name: 'reports', label: 'Báo cáo', icon: 'monitoring', group: 'Quản lý' },
  { name: 'settings', label: 'Cài đặt', icon: 'settings', group: 'Quản lý' },
  { name: 'simulator', label: 'Giả lập livestream', icon: 'bolt', group: 'Quản lý', adminOnly: true },
];

/** What a shop owner opens most on a phone; everything else sits under "Thêm". */
export const mobilePrimaryNames: readonly NavigationRouteName[] = ['dashboard', 'orders', 'inventory', 'ai'];

export function visibleNavigationItems(user?: AuthUser): readonly NavigationItem[] {
  return navigationItems.filter((item) => !item.adminOnly || user?.role === 'ADMIN');
}

const parentRoutes: Partial<Record<Route['name'], NavigationRouteName>> = {
  'product-detail': 'products',
  'inventory-detail': 'inventory',
  'receipt-create': 'receipts',
  'receipt-detail': 'receipts',
  'order-detail': 'orders',
  'channel-detail': 'channels',
  'ai-detail': 'ai',
  'ai-scenarios': 'ai',
};

export function isNavigationActive(route: Route, name: NavigationRouteName): boolean {
  return route.name === name || parentRoutes[route.name] === name;
}

export function currentNavigationLabel(route: Route): string {
  return navigationItems.find((item) => isNavigationActive(route, item.name))?.label ?? 'Không tìm thấy';
}
