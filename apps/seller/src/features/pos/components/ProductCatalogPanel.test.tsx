import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { posFixture } from '../../../mocks/pos';
import type { PosProductFixture } from '../pos.types';
import { ProductCatalogPanel } from './ProductCatalogPanel';
import { ProductCard } from './ProductCard';

afterEach(cleanup);

const base = posFixture.products[0]!;
const products: PosProductFixture[] = [
  { ...base, id: 'shirt-blue', name: 'Áo thun xanh', sku: 'SHIRT-BLUE-M', category: 'Áo thun', color: 'BLUE', size: 'M' },
  { ...base, id: 'shirt-red', name: 'Áo thun đỏ', sku: 'SHIRT-RED-L', category: 'Áo thun', color: 'RED', size: 'L' },
  { ...base, id: 'shoe', name: 'Giày chạy bộ', sku: 'SHOE-BLUE-M', category: 'FOOTWEAR', color: 'BLUE', size: 'M' },
];

const props = { products, search: '', onSearchChange: vi.fn(), onAdd: vi.fn(), hasMore: false, loadingMore: false, loadMoreError: null, onLoadMore: vi.fn() };

it('counts real categories and combines category, color and size filters before adding the selected SKU', () => {
  render(<ProductCatalogPanel {...props} />);
  expect(screen.getByRole('option', { name: 'Áo thun (2)' })).toHaveValue('Áo thun');
  expect(screen.getByRole('option', { name: 'Giày dép (1)' })).toHaveValue('FOOTWEAR');
  expect(screen.queryByRole('option', { name: /Túi/ })).not.toBeInTheDocument();
  fireEvent.change(screen.getByLabelText('Danh mục'), { target: { value: 'Áo thun' } });
  expect(screen.getAllByRole('article')).toHaveLength(2);
  expect(screen.queryByRole('heading', { name: 'Giày chạy bộ' })).not.toBeInTheDocument();
  fireEvent.change(screen.getByLabelText('Màu sắc'), { target: { value: 'BLUE' } });
  fireEvent.change(screen.getByLabelText('Kích thước'), { target: { value: 'L' } });
  expect(screen.queryAllByRole('article')).toHaveLength(0);
  expect(screen.getByText('Không có sản phẩm phù hợp với bộ lọc hiện tại.')).toBeInTheDocument();
  fireEvent.change(screen.getByLabelText('Kích thước'), { target: { value: 'M' } });
  fireEvent.click(screen.getByRole('button', { name: 'Thêm SHIRT-BLUE-M vào giỏ' }));
  expect(props.onAdd).toHaveBeenCalledWith(products[0]);
});

it('keeps an active category visible with zero matches after a server search changes the loaded products', () => {
  const { rerender } = render(<ProductCatalogPanel {...props} />);
  fireEvent.change(screen.getByLabelText('Danh mục'), { target: { value: 'Áo thun' } });
  fireEvent.change(screen.getByLabelText('Màu sắc'), { target: { value: 'BLUE' } });
  fireEvent.change(screen.getByLabelText('Kích thước'), { target: { value: 'M' } });
  rerender(<ProductCatalogPanel {...props} products={[{ ...products[2]!, color: 'RED', size: 'L' }]} search="Giày" />);
  expect(screen.getByLabelText('Danh mục')).toHaveValue('Áo thun');
  expect(screen.getByLabelText('Màu sắc')).toHaveValue('BLUE');
  expect(screen.getByLabelText('Kích thước')).toHaveValue('M');
  expect(screen.getByRole('option', { name: 'Áo thun (0)' })).toBeInTheDocument();
  expect(screen.queryAllByRole('article')).toHaveLength(0);
});

it.each([
  ['no stock', { ats: 0, status: 'out' as const }],
  ['no price', { priceValue: null }],
])('keeps the compact card unsellable with %s', (_name, change) => {
  const onAdd = vi.fn();
  render(<ProductCard product={{ ...base, ...change }} onAdd={onAdd} />);
  const button = screen.getByRole('button');
  expect(button).toBeDisabled();
  fireEvent.click(button);
  expect(onAdd).not.toHaveBeenCalled();
});
