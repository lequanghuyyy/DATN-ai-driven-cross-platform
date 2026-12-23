import { useEffect, useState, type Dispatch, type SetStateAction } from 'react';
import { familySources } from './NewProductReview';
import { Button } from '../../../components/ui/Button';
import { Input } from '../../../components/ui/Input';
import { Select } from '../../../components/ui/Select';
import { Pagination } from '../../../components/ui/Pagination';
import { reasonText, reviewLabels } from './listing-review.adapter';
import { listingReviewGroupsStyles as styles, reviewStatusStyles } from './listing-review-groups.styles';
import type { ReviewGroup, ReviewPage, ReviewQuery, Shop } from './listing-review.types';
interface Props {
  page: ReviewPage;
  query: ReviewQuery;
  shop: Shop;
  busy: boolean;
  loading: boolean;
  editable: boolean;
  selected: string[];
  setSelected: Dispatch<SetStateAction<string[]>>;
  setQuery: Dispatch<SetStateAction<ReviewQuery>>;
  setEditor: (group: ReviewGroup) => void;
  onPreview: () => void;
  wireEditing?: boolean;
  onGroup?: (ids:string[])=>void;
  onBuild?: (group: ReviewGroup) => void;
  metrics: { current: { edits: number; elapsed: number } };
}
export function ListingReviewGroups({
  page,
  query,
  shop,
  busy,
  loading,
  editable,
  selected,
  setSelected,
  setQuery,
  setEditor,
  onPreview,
  wireEditing = false,
  onGroup,
  onBuild,
}: Props) {
  const [searchText, setSearchText] = useState(query.query);
  useEffect(()=>setSearchText(query.query),[query.query]);
  return (
    <section aria-label="Nhóm biến thể" className="space-y-4">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <h3 className="font-display text-lg font-bold">
          {page.grouping ? (query.query||query.status!=='all'?`${page.totalGroups} kết quả`: `${page.totalGroups} nhóm · ${page.totalListings} bản đăng`) : query.query && page.productPool ? 'Kết quả tìm kiếm' : `${page.totalGroups} nhóm biến thể · ${page.totalListings} bản đăng`}
        </h3>
        <p className="text-caption text-graphite">{page.grouping?'Kiểm tra các cỡ và kênh bán trước khi lưu nhóm.':onGroup ? 'Chọn “Gom sản phẩm” để tìm cùng mẫu trên kênh khác.' : 'Không có nhóm được chọn sẵn.'}</p>
      </div>
      <form
        className="grid items-end gap-3 sm:grid-cols-[minmax(0,1fr)_minmax(10rem,auto)_auto]"
        onSubmit={(event) => {
          event.preventDefault();
          if (!busy)
            setQuery((current) => ({
              ...current,
              query: searchText.trim(),
              page: 1,
            }));
        }}
      >
        <div className="min-w-0 flex-1">
          <Input
            label="Tìm tên hoặc mã sản phẩm"
            value={searchText}
            disabled={busy}
            onChange={(event) => setSearchText(event.target.value)}
          />
        </div>
        <Select
          label="Trạng thái nhóm"
          value={query.status}
          disabled={busy}
          onChange={(event) =>
            setQuery((current) => ({
              ...current,
              status: event.target.value as ReviewQuery['status'],
              page: 1,
            }))
          }
        >
          <option value="all">Tất cả</option>
          {Object.entries(reviewLabels).map(([value, label]) => (
            <option value={value} key={value}>
              {label}
            </option>
          ))}
        </Select>
        <Button type="submit" variant="secondary" disabled={busy}>
          Tìm
        </Button>
      </form>
      {!page.groups.length ? (
        <p role="status">Không có nhóm phù hợp bộ lọc. Không tạo dữ liệu từ kết quả trống.</p>
      ) : null}
      <div className={styles.list}>
        <div className={styles.header} aria-hidden="true">
          <span className={styles.headerProduct}>Sản phẩm / biến thể</span>
          <span>Kênh bán</span>
          <span>Trạng thái</span>
          <span className={styles.headerActions}>Thao tác</span>
        </div>
        <ul className={styles.rows} aria-label="Danh sách nhóm biến thể" aria-busy={busy || loading}>
          {page.groups.map((group) => {
            const sources = shop.sources.filter((source) =>
              group.listings.some((listing) => listing.sourceId === source.id),
            );
            const skus = [...new Set(group.listings.flatMap((listing) => listing.sku ? [listing.sku] : []))];
            const skuLabel = skus.length
              ? `${skus.slice(0, 2).join(' · ')}${skus.length > 2 ? ` · +${skus.length - 2} mã` : ''}`
              : 'Chưa có SKU';
            const options = [...new Set(group.listings.flatMap((listing) => {
              const value = [listing.color, listing.size].filter(Boolean).join(' / ');
              return value ? [value] : [];
            }))].join(' · ');
            const listing = group.listings.length === 1 ? group.listings[0] : undefined;
            const details = [
              group.anchors ? group.anchors.length+' biến thể' : options,
              group.listings.length > 1 ? `${group.listings.length} bản đăng` : '',
              listing?.stock != null ? `Tồn trên kênh: ${listing.stock}` : '',
            ].filter(Boolean).join(' · ');
            const reasons = [...new Set(group.reasons.filter(code=>!group.anchors||code!=='STOCK_UNKNOWN').map(reasonText))];
            const pool=page.productPool;
            const anchor=group.listings.find(row=>pool?.listings.some(item=>item.snapshotId===row.snapshotId));
            const siblings=group.anchors ? group.anchors.flatMap(id=>pool?.listings.filter(row=>row.snapshotId===id)??[]) : pool && anchor && onGroup ? familySources(pool,anchor) : [];

            return (
              <li key={group.id}>
                <article className={styles.row}>
                  {page.grouping&&!group.batchEligible?<span aria-hidden="true" className={styles.selection}>·</span>:<label className={styles.selection}>
                    <input
                      type="checkbox"
                      className={styles.checkbox}
                      aria-label={`Chọn nhóm ${group.title}`}
                      disabled={
                        !editable ||
                        !group.batchEligible ||
                        (!wireEditing && (!group.canDecide || group.status === 'conflict'))
                      }
                      checked={selected.includes(group.id)}
                      onChange={() => setSelected((current) =>
                        current.includes(group.id) ? current.filter((id) => id !== group.id) : [...current, group.id],
                      )}
                    />
                  </label>}
                  <div className={styles.product}>
                    <h4 className={styles.title} title={group.title}>{group.title}</h4>
                    <p className={styles.sku} title={skus.join(' · ')}>{skuLabel}</p>
                    {details ? <p className={styles.attributes} title={details}>{details}</p> : null}
                  </div>
                  <div className={styles.details}>
                    <div className={styles.channels}>
                      {sources.map((source) => (
                        <span key={source.id} className={styles.channel} title={`${source.name} · ${source.seller}`}>
                          {source.name}
                        </span>
                      ))}
                      {!sources.length ? <span className={styles.note}>Chưa rõ kênh bán</span> : null}
                    </div>
                    <div className={styles.statusCell}>
                      <span className={`${styles.status} ${reviewStatusStyles[group.status]}`}>
                        {group.anchors&&group.status==='no_match'?'Chưa thấy bản trùng':reviewLabels[group.status]}
                      </span>
                      {!group.decision && group.listings.some(row=>!row.sku?.trim()) ? <p className={styles.note}>Thiếu mã trên kênh</p> : reasons.length ? (
                        <p className={styles.note} title={reasons.join(' ')}>{reasons.length} lưu ý khi đối chiếu</p>
                      ) : group.decisionLabel ? (
                        <p className={styles.note} title={group.decisionLabel}>{group.decisionLabel}</p>
                      ) : null}
                    </div>
                  </div>
                  <div className={styles.actions}>
                     {group.anchors ? (
                      <Button size="sm" disabled={!editable||!group.canCreate||siblings.length!==group.anchors.length} aria-label={'Xem nhóm '+group.title} onClick={()=>onGroup?.(group.anchors!)}>Xem nhóm</Button>
                    ) : onGroup && siblings.length>0 && siblings.length<=8 && !group.decision && (
                      <Button size="sm" disabled={!editable} aria-label={'Gom sản phẩm '+group.title+' · '+anchor?.sku}
                        onClick={()=>onGroup(siblings.map(item=>item.snapshotId))}>Gom sản phẩm</Button>
                    )}
                    {group.anchors && <details className="text-caption"><summary className="cursor-pointer text-graphite">Đã có trong OctoFlow?</summary>
                      {group.listings.map(item=><Button key={item.snapshotId} size="sm" variant="ghost" disabled={!editable} onClick={()=>setEditor({...group,anchors:undefined,listings:[item],title:item.title,canCreate:false,metadataSourceId:item.snapshotId,candidates:group.candidates.filter(c=>c.sourceId===item.snapshotId)})}>Liên kết {item.sku}</Button>)}
                    </details>}
                    {!group.anchors && <Button size="sm" variant="secondary" disabled={busy || loading}
                      aria-label={`Xem và đối chiếu ${group.title}`} onClick={() => setEditor(group)}>
                      Đối chiếu
                    </Button>}
                    {onBuild && !group.anchors && (!onGroup || !siblings.length || siblings.length>8) ? (
                      <Button size="sm" variant="ghost" disabled={!editable || group.listings.length > 16}
                        aria-label={`Tìm sản phẩm tương ứng ${group.title}`} onClick={() => onBuild(group)}>
                        Tìm gợi ý
                      </Button>
                    ) : null}
                  </div>
                </article>
              </li>
            );
          })}
        </ul>
      </div>
      <Pagination
        page={page.page}
        totalPages={page.totalPages}
        onPageChange={(value) => {
          if (!busy) setQuery((current) => ({ ...current, page: value }));
        }}
      />
      {(!onGroup || (page.saved??page.groups).some(group=>group.batchEligible)) && <>
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-card bg-surface-container-low p-4">
        <p>Đã chọn {selected.length} nhóm{page.saved?'':' trên trang đang xem'}.</p>
        {selected.length>0&&<Button variant="ghost" onClick={()=>setSelected([])}>Bỏ chọn</Button>}
        <Button disabled={!editable || !selected.length || selected.length>32 || (page.saved??page.groups).filter(g=>selected.includes(g.id)).reduce((n,g)=>n+g.listings.length,0)>64} onClick={onPreview}>
          {page.grouping?'Xem trước nhóm đã chọn':'Xem trước lô duyệt'} ({selected.length})
        </Button>
      </div>
      <p className="text-caption text-graphite">
        Mỗi lượt tối đa 32 nhóm và 64 bản đăng. Xem trước chưa nhập sản phẩm.
      </p>
      </>}
    </section>
  );
}
