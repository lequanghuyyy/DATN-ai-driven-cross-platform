import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiRequestError } from '../../core/api-error';
import { ProductDetailPage } from './ProductDetailPage';

const { getProductFromApi, transitionProductMock, updateVariantMock, importProductsMock } = vi.hoisted(() => ({
  getProductFromApi: vi.fn(),
  transitionProductMock: vi.fn(),
  updateVariantMock: vi.fn(),
  importProductsMock: vi.fn(),
}));
vi.mock('../../api/products', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../api/products')>()),
  getProduct: getProductFromApi,
  transitionProduct: transitionProductMock,
  updateVariant: updateVariantMock,
  importProducts: importProductsMock,
}));

const API_ID = '10000000-0000-4000-8000-000000000001';
const FIXTURE_ID = 'product-runner-001';

beforeEach(() => {
  getProductFromApi.mockReset();
  transitionProductMock.mockReset();
  updateVariantMock.mockReset();
  importProductsMock.mockReset();
  // The default for the whole file: the API is unreachable, so the page falls back to the
  // prototype catalogue. Every live case says so explicitly.
  getProductFromApi.mockRejectedValue(new Error('Không kết nối được API (HTTP 0).'));
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  window.history.replaceState({}, '', `/products/${FIXTURE_ID}`);
});

// ---------------------------------------------------------------------------
// The two sources on this screen are told apart by WHAT THEY RENDER, never by a badge.
//
// The prototype dossier owns the "Tóm tắt sản phẩm" grid, the "Bảng biến thể" matrix, the
// "Liên kết kênh bán" preview and the tab strip. The live view owns the "Tổng tồn kho của
// sản phẩm" totals, the "Các biến thể" table, the "Ánh xạ kênh bán" card, the "Vòng đời sản
// phẩm" control, the "Sửa biến thể …" editors and the "Nhập danh mục bằng CSV" panel.
//
// That split is the whole point of the screen: the prototype row has no writers behind it,
// and the live row does. A test that cannot tell them apart cannot catch a screen writing to
// a product the operator was never shown.
// ---------------------------------------------------------------------------

async function renderFixture(mode: 'default' | 'empty' | 'error' = 'default') {
  render(<ProductDetailPage id={FIXTURE_ID} mode={mode} />);
  if (mode === 'default') {
    // Waits for the VARIANT TABLE, not just the heading. The header renders before the table,
    // so a heading-only wait let the assertions below run against a page that had not drawn
    // its rows yet — fine on an idle machine, a failure under load.
    await waitFor(() => expect(screen.getByRole('table', { name: 'Biến thể và SKU của Pro Lightweight Runner 001' })).toBeInTheDocument());
  }
}

const apiDetail = (overrides: Record<string, unknown> = {}) => ({
  id: API_ID,
  name: 'Running Shoe 001',
  category: 'FOOTWEAR',
  brand: 'Vantage',
  description: 'Giày chạy bộ nhẹ.',
  master_sku: 'MSKU-RUN-4819',
  currency: 'VND',
  status: 'active',
  variant_count: 2,
  on_hand: 18,
  reserved: 3,
  safety_buffer: 2,
  available_to_sell: 13,
  variants: [
    { id: 'v-1', sku: 'SHOE-001-BLK-41', color: 'BLACK', color_description: 'Đen nhám', size: '41', price_minor: 990000, barcode: null, is_active: true, on_hand: 10, reserved: 2, safety_buffer: 1, available_to_sell: 7 },
    { id: 'v-2', sku: 'SHOE-001-WHT-42', color: 'WHITE', color_description: 'Trắng phấn', size: '42', price_minor: 990000, barcode: '8930001', is_active: false, on_hand: 8, reserved: 1, safety_buffer: 1, available_to_sell: 6 },
  ],
  ...overrides,
});

const apiResolves = (detail: unknown = apiDetail()) => getProductFromApi.mockResolvedValue(detail);

async function renderLive(detail: unknown = apiDetail()) {
  apiResolves(detail);
  render(<ProductDetailPage id={API_ID} mode="default" />);
  await waitFor(() => expect(screen.getByRole('region', { name: 'Tổng tồn kho của sản phẩm' })).toBeInTheDocument(), { timeout: 5000 });
}

/** Reads one metric card's own figure, so a neighbouring card's digits cannot satisfy it. */
const metricValue = (region: HTMLElement, label: string) =>
  within(region).getByText(label).closest('div.min-h-32')?.querySelector('strong')?.textContent;

describe('ProductDetailPage · prototype dossier', () => {
  it('renders the variant ledger and the precomputed inventory fields', async () => {
    await renderFixture();

    const summary = screen.getByRole('region', { name: 'Tóm tắt sản phẩm' });
    expect(summary).toHaveTextContent('MSKU-RUN-4819');
    // 280 − 25 − 10 = 245. The card shows the sellable figure and the three it came from.
    expect(summary).toHaveTextContent('245');
    expect(summary).toHaveTextContent('280');
    expect(summary).toHaveTextContent('25');
    expect(summary).toHaveTextContent('10');

    const table = screen.getByRole('table', { name: 'Biến thể và SKU của Pro Lightweight Runner 001' });
    const row = within(table).getByText('SHOE-001-BLK-42').closest('tr');
    expect(row).not.toBeNull();
    const cells = (row as HTMLTableRowElement).cells;
    expect(cells[3]?.textContent).toContain('SHOE-001-BLK-42');
    expect(cells[4]?.textContent).toBe('893521400142');
    // Intl separates the amount from the currency with a narrow no-break space, so the
    // separator is matched as whitespace rather than pasted in as a literal.
    expect(cells[5]?.textContent).toMatch(/^2\.350\.000\s*₫$/);
    // The three stock numbers and the sellable one, in the columns that carry them.
    expect(cells[6]?.textContent).toMatch(/^15.*Tồn.*10.*Giữ.*2.*Đệm$/);
    expect(cells[7]?.textContent).toMatch(/^3/);
  });

  it('copies a canonical SKU with accessible feedback', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });
    await renderFixture();

    const table = screen.getByRole('table', { name: 'Biến thể và SKU của Pro Lightweight Runner 001' });
    fireEvent.click(within(table).getByRole('button', { name: 'Sao chép SHOE-001-BLK-42' }));
    await waitFor(() => expect(writeText).toHaveBeenCalledWith('SHOE-001-BLK-42'));
    expect(screen.getByText('Đã sao chép SHOE-001-BLK-42')).toBeInTheDocument();
  });

  it('opens the real inventory lookup with the selected SKU', async () => {
    await renderFixture();

    const table = screen.getByRole('table', { name: 'Biến thể và SKU của Pro Lightweight Runner 001' });
    const row = within(table).getByText('SHOE-001-BLK-42').closest('tr');
    fireEvent.click(within(row as HTMLTableRowElement).getByRole('button', { name: 'Tra cứu tồn' }));
    expect(window.location.pathname).toBe('/inventory');
    expect(window.location.search).toBe('?sku=SHOE-001-BLK-42');
  });

  it('switches between overview and channel mapping panels', async () => {
    await renderFixture();

    fireEvent.click(screen.getByRole('tab', { name: 'Tổng quan' }));
    expect(screen.getByRole('heading', { name: 'Lưu ý' })).toBeInTheDocument();
    expect(screen.getByRole('region', { name: 'Tóm tắt sản phẩm' })).toBeInTheDocument();
    // The variant matrix belongs to the variants panel, not to the overview.
    expect(screen.queryByRole('table')).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole('tab', { name: 'Liên kết kênh bán' }));
    expect(screen.getByRole('region', { name: 'Liên kết kênh bán' })).toBeInTheDocument();
    expect(screen.getByText('SHOPEE-LR-B42')).toBeInTheDocument();
  });

  it('offers no writers over a prototype row', async () => {
    await renderFixture();

    // The prototype catalogue has no write route behind it. A lifecycle button, a variant
    // editor or an import panel over it would each offer an action against a product the
    // core has never heard of.
    expect(screen.queryByRole('region', { name: 'Vòng đời sản phẩm' })).toBeNull();
    expect(screen.queryAllByLabelText(/^Sửa biến thể/)).toHaveLength(0);
    expect(screen.queryByRole('region', { name: 'Nhập danh mục bằng CSV' })).toBeNull();
    // And none of the live view's own landmarks is on screen either.
    expect(screen.queryByRole('region', { name: 'Tổng tồn kho của sản phẩm' })).toBeNull();
    expect(screen.queryByRole('heading', { name: 'Các biến thể' })).toBeNull();
  });

  it('keeps explicit missing and error states', async () => {
    const { unmount } = render(<ProductDetailPage id="missing" mode="empty" />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Không tìm thấy sản phẩm' })).toBeInTheDocument());
    unmount();

    render(<ProductDetailPage id={FIXTURE_ID} mode="error" />);
    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Không thể tải dữ liệu'));
  });
});

// ---------------------------------------------------------------------------
// Live API mode.
// ---------------------------------------------------------------------------

describe('ProductDetailPage · live API', () => {
  it('renders the product totals the server summed', async () => {
    await renderLive();

    const totals = screen.getByRole('region', { name: 'Tổng tồn kho của sản phẩm' });
    // Each card's own figure, read from its own element: a substring match over the whole
    // section would let one card's digits satisfy another card's label.
    expect(metricValue(totals, 'Tồn kho')).toBe('18');
    expect(metricValue(totals, 'Đang giữ')).toBe('3');
    expect(metricValue(totals, 'Tồn đệm an toàn')).toBe('2');
    expect(metricValue(totals, 'Có thể bán')).toBe('13');
    // The card says which formula produced the sellable figure.
    expect(totals).toHaveTextContent(/Tồn kho . đang giữ . tồn đệm/);
  });

  it('shows every canonical variant with the four numbers taken as given', async () => {
    await renderLive();

    const table = screen.getByRole('table', { name: 'Danh sách biến thể' });
    expect(table).toHaveTextContent('SHOE-001-BLK-41');
    expect(table).toHaveTextContent('SHOE-001-WHT-42');
    expect(table).toHaveTextContent('990.000 ₫');
    // The inactive variant is labelled rather than hidden: it is still stock the core holds.
    expect(table).toHaveTextContent('ngừng bán');
    expect(table).toHaveTextContent('8930001');
    // The stored category is shown under its Vietnamese name, never as the raw enum.
    expect(screen.getByText('Giày dép')).toBeInTheDocument();
    expect(screen.queryByText('FOOTWEAR')).toBeNull();
  });

  it('does not invent a channel mapping the API does not return', async () => {
    await renderLive();

    expect(screen.getByRole('heading', { name: 'Ánh xạ kênh bán' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Mở màn Kênh bán' })).toBeInTheDocument();
    // The prototype's channel bindings and sellable-rate are absent, not filled in.
    expect(screen.queryByRole('region', { name: 'Liên kết kênh bán' })).toBeNull();
    expect(screen.queryByText(/sellable/i)).toBeNull();
  });

  it('says a master SKU is missing rather than substituting the name', async () => {
    await renderLive(apiDetail({ master_sku: null }));

    expect(screen.getByText('Chưa có SKU gốc')).toBeInTheDocument();
    expect(screen.queryByText('MSKU-RUN-4819')).toBeNull();
  });

  it('shows an unknown id as missing and does not fall back to another product', async () => {
    getProductFromApi.mockRejectedValue(new ApiRequestError(
      { code: 'PRODUCT_NOT_FOUND', message: 'Product was not found', request_id: 'req-404' },
      404,
    ));
    render(<ProductDetailPage id="30000000-0000-4000-8000-0000000000ff" mode="default" />);
    // A 404 is an answer. Substituting the prototype dossier for it would put a different
    // product on screen under the id that was asked for.
    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Không tìm thấy sản phẩm'));
    expect(screen.queryByRole('table')).toBeNull();
  });

  it('falls back to the prototype dossier when the API is unreachable', async () => {
    render(<ProductDetailPage id={FIXTURE_ID} mode="default" />);
    // `source` starts as 'fixture', so waiting for a landmark that only the prototype owns is
    // what proves the fallback has actually answered.
    await waitFor(() => expect(screen.getByRole('table', { name: 'Biến thể và SKU của Pro Lightweight Runner 001' })).toBeInTheDocument());
    expect(screen.getByRole('heading', { level: 1, name: 'Pro Lightweight Runner 001' })).toBeInTheDocument();
    // None of the live view's own landmarks is on screen.
    expect(screen.queryByRole('region', { name: 'Tổng tồn kho của sản phẩm' })).toBeNull();
    expect(screen.queryByRole('region', { name: 'Vòng đời sản phẩm' })).toBeNull();
  });
});

// The lifecycle route is the only writer of products.is_active, which is what makes a product
// unreservable. These cases pin the edges it offers and the ones it must not.
describe('ProductDetailPage · lifecycle', () => {
  it('offers only the moves the API accepts from active', async () => {
    await renderLive(apiDetail({ status: 'active' }));

    const panel = screen.getByRole('region', { name: 'Vòng đời sản phẩm' });
    expect(panel).toHaveTextContent('Chuyển sang Hết hàng');
    expect(panel).toHaveTextContent('Chuyển sang Lưu trữ');
    // draft -> active is not reachable from active, and there is no button that would 409.
    expect(panel).not.toHaveTextContent('Chuyển sang Đang bán');
  });

  it('draws no move at all from the terminal state', async () => {
    await renderLive(apiDetail({ status: 'archived' }));

    const panel = screen.getByRole('region', { name: 'Vòng đời sản phẩm' });
    expect(panel).toHaveTextContent('Đây là trạng thái cuối');
    expect(screen.queryByRole('button', { name: /^Chuyển sang/ })).toBeNull();
  });

  it('re-reads the product after a move instead of patching the card locally', async () => {
    transitionProductMock.mockResolvedValue(apiDetail({ status: 'out_of_stock' }));
    await renderLive(apiDetail({ status: 'active' }));

    fireEvent.click(screen.getByRole('button', { name: 'Chuyển sang Hết hàng' }));
    await waitFor(() => expect(transitionProductMock).toHaveBeenCalledWith(API_ID, 'out_of_stock', `product-ui-${API_ID}-active-to-out_of_stock`));
    // The card must re-read rather than optimistically flip: a local patch would show a state
    // the core has not confirmed, which is the one thing this screen cannot do.
    await waitFor(() => expect(getProductFromApi).toHaveBeenCalledTimes(2));
  });

  it('surfaces the reason instead of pretending the product changed', async () => {
    transitionProductMock.mockRejectedValue(new ApiRequestError(
      { code: 'IDEMPOTENCY_CONFLICT', message: 'Key already used for a different request', request_id: 'r-1' }, 409,
    ));
    await renderLive(apiDetail({ status: 'active' }));

    fireEvent.click(screen.getByRole('button', { name: 'Chuyển sang Hết hàng' }));
    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Key already used'));
    expect(getProductFromApi).toHaveBeenCalledTimes(1);
  });

  it('asks for a reason before a SKU rename and never sends one without it', async () => {
    updateVariantMock.mockResolvedValue(apiDetail().variants[0]);
    await renderLive(apiDetail({ status: 'active' }));

    const editor = within(screen.getByRole('region', { name: 'Sửa biến thể SHOE-001-BLK-41' }));
    const save = editor.getByRole('button', { name: 'Lưu thuộc tính' });
    await expect(save).toBeDisabled();

    fireEvent.change(editor.getByLabelText('SKU'), { target: { value: 'SHOE-001-BLK-49' } });
    // The reason field only appears once a rename is in progress, and the button stays off
    // until it carries text. A renamed SKU is the code a human reads at the till.
    await waitFor(() => expect(editor.queryByLabelText('Lý do đổi SKU')).not.toBeNull());
    await expect(save).toBeDisabled();
    fireEvent.change(editor.getByLabelText('Lý do đổi SKU'), { target: { value: 'mã cũ không quét được' } });
    await expect(save).toBeEnabled();
    fireEvent.click(save);
    await waitFor(() => expect(updateVariantMock).toHaveBeenCalledWith(
      API_ID,
      'v-1',
      expect.objectContaining({ sku: 'SHOE-001-BLK-49', reason: 'mã cũ không quét được' }),
      expect.any(String),
    ));
    // The card re-reads rather than patching the row locally.
    await waitFor(() => expect(getProductFromApi).toHaveBeenCalledTimes(2));
  });

  it('says so when the API refuses to hide a variant that has been sold', async () => {
    updateVariantMock.mockRejectedValue(new ApiRequestError(
      { code: 'VARIANT_HAS_SALES', message: 'This variant has been sold; its SKU stays on past orders', request_id: 'r-2' }, 409,
    ));
    await renderLive(apiDetail({ status: 'active' }));

    // One editor per variant, so the wait is on the collection rather than a single match: a
    // strict-mode throw inside waitFor retries until the test times out instead of failing
    // with a message that says what is wrong.
    await waitFor(() => expect(screen.getAllByRole('region', { name: /^Sửa biến thể/ }).length).toBeGreaterThan(0));
    const editor = screen.getAllByRole('region', { name: /^Sửa biến thể/ })[0]!;
    fireEvent.click(within(editor).getByRole('button', { name: 'Ẩn khỏi danh mục' }));
    // The refusal is shown as written. A silently ignored toggle teaches the operator the
    // button is broken; this one tells them the variant is on past orders.
    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('stays on past orders'));
  });
});

describe('ProductDetailPage · CSV import', () => {
  const file = 'master_sku,variant_sku,name,category,brand,color,size,currency\nIMP-A,IMP-A-41,One,FOOTWEAR,N,BLACK,41,VND\n';

  it('runs a dry run before it will let anything be committed', async () => {
    importProductsMock.mockResolvedValue({ batch_id: 'b-1', dry_run: true, created: 1, attached: 0, unchanged: 0, rejected: 0, problems: [], imported_at: '2026-10-13T00:00:00Z' });
    await renderLive(apiDetail({ status: 'active' }));

    const panel = within(screen.getByRole('region', { name: 'Nhập danh mục bằng CSV' }));
    const commit = panel.getByRole('button', { name: 'Ghi vào danh mục' });
    // Committing before reading the dry run would put a catalogue on screen that nobody has
    // looked at, so the button does not exist in a clickable state until one has come back.
    await expect(commit).toBeDisabled();

    fireEvent.change(panel.getByLabelText('Nội dung CSV'), { target: { value: file } });
    fireEvent.click(panel.getByRole('button', { name: 'Kiểm tra (không ghi)' }));
    await waitFor(() => expect(importProductsMock).toHaveBeenCalledWith(file, true, expect.any(AbortSignal)));
    await waitFor(() => expect(commit).toBeEnabled());
  });

  it('invalidates the dry run when the CSV is edited, forcing a re-check', async () => {
    importProductsMock.mockResolvedValue({ batch_id: 'b-3', dry_run: true, created: 1, attached: 0, unchanged: 0, rejected: 0, problems: [], imported_at: '2026-10-13T00:00:00Z' });
    await renderLive(apiDetail({ status: 'active' }));

    const panel = within(screen.getByRole('region', { name: 'Nhập danh mục bằng CSV' }));
    const commit = panel.getByRole('button', { name: 'Ghi vào danh mục' });
    fireEvent.change(panel.getByLabelText('Nội dung CSV'), { target: { value: file } });
    fireEvent.click(panel.getByRole('button', { name: 'Kiểm tra (không ghi)' }));
    await waitFor(() => expect(commit).toBeEnabled());

    // Editing the text makes the preview describe a file that no longer exists in the box. The
    // commit must go back to disabled until the NEW text has been checked.
    fireEvent.change(panel.getByLabelText('Nội dung CSV'), { target: { value: `${file}IMP-D,IMP-D-42,Two,FOOTWEAR,N,BLACK,42,VND\n` } });
    await expect(commit).toBeDisabled();
    await expect(panel.queryByText(/Kiểm tra xong/)).toBeNull();
    // Committing now would send text nobody dry-ran, so the API mock must not have been asked.
    expect(importProductsMock).toHaveBeenCalledTimes(1);
  });

  it('ignores a dry-run response that arrives after the CSV changed', async () => {
    let resolveDryRun!: (value: {
      batch_id: string; dry_run: boolean; created: number; attached: number; unchanged: number;
      rejected: number; problems: never[]; imported_at: string;
    }) => void;
    let signal: AbortSignal | undefined;
    importProductsMock.mockImplementationOnce((_csv: string, _dryRun: boolean, requestSignal?: AbortSignal) => {
      signal = requestSignal;
      return new Promise((resolve) => { resolveDryRun = resolve; });
    });
    await renderLive(apiDetail({ status: 'active' }));

    const panel = within(screen.getByRole('region', { name: 'Nhập danh mục bằng CSV' }));
    const nextFile = `${file}IMP-D,IMP-D-42,Two,FOOTWEAR,N,BLACK,42,VND\n`;
    fireEvent.change(panel.getByLabelText('Nội dung CSV'), { target: { value: file } });
    fireEvent.click(panel.getByRole('button', { name: 'Kiểm tra (không ghi)' }));
    await waitFor(() => expect(importProductsMock).toHaveBeenCalledTimes(1));

    fireEvent.change(panel.getByLabelText('Nội dung CSV'), { target: { value: nextFile } });
    expect(signal?.aborted).toBe(true);
    await act(async () => {
      resolveDryRun({ batch_id: 'stale-a', dry_run: true, created: 1, attached: 0, unchanged: 0, rejected: 0, problems: [], imported_at: '2026-10-13T00:00:00Z' });
      await Promise.resolve();
    });

    expect(panel.queryByText(/Kiểm tra xong/)).toBeNull();
    expect(panel.getByRole('button', { name: 'Ghi vào danh mục' })).toBeDisabled();
    expect(importProductsMock).toHaveBeenCalledTimes(1);
  });

  it('names the offending line and keeps the commit disabled', async () => {
    importProductsMock.mockResolvedValue({
      batch_id: 'b-2', dry_run: true, created: 0, attached: 0, unchanged: 1, rejected: 1,
      problems: [{ row_number: 3, sku: 'IMP-B', field: 'variant_sku', message: 'must match ^[A-Z0-9][A-Z0-9._-]{0,63}$' }],
      imported_at: '2026-10-13T00:00:00Z',
    });
    await renderLive(apiDetail({ status: 'active' }));

    const panel = within(screen.getByRole('region', { name: 'Nhập danh mục bằng CSV' }));
    fireEvent.change(panel.getByLabelText('Nội dung CSV'), { target: { value: file } });
    fireEvent.click(panel.getByRole('button', { name: 'Kiểm tra (không ghi)' }));
    await waitFor(() => expect(screen.getByText(/Dòng 3 \(IMP-B\)/)).toBeInTheDocument());
    // Line 1 is the header, so "dòng 3" is the row a human counts to find.
    expect(screen.getByText(/Dòng 3 \(IMP-B\)/)).toHaveTextContent('must match');
    await expect(panel.getByRole('button', { name: 'Ghi vào danh mục' })).toBeDisabled();
  });

  it('says the file is all-or-nothing before anyone clicks', async () => {
    await renderLive(apiDetail({ status: 'active' }));

    const panel = screen.getByRole('region', { name: 'Nhập danh mục bằng CSV' });
    expect(panel).toHaveTextContent('cả tệp không được ghi');
    // The draft rule is on screen because it is the part an operator is most likely to be
    // surprised by: an import that produced sellable products.
    expect(panel).toHaveTextContent('Bản nháp');
  });
});
