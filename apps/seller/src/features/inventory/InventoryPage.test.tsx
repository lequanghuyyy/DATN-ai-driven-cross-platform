import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiRequestError, parseApiError } from '../../core/api-error';
import { InventoryPage } from './InventoryPage';

const { getInventoryBySku, listInventory } = vi.hoisted(() => ({ getInventoryBySku: vi.fn(), listInventory: vi.fn() }));
vi.mock('../../api/inventory', () => ({ getInventoryBySku, listInventory }));

const snapshot = {
  variant_id: '20000000-0000-4000-8000-000000000002',
  product_id: '10000000-0000-4000-8000-000000000001',
  sku: 'SHOE-001-BLK-42',
  color: 'BLACK',
  size: '42',
  on_hand: 10,
  reserved: 8,
  safety_buffer: 1,
  available_to_sell: 42,
  version: 7,
};

function submit(sku = 'SHOE-001-BLK-42') {
  fireEvent.change(screen.getByLabelText('Canonical SKU'), { target: { value: sku } });
  fireEvent.click(screen.getByRole('button', { name: 'Tra cứu tồn' }));
}

function apiRow(overrides: Record<string, unknown> = {}) {
  return {
    variant_id: '20000000-0000-4000-8000-000000000002',
    product_id: '10000000-0000-4000-8000-000000000001',
    sku: 'SHOE-001-BLK-42',
    product_name: 'Running Shoe 001',
    category: 'FOOTWEAR',
    color: 'BLACK',
    size: '42',
    price_minor: 990000,
    currency: 'VND',
    on_hand: 10,
    reserved: 0,
    safety_buffer: 0,
    available_to_sell: 10,
    version: 3,
    ...overrides,
  };
}

// The seeded catalogue holds 34 variants and the fixture 7, so the API path is a genuinely
// different list — not the same rows wearing a different label. Anything that looks for a
// fixture-only SKU proves which source is on screen.
// The second row is deliberately low_stock (4 available) and the third sold out (0), so the
// three status buckets each have exactly one member and a wrong count cannot still be right.
const apiRows = [
  apiRow({ on_hand: 40, available_to_sell: 40 }),
  apiRow({ variant_id: 'v-3', sku: 'SCK-GRIP-OSZ-M-BLK', product_name: 'Performance Grip Socks', category: 'ACCESSORIES', color: 'Đen', size: 'M', price_minor: 220000, on_hand: 6, available_to_sell: 4 }),
  apiRow({ variant_id: 'v-4', sku: 'WLT-ZIP-TAN-01', product_name: 'Minimalist Leather Zip Wallet', category: 'ACCESSORIES', color: 'Nâu', size: 'One Size', price_minor: 420000, on_hand: 0, available_to_sell: 0 }),
];

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  window.history.replaceState({}, '', '/inventory');
});

// The default for the whole block: the API is unreachable, so the page is on the fixture
// baseline and stays there. Every pre-existing assertion below is a fixture-mode assertion,
// and saying so here is why none of them need to change.
const apiOffline = () => listInventory.mockRejectedValue(new Error('Không kết nối được API (HTTP 0).'));

describe('InventoryPage', () => {
  it('falls back to the fixture ledger when the API is unreachable', async () => {
    apiOffline();
    render(<InventoryPage />);

    await waitFor(() => expect(screen.getByRole('heading', { name: 'Canonical inventory ledger' })).toBeInTheDocument());
    expect(screen.getByRole('table')).toHaveTextContent('Pro Lightweight Runner 001');
    // 990.000 ₫ is the seed's price for this SKU; the fixture has no price column at all, so
    // its absence here is how the reader tells the two catalogues apart.
    expect(screen.queryByText('Giá')).toBeNull();
    expect(screen.getByText('Dữ liệu mẫu')).toBeInTheDocument();
  });

  it('shows input guidance without a lookup request', () => {
    render(<InventoryPage />);
    expect(screen.getByRole('heading', { name: 'Nhập SKU để tra cứu' })).toBeInTheDocument();
    expect(getInventoryBySku).not.toHaveBeenCalled();
  });

  it('shows loading while the backend snapshot request is pending', () => {
    getInventoryBySku.mockReturnValue(new Promise(() => undefined));
    render(<InventoryPage />);
    submit();
    expect(screen.getByText('Đang đọc snapshot tồn từ Go API…')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Đang đọc…' })).toBeDisabled();
  });

  it('renders backend-provided stock fields without deriving available_to_sell', async () => {
    getInventoryBySku.mockResolvedValue(snapshot);
    render(<InventoryPage />);
    submit();

    await waitFor(() => expect(screen.getByTestId('inventory-SHOE-001-BLK-42')).toBeInTheDocument());
    expect(screen.getByText('42', { exact: true })).toBeInTheDocument();
    expect(screen.getByText('available_to_sell')).toBeInTheDocument();
    expect(getInventoryBySku).toHaveBeenCalledWith('SHOE-001-BLK-42', expect.any(AbortSignal));
  });

  it('keeps input and renders a not-found empty state', async () => {
    getInventoryBySku.mockRejectedValue(new ApiRequestError(parseApiError({ error: { code: 'SKU_NOT_FOUND', message: 'not found', request_id: 'req-404' } })));
    render(<InventoryPage />);
    submit('MISSING');

    await waitFor(() => expect(screen.getByRole('heading', { name: 'Không tìm thấy SKU' })).toBeInTheDocument());
    expect(screen.getByLabelText('Canonical SKU')).toHaveValue('MISSING');
  });

  it('renders typed API errors and retries the same lookup', async () => {
    getInventoryBySku.mockRejectedValue(new ApiRequestError(parseApiError({ error: { code: 'INVENTORY_UNAVAILABLE', message: 'unavailable', request_id: 'req-503' } })));
    render(<InventoryPage />);
    submit();

    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Kho tạm thời không khả dụng'));
    fireEvent.click(screen.getByRole('button', { name: 'Thử lại' }));
    expect(getInventoryBySku).toHaveBeenCalledTimes(2);
  });

  it('filters the fixture ledger without replacing the API inspector', async () => {
    render(<InventoryPage />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Canonical inventory ledger' })).toBeInTheDocument());

    fireEvent.change(screen.getByLabelText('Tìm kiếm ledger'), { target: { value: 'WLT-ZIP-TAN-01' } });
    await waitFor(() => expect(screen.getByRole('table')).toHaveTextContent('Vintage Leather Zip Wallet'));
    expect(screen.getByRole('table')).not.toHaveTextContent('Pro Lightweight Runner 001');
    expect(screen.getByRole('heading', { name: 'Canonical SKU snapshot inspector' })).toBeInTheDocument();
  });

  it('uses a ledger SKU to request a backend snapshot', async () => {
    getInventoryBySku.mockResolvedValue(snapshot);
    render(<InventoryPage />);
    await waitFor(() => expect(screen.getByRole('table')).toBeInTheDocument());

    const row = within(screen.getByRole('table')).getByText('SHOE-001-BLK-42').closest('tr');
    expect(row).not.toBeNull();
    fireEvent.click(within(row as HTMLTableRowElement).getByRole('button', { name: 'Snapshot API' }));

    await waitFor(() => expect(screen.getByTestId('inventory-SHOE-001-BLK-42')).toBeInTheDocument());
    expect(getInventoryBySku).toHaveBeenCalledWith('SHOE-001-BLK-42', expect.any(AbortSignal));
  });

  it('opens the typed inventory detail route from the ledger', async () => {
    render(<InventoryPage />);
    await waitFor(() => expect(screen.getByRole('table')).toBeInTheDocument());
    const row = within(screen.getByRole('table')).getByText('SHOE-001-BLK-42').closest('tr');
    expect(row).not.toBeNull();
    fireEvent.click(within(row as HTMLTableRowElement).getByRole('button', { name: 'Chi tiết' }));
    expect(window.location.pathname).toBe('/inventory/SHOE-001-BLK-42');
  });

  it('supports explicit empty and fixture error states', async () => {
    apiOffline();
    const { unmount } = render(<InventoryPage mode="empty" />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Chưa có SKU trong ledger' })).toBeInTheDocument());
    unmount();

    render(<InventoryPage mode="error" />);
    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Không thể kết nối API'));
  });
});

// Live-data behaviour. Kept in its own block because the badge, the price column and the
// pagination controls are the parts that must differ between the two sources — and a test
// that cannot tell them apart cannot catch a screen quietly showing fixture as live.
describe('InventoryPage on live API data', () => {
  it('labels the screen as live and renders the API rows, not the fixture ones', async () => {
    listInventory.mockResolvedValue({ items: apiRows, nextCursor: null });
    render(<InventoryPage />);

    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());
    const table = screen.getByRole('table');
    // "Performance Grip Socks" exists only in the seeded API catalogue.
    expect(table).toHaveTextContent('Performance Grip Socks');
    // "Pro Lightweight Runner 001" exists only in the fixture: its absence is the proof that
    // a failed API read did not quietly leave the fixture underneath.
    expect(table).not.toHaveTextContent('Pro Lightweight Runner 001');
  });

  it('renders the price as VND minor units with no divisor', async () => {
    listInventory.mockResolvedValue({ items: [apiRow()], nextCursor: null });
    render(<InventoryPage />);

    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());
    // The ledger renders two responsive layouts, so the price cell appears twice. Asserting on
    // the digits rather than the separators keeps this about magnitude, which is what breaks.
    const cell = within(screen.getByRole('table')).getByText(/990\.000/);
    expect(cell.textContent?.replace(/\D/g, '')).toContain('990000');
  });

  it('asks the API for the first page by keyset cursor', async () => {
    listInventory.mockResolvedValue({ items: apiRows, nextCursor: 'cursor-2' });
    render(<InventoryPage />);

    await waitFor(() => expect(listInventory).toHaveBeenCalledWith({ limit: 50 }, expect.any(AbortSignal)));
    // next_cursor arrives as "cursor-2" and goes back out as the query's cursor.
    fireEvent.click(screen.getByRole('button', { name: 'Tải thêm' }));
    await waitFor(() => expect(listInventory).toHaveBeenCalledWith({ limit: 50, cursor: 'cursor-2' }, expect.any(AbortSignal)));
  });

  it('hides the load-more button on the last page instead of disabling it', async () => {
    listInventory.mockResolvedValue({ items: apiRows, nextCursor: null });
    render(<InventoryPage />);

    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());
    // A button that is present but permanently disabled cannot be told apart from "the next
    // page has not loaded yet"; omitting next_cursor means the walk is over and the control
    // goes away.
    expect(screen.queryByRole('button', { name: 'Tải thêm' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Sau →' })).toBeNull();
    expect(screen.getByText(/next_cursor/)).toBeInTheDocument();
  });

  it('keeps the rows already shown when the next page fails', async () => {
    listInventory.mockResolvedValueOnce({ items: [apiRow()], nextCursor: 'cursor-2' });
    listInventory.mockRejectedValueOnce(new Error('page two failed'));
    render(<InventoryPage />);

    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());
    fireEvent.click(screen.getByRole('button', { name: 'Tải thêm' }));

    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Không tải được trang tiếp theo'));
    // The badge stays green: page one was live and is still live. Flipping it would tell the
    // reader the numbers above it are fixture, which they are not.
    expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument();
    expect(screen.getByRole('table')).toHaveTextContent('Running Shoe 001');
  });

  it('keeps every API row when no location filter is chosen', async () => {
    listInventory.mockResolvedValue({ items: apiRows, nextCursor: null });
    render(<InventoryPage />);

    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());
    // D12. GET /api/v1/inventory has no location column, so an exact match against a
    // warehouse name filtered out all 34 seeded variants and left the fallback showing.
    expect(screen.getByRole('table')).toHaveTextContent('SCK-GRIP-OSZ-M-BLK');
    expect(screen.getByRole('table')).toHaveTextContent('WLT-ZIP-TAN-01');
    expect(screen.getByLabelText('Vị trí')).toHaveValue('all');
  });

  it('counts the quick filters from the visible rows rather than quoting the catalogue', async () => {
    listInventory.mockResolvedValue({ items: apiRows, nextCursor: null });
    render(<InventoryPage />);

    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());
    const quick = screen.getByRole('group', { name: 'Bộ lọc nhanh tồn kho' });
    // "14 sắp hết hàng" beside a 3-row ledger is a number about a catalogue that is not the
    // one on screen; these are counted, so the badge and the rows agree. Three distinct values
    // on purpose — a wrong count cannot still pass.
    const countOf = (label: RegExp) => within(quick).getByRole('button', { name: label }).querySelector('span:last-child')?.textContent;
    expect(countOf(/Tất cả SKU/)).toBe('3');
    expect(countOf(/Sắp hết hàng/)).toBe('1');
    expect(countOf(/Hết hàng/)).toBe('1');
    expect(countOf(/Sync conflict/)).toBe('0');
  });

  it('retries the API and recovers from the fallback', async () => {
    apiOffline();
    render(<InventoryPage />);

    await waitFor(() => expect(screen.getByText('Dữ liệu mẫu')).toBeInTheDocument());
    listInventory.mockResolvedValue({ items: apiRows, nextCursor: null });
    fireEvent.click(screen.getByRole('button', { name: 'Thử lại API' }));

    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());
    expect(screen.getByRole('table')).not.toHaveTextContent('Pro Lightweight Runner 001');
  });
});
