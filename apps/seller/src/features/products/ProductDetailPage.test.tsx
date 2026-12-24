import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { ProductDetailPage } from './ProductDetailPage';

vi.mock('../../api/products', async (importOriginal) => ({
  ...await importOriginal<typeof import('../../api/products')>(),
  listProductPublications: vi.fn().mockResolvedValue({ channels: [] }),
  getProduct: vi.fn().mockResolvedValue({ id: 'product', product_version: 1, name: 'Product', status: 'active', currency: 'VND', variants: [] }),
}));
vi.mock('../shared/useSystemSnapshot', () => ({ useSystemSnapshot: () => ({ snapshot: { system: { catalog_write_available: true } } }) }));
vi.mock('../realtime/RealtimeProvider', () => ({ useRealtimeRefresh: () => {} }));
vi.mock('./components/ProductApiDetailView', () => ({ ProductApiDetailView: () => <input aria-label="Product draft" defaultValue="" /> }));
vi.mock('./components/ProductCatalogEditor', () => ({ ProductCatalogEditor: () => null }));
vi.mock('./components/ProductPriceEditor', () => ({ ProductPriceEditor: () => null }));
vi.mock('./components/ProductMediaManager', () => ({ ProductMediaManager: () => null }));
vi.mock('./components/ProductPublicationPanel', () => ({ ProductPublicationPanel: () => null }));
vi.mock('./components/WooCommerceProductPanel', () => ({ WooCommerceProductPanel: () => null }));
vi.mock('./components/LazadaProductDetailPanel', () => ({ LazadaProductDetailPanel: () => null }));
vi.mock('./components/EbayProductPanel', () => ({ EbayProductPanel: () => null }));
vi.mock('./components/ChannelPriceManager', () => ({ ChannelPriceManager: () => <input aria-label="Channel price draft" defaultValue="" /> }));
vi.mock('./components/TikiProductPanel', () => ({ TikiProductPanel: () => <input aria-label="Tiki draft" defaultValue="" /> }));
vi.mock('../inventory/components/ProductAllocationPanel', () => ({ ProductAllocationPanel: () => <input aria-label="Allocation draft" defaultValue="" /> }));

afterEach(() => { cleanup(); window.history.replaceState({}, '', '/'); });

async function toggleDisclosure(title: string, open: boolean) {
  const summary = screen.getByText(title, { selector: 'summary > span' }).closest('summary')!;
  const disclosure = summary.closest('details')!;
  fireEvent.click(summary);
  await waitFor(() => expect(disclosure.open).toBe(open));
  return disclosure;
}

it.each(['Tiki', 'Lazada', 'Shopify', 'WooCommerce', 'eBay'])('opens only the linked %s section on the presence tab', async (channel) => {
  window.history.replaceState({}, '', `/products/product?tab=operations&channel=${channel.toLowerCase()}`);
  render(<ProductDetailPage id="product" mode="default" />);
  await screen.findByRole('tab', { name: 'Hiện diện trên kênh', selected: true });
  expect(screen.getByRole('tab', { name: 'Kênh bán & quản lý', selected: true })).toBeVisible();
  const target = screen.getByText(channel, { selector: 'summary > span' }).closest('summary')!;
  expect(target).toHaveFocus();
  expect(document.querySelectorAll('details[open]')).toHaveLength(1);
  expect(target.closest('details')).toHaveAttribute('open');
  expect(screen.queryByLabelText('Channel price draft')).toBeNull();
  await toggleDisclosure(channel, false);
  fireEvent.click(screen.getByRole('tab', { name: 'Giá' }));
  fireEvent.click(screen.getByRole('tab', { name: 'Hiện diện trên kênh' }));
  expect(target.closest('details')).not.toHaveAttribute('open');
});

it('keeps inventory links on the allocation tab', async () => {
  window.history.replaceState({}, '', '/products/product?tab=operations&allocation=1');
  render(<ProductDetailPage id="product" mode="default" />);
  expect(await screen.findByLabelText('Allocation draft')).toBeVisible();
  expect(screen.getByRole('tab', { name: 'Phân bổ tồn', selected: true })).toBeVisible();
});

it('retains product, Tiki, price and allocation drafts across tabs and disclosures', async () => {
  window.history.replaceState({}, '', '/products/product');
  render(<ProductDetailPage id="product" mode="default" canManageCatalog />);
  const product = await screen.findByLabelText('Product draft');
  fireEvent.change(product, { target: { value: 'Edited product' } });
  expect(screen.queryByLabelText('Channel price draft')).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole('tab', { name: 'Kênh bán & quản lý' }));
  const price = await screen.findByLabelText('Channel price draft');
  fireEvent.change(price, { target: { value: '790000' } });
  fireEvent.click(screen.getByRole('tab', { name: 'Hiện diện trên kênh' }));
  await toggleDisclosure('Tiki', true);
  const tiki = await screen.findByLabelText('Tiki draft');
  fireEvent.change(tiki, { target: { value: 'Category draft' } });
  expect(screen.getAllByRole('heading', { name: 'Đăng và đồng bộ' })).toHaveLength(1);
  fireEvent.click(screen.getByRole('tab', { name: 'Lịch sử' }));
  await screen.findByText('Chưa có kênh bán để xem lịch sử.');
  expect(tiki).not.toBeVisible();
  fireEvent.click(screen.getByRole('tab', { name: 'Hiện diện trên kênh' }));
  await toggleDisclosure('Tiki', false);
  await toggleDisclosure('Tiki', true);
  expect(screen.getByLabelText('Tiki draft')).toBe(tiki);
  expect(tiki).toHaveValue('Category draft');
  fireEvent.click(screen.getByRole('tab', { name: 'Phân bổ tồn' }));
  const allocation = await screen.findByLabelText('Allocation draft');
  fireEvent.change(allocation, { target: { value: '4' } });
  fireEvent.click(screen.getByRole('tab', { name: 'Thông tin sản phẩm' }));
  expect(screen.getByLabelText('Product draft')).toBe(product);
  expect(product).toHaveValue('Edited product');
  expect(allocation).not.toBeVisible();
  fireEvent.click(screen.getByRole('button', { name: 'Điều chỉnh tồn theo kênh' }));
  expect(screen.getByLabelText('Channel price draft')).toBe(price);
  expect(price).toHaveValue('790000');
  expect(screen.getByLabelText('Allocation draft')).toBe(allocation);
  expect(allocation).toHaveValue('4');
  fireEvent.click(screen.getByRole('tab', { name: 'Giá' }));
  expect(allocation).not.toBeVisible();
  fireEvent.click(screen.getByRole('tab', { name: 'Thông tin sản phẩm' }));
  fireEvent.click(screen.getByRole('button', { name: 'Điều chỉnh tồn theo kênh' }));
  await waitFor(() => expect(allocation).toBeVisible());
});
