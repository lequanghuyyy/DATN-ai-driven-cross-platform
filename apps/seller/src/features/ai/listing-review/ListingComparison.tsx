import { useState } from 'react';
import { Button } from '../../../components/ui/Button';
import { Input } from '../../../components/ui/Input';
import { Select } from '../../../components/ui/Select';
import { Modal } from '../../../components/ui/Modal';
import { reasonText, listingStatusLabel, reviewLabels, safeImagePath } from './listing-review.adapter';
import type { Candidate, DecisionInput, Listing, ReviewGroup, Source } from './listing-review.types';
import { reviewProductStyles as styles } from './review-product.styles';
import { ReviewProductNotices } from './ReviewProductNotices';

export function ListingEvidence({ listing, source }: { listing: Listing; source?: Source }) {
  const image = safeImagePath(listing.imagePath);
  return (
    <article className={styles.card}>
      {image ? <img src={image} alt={listing.title} className={styles.image} /> : null}
      <div className={styles.content}>
        <div className={styles.heading}>
          <p className={styles.source} title={source?.seller}>{source?.name ?? 'Kênh bán'}</p>
          <span className={styles.status}>{listingStatusLabel(listing.status)}</span>
        </div>
        <h4 className={styles.title}>{listing.title}</h4>
        <p className={styles.attributes}>
          <span className="font-mono">{listing.sku || 'Chưa có mã SKU'}</span>
          {[listing.color, listing.size].filter(Boolean).length ? ` · ${[listing.color, listing.size].filter(Boolean).join(' / ')}` : ''}
        </p>
        <dl className={styles.values}>
          <div className={styles.value}><dt className={styles.label}>Giá bán</dt><dd>{listing.price === null ? 'Chưa rõ' : `${listing.price} ${listing.currency ?? ''}`}</dd></div>
          <div className={styles.value}><dt className={styles.label}>Tồn trên kênh</dt><dd>{listing.stock ?? 'Chưa rõ'}</dd></div>
        </dl>
      </div>
    </article>
  );
}

type Draft = Pick<DecisionInput, 'action' | 'target' | 'metadata' | 'splitSnapshotIds'>;
export function DecisionEditor({
  group,
  sources,
  disabled,
  search,
  save,
  close,
}: {
  group: ReviewGroup;
  sources: Source[];
  disabled: boolean;
  search: (query: string) => Promise<Candidate[]>;
  save: (draft: Draft) => Promise<void>;
  close: () => void;
}) {
  const [action, setAction] = useState<Draft['action']>('link');
  const [candidates, setCandidates] = useState(group.candidates.slice(0, 5));
  const [selected, setSelected] = useState<Candidate | null>(null);
  const [manualIds, setManualIds] = useState<string[]>([]);
  const [query, setQuery] = useState('');
  const [sourceId, setSourceId] = useState(group.listings[0]?.snapshotId ?? '');
  const [title, setTitle] = useState(group.title);
  const [sku, setSku] = useState('');
  const [split, setSplit] = useState<string[]>([]);
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState('');
  const allowed =
    !disabled &&
    (action === 'skip' || group.canDecide) &&
    (action !== 'link' || selected?.eligible === true) &&
    (action !== 'create' || (group.canCreate && title.trim() !== '' && sku.trim() !== '' && sourceId !== '')) &&
    (action !== 'split' || (group.canSplit && split.length > 0 && split.length < group.listings.length));
  async function lookup() {
    setBusy(true);
    setMessage('');
    setSelected(null);
    setConfirmed(false);
    try {
      const rows = await search(query.trim());
      setCandidates(rows.slice(0, 5));
      setManualIds(rows.map((row) => row.id));
    } catch {
      setMessage('Không thể tìm SKU. Kiểm tra quyền và tải lại phiên trước khi thử lại.');
    } finally {
      setBusy(false);
    }
  }
  async function submit() {
    if (!allowed || !confirmed) return;
    setBusy(true);
    try {
      await save({
        action,
        target:
          action === 'link' && selected
            ? {
                id: selected.targetId,
                candidateId: manualIds.includes(selected.id) ? null : selected.id,
                setId: manualIds.includes(selected.id) ? null : selected.setId,
                fingerprint: selected.fingerprint,
              }
            : null,
        metadata:
          action === 'create'
            ? {
                title: title.trim(),
                sku: sku.trim(),
                sourceSnapshotId: sourceId,
              }
            : null,
        splitSnapshotIds: action === 'split' ? split : [],
      });
      close();
    } catch {
      setMessage('Chưa lưu quyết định. Tải lại phiên nếu dữ liệu hoặc quyền đã thay đổi.');
    } finally {
      setBusy(false);
    }
  }
  return (
    <Modal
      open
      title={`Đối chiếu · ${group.title}`}
      onClose={busy ? () => {} : close}
      className="max-w-5xl"
      description={`${reviewLabels[group.status]} · Chỉ lưu quyết định danh mục. Bước ghi danh mục được duyệt riêng.`}
      footer={
        <>
          <Button variant="secondary" onClick={close} disabled={busy}>
            Đóng
          </Button>
          <Button onClick={() => void submit()} disabled={!allowed || !confirmed} loading={busy}>
            Lưu quyết định đã xác nhận
          </Button>
        </>
      }
    >
      <div className="grid gap-4 font-body text-body-sm">
        <div className="space-y-2">
          {group.listings.map((listing) => (
            <ListingEvidence
              key={listing.snapshotId}
              listing={listing}
              source={sources.find((source) => source.id === listing.sourceId)}
            />
          ))}
        </div>
        <ReviewProductNotices reasons={[...group.reasons, ...group.listings.flatMap((listing) => listing.reasons)]} open={group.status === 'conflict'} />
        <Select
          label="Quyết định"
          value={action}
          disabled={disabled || busy}
          onChange={(event) => {
            setAction(event.target.value as Draft['action']);
            setConfirmed(false);
          }}
        >
          <option value="link">Chọn lại / đổi nhóm bằng ứng viên</option>
          <option value="create" disabled={!group.canCreate}>
            Đề xuất tạo SKU mới
          </option>
          <option value="skip">Bỏ qua (không phải nhãn sai)</option>
          <option value="split" disabled={!group.canSplit}>
            Tách nhóm
          </option>
        </Select>
        {action === 'link' ? (
          <>
            <div className="flex flex-wrap items-end gap-3">
              <div className="min-w-0 flex-1">
                <Input label="Tìm SKU OctoFlow thủ công" value={query} onChange={(event) => setQuery(event.target.value)} />
              </div>
              <Button variant="secondary" onClick={() => void lookup()} disabled={!query.trim() || disabled || busy}>
                Tìm SKU
              </Button>
            </div>
            <fieldset className="grid gap-3">
              <legend className="mb-2 font-semibold">Ứng viên (tối đa 5)</legend>
              {candidates.length === 0 ? (
                <p>Chưa có ứng viên. Tìm SKU hoặc đề xuất tạo mới sau khi kiểm tra trùng.</p>
              ) : null}
              {candidates.map((candidate) => (
                <label key={candidate.id} className="flex gap-3 rounded-control border border-line p-3">
                  <input
                    type="radio"
                    name="review-target"
                    disabled={!candidate.eligible || disabled || busy}
                    checked={selected?.id === candidate.id}
                    onChange={() => {
                      setSelected(candidate);
                      setConfirmed(false);
                    }}
                  />
                  <span className="min-w-0 break-words">
                    <strong>{candidate.title}</strong> · {candidate.sku}
                    <br />
                    Màu {candidate.color ?? 'Chưa rõ'} / size {candidate.size ?? 'Chưa rõ'}
                    <br />
                    {candidate.reasons.map((reason) => (
                      <span className="block" key={reason}>
                        {reasonText(reason)}
                      </span>
                    ))}
                  </span>
                </label>
              ))}
            </fieldset>
          </>
        ) : null}
        {action === 'create' ? (
          <>
            <Select
              label="Nguồn metadata nội bộ"
              value={sourceId}
              onChange={(event) => {
                const listing = group.listings.find((item) => item.snapshotId === event.target.value);
                setSourceId(event.target.value);
                setTitle(listing?.title ?? '');
                setConfirmed(false);
              }}
            >
              {group.listings.map((listing) => (
                <option key={listing.snapshotId} value={listing.snapshotId}>
                  {listing.title} · {listing.sku || 'Thiếu mã'}
                </option>
              ))}
            </Select>
            <Input
              label="Tên nội bộ"
              value={title}
              onChange={(event) => {
                setTitle(event.target.value);
                setConfirmed(false);
              }}
            />
            <Input
              label="SKU OctoFlow đề xuất"
              value={sku}
              onChange={(event) => {
                setSku(event.target.value);
                setConfirmed(false);
              }}
            />
            <p>OctoFlow sẽ kiểm tra trùng và quy tắc biến thể trước khi chấp nhận tạo mới.</p>
          </>
        ) : null}
        {action === 'split' ? (
          <fieldset>
            <legend>Listing tách sang nhóm khác</legend>
            {group.listings.map((listing) => (
              <label key={listing.snapshotId} className="mt-3 flex gap-3">
                <input
                  type="checkbox"
                  checked={split.includes(listing.snapshotId)}
                  disabled={disabled || busy}
                  onChange={() => {
                    setSplit((current) =>
                      current.includes(listing.snapshotId)
                        ? current.filter((id) => id !== listing.snapshotId)
                        : [...current, listing.snapshotId],
                    );
                    setConfirmed(false);
                  }}
                />
                {listing.title} · {listing.sku}
              </label>
            ))}
          </fieldset>
        ) : null}
        <label className="flex items-start gap-3 rounded-control bg-surface-container-low p-4">
          <input
            type="checkbox"
            checked={confirmed}
            disabled={!allowed || busy}
            onChange={(event) => setConfirmed(event.target.checked)}
          />
          Tôi đã kiểm tra bằng chứng và xác nhận quyết định này. Liên kết mới chưa kích hoạt đồng bộ.
        </label>
        {message ? (
          <p role="alert" className="text-error">
            {message}
          </p>
        ) : null}
      </div>
    </Modal>
  );
}
