import * as api from '../../../api/onboarding';
import { listingPrice } from './listing-price';
import { listProducts, getProduct } from '../../../api/products';
import { getChannelSettings } from '../../../api/channel-operations';
import { ApiRequestError } from '../../../core/api-error';
import type { components } from '../../../api/generated/openapi';
import {
  ReviewError,
  type BatchPreview,
  type Candidate,
  type Listing,
  type ListingReviewPort,
  type ReviewGroup,
  type ReviewPage,
  type ReviewSession,
  type SessionRef,
  type Shop,
  type Source,
} from './listing-review.types';

type CandidatePage = components['schemas']['OnboardingReviewCandidatePage'];
type DecisionPage = components['schemas']['OnboardingReviewDecisionPage'];
export async function loadAuthorizedReviewShops(signal: AbortSignal): Promise<Shop[]> {
  const directory = await api.listOnboardingShops(signal);
  if (!Array.isArray(directory.shops)) throw new ReviewError('failed');
  return Promise.all(
    directory.shops.map(async (item) => {
      const sources = await Promise.all(
        item.channel_ids.map(async (channelId) => {
          const settings = await getChannelSettings(channelId, signal);
          const channel = settings.channel;
          if (channel.id !== channelId || !['shopify', 'woocommerce', 'lazada', 'tiki'].includes(channel.code))
            throw new ReviewError('permission');
          const identity = settings.connector_identity;
          const seller =
            text(identity.seller_name) ??
            text(identity.store_name) ??
            text(identity.shop_domain) ??
            text(identity.seller_id) ??
            `Kết nối ${channelId}`;
          const source: Source = {
            id: channelId,
            channelId,
            name: channel.name,
            seller,
            platform: channel.code as Source['platform'],
            environment: channel.environment,
            canRead: channel.status === 'connected' && settings.connection_state === 'connected',
            reason: channel.status === 'connected' ? null : 'CONNECTION_CHANGED',
          };
          return source;
        }),
      );
      if (typeof item.can_manage !== 'boolean' || new Set(item.channel_ids).size !== item.channel_ids.length)
        throw new ReviewError('permission');
      return { id: item.shop_id, name: item.name, canRead: true, canManage: item.can_manage, sources };
    }),
  );
}
const version = (value: string) => /^[1-9][0-9]{0,19}$/.test(value);
const hardConflict = (reasons: string[]) => reasons.some((code) => /CONFLICT|COMBO|MAPPING_SCHEMA_LIMIT/.test(code));
function metadata(value: unknown): Record<string, unknown> {
  return value && typeof value === 'object' && !Array.isArray(value) ? (value as Record<string, unknown>) : {};
}
function text(value: unknown): string | null {
  return typeof value === 'string' && value !== '' ? value : null;
}
function attribute(snapshot: api.Snapshot, aliases: string[]) {
  return (
    Object.entries(snapshot.attributes ?? {}).find(([name]) =>
      aliases.includes(name.trim().toLocaleLowerCase('vi')),
    )?.[1] ?? null
  );
}
function fail(error: unknown): never {
  if (error instanceof ReviewError) throw error;
  if (error instanceof ApiRequestError) {
    if (error.status === 401 || error.status === 403) throw new ReviewError('permission');
    if (error.status === 404) throw new ReviewError('disabled');
    if (error.code === 'REVIEW_IDENTITY_CONFLICT') throw new ReviewError('conflict');
    if (error.code === 'ONBOARDING_ACTIVE_SESSION') throw new ReviewError('active_session');
    if (error.code === 'ONBOARDING_HISTORY_PROTECTED') throw new ReviewError('history_protected');
    if (error.status === 409) throw new ReviewError('stale');
    if (error.status === 503) throw new ReviewError('unavailable');
  }
  throw new ReviewError('failed');
}
function epochs(ref: SessionRef) {
  if (!version(ref.revision) || !ref.reviewRevision || !version(ref.reviewRevision)) throw new ReviewError('stale');
  return { shop_id: ref.shopId, session_revision: ref.revision, review_revision: ref.reviewRevision };
}
function checkEpochs(ref: SessionRef, page: { session_revision: string; review_revision: string }) {
  const expected = epochs(ref);
  if (page.session_revision !== expected.session_revision || page.review_revision !== expected.review_revision)
    throw new ReviewError('stale');
}
async function allPages<T, P extends { items: T[]; next_after?: string }>(
  read: (after?: string) => Promise<P>,
  verify: (page: P) => void,
) {
  const rows: T[] = [];
  const cursors = new Set<string>();
  let after: string | undefined;
  for (let index = 0; index < 100; index += 1) {
    const page = await read(after);
    verify(page);
    rows.push(...page.items);
    if (!page.next_after) return rows;
    if (cursors.has(page.next_after)) throw new ReviewError('failed');
    cursors.add(page.next_after);
    after = page.next_after;
  }
  // Never claim a truncated catalogue is complete.
  throw new ReviewError('unavailable');
}
function listing(snapshot: api.Snapshot, sourceId: string): Listing {
  const native = metadata(snapshot.raw_allowed?.source_metadata);
  const request = native.identity_kind === 'request';
  return {
    snapshotId: snapshot.snapshot_id,
    runId:snapshot.run_id,
    fingerprint: snapshot.fingerprint,
    sourceId,
    productId: request ? null : snapshot.external_product_id || null,
    variantId: request ? null : snapshot.external_variant_id || null,
    requestId: request ? text(native.request_id) : null,
    sku: snapshot.original_sku || null,
    title: snapshot.title,
    color: attribute(snapshot, ['color', 'colour', 'màu', 'màu sắc', 'color_family']),
    size: attribute(snapshot, ['size', 'kích thước', 'cỡ', 'kích cỡ']),
    price: snapshot.observed_price ?? null,
    currency: snapshot.currency ?? null,
    stock: snapshot.observed_stock ?? null,
    status: snapshot.listing_status,
    observedAt: snapshot.source_at,
    reasons: snapshot.reason_codes ?? [],
    imagePath: null,
    imageReason:
      snapshot.images.find((image) => image.status === 'FALLBACK')?.reason ?? 'Chưa có nguồn ảnh được kiểm soát',
  };
}
function decisionMembers(decision: api.ReviewDecision) {
  return [
    ...new Set(
      decision.choices.flatMap((choice) => [
        ...choice.members,
        ...(choice.target?.kind === 'snapshot' ? [choice.target.id] : []),
      ]),
    ),
  ];
}

/** Bootstrap is supplied only by a reviewed effective-permission contract, never inferred from role. */
export function createListingReviewPort(loadShops: (signal: AbortSignal) => Promise<Shop[]>, autoGroup = false): ListingReviewPort {
  let authorities: Shop[] = [];
  let latest: { ref: SessionRef; listings: Listing[]; groups: ReviewGroup[] } | null = null;
  let snapshotsCache:{key:string;items:Listing[]}|null=null;
  const retainedKeys = new Map<string, string>();
  function authority(shopId: string, write = false) {
    const shop = authorities.find((item) => item.id === shopId);
    if (!shop?.canRead || (write && !shop.canManage)) throw new ReviewError('permission');
    return shop;
  }
  async function permission(shopId: string, signal: AbortSignal, write = false) {
    authorities = await loadShops(signal);
    return authority(shopId, write);
  }
  async function guarded<T>(work: () => Promise<T>): Promise<T> {
    try {
      return await work();
    } catch (error) {
      return fail(error);
    }
  }
  async function current(shopId: string, sessionId: string, signal: AbortSignal): Promise<ReviewSession> {
    authorities = await loadShops(signal);
    const shop = authority(shopId);
    const item = await api.getOnboardingSession(shopId, sessionId, signal);
    if (item.shop_id !== shopId || item.id !== sessionId || !version(item.revision))
      throw new ReviewError('permission');
    const decisions =
      item.status === 'CANCELLED' ? null : await api.listReviewDecisions(sessionId, shopId, undefined, signal);
    if (decisions && (decisions.session_revision !== item.revision || !version(decisions.review_revision)))
      throw new ReviewError('stale');
    const unknown = item.scopes.some(
      (scope) =>
        !shop.sources.some(
          (source) =>
            source.channelId === scope.channel_id &&
            source.platform === scope.platform &&
            source.environment === scope.environment,
        ),
    );
    let stale = unknown || Boolean(item.safe_error_code && /CHANGED|STALE|EXPIRED/.test(item.safe_error_code));
    let emptyCatalog = item.scopes.length > 0;
    const progress = await Promise.all(
      item.scopes.map(async (scope) => {
        const source = shop.sources.find((source) => source.channelId === scope.channel_id);
        const proof =
          source?.canRead && item.status !== 'CANCELLED'
            ? await api.getOnboardingSnapshots(shopId, sessionId, scope.id, undefined, signal)
            : null;
        const changed =
          proof &&
          (proof.status === 'STALE' ||
            proof.scope_id !== scope.id ||
            proof.session_revision !== item.revision ||
            proof.identity_hash !== scope.identity_hash ||
            proof.connection_generation !== scope.connection_generation);
        stale = stale || Boolean(changed);
        const complete = Boolean(proof?.complete && !changed);
        emptyCatalog = emptyCatalog && complete && proof?.items.length === 0 && !proof.next_after;
        return {
          scopeId: scope.id,
          sourceId: source?.id ?? scope.channel_id,
          sourceLabel: `${scope.platform} · ${scope.channel_id}`,
          pages: scope.page_count,
          listings: scope.processed_count,
          status: scope.status,
          complete,
          ordersComplete: proof?.orders_complete ?? false,
          ordersReady: proof?.orders_ready ?? false,
          readAt: scope.heartbeat_at,
          reasons: [
            ...(scope.safe_error_code ? [scope.safe_error_code] : []),
            ...(!source || changed ? ['GENERATION_CHANGED'] : []),
          ],
          canRetry: Boolean(source && !stale && (scope.status === 'BLOCKED' || scope.status === 'PAUSED')),
        };
      }),
    );
    let coreEmpty = false;
    if (emptyCatalog && !stale && item.status === 'REVIEW_READY') {
      try {
        const products = await listProducts({ limit: 1 }, signal);
        coreEmpty = products.items.length === 0 && products.nextCursor === null;
      } catch (error) {
        if (signal.aborted) throw error;
      }
    }
    return {
      id: item.id,
      shopId,
      revision: item.revision,
      reviewRevision: decisions?.review_revision,
      status: item.status,
      updatedAt: item.updated_at,
      ordersFrom: item.orders_from ?? '',
      ordersTo: item.orders_to ?? '',
      canManage: shop.canManage,
      stale,
      coreEmpty,
      catalogEmpty: emptyCatalog,
      progress,
    };
  }
  function cached(ref: SessionRef) {
    if (
      !latest ||
      latest.ref.shopId !== ref.shopId ||
      latest.ref.sessionId !== ref.sessionId ||
      latest.ref.revision !== ref.revision ||
      latest.ref.reviewRevision !== ref.reviewRevision
    )
      throw new ReviewError('stale');
    return latest;
  }
  const port: ListingReviewPort = {
    wireEditing: true,
    shops: (signal) =>
      guarded(async () => {
        authorities = await loadShops(signal);
        return authorities;
      }),
    removeHistory: (ref, key, signal) =>
      guarded(async () => {
        await permission(ref.shopId, signal, true);
        const removed = await api.commandOnboardingSession(ref.sessionId, 'remove',
          { shop_id: ref.shopId, expected_revision: ref.revision }, key, signal);
        if (removed.shop_id !== ref.shopId || removed.id !== ref.sessionId || removed.status !== 'CANCELLED')
          throw new ReviewError('stale');
        if (latest?.ref.sessionId === ref.sessionId) latest = null;
      }),
    history: (shopId, after, signal) =>
      guarded(async () => {
        authority(shopId);
        const page = await api.listOnboardingSessions(
          { shop_id: shopId, limit: 20, ...(after ? { after } : {}) },
          signal,
        );
        if (page.sessions.some((item) => item.shop_id !== shopId)) throw new ReviewError('permission');
        return {
          sessions: page.sessions.map((item) => ({
            id: item.id,
            channelIds: item.scopes.map((scope) => scope.channel_id),
            shopId,
            revision: item.revision,
            status: item.status,
            updatedAt: item.updated_at,
            ordersFrom: item.orders_from ?? '',
            ordersTo: item.orders_to ?? '',
            progress: [],
            canManage: authority(shopId).canManage,
            stale: false,
            coreEmpty: false,
            catalogEmpty: false,
          })),
          next: page.next_after ?? null,
        };
      }),
    session: (shopId, sessionId, signal) => guarded(() => current(shopId, sessionId, signal)),
    start: (input, signal) =>
      guarded(async () => {
        const shop = await permission(input.shopId, signal, true);
        if (
          !input.channelIds.length ||
          new Set(input.channelIds).size !== input.channelIds.length ||
          input.channelIds.some((id) => !shop.sources.some((source) => source.channelId === id && source.canRead))
        )
          throw new ReviewError('permission');
        const result = await api.createOnboardingSession(
          {
            shop_id: input.shopId,
            channel_ids: input.channelIds,
            ...(autoGroup ? { auto_group: true } : {}),
          },
          input.idempotencyKey,
          signal,
        );
        return current(input.shopId, result.id, signal);
      }),
    grouping: !autoGroup ? undefined : (ref,action,key,signal)=>guarded(async()=>{
      await permission(ref.shopId,signal,true);
      await api.controlGrouping(ref.sessionId,{...epochs(ref),action},key,signal);
      return current(ref.shopId,ref.sessionId,signal);
    }),
    command: (ref, action, key, signal) =>
      guarded(async () => {
        await permission(ref.shopId, signal, true);
        const result = await api.commandOnboardingSession(
          ref.sessionId,
          action,
          { shop_id: ref.shopId, expected_revision: ref.revision },
          key,
          signal,
        );
        if (result.shop_id !== ref.shopId || result.id !== ref.sessionId) throw new ReviewError('permission');
        return current(ref.shopId, ref.sessionId, signal);
      }),
    retrySource: (ref, scopeId, key, signal) =>
      guarded(async () => {
        await permission(ref.shopId, signal, true);
        const result = await api.retryOnboardingSource(
          ref.sessionId,
          scopeId,
          { shop_id: ref.shopId, expected_revision: ref.revision },
          key,
          signal,
        );
        if (result.scope_id !== scopeId) throw new ReviewError('permission');
        return current(ref.shopId, ref.sessionId, signal);
      }),
    groups: (ref, query, signal) =>
      guarded(async () => {
        latest = null;
        const shop = await permission(ref.shopId, signal);
        epochs(ref);
        const session = await api.getOnboardingSession(ref.shopId, ref.sessionId, signal);
        if (session.shop_id !== ref.shopId || session.id !== ref.sessionId || session.revision !== ref.revision)
          throw new ReviewError('stale');
        const listings: Listing[] = [];
        for (const scope of session.scopes) {
          const source = shop.sources.find(
            (item) =>
              item.channelId === scope.channel_id &&
              item.platform === scope.platform &&
              item.environment === scope.environment,
          );
          if (!source?.canRead) throw new ReviewError('permission');
          const proof=await api.getOnboardingSnapshots(ref.shopId,ref.sessionId,scope.id,undefined,signal);
          if (!proof.complete) continue;
          if(proof.session_revision!==ref.revision||proof.scope_id!==scope.id||proof.connection_generation!==scope.connection_generation||proof.identity_hash!==scope.identity_hash||proof.status==='STALE') throw new ReviewError('stale');
          const cacheKey=JSON.stringify([ref.shopId,ref.sessionId,ref.revision,session.scopes.map(s=>[s.id,s.channel_id,s.connection_generation,s.identity_hash])]);
          if(snapshotsCache?.key===cacheKey&&proof.run_id&&snapshotsCache.items.some(row=>row.sourceId===source.id&&row.runId===proof.run_id)){
            listings.push(...snapshotsCache.items.filter(row=>row.sourceId===source.id&&row.runId===proof.run_id));
            continue;
          }
          const snapshots = await allPages<api.Snapshot, api.SnapshotPage>(
            (after) => api.getOnboardingSnapshots(ref.shopId, ref.sessionId, scope.id, after, signal),
            (page) => {
              if (
                page.scope_id !== scope.id ||
                page.session_revision !== ref.revision ||
                page.connection_generation !== scope.connection_generation ||
                page.identity_hash !== scope.identity_hash ||
                page.status === 'STALE'
              )
                throw new ReviewError('stale');
            },
          );
          listings.push(...snapshots.map((snapshot) => listing(snapshot, source.id)));
        }
        if(session.status==='REVIEW_READY')snapshotsCache={key:JSON.stringify([ref.shopId,ref.sessionId,ref.revision,session.scopes.map(s=>[s.id,s.channel_id,s.connection_generation,s.identity_hash])]),items:listings};
        let grouping:CandidatePage['grouping'];
        let suggested: components['schemas']['OnboardingReviewGroup'][] = [];
        const candidates = await allPages<api.ReviewCandidate, CandidatePage>(
          async (after) => {
            const page = await api.listReviewCandidates(
              ref.sessionId,
              { shop_id: ref.shopId, limit: 100, ...(after ? { after } : {}) },
              signal,
            );
            if (!after) {suggested = page.groups;grouping=page.grouping;}
            return page;
          },
          (page) => checkEpochs(ref, page),
        );
        const decisions = await allPages<api.ReviewDecision, DecisionPage>(
          (after) => api.listReviewDecisions(ref.sessionId, ref.shopId, after, signal),
          (page) => checkEpochs(ref, page),
        );
        const byId = new Map(listings.map((item) => [item.snapshotId, item]));
        const projectCandidates = (ids: string[]) =>
          candidates
            .filter((candidate) => ids.includes(candidate.source_id) && candidate.target)
            .map((candidate): Candidate => {
              const source = byId.get(candidate.source_id);
              const target = candidate.target?.kind === 'snapshot' ? byId.get(candidate.target.id) : null;
              if (
                !source ||
                source.fingerprint !== candidate.source_fingerprint ||
                (candidate.target?.kind === 'snapshot' &&
                  (!target || target.fingerprint !== candidate.target_fingerprint))
              )
                throw new ReviewError('stale');
              return {
                id: candidate.id,
                setId: candidate.batch_id,
                sourceId: candidate.source_id,
                targetId: candidate.target!.id,
                targetKind: candidate.target!.kind,
                channelLabel: target ? authority(ref.shopId).sources.find((source) => source.id === target.sourceId)?.name ?? 'Kênh bán' : 'OctoFlow',
                title: target?.title ?? candidate.target_product?.title ?? 'Sản phẩm trong OctoFlow',
                sku: target?.sku ?? candidate.target_product?.sku ?? '',
                color: target?.color ?? candidate.target_product?.color ?? null,
                size: target?.size ?? candidate.target_product?.size ?? null,
                rank: 0,
                scores: candidate.score === null ? [] : [{ method: candidate.method, value: candidate.score }],
                scoreKind: candidate.score_kind,
                modelVersion: candidate.model_version,
                reasons: candidate.reason_codes,
                eligible: !hardConflict(candidate.reason_codes) && candidate.outcome !== 'NEEDS_VERIFICATION',
                fingerprint: candidate.target_fingerprint || null,
              };
            });
        const canGroup = (row: Listing) => Boolean(row.sku?.trim() && row.productId && row.variantId && !row.requestId && !hardConflict(row.reasons) &&
          (!/draft|request/i.test(row.status) || (row.status === 'DRAFT' && shop.sources.some(s=>s.id===row.sourceId && s.platform==='shopify'))));
        const groups: ReviewGroup[] = [];
        const assigned = new Set<string>();
        function add(
          id: string,
          ids: string[],
          reasons: string[],
          decision?: api.ReviewDecision,
          target?: components['schemas']['OnboardingReviewTarget'] | null,
          metadataSourceId?: string,
        ) {
          const members = ids.map((id) => {
            const row = byId.get(id);
            if (!row) throw new ReviewError('stale');
            return row;
          });
          reasons = [...new Set([...reasons, ...members.flatMap((row) => row.reasons)])];
          const conflicts = hardConflict(reasons);
          const writable = members.every(canGroup) && !conflicts;
          const related = candidates.filter((row) => ids.includes(row.source_id));
          const row: ReviewGroup = {
            id,
            title: decision?.choices[0]?.metadata_override?.name || [...new Set(members.map(row => row.title))].join(' / '),
            listings: members,
            candidates: projectCandidates(ids),
            status: decision?.choices.every((choice) => choice.kind === 'skip')
              ? 'skipped'
              : conflicts
                ? 'conflict'
                : decision?.status === 'APPROVED'
                  ? 'approved'
                  : related.some((row) => row.outcome === 'VERIFIED_EXISTING')
                    ? 'linked'
                    : related.some((row) => row.outcome === 'NO_CANDIDATES')
                      ? 'no_match'
                      : 'review',
            reasons,
            aiAvailable: related.some((row) => row.score_kind === 'calibrated_sampled_pair_probability'),
            canDecide: writable,
            canCreate: writable,
            canSplit: Boolean(decision && ids.length > 1),
            batchEligible: decision?.status === 'DRAFT',
            decisionLabel: decision ? `${({match:'Liên kết',create:'Tạo mới',skip:'Bỏ qua',split:'Tách nhóm'} as Record<string,string>)[decision.action] ?? 'Đã chọn'} · ${decision.status === 'APPROVED' ? 'Đã xác nhận' : 'Chờ xác nhận'}` : null,
            decision,
            suggestedTarget: target,
            metadataSourceId,
          };
          groups.push(row);
          ids.forEach((id) => assigned.add(id));
        }
        for (const decision of decisions.filter((row) => row.status !== 'SUPERSEDED'))
          add(`decision:${decision.id}`, decisionMembers(decision), [], decision);
        const reserved = new Set(assigned);
        for (const candidate of candidates)
          if (candidate.outcome === 'VERIFIED_EXISTING' || candidate.reason_codes.includes('PRIOR_LINK_REQUIRES_VERIFICATION'))
            reserved.add(candidate.source_id);
        const proposals:string[][]=[];
        const finished=grouping?.state==='ready'||grouping?.state==='partial';
        const existing=new Set(grouping?.existing);
        const check=new Set(grouping?.check);
        const missingSku = listings.filter(row => check.has(row.snapshotId) &&
          !existing.has(row.snapshotId) && !reserved.has(row.snapshotId) && !row.sku?.trim() &&
          row.productId && row.variantId && !row.requestId && !hardConflict(row.reasons));
        const serverPage=finished&&grouping?.version?await api.listProductGroups(ref.sessionId,{...epochs(ref),q:query.query,status:query.status,page:query.page,version:grouping.version},signal):null;
        const visible=serverPage?new Map(serverPage.rows.map(row=>[row.decision?'decision:'+row.decision:row.lines[0]?.[0],row])):null;
        if(finished){
          for(const id of [...existing,...check])reserved.add(id);
          for(const family of grouping?.families??[]){
            const rows=family.map(line=>line.filter(id=>!reserved.has(id))).filter(line=>line.length);
            if(!rows.length) continue;
            const ids=rows.flat();
            proposals.push(...rows.filter(row=>row.length>1));
            if(visible&&!visible.has(ids[0])){ids.forEach(id=>assigned.add(id));continue;}
            if(ids.some(id=>assigned.has(id))||new Set(ids).size!==ids.length)throw new ReviewError('stale');
            add('family:'+ids[0],ids,[]);
            const group=groups.at(-1)!;
            if(group.canCreate)group.anchors=rows.map(row=>row[0]!);
            group.title=group.listings[0]!.title;
            const uncertain=rows.some(row=>row.length===1&&grouping?.options?.[row[0]!]?.length);
            group.status=!group.canCreate?'conflict':uncertain?'review':rows.some(row=>row.length>1)?'suggested':grouping?.state==='partial'?'review':'no_match';
            if(visible?.get(ids[0])?.status==='review')group.status='review';
          }
        }
        if(!finished)for (const group of suggested)
          if (group.members.every((id) => !assigned.has(id)))
            add(
              `suggestion:${group.members.join(':')}`,
              group.members,
              group.reason_codes,
              undefined,
              group.target,
              group.metadata_source_id,
            );
        for (const row of listings)
          if (!assigned.has(row.snapshotId)&&(!visible||visible.has(row.snapshotId))) {
            add(`source:${row.snapshotId}`, [row.snapshotId], row.reasons);
            const item=groups.at(-1)!;
            if(existing.has(row.snapshotId)||check.has(row.snapshotId)){
              item.canCreate=false;
              if(item.status!=='linked')item.status=!row.sku?'conflict':'possible';
            }
          }
        if(finished){
          const order=(g:ReviewGroup)=>g.decision?0:g.status==='suggested'?1:g.status==='review'?2:g.status==='no_match'?3:4;
          groups.sort((a,b)=>order(a)-order(b));
        }
        signal.throwIfAborted();
        latest = { ref: { ...ref }, listings, groups };
        const filtered = groups.filter(
          (group) =>
            (query.status === 'all' || group.status === query.status) &&
            (!query.query ||
              `${group.title} ${group.listings.map((row) => row.title+" "+row.sku).join(' ')}`
                .toLocaleLowerCase('vi')
                .includes(query.query.toLocaleLowerCase('vi'))),
        );
        const size = 16;
        const totalPages = Math.max(1, Math.ceil((serverPage?.count??filtered.length) / size));
        const page = Math.min(query.page, totalPages);
        const result: ReviewPage = {
          grouping,
          saved:groups.filter(g=>g.decision),
          productPool: {
            missingSku,
            options:finished?grouping?.options??{}:undefined,
            unavailable: candidates.filter(row=>row.outcome==='AI_UNAVAILABLE' || row.reason_codes.includes('AI_UNAVAILABLE')).map(row=>row.source_id),
            listings: listings.filter(row => !reserved.has(row.snapshotId) && canGroup(row)),
            suggestions: finished?proposals:suggested.filter(g => !g.target).map(g=>g.members),
            candidates: groups.flatMap(group => group.candidates).filter(c=>c.targetKind==='snapshot' && c.eligible),
          },
          sessionId: ref.sessionId,
          revision: ref.revision,
          reviewRevision: ref.reviewRevision,
          groups: serverPage?serverPage.rows.map(row=>{
            const g=groups.find(g=>row.decision?g.decision?.id===row.decision:g.listings[0]?.snapshotId===row.lines[0]?.[0]);
            if(!g)throw new ReviewError('stale');
            return g;
          }):filtered.slice((page - 1) * size, page * size),
          page,
          totalPages,
          totalGroups: String(serverPage?.count??groups.length),
          totalListings: String(listings.length),
        };
        return result;
      }),
    buildCandidates: (ref, sourceIds, key, signal, newProduct = false) =>
      guarded(async () => {
        await permission(ref.shopId, signal, true);
        const data = cached(ref);
        if (
          !sourceIds.length ||
          sourceIds.length > 16 ||
          new Set(sourceIds).size !== sourceIds.length ||
          sourceIds.some((id) => !data.listings.some((row) => row.snapshotId === id))
        )
          throw new ReviewError('stale');
        const result = await api.buildReviewCandidates(
          ref.sessionId,
          { ...epochs(ref), source_ids: sourceIds, ...(newProduct ? { new_product: true } : {}) },
          key,
          signal,
        );
        if (result.session_revision !== ref.revision) throw new ReviewError('stale');
        latest = null;
        const session = await current(ref.shopId, ref.sessionId, signal);
        if (newProduct && (session.stale || session.revision !== result.session_revision || session.reviewRevision !== result.review_revision))
          throw new ReviewError('stale');
        return session;
      }),
    searchCore: (ref, query, signal) =>
      guarded(async () => {
        await permission(ref.shopId, signal);
        epochs(ref);
        const page = await listProducts({ q: query, limit: 25 }, signal);
        const matches: Candidate[] = [];
        for (const product of page.items) {
          const detail = await getProduct(product.id, signal);
          for (const variant of detail.variants)
            if (
              variant.is_active &&
              matches.length < 5 &&
              `${detail.name} ${variant.sku}`.toLocaleLowerCase('vi').includes(query.toLocaleLowerCase('vi'))
            )
              matches.push({
                id: `manual:${variant.id}`,
                setId: '',
                targetId: variant.id,
                targetKind: 'core',
                title: detail.name,
                sku: variant.sku,
                color: variant.color ?? null,
                size: variant.size ?? null,
                rank: 0,
                scores: [],
                reasons: [],
                eligible: true,
                fingerprint: null,
              });
          if (matches.length >= 5) break;
        }
        return matches;
      }),
    lookupCore: (ref, variantId, signal) =>
      guarded(async () => {
        await permission(ref.shopId, signal);
        epochs(ref);
        let cursor: string | undefined;
        const seen = new Set<string>();
        for (let count = 0; count < 10; count += 1) {
          const page = await listProducts({ limit: 100, ...(cursor ? { cursor } : {}) }, signal);
          for (const product of page.items) {
            const detail = await getProduct(product.id, signal);
            const variant = detail.variants.find((row) => row.id === variantId);
            if (variant)
              return {
                id: `manual:${variant.id}`,
                setId: '',
                targetId: variant.id,
                targetKind: 'core',
                title: detail.name,
                sku: variant.sku,
                color: variant.color ?? null,
                size: variant.size ?? null,
                rank: 0,
                scores: [],
                reasons: [],
                eligible: variant.is_active,
                fingerprint: null,
                core: {
                  productId: product.id,
                  currency: detail.currency,
                  price:
                    variant.price_minor === null || variant.price_minor === undefined
                      ? null
                      : String(variant.price_minor),
                  stock: variant.on_hand,
                  barcode: variant.barcode ?? null,
                },
              };
          }
          if (!page.nextCursor || seen.has(page.nextCursor)) break;
          seen.add(page.nextCursor);
          cursor = page.nextCursor;
        }
        throw new ReviewError('unavailable');
      }),
    decide: async () => {
      throw new ReviewError('conflict');
    },
    decideChoices: (ref, draft, key, signal) =>
      guarded(async () => {
        await permission(ref.shopId, signal, true);
        cached(ref);
        const result = await api.saveReviewDecision(ref.sessionId, { ...epochs(ref), ...draft }, key, signal);
        if (result.session_revision !== ref.revision) throw new ReviewError('stale');
        latest = null;
        return current(ref.shopId, ref.sessionId, signal);
      }),
    preview: (ref, groupIds, signal) =>
      guarded(async () => {
        await permission(ref.shopId, signal, true);
        const data = cached(ref);
        const decisionIds = groupIds.map((id) => {
          const group = data.groups.find((group) => group.id === id);
          if (!group?.decision || group.decision.status !== 'DRAFT') throw new ReviewError('stale');
          return group.decision.id;
        });
        if(decisionIds.length>32||data.groups.filter(g=>groupIds.includes(g.id)).reduce((n,g)=>n+g.listings.length,0)>64)throw new ReviewError('conflict');
        const body = { ...epochs(ref), decision_ids: decisionIds };
        const keyId = JSON.stringify(body);
        const key = retainedKeys.get(keyId) ?? crypto.randomUUID();
        retainedKeys.set(keyId, key);
        const result = await api.previewReviewDecisions(ref.sessionId, body, key, signal);
        retainedKeys.delete(keyId);
        checkEpochs(ref, result);
        if (
          result.decision_ids.length !== decisionIds.length ||
          new Set(result.decision_ids).size !== decisionIds.length ||
          result.decision_ids.some((id) => !decisionIds.includes(id))
        )
          throw new ReviewError('stale');
        const preview: BatchPreview = {
          sessionId: ref.sessionId,
          revision: ref.revision,
          groupIds,
          digest: result.digest,
          expiresAt: result.expires_at,
          blockers: [],
          wire: result,
          changes: result.changes.map(choice => {
            const core = choice.target?.kind === 'core';
            const skip = choice.kind === 'skip';
            const ids = [...new Set([...choice.members,
              ...(choice.target?.kind === 'snapshot' ? [choice.target.id] : [])])];
            const rows = ids.map(id => {
              const row = data.listings.find(item => item.snapshotId === id);
              if (!row) throw new ReviewError('stale');
              return row;
            });
            const source = rows.find(row => row.snapshotId === choice.metadata_source_id) ?? rows[0];
            const priced = choice.price_source_id ? rows.find(row => row.snapshotId === choice.price_source_id) : source;
            if (choice.price_source_id && !priced) throw new ReviewError('stale');
            const target = core ? data.groups.flatMap(group => group.candidates)
              .find(candidate => candidate.targetId === choice.target?.id) : undefined;
            const fields: Record<string, string> = { color:'Màu', size:'Cỡ', brand:'Thương hiệu', model:'Mẫu', pack:'Số lượng', gtin:'Mã vạch' };
            const value = (field: 'color' | 'size') => target?.[field] || source?.[field] ||
              choice.verifications.find(v => v.snapshot_id === source?.snapshotId && v.name === field)?.raw || '';
            return {
              family: choice.new_family_key,
              title: choice.metadata_override?.name || target?.title || (core ? 'Sản phẩm đã chọn' : source?.title) || 'Bản đăng đã chọn',
              action: skip ? 'Bỏ qua' : core ? 'Liên kết với sản phẩm có sẵn' : 'Tạo mới',
              info: [], notes: [],
              variants: skip ? [] : [{
                sku: choice.metadata_override?.sku || target?.sku || (core ? '' : source?.sku) || '',
                color: value('color'), size: value('size'),
                ...(!core && priced ? { price: listingPrice(priced),
                  details: ['Giá từ ' + (authority(ref.shopId).sources.find(s => s.id === priced.sourceId)?.name ?? 'kênh đã chọn')] } : {}),
              }],
              channels: rows.map(row => ({
                name: authority(ref.shopId).sources.find(s => s.id === row.sourceId)?.name ?? 'Kênh bán',
                title: row.title, sku: row.sku ?? '',
                note: choice.verifications
                  .filter(v => v.snapshot_id === row.snapshotId)
                  .filter(v => v.system || !['color','size'].includes(v.name) ||
                    v.raw !== value(v.name as 'color' | 'size'))
                  .map(v => [fields[v.name], v.raw, v.system].filter(Boolean).join(' ')).join(' · '),
              })),
            };
          }),
        };
        return preview;
      }),
    approve: (ref, preview, key, signal) =>
      guarded(async () => {
        await permission(ref.shopId, signal, true);
        const data = cached(ref);
        if (
          !preview.wire ||
          preview.sessionId !== ref.sessionId ||
          preview.revision !== ref.revision ||
          !Number.isFinite(Date.parse(preview.expiresAt)) ||
          Date.parse(preview.expiresAt) <= Date.now() ||
          preview.expiresAt !== preview.wire.expires_at ||
          preview.digest !== preview.wire.digest ||
          preview.groupIds.some((id) => !data.groups.some((group) => group.id === id))
        )
          throw new ReviewError('stale');
        checkEpochs(ref, preview.wire);
        const result = await api.approveReviewDecisions(
          ref.sessionId,
          {
            ...epochs(ref),
            decision_ids: preview.wire.decision_ids,
            preview_id: preview.wire.id,
            digest: preview.digest,
            confirm_catalog_only: true,
          },
          key,
          signal,
        );
        if (
          !result.catalog_only ||
          result.decision_ids.length !== preview.wire.decision_ids.length ||
          new Set(result.decision_ids).size !== result.decision_ids.length ||
          result.decision_ids.some((id) => !preview.wire!.decision_ids.includes(id))
        )
          throw new ReviewError('failed');
        latest = null;
        return current(ref.shopId, ref.sessionId, signal);
      }),
  };
  return port;
}
