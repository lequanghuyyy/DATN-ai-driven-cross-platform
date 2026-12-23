import { afterEach, describe, expect, it, vi } from 'vitest';
import { activateRuntimeAuth, clearRuntimeAuth } from '../../auth/auth-runtime';
import { createListingReviewPort, loadAuthorizedReviewShops } from './listing-review.http';
import { wireChoice, wireId, wireServer, wireSession, wireShop } from './listing-review.wire-fixtures';
import type { ListingReviewPort, ReviewSession, SessionRef } from './listing-review.types';
import * as api from '../../../api/onboarding';

afterEach(() => {
  vi.unstubAllGlobals();
  clearRuntimeAuth();
});
const refOf = (session: ReviewSession): SessionRef => ({
  shopId: session.shopId,
  sessionId: session.id,
  revision: session.revision,
  reviewRevision: session.reviewRevision,
});
async function setup(manage = true) {
  const server = wireServer();
  activateRuntimeAuth({ bearer: '', csrf: 'fixture-csrf' });
  vi.stubGlobal(
    'fetch',
    vi.fn((input: Request) => server.handle(input)),
  );
  const loadShops = vi.fn(async () => [{ ...structuredClone(wireShop), canManage: manage }]);
  const port = createListingReviewPort(loadShops);
  const signal = new AbortController().signal;
  await port.shops(signal);
  const current = await port.session(wireShop.id, wireSession.id, signal);
  return { ...server, port, signal, ref: refOf(current), loadShops };
}
async function savePlan(port: ListingReviewPort, ref: SessionRef, signal: AbortSignal) {
  return port.decideChoices!(
    ref,
    { action: 'match', choices: [wireChoice], supersedes_ids: [] },
    'save-authored',
    signal,
  );
}
describe('AI03-16 approved HTTP contract integration', () => {
  it.each([false, true])('only requests automatic grouping when enabled (%s)', async (enabled) => {
    const { loadShops, signal } = await setup();
    const port = createListingReviewPort(loadShops, enabled);
    await port.shops(signal);
    const create = vi.spyOn(api, 'createOnboardingSession').mockRejectedValueOnce(new Error('stop after request'));
    try {
      await expect(port.start({shopId: wireShop.id, channelIds: [wireId(11)], idempotencyKey: 'scan'}, signal)).rejects.toThrow();
      expect(create.mock.calls[0]?.[0]).toEqual({
        shop_id: wireShop.id, channel_ids: [wireId(11)], ...(enabled ? {auto_group: true} : {}),
      });
      expect(Boolean(port.grouping)).toBe(enabled);
    } finally {
      create.mockRestore();
    }
  });
  it('uses durable product groups without sending a build or opening a Core lookup', async()=>{
    const {port,ref,signal,state}=await setup();
    const fetchPage=globalThis.fetch;
    vi.stubGlobal('fetch',vi.fn(async(request:Request)=>{
      if(new URL(request.url).pathname.endsWith('/review/product-groups')){
        expect(new URL(request.url).searchParams.get('q')).toBe('SOURCE-2');
        return Response.json({count:1,total:1,listings:2,page:1,rows:[{status:'suggested',lines:[[wireId(31),wireId(32)]]}]});
      }
      const response=await fetchPage(request);
      if(!new URL(request.url).pathname.endsWith('/review/candidates'))return response;
      return Response.json({...await response.json(),grouping:{state:'ready',version:'current-run',progress:1,total:1,families:[[[wireId(31),wireId(32)]]]}});
    }));
    const page=await port.groups(ref,{query:'SOURCE-2',status:'suggested',page:1},signal);
    expect(page.groups).toHaveLength(1);
    expect(page.groups[0]?.anchors).toEqual([wireId(31)]);
    expect(page.productPool?.suggestions).toEqual([[wireId(31),wireId(32)]]);
    expect(state.calls.some(c=>c.method==='POST'||c.path.startsWith('/api/v1/products'))).toBe(false);
  });
  it.each([true, false])('renders Core product information without exposing target UUIDs (summary=%s)', async (summary) => {
    const { port, ref, signal, state } = await setup();
    state.built = true;
    const originalFetch = globalThis.fetch;
    vi.stubGlobal('fetch', vi.fn(async (request: Request) => {
      const response = await originalFetch(request);
      if (!new URL(request.url).pathname.endsWith('/review/candidates')) return response;
      const data = await response.json();
      data.items = data.items.map((candidate: api.ReviewCandidate) => ({
        ...candidate,
        target: { kind: 'core', id: wireId(90) },
        ...(summary ? { target_product: { title: 'Áo OctoFlow', sku: 'OCTO-M', color: 'Navy', size: 'M' } } : {}),
      }));
      return new Response(JSON.stringify(data), { headers: { 'Content-Type': 'application/json' } });
    }));
    const page = await port.groups(ref, { query: '', status: 'all', page: 1 }, signal);
    const candidate = page.groups.flatMap((group) => group.candidates).find((item) => item.targetId === wireId(90));
    expect(candidate).toMatchObject({ targetId: wireId(90), title: summary ? 'Áo OctoFlow' : 'Sản phẩm trong OctoFlow', sku: summary ? 'OCTO-M' : '', eligible: true });
    expect(candidate?.title).not.toContain(wireId(90));
    expect(state.calls.some((call) => call.path.startsWith('/api/v1/products'))).toBe(false);
  });
  it.each([
    ['ONBOARDING_ACTIVE_SESSION', 'active_session'],
    ['ONBOARDING_CONFLICT', 'stale'],
    ['ONBOARDING_STALE_REVISION', 'stale'],
    ['ONBOARDING_CONNECTION_CHANGED', 'stale'],
  ] as const)('keeps scan conflict %s distinct without retrying the create command', async (code, expected) => {
    const { port, signal, state } = await setup();
    state.fail = code;
    await expect(port.start({ shopId: wireShop.id, channelIds: [wireId(11)], idempotencyKey: 'scan-conflict' }, signal)).rejects.toMatchObject({ code: expected });
    expect(state.calls.filter((call) => call.method === 'POST')).toHaveLength(1);
  });
  it('discovers the authenticated shop directory and only resolves its whitelisted channel IDs', async () => {
    const server = wireServer();
    vi.stubGlobal(
      'fetch',
      vi.fn((request: Request) => server.handle(request)),
    );
    const port = createListingReviewPort(loadAuthorizedReviewShops);
    const shops = await port.shops(new AbortController().signal);
    expect(shops).toMatchObject([
      {
        id: wireShop.id,
        canManage: true,
        sources: [
          { channelId: wireId(11), platform: 'lazada' },
          { channelId: wireId(12), platform: 'lazada' },
        ],
      },
    ]);
    expect(server.state.calls.map((call) => call.path)).toEqual([
      '/api/v1/onboarding/shops',
      `/api/v1/channels/${wireId(11)}/settings`,
      `/api/v1/channels/${wireId(12)}/settings`,
    ]);
    expect(server.state.calls.every((call) => call.method === 'GET')).toBe(true);
  });
  it('empty memberships do not trigger channel reads or create fake shops', async () => {
    const server = wireServer();
    server.state.noMembership = true;
    vi.stubGlobal(
      'fetch',
      vi.fn((request: Request) => server.handle(request)),
    );
    const shops = await createListingReviewPort(loadAuthorizedReviewShops).shops(new AbortController().signal);
    expect(shops).toEqual([]);
    expect(server.state.calls).toHaveLength(1);
  });
  it('rechecks effective manage permission immediately before every command', async () => {
    const server = wireServer();
    vi.stubGlobal(
      'fetch',
      vi.fn((request: Request) => server.handle(request)),
    );
    const port = createListingReviewPort(loadAuthorizedReviewShops);
    const signal = new AbortController().signal;
    await port.shops(signal);
    const current = await port.session(wireShop.id, wireSession.id, signal);
    server.state.canManage = false;
    await expect(port.command(refOf(current), 'cancel', 'revoked', signal)).rejects.toMatchObject({
      code: 'permission',
    });
    expect(server.state.calls.some((call) => call.method === 'POST')).toBe(false);
    expect((await port.shops(signal))[0]?.canManage).toBe(false);
  });
  it('roundtrips create-only metadata through decision, server preview and exact approval', async () => {
    const { port, ref, signal, state } = await setup();
    await port.groups(ref, { query: '', status: 'all', page: 1 }, signal);
    const { metadata_override: _none, ...base } = wireChoice;
    const choice = {
      ...base,
      kind: 'create' as const,
      target: null,
      candidate_id: null,
      batch_id: null,
      new_family_key: 'seller-family',
      metadata_override: { name: 'Tên nội bộ do người bán chọn', sku: 'NEW-INTERNAL-M' },
    };
    const saved = await port.decideChoices!(
      ref,
      { action: 'create', choices: [choice], supersedes_ids: [] },
      'metadata',
      signal,
    );
    const page = await port.groups(refOf(saved), { query: '', status: 'all', page: 1 }, signal);
    expect(page.groups[0]?.decision?.choices[0]?.metadata_override).toEqual(choice.metadata_override);
    const preview = await port.preview(refOf(saved), [page.groups[0]!.id], signal);
    expect(preview.changes[0]).toMatchObject({
      title: 'Tên nội bộ do người bán chọn', family: 'seller-family',
      variants: [{sku: 'NEW-INTERNAL-M'}],
    });
    await port.approve(refOf(saved), preview, 'metadata-approve', signal);
    expect(state.calls.find((call) => call.method === 'POST' && call.path.endsWith('/decisions'))?.body).toMatchObject({
      choices: [
        {
          metadata_override: choice.metadata_override,
          metadata_source_id: wireId(31),
          new_family_key: 'seller-family',
        },
      ],
    });
  });
  it('reads without automatic scan/build, then explicitly builds, stages, previews and approves exact decision IDs', async () => {
    const { port, signal, state, ref } = await setup();
    await port.history(wireShop.id, null, signal);
    const initial = await port.groups(ref, { query: '', status: 'all', page: 1 }, signal);
    expect(initial.totalListings).toBe('2');
    expect(initial.groups).toHaveLength(2);
    expect(initial.groups[0]?.listings[0]?.productId).toBe('900719925474099311');
    expect(state.calls.every((call) => call.method === 'GET')).toBe(true);
    const built = await port.buildCandidates!(ref, [wireId(31), wireId(32)], 'build-authored', signal);
    expect(built.revision).toBe('1');
    expect(built.reviewRevision).toBe('2');
    const ready = await port.groups(refOf(built), { query: '', status: 'all', page: 1 }, signal);
    expect(ready.groups).toHaveLength(1);
    expect(ready.groups[0]?.candidates[0]).toMatchObject({
      targetKind: 'snapshot',
      setId: wireId(50),
      scoreKind: 'similarity_not_probability',
    });
    const saved = await savePlan(port, refOf(built), signal);
    expect(saved.reviewRevision).toBe('3');
    const staged = await port.groups(refOf(saved), { query: '', status: 'all', page: 1 }, signal);
    expect(staged.groups[0]?.batchEligible).toBe(true);
    const preview = await port.preview(refOf(saved), [staged.groups[0]!.id], signal);
    expect(preview.wire?.decision_ids).toEqual([wireId(60)]);
    const approved = await port.approve(refOf(saved), preview, 'approve-authored', signal);
    expect(approved.reviewRevision).toBe('4');
    const posts = state.calls.filter((call) => call.method === 'POST');
    expect(posts.map((call) => call.path.split('/review/')[1])).toEqual([
      'candidates/build',
      'decisions',
      'preview',
      'approve',
    ]);
    for (const post of posts) {
      expect(post.csrf).toBe('fixture-csrf');
      expect(post.key).toBeTruthy();
      expect(post.body).not.toHaveProperty('high');
      expect(post.body).not.toHaveProperty('actor_id');
    }
    expect(posts[1]?.body).toEqual({
      shop_id: wireShop.id,
      session_revision: '1',
      review_revision: '2',
      action: 'match',
      choices: [wireChoice],
      supersedes_ids: [],
    });
    expect(posts[3]?.body).toMatchObject({
      session_revision: '1',
      review_revision: '3',
      decision_ids: [wireId(60)],
      preview_id: wireId(70),
      digest: 'a'.repeat(64),
      confirm_catalog_only: true,
    });
    expect(state.calls.some((call) => /untrusted|inventory|catalog\/commit|activate|feedback/.test(call.path))).toBe(
      false,
    );
  });
  it.each([
    ['FEATURE_OFF', 'disabled'],
    ['FORBIDDEN', 'permission'],
    ['REVIEW_EVIDENCE_CHANGED', 'stale'],
    ['REVIEW_IDENTITY_CONFLICT', 'conflict'],
    ['SERVICE_UNAVAILABLE', 'unavailable'],
  ] as const)('maps %s to %s without fixture fallback', async (code, expected) => {
    const { port, signal, state } = await setup();
    state.fail = code;
    await expect(port.session(wireShop.id, wireSession.id, signal)).rejects.toMatchObject({ code: expected });
  });
  it('fails closed for a missing effective-permission bootstrap', async () => {
    const fetch = vi.fn();
    vi.stubGlobal('fetch', fetch);
    const port = createListingReviewPort(async () => []);
    const signal = new AbortController().signal;
    await port.shops(signal);
    await expect(
      port.start(
        {
          shopId: wireShop.id,
          channelIds: [wireId(11)],
          ordersFrom: wireSession.orders_from ?? '',
          ordersTo: wireSession.orders_to ?? '',
          idempotencyKey: 'denied',
        },
        signal,
      ),
    ).rejects.toMatchObject({ code: 'permission' });
    expect(fetch).not.toHaveBeenCalled();
  });
  it('never promotes an ADMIN role or read access to a manage grant', async () => {
    const { port, ref, signal, state } = await setup(false);
    await port.groups(ref, { query: '', status: 'all', page: 1 }, signal);
    await expect(port.buildCandidates!(ref, [wireId(31)], 'denied', signal)).rejects.toMatchObject({
      code: 'permission',
    });
    await expect(port.command(ref, 'cancel', 'denied', signal)).rejects.toMatchObject({ code: 'permission' });
    expect(state.calls.every((call) => call.method === 'GET')).toBe(true);
  });
  it('refreshes effective permissions on session polling', async () => {
    const { port, signal, loadShops } = await setup();
    loadShops.mockResolvedValue([{ ...wireShop, canManage: false }]);
    expect((await port.session(wireShop.id, wireSession.id, signal)).canManage).toBe(false);
  });
  it('rejects changed source generation and independent review revisions', async () => {
    const { port, ref, signal, state } = await setup();
    state.staleScope = true;
    await expect(port.groups(ref, { query: '', status: 'all', page: 1 }, signal)).rejects.toMatchObject({
      code: 'stale',
    });
    state.staleScope = false;
    state.reviewRevision = '2';
    await expect(port.groups(ref, { query: '', status: 'all', page: 1 }, signal)).rejects.toMatchObject({
      code: 'stale',
    });
  });
  it('rejects a preview that returns decisions outside the selected set', async () => {
    const { port, ref, signal, state } = await setup();
    await port.groups(ref, { query: '', status: 'all', page: 1 }, signal);
    const saved = await savePlan(port, ref, signal);
    const groups = await port.groups(refOf(saved), { query: '', status: 'all', page: 1 }, signal);
    state.foreignPreview = true;
    await expect(port.preview(refOf(saved), [groups.groups[0]!.id], signal)).rejects.toMatchObject({ code: 'stale' });
    expect(state.calls.filter((call) => call.path.endsWith('/approve'))).toHaveLength(0);
  });
  it('uses session expected_revision and session scope ID on retry/cancel', async () => {
    const { port, ref, signal, state } = await setup();
    await port.retrySource(ref, wireId(21), 'retry-source', signal);
    expect(state.calls.find((call) => call.path.endsWith('/sources/' + wireId(21) + '/retry'))?.body).toEqual({
      shop_id: wireShop.id,
      expected_revision: '1',
    });
    await port.command({ ...ref, revision: '2' }, 'cancel', 'cancel', signal);
    expect(state.calls.find((call) => call.path.endsWith('/cancel'))?.body).toEqual({
      shop_id: wireShop.id,
      expected_revision: '2',
    });
  });
  it('passes AbortSignal to the authenticated generated client', async () => {
    const controller = new AbortController();
    controller.abort();
    const spy = vi.fn(async (request: Request) => {
      if (request.signal.aborted) throw new DOMException('Aborted', 'AbortError');
      return new Response('{}');
    });
    vi.stubGlobal('fetch', spy);
    await expect(api.getOnboardingSession(wireShop.id, wireSession.id, controller.signal)).rejects.toMatchObject({
      name: 'AbortError',
    });
    expect(spy.mock.calls[0]?.[0].signal.aborted).toBe(true);
  });
});
