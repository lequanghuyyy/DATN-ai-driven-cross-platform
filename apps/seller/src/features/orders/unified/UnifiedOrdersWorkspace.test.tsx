import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { UnifiedOrdersWorkspace } from './UnifiedOrdersWorkspace';
import {
  assertPage,
  onboardingHref,
  originalAmount,
  readUnifiedQuery,
  unifiedHref,
} from './unified-orders.logic';
import { testQuery, unifiedTestPort } from './unified-orders.test-fixtures';
import type { UnifiedOrderDetail } from './unified-orders.types';
import { OrdersPage } from '../OrdersPage';
import { OrderDetailPage } from '../OrderDetailPage';
import { ReportsPage } from '../../reports/ReportsPage';

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  history.replaceState(null, '', '/orders');
});
function ready(kind: 'orders' | 'reports' = 'orders', id?: string) {
  const fixture = unifiedTestPort();
  history.replaceState(null, '', unifiedHref(testQuery, kind, id));
  const view = render(<UnifiedOrdersWorkspace port={fixture.port} kind={kind} id={id} />);
  return { ...fixture, ...view };
}
async function loaded() {
  return screen.findByRole('region', { name: 'Tổng trong phạm vi' });
}
describe('AI03-20 independent unified order UI', () => {
  it.each(['orders', 'reports', 'detail'] as const)(
    'production %s reports a disabled real bootstrap without fake data or automatic writes',
    async (kind) => {
      const fetch = vi
        .spyOn(globalThis, 'fetch')
        .mockImplementation(async () => new Response('', { status: 404 }));
      history.replaceState(null, '', '/orders?view=unified&shop=unverified');
      render(
        kind === 'orders' ? (
          <OrdersPage mode="default" />
        ) : kind === 'reports' ? (
          <ReportsPage mode="default" />
        ) : (
          <OrderDetailPage id="logical-merged" mode="default" />
        ),
      );
      expect(await screen.findByRole('alert')).toHaveTextContent('đang tắt');
      expect(screen.getByRole('button', { name: 'Áp dụng bộ lọc' })).toBeDisabled();
      expect(fetch.mock.calls.every((call) => (call[0] as Request).method === 'GET')).toBe(true);
    },
  );
  it('shows one logical URL for a history/live order and keeps same native ID across sellers separate', async () => {
    const { state } = ready();
    await loaded();
    const list = screen.getByRole('region', { name: 'Danh sách đơn logic' });
    const links = within(list).getAllByRole('link');
    expect(links).toHaveLength(2);
    expect(links[0]).toHaveAttribute('href', unifiedHref(testQuery, 'orders', 'logical-merged'));
    expect(links[1]).toHaveAttribute('href', unifiedHref(testQuery, 'orders', 'logical-history'));
    expect(list).toHaveTextContent('Lịch sử + Core/live');
    expect(list).toHaveTextContent('seller-A');
    expect(list).toHaveTextContent('seller-B');
    expect(state.calls.every((call) => ['directory', 'list'].includes(call.kind))).toBe(true);
  });
  it('paginates by exact cursor for equal source timestamps, returning to prior page without replay', async () => {
    const { state } = ready();
    await loaded();
    fireEvent.click(screen.getByRole('button', { name: 'Trang sau' }));
    await screen.findByRole('link', { name: 'Đơn POS-EXISTING' });
    expect(screen.getByRole('region', { name: 'Danh sách đơn logic' })).not.toHaveTextContent(
      '90071992547409939999',
    );
    fireEvent.click(screen.getByRole('button', { name: 'Trang trước' }));
    await screen.findAllByRole('link', { name: 'Đơn 90071992547409939999' });
    expect(
      state.calls
        .filter((call) => call.kind === 'list')
        .map((call) => (call.input as { cursor: string | null }).cursor),
    ).toEqual([null, '2', null]);
  });
  it('applies native/Core SKU, source dates, channel, state and unresolved filters and preserves them in report/onboarding navigation', async () => {
    const { state } = ready();
    await loaded();
    fireEvent.change(screen.getByLabelText('Tài khoản kênh'), { target: { value: 'channel-A' } });
    fireEvent.change(screen.getByLabelText('SKU Core hoặc SKU nguồn lúc mua'), {
      target: { value: 'RENAMED-CORE' },
    });
    fireEvent.change(screen.getByLabelText('Trạng thái mở/đóng'), { target: { value: 'closed' } });
    fireEvent.click(screen.getByLabelText('Chỉ đơn còn dòng chưa nối SKU'));
    fireEvent.click(screen.getByRole('button', { name: 'Áp dụng bộ lọc' }));
    await waitFor(() =>
      expect(
        screen.getByRole('region', { name: 'Danh sách đơn logic' }).querySelectorAll('article'),
      ).toHaveLength(1),
    );
    const expected = {
      ...testQuery,
      channelId: 'channel-A',
      sku: 'RENAMED-CORE',
      state: 'closed',
      unresolvedOnly: true,
    };
    expect(state.calls.filter((call) => call.kind === 'list').at(-1)?.input).toEqual({
      query: expected,
      cursor: null,
    });
    expect(screen.getByRole('link', { name: 'Báo cáo cùng bộ lọc' })).toHaveAttribute(
      'href',
      unifiedHref({ ...expected, datasetRevision: 'datasetRevision-test-1' }, 'reports'),
    );
    expect(screen.getByRole('link', { name: 'Về phiên onboarding' })).toHaveAttribute(
      'href',
      onboardingHref(expected),
    );
    expect(readUnifiedQuery(location.search)).toEqual(expected);
  });
  it('renders exact source lines with same SKU/different prices, missing vs zero and observational refund', async () => {
    const { state } = ready('orders', 'logical-history');
    await screen.findByRole('region', { name: 'Chứng cứ đơn hàng' });
    expect(
      screen.getByText('Chỉ xem lịch sử · không bán lại, hủy hoặc hoàn từ quan sát'),
    ).toBeInTheDocument();
    const lines = screen.getByRole('region', { name: 'Dòng và giá gốc' });
    expect(lines.querySelectorAll('article')).toHaveLength(2);
    expect(lines).toHaveTextContent('12,875 USD');
    expect(lines).toHaveTextContent('OLD-SKU');
    expect(lines).toHaveTextContent('Chưa nối');
    expect(screen.getByRole('region', { name: 'Tiền gốc của đơn' })).toHaveTextContent('25,75 USD');
    expect(screen.getByRole('region', { name: 'Tiền gốc của đơn' })).toHaveTextContent('0');
    expect(screen.getByRole('region', { name: 'Tiền gốc của đơn' })).toHaveTextContent('Chưa có');
    expect(
      screen.queryByRole('button', { name: /Hủy đơn|Hoàn tiền|Nhận hàng|Bán lại/ }),
    ).not.toBeInTheDocument();
    expect(state.calls.every((call) => ['directory', 'detail'].includes(call.kind))).toBe(true);
  });
  it('shows currency totals and API gaps rather than merging currencies/POS or zero-filling history', async () => {
    ready('reports');
    await loaded();
    expect(screen.getByText('Tiền tệ VND · Không quy đổi')).toBeInTheDocument();
    expect(screen.getByText('Tiền tệ USD · Không quy đổi')).toBeInTheDocument();
    expect(screen.getByRole('region', { name: 'Tổng trong phạm vi' })).toHaveTextContent('2.199');
    expect(screen.getByRole('region', { name: 'Độ đầy đủ và khoảng trống' })).toHaveTextContent(
      'Quyền API lịch sử giới hạn',
    );
    expect(screen.getByRole('note')).toHaveTextContent('Không trộn với KPI vận hành POS');
  });
  it('exports only after click with identical scope and datasetRevision', async () => {
    const { port, state } = ready();
    const create = vi.fn(() => 'blob:test-only');
    vi.stubGlobal('URL', Object.assign(URL, { createObjectURL: create, revokeObjectURL: vi.fn() }));
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});
    await loaded();
    expect(state.calls.some((call) => call.kind === 'export')).toBe(false);
    fireEvent.click(screen.getByRole('button', { name: 'Xuất CSV cùng phạm vi' }));
    await screen.findByText(/Đã xuất CSV server/);
    expect(state.calls.find((call) => call.kind === 'export')?.input).toEqual({
      query: testQuery,
      datasetRevision: 'datasetRevision-test-1',
    });
    expect(create).toHaveBeenCalledTimes(1);
    expect(click).toHaveBeenCalledTimes(1);
    expect(port).toBeDefined();
  });
  it.each(['query', 'duplicate', 'cross-shop', 'channel', 'datasetRevision'])(
    'rejects %s list scope or pagination response',
    async (problem) => {
      const fixture = unifiedTestPort();
      const original = fixture.port.list;
      fixture.port.list = async (...args) => {
        const page = await original(...args);
        if (problem === 'query') page.query.sessionId = 'other';
        if (problem === 'duplicate') page.orders[1] = structuredClone(page.orders[0]!);
        if (problem === 'cross-shop') page.orders[0]!.shopId = 'other';
        if (problem === 'channel') page.orders[0]!.channelId = 'unauthorized';
        if (problem === 'datasetRevision') page.datasetRevision = '';
        return page;
      };
      history.replaceState(null, '', unifiedHref(testQuery));
      render(<UnifiedOrdersWorkspace port={fixture.port} />);
      await screen.findByRole('alert');
      expect(screen.queryByRole('region', { name: 'Danh sách đơn logic' })).not.toBeInTheDocument();
      expect(
        screen.queryByRole('button', { name: 'Xuất CSV cùng phạm vi' }),
      ).not.toBeInTheDocument();
    },
  );
  it('rejects cross-page duplicates instead of rendering/counting a second copy', async () => {
    const fixture = unifiedTestPort();
    const original = fixture.port.list;
    fixture.port.list = async (...args) => {
      const page = await original(...args);
      if (args[1]) page.orders = [structuredClone(fixture.state.orders[0]!)];
      return page;
    };
    history.replaceState(null, '', unifiedHref(testQuery));
    render(<UnifiedOrdersWorkspace port={fixture.port} />);
    await loaded();
    fireEvent.click(screen.getByRole('button', { name: 'Trang sau' }));
    await screen.findByRole('alert');
    expect(screen.queryByRole('region', { name: 'Danh sách đơn logic' })).not.toBeInTheDocument();
  });
  it('requires report totals to match the same filter datasetRevision', async () => {
    const fixture = unifiedTestPort();
    const original = fixture.port.report;
    fixture.port.report = async (...args) => {
      const report = await original(...args);
      report.summary.amounts[0]!.total = '999999';
      return report;
    };
    history.replaceState(null, '', unifiedHref(testQuery, 'reports'));
    render(<UnifiedOrdersWorkspace port={fixture.port} kind="reports" />);
    await screen.findByRole('alert');
    expect(screen.queryByRole('region', { name: 'Tổng trong phạm vi' })).not.toBeInTheDocument();
  });
  it('keeps explicit loading/error/empty and permission states without automatic writes', async () => {
    const fixture = unifiedTestPort();
    fixture.state.failed = true;
    history.replaceState(null, '', unifiedHref(testQuery));
    const view = render(<UnifiedOrdersWorkspace port={fixture.port} />);
    expect(screen.getByRole('status')).toHaveTextContent('Đang đọc');
    await screen.findByRole('alert');
    fixture.state.failed = false;
    fixture.state.orders = [];
    fireEvent.click(screen.getByRole('button', { name: 'Tải lại phạm vi' }));
    await screen.findByText(/Không có đơn phù hợp trong phần dữ liệu đã đọc/);
    fixture.state.read = false;
    view.unmount();
    render(<UnifiedOrdersWorkspace port={fixture.port} />);
    await screen.findByRole('alert');
    expect(fixture.state.calls.some((call) => call.kind === 'linkHistory')).toBe(false);
  });
  it('requires proof, explicit selected Core SKU/reason/confirmation and audited receipt before updating a historical line', async () => {
    const { state } = ready('orders', 'logical-history');
    await screen.findByRole('region', { name: 'Chứng cứ đơn hàng' });
    fireEvent.click(screen.getByRole('button', { name: 'Xác minh SKU dòng 9007199254740995001' }));
    const dialog = screen.getByRole('dialog');
    expect(within(dialog).getByRole('button', { name: 'Lưu xác minh đã xem' })).toBeDisabled();
    fireEvent.change(within(dialog).getByLabelText('Tìm SKU Core cần xác minh'), {
      target: { value: 'VERIFIED' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Tìm SKU' }));
    fireEvent.click(await within(dialog).findByRole('radio'));
    fireEvent.change(within(dialog).getByLabelText('Lý do xác minh (lưu audit)'), {
      target: { value: 'Đã đối chiếu chứng cứ dòng gốc' },
    });
    fireEvent.click(within(dialog).getByRole('checkbox'));
    const save = within(dialog).getByRole('button', { name: 'Lưu xác minh đã xem' });
    fireEvent.click(save);
    fireEvent.click(save);
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(screen.getByRole('region', { name: 'Audit xác minh SKU' })).toHaveTextContent(
      'Actor kiểm thử',
    );
    expect(state.calls.filter((call) => call.kind === 'linkHistory')).toHaveLength(1);
    expect(state.calls.find((call) => call.kind === 'linkHistory')?.input).toMatchObject({
      shopId: testQuery.shopId,
      sessionId: testQuery.sessionId,
      observationId: 'observation-logical-history',
      fingerprint: 'proof-logical-history',
      revision: '9007199254740993',
      lineKey: 'native:9007199254740995001',
      confirmed: true,
    });
  });
  it('does not expose history link controls without server capability', async () => {
    const fixture = unifiedTestPort();
    fixture.state.orders[1]!.lines.forEach((line) => (line.canVerify = false));
    history.replaceState(null, '', unifiedHref(testQuery, 'orders', 'logical-history'));
    render(<UnifiedOrdersWorkspace port={fixture.port} id="logical-history" />);
    await screen.findByRole('region', { name: 'Chứng cứ đơn hàng' });
    expect(screen.queryByRole('button', { name: /Xác minh SKU dòng/ })).not.toBeInTheDocument();
  });
  it('ignores a late detail response after shop/session changes', async () => {
    const fixture = unifiedTestPort();
    let resolve!: (value: UnifiedOrderDetail) => void;
    fixture.port.detail = () =>
      new Promise((done) => {
        resolve = done;
      });
    history.replaceState(null, '', unifiedHref(testQuery, 'orders', 'logical-history'));
    const view = render(<UnifiedOrdersWorkspace port={fixture.port} id="logical-history" />);
    await waitFor(() => expect(resolve).toBeDefined());
    history.replaceState(
      null,
      '',
      unifiedHref({ ...testQuery, shopId: 'other' }, 'orders', 'logical-history'),
    );
    view.rerender(<UnifiedOrdersWorkspace port={fixture.port} id="logical-history" />);
    await act(async () =>
      resolve({
        ...testQuery,
        datasetRevision: 'old-dataset',
        order: structuredClone(fixture.state.orders[1]!),
      }),
    );
    await screen.findByRole('alert');
    expect(screen.queryByRole('region', { name: 'Chứng cứ đơn hàng' })).not.toBeInTheDocument();
  });
  it('preserves large/native currency precision and rejects duplicate logical IDs', async () => {
    expect(originalAmount('9007199254740993.75', 'USD')).toBe('9.007.199.254.740.993,75\u2009USD');
    expect(originalAmount(null, 'VND')).toBe('Chưa có');
    expect(originalAmount('0', 'VND')).toBe('0\u2009VND');
    const { port } = unifiedTestPort();
    const page = await port.list(testQuery, null, new AbortController().signal);
    page.orders.push(structuredClone(page.orders[0]!));
    expect(() => assertPage(testQuery, page)).toThrow();
  });
  it('never treats an existing Core ID as operation permission or follows an untrusted canonical href', async () => {
    const fixture = unifiedTestPort();
    fixture.state.orders[0]!.canOperate = false;
    history.replaceState(null, '', unifiedHref(testQuery));
    render(<UnifiedOrdersWorkspace port={fixture.port} />);
    await loaded();
    expect(screen.getByRole('region', { name: 'Danh sách đơn logic' })).toHaveTextContent(
      'Chỉ xem · không có quyền vận hành được xác minh',
    );
    const signal = new AbortController().signal;
    const page = await fixture.port.list(testQuery, null, signal);
    page.orders[0]!.href = 'https://untrusted.invalid/order';
    expect(() => assertPage(testQuery, page)).toThrow();
    page.orders[0]!.href = '/orders/logical-merged';
    page.orders[0]!.canOperate = true;
    page.orders[0]!.commandOrderId = 'foreign-core';
    expect(() => assertPage(testQuery, page)).toThrow();
  });
  it('stale next page clears the list and requires an explicit reload from the first cursor', async () => {
    const fixture = unifiedTestPort();
    history.replaceState(null, '', unifiedHref(testQuery));
    render(<UnifiedOrdersWorkspace port={fixture.port} />);
    await loaded();
    fixture.state.version = 'new-dataset';
    fireEvent.click(screen.getByRole('button', { name: 'Trang sau' }));
    await screen.findByRole('alert');
    expect(screen.queryByRole('region', { name: 'Danh sách đơn logic' })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Tải lại phạm vi' }));
    await loaded();
    expect(fixture.state.calls.filter((call) => call.kind === 'list').at(-1)?.input).toMatchObject({
      cursor: null,
    });
  });
  it('unknown money remains unknown, while currency known/unknown counts remain visible', async () => {
    const fixture = unifiedTestPort();
    fixture.state.orders[0]!.money.total = null;
    history.replaceState(
      null,
      '',
      unifiedHref({ ...testQuery, channelId: 'channel-A' }, 'reports'),
    );
    render(<UnifiedOrdersWorkspace port={fixture.port} kind="reports" />);
    await loaded();
    expect(screen.getByRole('region', { name: 'Tổng trong phạm vi' })).toHaveTextContent(
      '0 đơn có số tiền · 1 đơn chưa rõ số tiền',
    );
    expect(screen.getByRole('region', { name: 'Tổng trong phạm vi' })).toHaveTextContent('Chưa có');
  });
  it('filters source dates as a Vietnam-time half-open interval without widening the window', async () => {
    const { state } = ready();
    await loaded();
    fireEvent.change(screen.getByLabelText('Ngày nguồn từ (giờ VN)'), {
      target: { value: '2026-12-01T07:00' },
    });
    fireEvent.change(screen.getByLabelText('Ngày nguồn đến (không gồm, giờ VN)'), {
      target: { value: '2026-12-02T07:00' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Áp dụng bộ lọc' }));
    await loaded();
    expect(state.calls.filter((call) => call.kind === 'list').at(-1)?.input).toMatchObject({
      query: { from: '2026-12-01T00:00:00.000Z', to: '2026-12-02T00:00:00.000Z' },
    });
  });
});
