import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import type { ProductApiDetail } from '../product.detail.api';
import { ProductMediaManager } from './ProductMediaManager';

const list = vi.hoisted(() => vi.fn());
vi.mock('../../../api/products', () => ({
  listProductMedia: list,
  getProductMediaContent: async () => new Blob(),
}));
vi.mock('./CatalogImagePicker', () => ({ CatalogImagePicker: () => null }));
afterEach(cleanup);

function show(legacy = false) {
  list.mockResolvedValue({ media: [{ id: 'w', color_code: 'WHITE' }, ...(legacy ? [{ id: 'old' }] : [])] });
  const product = { id: 'p', variants: [{ id: '1', color: 'WHITE' }, { id: '2', color: 'BLACK' }] } as ProductApiDetail;
  render(<ProductMediaManager product={product} canWrite onUpdated={vi.fn()} />);
}

it('opens the first color directly and switches to an empty color', async () => {
  show();
  await screen.findByRole('list', { name: 'Thứ tự ảnh' });
  const select = screen.getByRole('combobox');
  expect(select).toHaveValue('color:WHITE');
  expect(screen.getAllByRole('option')).toHaveLength(2);
  fireEvent.change(select, { target: { value: 'color:BLACK' } });
  expect(screen.getByText(/Chưa có ảnh cho/)).toBeInTheDocument();
});

it('keeps old unassigned images accessible without offering uploads there', async () => {
  show(true);
  await screen.findByRole('option', { name: 'Ảnh cũ chưa phân màu' });
  fireEvent.change(screen.getByRole('combobox'), { target: { value: '' } });
  expect(screen.getByRole('list', { name: 'Thứ tự ảnh' })).toBeInTheDocument();
  expect(screen.queryByLabelText('Chọn ảnh sản phẩm')).toBeNull();
});
