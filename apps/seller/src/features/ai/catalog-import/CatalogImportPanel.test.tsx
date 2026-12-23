import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { CatalogImportPanel } from './CatalogImportPanel';
import { CatalogChanges } from './CatalogChanges';
import {
  catalogContext,
  catalogDecisions,
  catalogPlan,
  catalogResult,
  catalogTestPort,
} from './catalog-import.test-fixtures';
import {
  CatalogImportError,
  type CatalogContext,
  type CatalogImportPort,
  type CatalogPlan,
  type CatalogResult,
} from './catalog-import.types';

const changedReceipts: [string, (receipt: CatalogResult) => void][] = [
  [
    'parent name',
    (receipt) => {
      receipt.changes[0]!.product!.name = 'Unreviewed parent';
    },
  ],
  [
    'parent SKU',
    (receipt) => {
      receipt.changes[0]!.product!.masterSku = 'UNREVIEWED';
    },
  ],
  [
    'parent metadata',
    (receipt) => {
      receipt.changes[0]!.product!.metadata['Thương hiệu'] = 'Unreviewed brand';
    },
  ],
  [
    'variant SKU',
    (receipt) => {
      receipt.changes[0]!.product!.variants[0]!.sku = 'UNREVIEWED-M';
    },
  ],
  [
    'variant color',
    (receipt) => {
      receipt.changes[0]!.product!.variants[0]!.color = 'RED';
    },
  ],
  [
    'variant size',
    (receipt) => {
      receipt.changes[0]!.product!.variants[0]!.size = 'XL';
    },
  ],
  [
    'variant price',
    (receipt) => {
      receipt.changes[0]!.product!.variants[0]!.price = '999999 VND';
    },
  ],
  [
    'variant barcode',
    (receipt) => {
      receipt.changes[0]!.product!.variants[0]!.barcode = '9999999999999';
    },
  ],
  [
    'variant metadata',
    (receipt) => {
      receipt.changes[0]!.product!.variants[0]!.metadata['Hệ size'] = 'EU';
    },
  ],
  [
    'family',
    (receipt) => {
      receipt.changes[0]!.familyKey = 'unreviewed-family';
    },
  ],
  [
    'missing product',
    (receipt) => {
      receipt.changes[0]!.product = null;
    },
  ],
  [
    'missing variant',
    (receipt) => {
      receipt.changes[0]!.product!.variants = [];
    },
  ],
  [
    'duplicate native link replacing another',
    (receipt) => {
      const links = receipt.changes[0]!.links;
      links[1] = structuredClone(links[0]!);
    },
  ],
  [
    'missing native link',
    (receipt) => {
      receipt.changes[0]!.links.pop();
    },
  ],
];

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.restoreAllMocks();
});
const previewButton = () => screen.getByRole('button', { name: /Xem trước nhập danh mục/ });
const commitButton = () => screen.getByRole('button', { name: 'Nhập danh mục đã xem' });
function setup(port: CatalogImportPort | null = catalogTestPort(), context = catalogContext) {
  const view = render(<CatalogImportPanel context={context} decisions={catalogDecisions} port={port} />);
  return {
    ...view,
    port,
    update: (next: CatalogContext) =>
      view.rerender(<CatalogImportPanel context={next} decisions={catalogDecisions} port={port} />),
  };
}
async function selectFirst() {
  const checkbox = screen.getByRole('checkbox', { name: /Áo navy/ });
  await waitFor(() => expect(checkbox).toBeEnabled());
  fireEvent.click(checkbox);
}
async function preview() {
  await selectFirst();
  fireEvent.click(previewButton());
  return await screen.findByRole('dialog');
}
function confirm() {
  fireEvent.click(within(screen.getByRole('dialog')).getByRole('checkbox'));
}
describe('AI03-17 catalog import controls and checkpoints', () => {
  it('shows one family with both sizes and scoped SKU pairs without turning notes into failures', async () => {
    const port = catalogTestPort();
    port.preview = async (scope, ids) => {
      const plan = catalogPlan(scope, ids);
      const base = plan.changes[0]!;
      plan.changes = ['42','43'].map((size, i) => {
        const change = structuredClone(base);
        change.choiceIndex = i;
        change.product!.name = 'Giày thể thao đa năng';
        change.product!.metadata = { category:'', brand:'OctoFlow Store', currency:'VND' };
        Object.assign(change.product!.variants[0]!, {
          color:'BLACK', size:'EU-' + size, price:'590000 VND', sku:'GTTDN-SH-DEN-' + size,
        });
        change.reasons = ['SOURCE_MEDIA_REMAINS_STAGED'];
        change.links = [change.links[0]!, change.links[i + 1]!];
        change.links[0]!.sku = 'GTTDN-SH-DEN-' + size;
        change.links[0]!.reasons = ['ACTIVATION_REQUIRES_SEPARATE_APPROVAL','STOCK_UNKNOWN','SOURCE_NOT_ACTIVE'];
        change.links[1]!.sku = i ? 'GK1' : 'WC-GTT-1';
        change.links[1]!.reasons = i ? ['DRAFT_READ_UNVERIFIED'] : ['STOCK_NOT_MANAGED','STOCK_UNKNOWN'];
        return change;
      });
      return plan;
    };
    setup(port);
    const dialog = await preview();
    expect(within(dialog).getAllByRole('article')).toHaveLength(1);
    expect(dialog).toHaveTextContent('2 biến thể · 4 bản đăng');
    expect(dialog).not.toHaveTextContent(/Chưa thể hoàn tất|category|brand|currency|STOCK_UNKNOWN/);
    expect(within(dialog).getAllByText('590.000 ₫')).toHaveLength(2);
    expect(within(dialog).getByText('Đen / EU 42').closest('div.grid')).toHaveTextContent('WC-GTT-1');
    expect(within(dialog).getByText('Đen / EU 43').closest('div.grid')).toHaveTextContent('GK1');
    const note = within(dialog).getByText('Ghi chú từ kênh bán');
    fireEvent.click(note);
    expect(within(dialog).getByText(/Ảnh từ kênh bán/)).toBeVisible();
    expect(within(dialog).getAllByText(/chưa hoạt động trên kênh/)).toHaveLength(1);
    expect(within(dialog).queryByRole('alert')).toBeNull();
    confirm();
    expect(commitButton()).toBeEnabled();
    fireEvent.click(within(dialog).getByRole('button',{name:'Quay lại'}));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(previewButton()).toBeEnabled();
  });
  it('keeps different decisions apart and displays genuine conflicts even with an unknown code', () => {
    const plan = catalogPlan(catalogContext,['first','second']);
    plan.changes[0]!.blocked = true;
    plan.changes[0]!.reasons = ['CORE_SKU_ALREADY_EXISTS','UNKNOWN_CODE'];
    render(<CatalogChanges changes={plan.changes}/>);
    expect(screen.getAllByRole('article')).toHaveLength(2);
    expect(screen.getByText(/Mã này đã có trong OctoFlow/)).toBeVisible();
    expect(screen.queryByText(/UNKNOWN_CODE/)).toBeNull();
  });
  it('carries only the approved selection into the catalogue preview without submitting',async()=>{
    const port=catalogTestPort();
    render(<CatalogImportPanel context={catalogContext} decisions={catalogDecisions} initialSelection={[catalogDecisions[0]!.id,'unrelated']} port={port}/>);
    await waitFor(()=>expect(screen.getByRole('checkbox',{name:/Áo navy/})).toBeChecked());
    expect(previewButton()).toHaveTextContent('(1)');
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });
  it.each(changedReceipts)(
    'R1 treats %s as uncertain and never reports import success',
    async (_label, mutate) => {
      const port = catalogTestPort();
      port.commit = vi.fn<CatalogImportPort['commit']>(async (_scope, plan) => {
        const receipt = catalogResult(plan);
        mutate(receipt);
        return receipt;
      });
      setup(port);
      await preview();
      confirm();
      fireEvent.click(commitButton());
      expect(await screen.findByRole('alert')).toHaveTextContent('Chưa xác nhận được kết quả nhập');
      expect(screen.queryByRole('region', { name: 'Kết quả nhập danh mục' })).not.toBeInTheDocument();
      expect(commitButton()).toBeDisabled();
      expect(port.commit).toHaveBeenCalledTimes(1);
    },
  );
  it('R1 accepts reordered native links and variants with unchanged metadata and new server IDs', async () => {
    const port = catalogTestPort();
    port.preview = async (scope, ids) => {
      const plan = catalogPlan(scope, ids);
      plan.changes[0]!.product!.variants.push({
        ...structuredClone(plan.changes[0]!.product!.variants[0]!),
        sku: 'INTERNAL-NAVY-L',
        size: 'L',
      });
      return plan;
    };
    port.commit = vi.fn<CatalogImportPort['commit']>(async (_scope, plan) => {
      const receipt = catalogResult(plan);
      receipt.changes[0]!.links.reverse();
      receipt.changes[0]!.product!.variants.reverse();
      return receipt;
    });
    setup(port);
    await preview();
    confirm();
    fireEvent.click(commitButton());
    expect(await screen.findByRole('region', { name: 'Kết quả nhập danh mục' })).toHaveTextContent(
      'Áo navy đã xác nhận',
    );
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    expect(port.commit).toHaveBeenCalledTimes(1);
  });
  it('supports an explicitly unbound port without fetching or presenting synthetic data', () => {
    const fetch = vi.spyOn(globalThis, 'fetch');
    render(<CatalogImportPanel context={catalogContext} decisions={[]} />);
    expect(screen.getByText(/Nhập danh mục chưa sẵn sàng/)).toBeInTheDocument();
    expect(previewButton()).toBeDisabled();
    expect(screen.queryByText('INTERNAL-NAVY-M')).not.toBeInTheDocument();
    expect(fetch).not.toHaveBeenCalled();
  });
  it('requires explicit selection, displays exact parents/variants/native IDs and separate confirmation', async () => {
    const port = catalogTestPort();
    port.preview = vi.fn(port.preview);
    port.commit = vi.fn(port.commit);
    setup(port);
    expect(port.preview).not.toHaveBeenCalled();
    expect(previewButton()).toBeDisabled();
    const dialog = await preview();
    expect(port.preview).toHaveBeenCalledTimes(1);
    expect(dialog).toHaveTextContent('INTERNAL-NAVY-M');
    expect(dialog).toHaveTextContent('Metadata nội bộ đã chọn');
    expect(dialog).not.toHaveTextContent('9007199254740993000');
    expect(dialog).toHaveTextContent('4 liên kết ngoài');
    expect(dialog).not.toHaveTextContent('seller-test-0');
    expect(dialog).toHaveTextContent('Tồn ban đầu của biến thể mới: 0');
    expect(dialog).toHaveTextContent('Chưa đủ chứng cứ kho');
    expect(commitButton()).toBeDisabled();
    expect(port.commit).not.toHaveBeenCalled();
    confirm();
    fireEvent.click(commitButton());
    await screen.findByRole('region', { name: 'Kết quả nhập danh mục' });
    expect(port.commit).toHaveBeenCalledTimes(1);
    expect(screen.queryByText('core-product-test')).not.toBeInTheDocument();
    expect(screen.getByRole('checkbox', { name: /Áo navy/ })).toBeDisabled();
    fireEvent.click(screen.getByRole('button', { name: 'Tải lại phiên để tiếp tục' }));
    expect(screen.queryByRole('region', { name: 'Kết quả nhập danh mục' })).not.toBeInTheDocument();
    await waitFor(() => expect(screen.getByRole('checkbox', { name: /Áo đen/ })).toBeEnabled());
  });
  it.each(['canManage', 'ready', 'stale', 'loading', 'error'] as const)(
    'invalidates dialog when %s changes and sends zero commands',
    async (field) => {
      const port = catalogTestPort();
      port.commit = vi.fn(port.commit);
      const view = setup(port);
      await preview();
      confirm();
      const old = commitButton();
      view.update({ ...catalogContext, [field]: !catalogContext[field] });
      if (field === 'stale' || field === 'loading' || field === 'error')
        expect(screen.queryByRole('region', { name: 'Các lô danh mục đã nhập' })).not.toBeInTheDocument();
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
      fireEvent.click(old);
      expect(port.commit).not.toHaveBeenCalled();
      expect(previewButton()).toBeDisabled();
    },
  );
  it.each(['shopId', 'sessionId', 'sessionRevision', 'reviewRevision'] as const)(
    'discards old confirmation on %s change',
    async (field) => {
      const port = catalogTestPort();
      port.commit = vi.fn(port.commit);
      const view = setup(port);
      await preview();
      confirm();
      const old = commitButton();
      view.update({
        ...catalogContext,
        [field]: field.endsWith('Revision') ? '8' : 'other-scope',
      });
      fireEvent.click(old);
      expect(port.commit).not.toHaveBeenCalled();
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
      expect(previewButton()).toBeDisabled();
    },
  );
  it.each([
    'wrong-shop',
    'wrong-session',
    'wrong-session-revision',
    'wrong-review-revision',
    'wrong-set',
    'duplicate-set',
    'missing-change',
    'blank-digest',
    'expired',
    'invalid-date',
  ] as const)('rejects %s preview', async (problem) => {
    const port = catalogTestPort();
    port.commit = vi.fn(port.commit);
    port.preview = async (scope, ids) => {
      const plan = catalogPlan(scope, ids);
      if (problem === 'wrong-shop') plan.shopId = 'other';
      if (problem === 'wrong-session') plan.sessionId = 'other';
      if (problem === 'wrong-session-revision') plan.sessionRevision = '2';
      if (problem === 'wrong-review-revision') plan.reviewRevision = '2';
      if (problem === 'wrong-set') plan.decisionIds = ['other'];
      if (problem === 'duplicate-set') plan.decisionIds.push(ids[0]!);
      if (problem === 'missing-change') plan.changes = [];
      if (problem === 'blank-digest') plan.digest = '';
      if (problem === 'expired') plan.expiresAt = new Date(0).toISOString();
      if (problem === 'invalid-date') plan.expiresAt = 'invalid';
      return plan;
    };
    setup(port);
    await selectFirst();
    fireEvent.click(previewButton());
    await screen.findByRole('alert');
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(port.commit).not.toHaveBeenCalled();
  });
  it('expires an open preview and invalidates the old confirmation', async () => {
    const port = catalogTestPort();
    port.commit = vi.fn(port.commit);
    setup(port);
    await preview();
    confirm();
    const old = commitButton();
    vi.useFakeTimers();
    await act(async () => {
      vi.setSystemTime(Date.now() + 180000);
    });
    // Handler also checks wall time, even before the display timer fires.
    fireEvent.click(old);
    expect(port.commit).not.toHaveBeenCalled();
    vi.useRealTimers();
  });
  it.each(['blocked', 'active'] as const)('shows %s rows without allowing an import', async (mode) => {
    const port = catalogTestPort();
    port.commit = vi.fn(port.commit);
    port.preview = async (scope, ids) => {
      const plan = catalogPlan(scope, ids);
      if (mode === 'blocked') {
        plan.changes[0]!.blocked = true;
        plan.changes[0]!.reasons = ['MAPPING_SCHEMA_LIMIT'];
      } else plan.changes[0]!.links[0]!.active = true;
      return plan;
    };
    setup(port);
    await preview();
    expect(commitButton()).toBeDisabled();
    expect(within(screen.getByRole('dialog')).getByRole('checkbox')).toBeDisabled();
    expect(port.commit).not.toHaveBeenCalled();
  });
  it('sends exactly one command for repeated clicks and preserves the reviewed immutable plan', async () => {
    const port = catalogTestPort();
    let resolve!: (value: ReturnType<typeof catalogResult>) => void;
    let original!: CatalogPlan;
    port.preview = async (scope, ids) => {
      original = catalogPlan(scope, ids);
      return original;
    };
    port.commit = vi.fn(
      () =>
        new Promise<ReturnType<typeof catalogResult>>((done) => {
          resolve = done;
        }),
    );
    setup(port);
    await preview();
    original.digest = 'mutated-upstream';
    confirm();
    const button = commitButton();
    fireEvent.click(button);
    fireEvent.click(button);
    expect(port.commit).toHaveBeenCalledTimes(1);
    const frozen = vi.mocked(port.commit).mock.calls[0]![1];
    expect(frozen.digest).toBe('test-catalog-digest-17');
    await act(async () => resolve(catalogResult(frozen)));
  });
  it.each(['digest', 'ids', 'active', 'identity', 'catalog-only'] as const)(
    'never reports success for an invalid %s receipt',
    async (field) => {
      const port = catalogTestPort();
      port.commit = async (_scope, plan) => {
        const result = catalogResult(plan);
        if (field === 'digest') result.digest = 'other';
        if (field === 'ids') result.decisionIds = ['other'];
        if (field === 'active') result.changes[0]!.links[0]!.active = true;
        if (field === 'identity') result.changes[0]!.links[0]!.variantId = 'other';
        if (field === 'catalog-only') result.catalogOnly = false;
        return result;
      };
      setup(port);
      await preview();
      confirm();
      fireEvent.click(commitButton());
      await screen.findByRole('alert');
      expect(screen.queryByRole('region', { name: 'Kết quả nhập danh mục' })).not.toBeInTheDocument();
    },
  );
  it('keeps the same idempotency key on explicit retry after an uncertain response, requiring confirmation again', async () => {
    const port = catalogTestPort();
    port.commit = vi.fn(port.commit).mockRejectedValueOnce(new CatalogImportError('uncertain'));
    setup(port);
    await preview();
    confirm();
    fireEvent.click(commitButton());
    await within(screen.getByRole('dialog')).findByRole('alert');
    expect(commitButton()).toBeDisabled();
    expect(port.commit).toHaveBeenCalledTimes(1);
    confirm();
    fireEvent.click(commitButton());
    await screen.findByRole('region', { name: 'Kết quả nhập danh mục' });
    const calls = vi.mocked(port.commit).mock.calls;
    expect(calls[0]![2]).toBe(calls[1]![2]);
    expect(calls[0]![1]).toEqual(calls[1]![1]);
  });
  it('ignores late preview after permission revocation and aborts its request', async () => {
    const port = catalogTestPort();
    let resolve!: (plan: CatalogPlan) => void;
    port.preview = vi.fn(
      () =>
        new Promise<CatalogPlan>((done) => {
          resolve = done;
        }),
    );
    const view = setup(port);
    await selectFirst();
    fireEvent.click(previewButton());
    expect(screen.getByRole('status')).toHaveTextContent('Đang chuẩn bị');
    view.update({ ...catalogContext, canManage: false });
    await act(async () => resolve(catalogPlan()));
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(vi.mocked(port.preview).mock.calls[0]![3].aborted).toBe(true);
  });
  it('shows an unavailable preview error without retrying automatically', async () => {
    const port = catalogTestPort();
    port.preview = vi.fn().mockRejectedValue(new CatalogImportError('unavailable'));
    setup(port);
    await selectFirst();
    fireEvent.click(previewButton());
    await screen.findByRole('alert');
    expect(port.preview).toHaveBeenCalledTimes(1);
    await waitFor(() => expect(previewButton()).toBeEnabled());
  });
  it('recovers persisted checkpoints on a fresh render and never selects a completed decision', async () => {
    const port = catalogTestPort();
    port.preview = vi.fn(port.preview);
    port.commit = vi.fn(port.commit);
    const plan = catalogPlan();
    const receipt = catalogResult(plan);
    port.history = vi.fn(async (scope) => ({
      ...scope,
      nextAfter: null,
      items: [
        {
          previewId: receipt.previewId,
          digest: receipt.digest,
          reviewRevision: '6',
          decisionIds: receipt.decisionIds,
          completedDecisionIds: receipt.decisionIds,
          changes: receipt.changes,
          committedAt: new Date().toISOString(),
        },
      ],
    }));
    const view = setup(port);
    await screen.findByText('Lịch sử nhập danh mục · 1 lô đã nhập');
    expect(screen.getByRole('checkbox', { name: /Áo navy/ })).toBeDisabled();
    expect(screen.getByRole('checkbox', { name: /Áo đen/ })).toBeEnabled();
    view.unmount();
    render(<CatalogImportPanel context={catalogContext} decisions={catalogDecisions.slice(0,1)} port={port}/>);
    await screen.findByText('Lịch sử nhập danh mục · 1 lô đã nhập');
    expect(screen.queryByRole('button',{ name:/Xem trước nhập danh mục/ })).toBeNull();
    fireEvent.click(screen.getByText(/Lô đã nhập/));
    expect(screen.getByRole('link',{name:'Xem sản phẩm'})).toHaveAttribute('href','/products/core-product-test');
    expect(screen.getByRole('checkbox', { name: /Áo navy/ })).toBeDisabled();
    expect(port.preview).not.toHaveBeenCalled();
    expect(port.commit).not.toHaveBeenCalled();
  });
  it('reads all cursor pages before unlocking writes, then paginates checkpoint details', async () => {
    const port = catalogTestPort();
    const items = Array.from({ length: 6 }, (_, index) => ({
      previewId: `batch-${index}`,
      digest: `digest-${index}`,
      reviewRevision: '6',
      decisionIds: [`completed-${index}`],
      completedDecisionIds: [`completed-${index}`],
      changes: catalogResult(catalogPlan()).changes,
      committedAt: new Date().toISOString(),
    }));
    port.history = vi.fn(async (scope, after) => ({
      ...scope,
      nextAfter: after ? null : 'cursor-1',
      items: after ? items.slice(5) : items.slice(0, 5),
    }));
    setup(port);
    expect(screen.getByRole('checkbox', { name: /Áo navy/ })).toBeDisabled();
    await screen.findByText('Lịch sử nhập danh mục · 6 lô đã nhập');
    expect(vi.mocked(port.history).mock.calls.map((call) => call[1])).toEqual([null, 'cursor-1']);
    const checkpoints = screen.getByRole('region', { name: 'Các lô danh mục đã nhập' });
    expect(within(checkpoints).getAllByText(/Lô đã nhập/)).toHaveLength(5);
    expect(checkpoints).not.toHaveTextContent('batch-0');
    fireEvent.click(within(checkpoints).getByRole('button', { name: 'Trang sau' }));
    expect(within(checkpoints).getAllByText(/Lô đã nhập/)).toHaveLength(1);
    expect(checkpoints).not.toHaveTextContent('batch-5');
  });
  it.each(['scope', 'revision', 'cursor', 'failure'] as const)(
    'locks writes when checkpoint %s cannot be verified',
    async (problem) => {
      const port = catalogTestPort();
      port.preview = vi.fn(port.preview);
      port.commit = vi.fn(port.commit);
      port.history = async (scope) => {
        if (problem === 'failure') throw new CatalogImportError('unavailable');
        return {
          ...scope,
          ...(problem === 'scope' ? { shopId: 'other' } : {}),
          ...(problem === 'revision' ? { reviewRevision: '99' } : {}),
          items: [],
          nextAfter: problem === 'cursor' ? 'same-cursor' : null,
        };
      };
      setup(port);
      await screen.findByRole('alert');
      expect(previewButton()).toBeDisabled();
      expect(port.preview).not.toHaveBeenCalled();
      expect(port.commit).not.toHaveBeenCalled();
    },
  );
  it('preserves verified existing active mappings without enabling a new activation', async () => {
    const port = catalogTestPort();
    port.preview = async (scope, ids) => {
      const plan = catalogPlan(scope, ids);
      const link = plan.changes[0]!.links[0]!;
      link.active = true;
      link.listingId = 'existing-listing';
      link.reasons = ['EXISTING_MAPPING_PRESERVED'];
      return plan;
    };
    port.commit = async (_scope, plan) => {
      const result = catalogResult(plan);
      result.changes[0]!.links[0]!.listingId = 'existing-listing';
      return result;
    };
    setup(port);
    await preview();
    confirm();
    expect(commitButton()).toBeEnabled();
    fireEvent.click(commitButton());
    await screen.findByRole('region', { name: 'Kết quả nhập danh mục' });
  });
  it('shows existing Core metadata as unchanged in the reviewed scope', async () => {
    const port = catalogTestPort();
    port.preview = async (scope, ids) => {
      const plan = catalogPlan(scope, ids);
      const change = plan.changes[0]!;
      change.product = null;
      change.productId = 'existing-core-parent';
      change.variantId = 'existing-core-variant';
      change.existingCore = {
        'Tên sản phẩm': 'Tên Core giữ nguyên',
        'SKU Core': 'EXISTING-M',
        Giá: '350000 VND',
        'Thương hiệu': 'Nhãn cũ',
      };
      return plan;
    };
    setup(port);
    const dialog = await preview();
    expect(within(dialog).getByRole('region', { name: 'Thông tin sản phẩm hiện có' })).toHaveTextContent(
      'EXISTING-M',
    );
    expect(dialog).toHaveTextContent('350.000 ₫');
    expect(dialog).toHaveTextContent('Giữ nguyên thông tin và tồn OctoFlow hiện có.');
  });
});
