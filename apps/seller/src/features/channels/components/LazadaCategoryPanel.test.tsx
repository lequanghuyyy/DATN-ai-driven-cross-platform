import { useState } from 'react';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { LazadaCategoryPanel } from './LazadaCategoryPanel';

const api = vi.hoisted(() => ({ categories: vi.fn(), attributes: vi.fn(), suggestions: vi.fn() }));
vi.mock('../../../api/lazada', () => ({
  getLazadaCategories: api.categories,
  getLazadaCategoryAttributes: api.attributes,
  getLazadaCategorySuggestions: api.suggestions,
}));

afterEach(() => { cleanup(); vi.clearAllMocks(); });

describe('LazadaCategoryPanel', () => {
  it('shows relevant live leaf categories first and keeps the entire live tree searchable', async () => {
    api.categories.mockResolvedValue({ data: [
      { category_id: 10, name: 'Thời trang nữ', leaf: false, children: [{ category_id: 11, name: 'Áo thun nữ', leaf: true }] },
      { category_id: 20, name: 'Điện tử', leaf: false, children: [{ category_id: 21, name: 'Điện thoại', leaf: true }] },
    ] });
    api.attributes.mockResolvedValue({ data: [{ name: 'material', label: 'Chất liệu trang phục', attribute_type: 'normal', input_type: 'singleselect', is_mandatory: 1 }] });
    api.suggestions.mockResolvedValue({ data: { categorySuggestions: [] } });
    const onSelect = vi.fn();
    function Subject() {
      const [selectedCategoryId, setSelectedCategoryId] = useState('');
      return <LazadaCategoryPanel channelId="channel-1" productId="product-1" productName="Áo thun nữ" coreCategory="Thời trang nữ" selectedCategoryId={selectedCategoryId} onSelect={(id, path, attributes) => { setSelectedCategoryId(id); onSelect(id, path, attributes); }} />;
    }
    render(<Subject />);

    expect(await screen.findByRole('button', { name: 'Thời trang nữ › Áo thun nữ' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Điện tử › Điện thoại' })).not.toBeInTheDocument();
    fireEvent.change(screen.getByRole('textbox', { name: 'Tìm ngành hàng Lazada' }), { target: { value: 'Điện thoại' } });
    fireEvent.click(await screen.findByRole('button', { name: 'Điện tử › Điện thoại' }));
    expect(await screen.findByText('Chất liệu trang phục')).toBeInTheDocument();
    expect(onSelect).toHaveBeenCalledWith('21', 'Điện tử › Điện thoại', expect.any(Array));
  });
});
