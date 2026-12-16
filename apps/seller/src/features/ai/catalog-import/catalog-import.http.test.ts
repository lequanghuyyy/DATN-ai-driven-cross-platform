import { afterEach, describe, expect, it, vi } from 'vitest';
import { activateRuntimeAuth, clearRuntimeAuth } from '../../auth/auth-runtime';
import { createCatalogImportPort } from './catalog-import.http';
import { catalogWireServer } from './catalog-import.wire-fixtures';
import { wireId } from '../listing-review/listing-review.wire-fixtures';
import type { components } from '../../../api/generated/openapi';

type Receipt = components['schemas']['OnboardingCatalogReceipt'];
function receiptResponse(
  handle: (request: Request) => Promise<Response>,
  mutate: (receipt: Receipt) => void,
) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (request: Request) => {
      const response = await handle(request);
      if (!new URL(request.url).pathname.endsWith('/catalog/commit') || !response.ok) return response;
      const receipt = (await response.json()) as Receipt;
      mutate(receipt);
      return new Response(JSON.stringify(receipt), { status: response.status, headers: response.headers });
    }),
  );
}
const receiptChanges: [string, (receipt: Receipt) => void][] = [
  [
    'parent name',
    (receipt) => {
      receipt.changes[0]!.create!.name = 'Unreviewed parent';
    },
  ],
  [
    'parent SKU',
    (receipt) => {
      receipt.changes[0]!.create!.master_sku = 'UNREVIEWED';
    },
  ],
  [
    'parent attributes',
    (receipt) => {
      receipt.changes[0]!.create!.attributes = { material: 'silk' };
    },
  ],
  [
    'variant SKU',
    (receipt) => {
      receipt.changes[0]!.create!.variants[0]!.sku = 'UNREVIEWED-M';
    },
  ],
  [
    'variant color',
    (receipt) => {
      receipt.changes[0]!.create!.variants[0]!.color = 'RED';
    },
  ],
  [
    'variant size',
    (receipt) => {
      receipt.changes[0]!.create!.variants[0]!.size = 'XL';
    },
  ],
  [
    'variant price',
    (receipt) => {
      receipt.changes[0]!.create!.variants[0]!.price_minor = 999999;
    },
  ],
  [
    'variant barcode',
    (receipt) => {
      receipt.changes[0]!.create!.variants[0]!.barcode = '9999999999999';
    },
  ],
  [
    'variant package',
    (receipt) => {
      receipt.changes[0]!.create!.variants[0]!.package = { weight_kg: '9.999' };
    },
  ],
  [
    'family',
    (receipt) => {
      receipt.changes[0]!.family_key = 'unreviewed-family';
    },
  ],
  [
    'missing product',
    (receipt) => {
      receipt.changes[0]!.create = null;
    },
  ],
  [
    'missing variant',
    (receipt) => {
      receipt.changes[0]!.create!.variants = [];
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
  vi.unstubAllGlobals();
  clearRuntimeAuth();
});
function setup() {
  const server = catalogWireServer();
  activateRuntimeAuth({ bearer: '', csrf: 'fixture-csrf' });
  vi.stubGlobal(
    'fetch',
    vi.fn((request: Request) => server.handle(request)),
  );
  return {
    ...server,
    port: createCatalogImportPort(),
    signal: new AbortController().signal,
  };
}
describe('AI03-17 generated HTTP integration', () => {
  it.each(receiptChanges)(
    'R1 rejects %s in a receipt with unchanged digest, IDs and revisions as uncertain',
    async (_label, mutate) => {
      const { port, scope, decisionId, signal, handle, catalogState } = setup();
      const plan = await port.preview(scope, [decisionId], 'preview', signal);
      receiptResponse(handle, mutate);
      await expect(port.commit(scope, plan, 'commit', signal)).rejects.toMatchObject({ code: 'uncertain' });
      expect(catalogState.catalogCalls).toHaveLength(2);
    },
  );
  it('R1 accepts unchanged metadata and one-to-one reordered links/variants with valid newly allocated IDs', async () => {
    const { port, scope, decisionId, signal, handle, wireChange } = setup();
    wireChange.create!.variants.push({
      ...structuredClone(wireChange.create!.variants[0]!),
      sku: 'HTTP-CORE-L',
      size: 'L',
    });
    const plan = await port.preview(scope, [decisionId], 'preview', signal);
    receiptResponse(handle, (receipt) => {
      const change = receipt.changes[0]!;
      change.links.reverse();
      change.create!.variants.reverse();
    });
    const result = await port.commit(scope, plan, 'commit', signal);
    expect(result.changes[0]).toMatchObject({
      productId: wireId(803),
      variantId: wireId(804),
      familyKey: plan.changes[0]!.familyKey,
    });
    expect(result.changes[0]!.links.map((link) => link.snapshotId)).toEqual(
      [...plan.changes[0]!.links].reverse().map((link) => link.snapshotId),
    );
    expect(result.changes[0]!.links.every((link) => Boolean(link.listingId))).toBe(true);
  });
  it('roundtrips exact scope, revisions, decision set, digest and CSRF with two explicit typed POSTs', async () => {
    const { port, scope, decisionId, signal, catalogState } = setup();
    expect(catalogState.catalogCalls).toHaveLength(0);
    const plan = await port.preview(scope, [decisionId], 'preview-authored', signal);
    expect(plan.changes[0]!.product).toMatchObject({
      name: 'Áo nhập từ kế hoạch HTTP',
      variants: [
        {
          sku: 'HTTP-CORE-M',
          price: '120000 VND',
          metadata: { package: '{"weight_kg":"0.300"}' },
        },
      ],
    });
    expect(plan.changes[0]!.links[0]!.productId).toBe('900719925474099311');
    const result = await port.commit(scope, plan, 'commit-authored', signal);
    expect(result).toMatchObject({
      catalogOnly: true,
      committedReviewRevision: '4',
      decisionIds: [decisionId],
    });
    expect(
      catalogState.catalogCalls.map((call) => ({
        body: call.body,
        key: call.key,
        csrf: call.csrf,
      })),
    ).toEqual([
      {
        body: {
          shop_id: scope.shopId,
          session_revision: '1',
          review_revision: '3',
          decision_ids: [decisionId],
        },
        key: 'preview-authored',
        csrf: 'fixture-csrf',
      },
      {
        body: {
          shop_id: scope.shopId,
          session_revision: '1',
          review_revision: '3',
          decision_ids: [decisionId],
          preview_id: plan.id,
          digest: plan.digest,
          confirm_catalog_only: true,
        },
        key: 'commit-authored',
        csrf: 'fixture-csrf',
      },
    ]);
  });
  it('rechecks effective permissions before commit; revoke produces zero commit requests', async () => {
    const { port, scope, decisionId, signal, state, catalogState } = setup();
    const plan = await port.preview(scope, [decisionId], 'preview', signal);
    state.canManage = false;
    await expect(port.commit(scope, plan, 'commit', signal)).rejects.toMatchObject({ code: 'permission' });
    expect(catalogState.catalogCalls).toHaveLength(1);
  });
  it.each([
    'shop',
    'session',
    'session-revision',
    'review-revision',
    'not-approved',
    'duplicate',
    'too-many',
  ])('rejects %s before a preview write', async (problem) => {
    const { port, scope, decisionId, signal, state, catalogState } = setup();
    const request = { ...scope };
    let ids = [decisionId];
    if (problem === 'shop') request.shopId = 'other';
    if (problem === 'session') state.session.id = 'other';
    if (problem === 'session-revision') request.sessionRevision = '9';
    if (problem === 'review-revision') request.reviewRevision = '9';
    if (problem === 'not-approved') state.decisions[0]!.status = 'DRAFT';
    if (problem === 'duplicate') ids = [decisionId, decisionId];
    if (problem === 'too-many') ids = Array.from({ length: 33 }, (_, index) => String(index));
    await expect(port.preview(request, ids, 'preview', signal)).rejects.toBeInstanceOf(Error);
    expect(catalogState.catalogCalls).toHaveLength(0);
  });
  it('rejects a swapped preview decision set', async () => {
    const { port, scope, decisionId, signal, catalogState } = setup();
    catalogState.wrongSet = true;
    await expect(port.preview(scope, [decisionId], 'preview', signal)).rejects.toMatchObject({
      code: 'stale',
    });
  });
  it('rejects mutated digest/content before commit', async () => {
    const { port, scope, decisionId, signal, catalogState } = setup();
    const plan = await port.preview(scope, [decisionId], 'preview', signal);
    plan.digest = 'b'.repeat(64);
    await expect(port.commit(scope, plan, 'commit', signal)).rejects.toMatchObject({ code: 'stale' });
    expect(catalogState.catalogCalls).toHaveLength(1);
  });
  it('rejects a wrong receipt digest as uncertain, without claiming success', async () => {
    const { port, scope, decisionId, signal, catalogState } = setup();
    const plan = await port.preview(scope, [decisionId], 'preview', signal);
    catalogState.wrongReceipt = true;
    await expect(port.commit(scope, plan, 'commit', signal)).rejects.toMatchObject({ code: 'uncertain' });
  });
  it('preserves structured conflict IDs and reason for the affected part', async () => {
    const { port, scope, decisionId, signal, catalogState } = setup();
    catalogState.fail = 'CATALOG_ALREADY_COMMITTED';
    await expect(port.preview(scope, [decisionId], 'preview', signal)).rejects.toMatchObject({
      code: 'conflict',
      decisionIds: [decisionId],
      reason: 'CATALOG_ALREADY_COMMITTED',
    });
  });
  it('explains feature-off instead of manufacturing an empty preview', async () => {
    const { port, scope, decisionId, signal, catalogState } = setup();
    catalogState.fail = 'FEATURE_OFF';
    catalogState.status = 404;
    await expect(port.preview(scope, [decisionId], 'preview', signal)).rejects.toMatchObject({
      code: 'disabled',
    });
  });
  it('reads committed checkpoints after reload in the new review epoch, without another POST', async () => {
    const { port, scope, decisionId, signal, catalogState } = setup();
    const plan = await port.preview(scope, [decisionId], 'preview', signal);
    await port.commit(scope, plan, 'commit', signal);
    const fresh = createCatalogImportPort();
    const page = await fresh.history({ ...scope, reviewRevision: '4' }, null, signal);
    expect(page.items).toHaveLength(1);
    expect(page.items[0]).toMatchObject({
      decisionIds: [decisionId],
      completedDecisionIds: [decisionId],
      previewId: plan.id,
    });
    expect(catalogState.catalogCalls).toHaveLength(2);
  });
  it.each(['wrong-shop', 'wrong-session', 'wrong-revision'] as const)(
    'rejects %s checkpoint reads',
    async (problem) => {
      const { port, scope, signal, state } = setup();
      const ref = { ...scope };
      if (problem === 'wrong-shop') ref.shopId = 'other';
      if (problem === 'wrong-session') state.session.id = 'other';
      if (problem === 'wrong-revision') ref.reviewRevision = '99';
      await expect(port.history(ref, null, signal)).rejects.toBeInstanceOf(Error);
    },
  );
  it('allows a read-only member to see scoped checkpoints while refusing preview writes', async () => {
    const { port, scope, signal, state, decisionId, catalogState } = setup();
    state.canManage = false;
    expect((await port.history(scope, null, signal)).items).toEqual([]);
    await expect(port.preview(scope, [decisionId], 'preview', signal)).rejects.toMatchObject({
      code: 'permission',
    });
    expect(catalogState.catalogCalls).toHaveLength(0);
  });
  it('sends the exact scoped cursor and verifies revisions independently on every checkpoint page', async () => {
    const { port, scope, decisionId, signal, catalogState, handle } = setup();
    const plan = await port.preview(scope, [decisionId], 'preview', signal);
    await port.commit(scope, plan, 'commit', signal);
    const queries: string[] = [];
    vi.stubGlobal(
      'fetch',
      vi.fn((request: Request) => {
        const url = new URL(request.url);
        if (!url.pathname.endsWith('/catalog/batches')) return handle(request);
        queries.push(url.search);
        return Promise.resolve(
          new Response(
            JSON.stringify({
              session_revision: '1',
              review_revision: url.searchParams.has('after') ? '999' : '4',
              items: catalogState.batches,
              ...(url.searchParams.has('after') ? {} : { next_after: wireId(802) }),
            }),
            { status: 200, headers: { 'Content-Type': 'application/json' } },
          ),
        );
      }),
    );
    const fresh = { ...scope, reviewRevision: '4' };
    const first = await port.history(fresh, null, signal);
    expect(first.nextAfter).toBe(wireId(802));
    await expect(port.history(fresh, first.nextAfter, signal)).rejects.toMatchObject({ code: 'stale' });
    expect(queries.map((query) => Object.fromEntries(new URLSearchParams(query)))).toEqual([
      { shop_id: scope.shopId, limit: '100' },
      { shop_id: scope.shopId, limit: '100', after: wireId(802) },
    ]);
  });
  it('projects the exact existing Core metadata and preserves the chosen Core IDs', async () => {
    const { port, scope, decisionId, signal, wireChange } = setup();
    wireChange.action = 'match';
    wireChange.create = null;
    wireChange.product_id = wireId(803);
    wireChange.variant_id = wireId(804);
    wireChange.existing_core = {
      name: 'Core kept unchanged',
      sku: 'EXISTING-M',
      master_sku: 'EXISTING',
      color: 'NAVY',
      size: 'M',
      brand: 'Original brand',
      description: 'Original description',
      currency: 'VND',
      price_minor: 350000,
      barcode: null,
    };
    const plan = await port.preview(scope, [decisionId], 'preview', signal);
    expect(plan.changes[0]!.existingCore).toMatchObject({
      'Tên sản phẩm': 'Core kept unchanged',
      'SKU Core': 'EXISTING-M',
      Giá: '350000 VND',
      'Mô tả': 'Original description',
    });
    const result = await port.commit(scope, plan, 'commit', signal);
    expect(result.changes[0]).toMatchObject({
      productId: wireId(803),
      variantId: wireId(804),
      existingCore: plan.changes[0]!.existingCore,
    });
  });
  it('keeps native source metadata and image counts without exposing sensitive fields or loading raw images', async () => {
    const { port, scope, decisionId, signal } = setup();
    const plan = await port.preview(scope, [decisionId], 'preview', signal);
    expect(plan.changes[0]!.links[0]!.sourceMetadata).toEqual({
      identity_kind: 'listing',
      request_id: 'authored-request-1',
    });
    expect(plan.changes[0]!.sourceImageCount).toBe(1);
    expect(
      vi
        .mocked(fetch)
        .mock.calls.every((call) => new URL((call[0] as Request).url).pathname.startsWith('/api/v1/')),
    ).toBe(true);
  });
});
