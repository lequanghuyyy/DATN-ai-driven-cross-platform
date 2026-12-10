import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import type { ComponentProps } from 'react';
import { afterEach, expect, it, vi } from 'vitest';
import type { WooCommerceStatus } from '../../../api/woocommerce';
import type { LazadaStatus } from '../../../api/lazada';
import { ChannelsHeader } from './ChannelsHeader';

afterEach(() => { cleanup(); vi.clearAllMocks(); });

const lazada: LazadaStatus = {
  enabled: true, configured: true, country: 'vn', connection: null,
  write_enabled: false, product_write_enabled: false, inventory_write_enabled: false, order_write_enabled: false,
};
const woo: WooCommerceStatus = {
  enabled: true, configured: true, connected: false, connection_status: 'disconnected', channel_status: 'disconnected',
  environment: 'development', currency_compatible: true, auth_mode: 'oauth1a_header', callback_configured: true,
  write_enabled: false, order_import_enabled: false, product_write_enabled: false, order_write_enabled: false,
  capabilities: { store_identity_read: false, products_read: false, orders_read: false, currency_vnd: true },
};
const props: ComponentProps<typeof ChannelsHeader> = {
  onRefresh: vi.fn(), refreshing: false, canManage: true,
  ebayEnabled: true, ebayConnections: 0, ebayConnecting: false, onConnectEbay: vi.fn(),
  woocommerceStatus: woo, woocommerceStatusError: null, woocommerceConnecting: false,
  onConnectWooCommerce: vi.fn(), onOpenWooCommerce: vi.fn(),
  lazadaStatus: lazada, lazadaConnecting: false, onConnectLazada: vi.fn(), onOpenLazada: vi.fn(),
};

it('groups actions by platform and preserves each connection callback', () => {
  render(<ChannelsHeader {...props} />);
  fireEvent.click(within(screen.getByRole('article', { name: 'Kết nối eBay' })).getByRole('button', { name: 'Kết nối eBay Sandbox' }));
  fireEvent.click(within(screen.getByRole('article', { name: 'Kết nối WooCommerce' })).getByRole('button', { name: 'Kết nối WooCommerce' }));
  fireEvent.click(within(screen.getByRole('article', { name: 'Kết nối Lazada' })).getByRole('button', { name: 'Kết nối Lazada VN' }));
  expect(props.onConnectEbay).toHaveBeenCalledOnce();
  expect(props.onConnectWooCommerce).toHaveBeenCalledOnce();
  expect(props.onConnectLazada).toHaveBeenCalledOnce();
  expect(screen.queryByRole('button', { name: 'Thêm kênh bán' })).not.toBeInTheDocument();
});

it('offers management actions for existing channels and preserves Lazada reauthorization', () => {
  render(<ChannelsHeader {...props} woocommerceStatus={{ ...woo, connected: true, connection_status: 'connected', channel_status: 'connected', channel_id: 'woo' }} lazadaStatus={{ ...lazada, connection: { channel_id: 'lazada', seller_id: '123', country: 'vn', status: 'connected' } }} />);
  fireEvent.click(screen.getByRole('button', { name: 'Mở kênh website' }));
  fireEvent.click(screen.getByRole('button', { name: 'Mở Lazada' }));
  fireEvent.click(screen.getByRole('button', { name: 'Cấp quyền lại Lazada' }));
  expect(props.onOpenWooCommerce).toHaveBeenCalledOnce();
  expect(props.onOpenLazada).toHaveBeenCalledOnce();
  expect(props.onConnectLazada).toHaveBeenCalledOnce();
  expect(screen.queryByRole('button', { name: 'WooCommerce đã kết nối' })).not.toBeInTheDocument();
});

it('keeps administrative connection actions unavailable to staff', () => {
  render(<ChannelsHeader {...props} canManage={false} />);
  expect(screen.queryByRole('button', { name: /Kết nối/ })).not.toBeInTheDocument();
  expect(screen.getAllByText('Chỉ quản trị viên có thể kết nối kênh.')).toHaveLength(3);
});

it('shows pending and failed states without enabling an unconfigured connection', () => {
  render(<ChannelsHeader {...props} refreshing woocommerceStatus={null} woocommerceStatusError="Không đọc được kết nối" lazadaStatus={null} ebayEnabled={false} />);
  expect(screen.getByRole('button', { name: 'Đang làm mới…' })).toBeDisabled();
  expect(screen.getByRole('button', { name: 'Kết nối WooCommerce' })).toBeDisabled();
  expect(screen.getByRole('button', { name: 'Kết nối Lazada VN' })).toBeDisabled();
  expect(screen.getByRole('button', { name: 'Kết nối eBay Sandbox' })).toBeDisabled();
  expect(within(screen.getByRole('article', { name: 'Kết nối WooCommerce' })).getByText('Cần kiểm tra')).toBeInTheDocument();
  expect(within(screen.getByRole('article', { name: 'Kết nối Lazada' })).getByText('Đang kiểm tra…')).toBeInTheDocument();
});
