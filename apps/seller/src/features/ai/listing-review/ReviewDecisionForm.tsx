import { useState } from 'react';
import type { ReviewChoice } from '../../../api/onboarding';
import { Button } from '../../../components/ui/Button';
import { Input } from '../../../components/ui/Input';
import { Select } from '../../../components/ui/Select';
import { Modal } from '../../../components/ui/Modal';
import { ListingEvidence } from './ListingComparison';
import { ReviewProductNotices } from './ReviewProductNotices';
import { reasonText } from './listing-review.adapter';
import type { Candidate, ReviewGroup, Source, WireDecisionDraft } from './listing-review.types';

const blank = (members: string[], kind: ReviewChoice['kind'] = 'match'): ReviewChoice => ({
  kind,
  members,
  target: null,
  metadata_source_id: members[0] ?? '',
  candidate_id: null,
  batch_id: null,
  unit_listing_confirmed: false,
  verifications: [],
  new_family_key: '',
});
function metadataValid(choice: ReviewChoice) {
  const override = choice.metadata_override;
  return (
    !override ||
    (choice.kind === 'create' &&
      Object.keys(override).length > 0 &&
      (override.name === undefined ||
        (override.name.trim() !== '' && [...override.name].length <= 200 && !/\p{Cc}/u.test(override.name))) &&
      (override.sku === undefined || /^[A-Z0-9][A-Z0-9._-]{0,63}$/.test(override.sku)))
  );
}
export function ReviewDecisionForm({
  group,
  sources,
  disabled,
  search,
  lookupCore,
  save,
  close,
}: {
  group: ReviewGroup;
  sources: Source[];
  disabled: boolean;
  search: (query: string) => Promise<Candidate[]>;
  save: (draft: WireDecisionDraft) => Promise<void>;
  close: () => void;
  lookupCore?: (variantId: string) => Promise<Candidate>;
}) {
  const [split, setSplit] = useState(Boolean(group.decision && group.decision.choices.length > 1));
  const [choices, setChoices] = useState<ReviewChoice[]>(() =>
    group.decision
      ? structuredClone(group.decision.choices).map((choice) => ({
          ...choice,
          members: [...new Set([...choice.members, ...(choice.target?.kind === 'snapshot' ? [choice.target.id] : [])])],
        }))
      : [
          {
            ...blank(group.listings.map((row) => row.snapshotId)),
            target: group.suggestedTarget ?? null,
            metadata_source_id: group.metadataSourceId ?? group.listings[0]?.snapshotId ?? '',
          },
        ],
  );
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [reason, setReason] = useState('');
  const [error, setError] = useState('');
  const assigned = choices.flatMap((choice) => choice.members);
  const sameMembers =
    assigned.length === group.listings.length &&
    new Set(assigned).size === assigned.length &&
    group.listings.every((row) => assigned.includes(row.snapshotId));
  const valid =
    !disabled &&
    !busy &&
    sameMembers &&
    choices.length <= 8 &&
    choices.every(
      (choice) =>
        metadataValid(choice) &&
        choice.members.length > 0 &&
        choice.members.length <= 8 &&
        (choice.kind === 'skip' ||
          (group.canDecide &&
            choice.unit_listing_confirmed &&
            (choice.members.includes(choice.metadata_source_id) || choice.target?.id === choice.metadata_source_id) &&
            (choice.kind !== 'match' || choice.target !== null))),
    ) &&
    (!split || Boolean(group.decision && choices.length >= 2));
  function update(index: number, choice: ReviewChoice) {
    setChoices((current) => current.map((row, position) => (position === index ? choice : row)));
    setConfirmed(false);
  }
  async function submit() {
    if (!valid || !confirmed) return;
    setBusy(true);
    setError('');
    try {
      await save({
        action: split ? 'split' : group.decision ? 'reselect' : choices[0]!.kind,
        choices,
        supersedes_ids: group.decision ? [group.decision.id] : [],
        ...(reason.trim() ? { reason: reason.trim() } : {}),
      });
      close();
    } catch {
      setError('Chưa lưu được lựa chọn. Tải lại danh sách sản phẩm rồi thử lại.');
    } finally {
      setBusy(false);
    }
  }
  return (
    <Modal
      open
      title={`Đối chiếu · ${group.title}`}
      onClose={busy ? () => {} : close}
      className="max-w-4xl"
      description="Kiểm tra sản phẩm và chọn cách đưa vào OctoFlow."
      footer={
        <>
          <Button variant="secondary" disabled={busy} onClick={close}>
            Đóng
          </Button>
          <Button disabled={!valid || !confirmed} loading={busy} onClick={() => void submit()}>
            Lưu lựa chọn
          </Button>
        </>
      }
    >
      <div className="space-y-4 font-body text-body-sm">
        <div className="space-y-2" aria-label="Sản phẩm trên kênh">
          {group.listings.map((row) => (
            <ListingEvidence
              key={row.snapshotId}
              listing={row}
              source={sources.find((source) => source.id === row.sourceId)}
            />
          ))}
        </div>
        <ReviewProductNotices reasons={[...group.reasons, ...group.listings.flatMap((row) => row.reasons)]} open={group.status === 'conflict'} />
        {group.decision ? (
          <label className="flex gap-3">
            <input
              type="checkbox"
              checked={split}
              disabled={disabled || busy || !group.canSplit}
              onChange={(event) => {
                setSplit(event.target.checked);
                setConfirmed(false);
                setChoices(
                  event.target.checked ? [blank([]), blank([])] : [blank(group.listings.map((row) => row.snapshotId))],
                );
              }}
            />
            Tách quyết định thành các nhóm độc lập
          </label>
        ) : null}
        {!group.decision && group.listings.some(item=>!item.sku?.trim()) ? (
          <p role="alert">Sản phẩm chưa có mã SKU trên kênh. Hãy bổ sung mã trên kênh bán và quét lại để có thể nhập.</p>
        ) : choices.map((choice, index) => (
          <ChoiceFields
            key={index}
            index={index}
            choice={choice}
            group={group}
            split={split}
            disabled={disabled || busy}
            search={search}
            lookupCore={lookupCore}
            update={(next) => update(index, next)}
          />
        ))}
        {split && choices.length < 8 ? (
          <Button
            variant="secondary"
            disabled={disabled || busy}
            onClick={() => {
              setChoices((current) => [...current, blank([])]);
              setConfirmed(false);
            }}
          >
            Thêm nhóm tách
          </Button>
        ) : null}
        {!sameMembers ? (
          <p role="note">
            Mỗi bản đăng cần thuộc đúng một nhóm. Chọn đủ sản phẩm trước khi tiếp tục.
          </p>
        ) : null}
        <details>
          <summary className="min-h-9 cursor-pointer content-center text-caption font-semibold text-graphite">Thêm ghi chú</summary>
          <Input
            label="Lý do quyết định (tùy chọn)"
            maxLength={128}
            value={reason}
            disabled={disabled || busy}
            onChange={(event) => {
              setReason(event.target.value);
              setConfirmed(false);
            }}
          />
        </details>
        <label className="flex items-start gap-3 rounded-control bg-surface-container-low p-4">
          <input
            type="checkbox"
            checked={confirmed}
            disabled={!valid}
            onChange={(event) => setConfirmed(event.target.checked)}
          />
          Tôi đã kiểm tra sản phẩm và xác nhận lựa chọn này.
        </label>
        <p className="text-caption text-graphite">Chỉ lưu lựa chọn. Bạn sẽ xem trước và xác nhận riêng khi nhập sản phẩm vào OctoFlow.</p>
        {error ? (
          <p role="alert" className="text-error">
            {error}
          </p>
        ) : null}
      </div>
    </Modal>
  );
}

function ChoiceFields({
  index,
  choice,
  group,
  split,
  disabled,
  search,
  lookupCore,
  update,
}: {
  index: number;
  choice: ReviewChoice;
  group: ReviewGroup;
  split: boolean;
  disabled: boolean;
  search: (query: string) => Promise<Candidate[]>;
  update: (choice: ReviewChoice) => void;
  lookupCore?: (variantId: string) => Promise<Candidate>;
}) {
  const [query, setQuery] = useState('');
  const [results, setResults] = useState<Candidate[]>([]);
  const [searching, setSearching] = useState(false);
  const [searchError, setSearchError] = useState('');
  const [coreEvidence, setCoreEvidence] = useState<Candidate | null>(null);
  const [proofName, setProofName] = useState<'brand' | 'model' | 'color' | 'size' | 'pack' | 'gtin'>('size');
  const [proofSource, setProofSource] = useState(group.listings[0]?.snapshotId ?? '');
  const [proofValue, setProofValue] = useState('');
  const [proofSystem, setProofSystem] = useState('');
  const candidates = [
    ...group.candidates.filter((row) => !row.sourceId || choice.members.includes(row.sourceId)),
    ...results,
  ].slice(0, 5);
  const targetLabel = choice.target
    ? (candidates.find((row) => row.targetId === choice.target?.id)?.title ??
      'Sản phẩm đã chọn')
    : '';
  const setKind = (kind: ReviewChoice['kind']) => {
    const base = { ...choice };
    delete base.metadata_override;
    update({
      ...base,
      kind,
      target: null,
      candidate_id: null,
      batch_id: null,
      metadata_source_id: choice.members.includes(choice.metadata_source_id)
        ? choice.metadata_source_id
        : (choice.members[0] ?? ''),
    });
  };
  function changeMetadata(field: 'name' | 'sku', value: string) {
    const override = { ...choice.metadata_override };
    if (value === '') delete override[field];
    else override[field] = value;
    const base = { ...choice };
    delete base.metadata_override;
    update(Object.keys(override).length ? { ...base, metadata_override: override } : base);
  }
  const selectedSource = group.listings.find((row) => row.snapshotId === choice.metadata_source_id);
  return (
    <fieldset disabled={disabled} className="space-y-3 rounded-card border border-line p-3">
      <legend className={split ? 'px-2 font-semibold' : 'sr-only'}>Nhóm {index + 1}</legend>
      {split ? (
        <fieldset className="space-y-2">
          <legend className="mb-2 font-semibold">Sản phẩm thuộc nhóm {index + 1}</legend>
          {group.listings.map((row) => (
            <label className="flex gap-3" key={row.snapshotId}>
              <input
                type="checkbox"
                checked={choice.members.includes(row.snapshotId)}
                onChange={(event) =>
                  update({
                    ...choice,
                    members: event.target.checked
                      ? [...choice.members, row.snapshotId]
                      : choice.members.filter((id) => id !== row.snapshotId),
                    candidate_id: null,
                    batch_id: null,
                  })
                }
              />
              {row.title} · {row.sku || 'Thiếu mã'}
            </label>
          ))}
        </fieldset>
      ) : null}
      <Select
        label={`Quyết định nhóm ${index + 1}`}
        value={choice.kind}
        onChange={(event) => setKind(event.target.value as ReviewChoice['kind'])}
      >
        <option value="match" disabled={!group.canDecide}>
          Liên kết với sản phẩm đã có
        </option>
        <option value="create" disabled={!group.canCreate}>
          Đề xuất sản phẩm mới
        </option>
        <option value="skip">Bỏ qua</option>
      </Select>
      {choice.kind === 'match' ? (
        <>
          <div className="flex flex-wrap items-end gap-3">
            <div className="min-w-0 flex-1">
              <Input
                label={`Tìm SKU OctoFlow nhóm ${index + 1}`}
                maxLength={64}
                value={query}
                onChange={(event) => setQuery(event.target.value)}
              />
            </div>
            <Button
              variant="secondary"
              loading={searching}
              disabled={!query.trim()}
              onClick={() => {
                setSearching(true);
                setSearchError('');
                void search(query.trim())
                  .then(setResults)
                  .catch(() => setSearchError('Không thể tìm sản phẩm trong phiên hiện hành.'))
                  .finally(() => setSearching(false));
              }}
            >
              Tìm SKU
            </Button>
          </div>
          {choice.target ? <p className="break-words text-caption text-graphite">Đã chọn: {targetLabel}</p> : null}
          {choice.target?.kind === 'core' && lookupCore ? (
            <Button
              variant="secondary"
              loading={searching}
              onClick={() => {
                setSearching(true);
                setCoreEvidence(null);
                setSearchError('');
                void lookupCore(choice.target!.id)
                  .then(setCoreEvidence)
                  .catch(() => setSearchError('Chưa tải được thông tin sản phẩm OctoFlow. Dùng tìm kiếm SKU để thu hẹp phạm vi.'))
                  .finally(() => setSearching(false));
              }}
            >
              Xem sản phẩm đã chọn
            </Button>
          ) : null}
          {coreEvidence && coreEvidence.targetId === choice.target?.id ? (
            <article className="rounded-card bg-surface-container-low p-4">
              <h4 className="font-semibold">OctoFlow · {coreEvidence.title}</h4>
              <p>
                {coreEvidence.sku} · {coreEvidence.color ?? 'Chưa rõ màu'} / {coreEvidence.size ?? 'Chưa rõ size'}
              </p>
              <p>
                Giá OctoFlow: {coreEvidence.core?.price ?? 'Chưa rõ'} {coreEvidence.core?.currency}
              </p>
              <p>Tồn OctoFlow hiện tại: {coreEvidence.core?.stock ?? 'Chưa rõ'}</p>
              <p className="break-all">
                Mã vạch: {coreEvidence.core?.barcode ?? 'Chưa rõ'}
              </p>
            </article>
          ) : null}
          <div className="space-y-3">
            {candidates.map((candidate) => (
              <label className="flex items-start gap-3 rounded-control border border-line p-3" key={candidate.id}>
                <input
                  type="radio"
                  name={`wire-target-${index}`}
                  checked={
                    choice.target?.id === candidate.targetId &&
                    choice.candidate_id === (candidate.setId ? candidate.id : null)
                  }
                  disabled={!candidate.eligible}
                  onChange={() =>
                    update({
                      ...choice,
                      target: { kind: candidate.targetKind ?? 'core', id: candidate.targetId },
                      candidate_id: candidate.setId ? candidate.id : null,
                      batch_id: candidate.setId || null,
                    })
                  }
                />
                <span className="min-w-0 break-words">
                  <strong>{candidate.title}</strong> · {candidate.sku}
                  <span className="ml-2 inline-block rounded-control bg-surface-container-low px-2 py-0.5 text-caption font-semibold text-graphite">{candidate.channelLabel ?? (candidate.targetKind === 'snapshot' ? 'Kênh bán' : 'OctoFlow')}</span>
                  <br />
                  {candidate.color ?? 'Chưa rõ màu'} / {candidate.size ?? 'Chưa rõ size'}
                  <br />
                  {!candidate.eligible ? <span className="block text-caption text-badge-blocked-text">Chưa thể liên kết. Cần kiểm tra thông tin sản phẩm.</span> : null}
                  {!candidate.eligible ? [...new Set(candidate.reasons.map(reasonText))].slice(0, 2).map((reason) => <span key={reason} className="block text-caption text-badge-blocked-text">{reason}</span>) : null}
                </span>
              </label>
            ))}
          </div>
          {!candidates.length ? <p className="text-caption text-graphite">Chưa có sản phẩm gợi ý. Tìm theo mã SKU để chọn sản phẩm trong OctoFlow.</p> : null}
          {searchError ? <p role="alert">{searchError}</p> : null}
        </>
      ) : null}
      {choice.kind !== 'skip' ? (
        <>
          {choice.members.length + (choice.target && !choice.members.includes(choice.target.id) ? 1 : 0) > 1 || !choice.metadata_source_id ? <Select
            label={`Dùng tên và mã từ nhóm ${index + 1}`}
            value={choice.metadata_source_id}
            onChange={(event) => update({ ...choice, metadata_source_id: event.target.value })}
          >
            <option value="">Chọn nguồn</option>
            {group.listings
              .filter((row) => choice.members.includes(row.snapshotId))
              .map((row) => (
                <option key={row.snapshotId} value={row.snapshotId}>
                  {row.title} · {row.sku || 'Thiếu mã'}
                </option>
              ))}
            {choice.target && !choice.members.includes(choice.target.id) ? (
              <option value={choice.target.id}>{targetLabel}</option>
            ) : null}
          </Select> : null}
          {choice.kind === 'create' ? (
            <div className="grid gap-4 sm:grid-cols-2">
              <Input
                label={`Tên nội bộ nhóm ${index + 1}`}
                maxLength={400}
                value={choice.metadata_override?.name ?? ''}
                placeholder={selectedSource?.title}
                hint="Để trống để dùng tên từ nguồn đã chọn."
                error={
                  choice.metadata_override?.name !== undefined &&
                  (!choice.metadata_override.name.trim() ||
                    [...choice.metadata_override.name].length > 200 ||
                    /\p{Cc}/u.test(choice.metadata_override.name))
                    ? 'Tên cần có nội dung, tối đa 200 ký tự và không chứa ký tự điều khiển.'
                    : undefined
                }
                onChange={(event) => changeMetadata('name', event.target.value)}
              />
              <Input
                label={`SKU nội bộ nhóm ${index + 1}`}
                maxLength={64}
                value={choice.metadata_override?.sku ?? ''}
                placeholder={selectedSource?.sku ?? undefined}
                hint="Để trống để dùng mã sản phẩm trên kênh."
                error={
                  choice.metadata_override?.sku !== undefined &&
                  !/^[A-Z0-9][A-Z0-9._-]{0,63}$/.test(choice.metadata_override.sku)
                    ? 'Dùng chữ hoa, số, dấu chấm, gạch nối hoặc gạch dưới; không tự đổi chữ hay bỏ khoảng trắng.'
                    : undefined
                }
                onChange={(event) => changeMetadata('sku', event.target.value)}
              />
            </div>
          ) : null}
          {choice.kind === 'create' ? (
            <details>
              <summary className="min-h-9 cursor-pointer content-center text-caption font-semibold">Gộp các biến thể vào cùng sản phẩm</summary>
              <Input
                label={`Mã nhóm sản phẩm mới ${index + 1}`}
                maxLength={64}
                value={choice.new_family_key}
                hint="Tùy chọn. Dùng cùng mã nhóm cho các biến thể thuộc một sản phẩm mới."
                onChange={(event) => update({ ...choice, new_family_key: event.target.value })}
              />
            </details>
          ) : null}
          <label className="flex items-start gap-3">
            <input
              type="checkbox"
              checked={choice.unit_listing_confirmed}
              onChange={(event) => update({ ...choice, unit_listing_confirmed: event.target.checked })}
            />
            Tôi xác nhận mỗi bản đăng là một biến thể bán lẻ, không phải bộ sản phẩm.
          </label>
          <details>
            <summary className="min-h-9 cursor-pointer content-center text-caption font-semibold text-graphite">Bổ sung thông tin sản phẩm</summary>
            <div className="mt-3 grid gap-3 sm:grid-cols-2">
              <Select
                label={`Sản phẩm cần bổ sung nhóm ${index + 1}`}
                value={proofSource}
                onChange={(event) => setProofSource(event.target.value)}
              >
                {group.listings
                  .filter((row) => choice.members.includes(row.snapshotId))
                  .map((row) => (
                    <option key={row.snapshotId} value={row.snapshotId}>
                      {row.title}
                    </option>
                  ))}
              </Select>
              <Select
                label={`Thuộc tính xác minh nhóm ${index + 1}`}
                value={proofName}
                onChange={(event) => setProofName(event.target.value as typeof proofName)}
              >
                {Object.entries({ brand: 'Thương hiệu', model: 'Mẫu sản phẩm', color: 'Màu sắc', size: 'Kích cỡ', pack: 'Quy cách đóng gói', gtin: 'Mã vạch' }).map(([name, label]) => (
                  <option key={name} value={name}>{label}</option>
                ))}
              </Select>
              <Input
                label={`Giá trị xác minh nhóm ${index + 1}`}
                maxLength={128}
                value={proofValue}
                onChange={(event) => setProofValue(event.target.value)}
              />
              <Input
                label={`Hệ size nhóm ${index + 1}`}
                maxLength={32}
                value={proofSystem}
                onChange={(event) => setProofSystem(event.target.value)}
              />
            </div>
            <Button
              className="mt-3"
              variant="secondary"
              disabled={
                !proofValue.trim() || !choice.members.includes(proofSource) || choice.verifications.length >= 48
              }
              onClick={() => {
                update({
                  ...choice,
                  verifications: [
                    ...choice.verifications,
                    {
                      snapshot_id: proofSource,
                      name: proofName,
                      raw: proofValue.trim(),
                      system: proofName === 'size' ? proofSystem.trim() : '',
                      size_state: proofName === 'size' ? 'verified' : '',
                    },
                  ],
                });
                setProofValue('');
              }}
            >
              Thêm xác minh đã kiểm tra
            </Button>
            <p className="mt-2 text-caption text-graphite">Chỉ bổ sung thông tin bạn đã kiểm tra trên sản phẩm.</p>
          </details>
          {choice.verifications.map((proof, position) => (
            <p className="flex flex-wrap items-center gap-2 break-all" key={position}>
              {group.listings.find((row)=>row.snapshotId===proof.snapshot_id)?.title ?? 'Sản phẩm đã chọn'} · {({ brand: 'Thương hiệu', model: 'Mẫu sản phẩm', color: 'Màu sắc', size: 'Kích cỡ', pack: 'Quy cách đóng gói', gtin: 'Mã vạch' } as Record<string, string>)[proof.name] ?? 'Thuộc tính'}: {proof.raw} {proof.system}
              <Button
                variant="ghost"
                size="sm"
                onClick={() =>
                  update({ ...choice, verifications: choice.verifications.filter((_, index) => index !== position) })
                }
              >
                Bỏ xác minh
              </Button>
            </p>
          ))}
        </>
      ) : null}
    </fieldset>
  );
}
