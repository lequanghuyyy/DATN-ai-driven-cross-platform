import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { HistorySkuReview } from './HistorySkuReview';
import { testOrder, unifiedTestPort } from './unified-orders.test-fixtures';
import type { UnifiedOrdersPort } from './unified-orders.types';
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});
async function confirm() {
  fireEvent.change(screen.getByLabelText('Tìm SKU Core cần xác minh'), {
    target: { value: 'VERIFIED' },
  });
  fireEvent.click(screen.getByRole('button', { name: 'Tìm SKU' }));
  fireEvent.click(await screen.findByRole('radio'));
  fireEvent.change(screen.getByLabelText('Lý do xác minh (lưu audit)'), {
    target: { value: 'Đối chiếu nguồn' },
  });
  fireEvent.click(screen.getByRole('checkbox'));
}
describe('AI03-20 historical audited SKU verification', () => {
  it.each(['registry', 'observation', 'variant'] as const)(
    'rejects a wrong %s receipt without showing success',
    async (field) => {
      const { port } = unifiedTestPort();
      const original = port.linkHistory;
      port.linkHistory = async (...args) => {
        const reply = await original(...args);
        if (field === 'registry') reply.registryId = 'other';
        if (field === 'observation') reply.observationId = 'other';
        if (field === 'variant') reply.verifiedLines['native:9007199254740995001'] = 'wrong';
        return reply;
      };
      const saved = vi.fn();
      const close = vi.fn();
      render(
        <HistorySkuReview
          port={port}
          order={testOrder('logical-history')}
          lineKey="native:9007199254740995001"
          saved={saved}
          close={close}
        />,
      );
      await confirm();
      fireEvent.click(screen.getByRole('button', { name: 'Lưu xác minh đã xem' }));
      await screen.findByRole('alert');
      expect(saved).not.toHaveBeenCalled();
      expect(close).not.toHaveBeenCalled();
      expect(screen.getByRole('button', { name: 'Lưu xác minh đã xem' })).toBeDisabled();
    },
  );
  it('revokes the open confirmation when capability is withdrawn and sends zero commands', async () => {
    const { port } = unifiedTestPort();
    port.linkHistory = vi.fn(port.linkHistory);
    const saved = vi.fn();
    const order = testOrder('logical-history');
    const props = { port, lineKey: 'native:9007199254740995001', saved, close: vi.fn() };
    const view = render(<HistorySkuReview {...props} order={order} />);
    await confirm();
    const button = screen.getByRole('button', { name: 'Lưu xác minh đã xem' });
    const changed = structuredClone(order);
    changed.lines[1]!.canVerify = false;
    view.rerender(<HistorySkuReview {...props} order={changed} />);
    fireEvent.click(button);
    expect(port.linkHistory).not.toHaveBeenCalled();
    expect(button).toBeDisabled();
  });
  it('ignores an old response after proof changes without recording the stale decision in the view', async () => {
    const { port } = unifiedTestPort();
    type Receipt = Awaited<ReturnType<UnifiedOrdersPort['linkHistory']>>;
    let resolve!: (value: Receipt) => void;
    port.linkHistory = vi.fn(
      () =>
        new Promise<Receipt>((done) => {
          resolve = done;
        }),
    );
    const order = testOrder('logical-history');
    const props = { port, lineKey: 'native:9007199254740995001', saved: vi.fn(), close: vi.fn() };
    const view = render(<HistorySkuReview {...props} order={order} />);
    await confirm();
    fireEvent.click(screen.getByRole('button', { name: 'Lưu xác minh đã xem' }));
    await waitFor(() => expect(resolve).toBeDefined());
    view.rerender(<HistorySkuReview {...props} order={{ ...order, fingerprint: 'new-proof' }} />);
    await act(async () =>
      resolve({
        registryId: order.registryId!,
        observationId: order.observationId,
        verifiedLines: {},
      }),
    );
    expect(props.saved).not.toHaveBeenCalled();
    expect(vi.mocked(port.linkHistory).mock.calls[0]![2].aborted).toBe(true);
  });
  it.each(['scope', 'fingerprint', 'revision', 'line', 'dataset'] as const)(
    'rejects %s in the detail reloaded after a valid verification receipt',
    async (field) => {
      const { port } = unifiedTestPort();
      const original = port.detail;
      port.detail = async (...args) => {
        const reply = await original(...args);
        if (field === 'scope') reply.shopId = 'other';
        if (field === 'fingerprint') reply.order.fingerprint = 'other';
        if (field === 'revision') reply.order.revision = '';
        if (field === 'line') reply.order.lines[1]!.coreVariantId = 'other';
        if (field === 'dataset') reply.datasetRevision = '';
        return reply;
      };
      const saved = vi.fn();
      render(
        <HistorySkuReview
          port={port}
          order={testOrder('logical-history')}
          lineKey="native:9007199254740995001"
          saved={saved}
          close={vi.fn()}
        />,
      );
      await confirm();
      fireEvent.click(screen.getByRole('button', { name: 'Lưu xác minh đã xem' }));
      await screen.findByRole('alert');
      expect(saved).not.toHaveBeenCalled();
    },
  );
  it.each(['global', 'line', 'url'] as const)(
    'keeps writing locked for an unverified %s capability or context',
    (mode) => {
      const { port } = unifiedTestPort();
      port.linkHistory = vi.fn(port.linkHistory);
      port.searchCore = vi.fn(port.searchCore);
      const order = testOrder('logical-history');
      order.canOperate = true;
      if (mode === 'global') order.verification!.canVerify = false;
      if (mode === 'line') order.lines[1]!.canVerify = false;
      if (mode === 'url') order.verification!.historyLinkUrl = 'https://untrusted.invalid/guess';
      render(
        <HistorySkuReview
          port={port}
          order={order}
          lineKey="native:9007199254740995001"
          saved={vi.fn()}
          close={vi.fn()}
        />,
      );
      expect(screen.getByRole('button', { name: 'Tìm SKU' })).toBeDisabled();
      expect(screen.getByRole('button', { name: 'Lưu xác minh đã xem' })).toBeDisabled();
      expect(port.linkHistory).not.toHaveBeenCalled();
      expect(port.searchCore).not.toHaveBeenCalled();
    },
  );
  it('uses the server verification URL/context and refreshes detail/revision even without Core-operation permission', async () => {
    const { port, state } = unifiedTestPort();
    const order = testOrder('logical-history');
    order.canOperate = false;
    order.commandOrderId = null;
    const saved = vi.fn();
    render(
      <HistorySkuReview
        port={port}
        order={order}
        lineKey="native:9007199254740995001"
        saved={saved}
        close={vi.fn()}
      />,
    );
    await confirm();
    fireEvent.click(screen.getByRole('button', { name: 'Lưu xác minh đã xem' }));
    await waitFor(() => expect(saved).toHaveBeenCalled());
    expect(state.calls.filter((call) => call.kind === 'linkHistory')).toHaveLength(1);
    expect(state.calls.find((call) => call.kind === 'linkHistory')?.input).toMatchObject({
      historyLinkUrl: order.verification!.historyLinkUrl,
      historySessionId: order.verification!.sessionId,
      registryId: order.verification!.registryId,
      observationId: order.verification!.observationId,
    });
    expect(state.calls.at(-1)?.kind).toBe('detail');
    expect(saved.mock.calls[0]![1]).toBe('datasetRevision-after-verification');
  });
});
