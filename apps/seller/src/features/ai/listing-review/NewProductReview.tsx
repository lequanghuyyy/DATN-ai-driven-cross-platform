import { useState } from "react";
import { Button } from "../../../components/ui/Button";
import { Input } from "../../../components/ui/Input";
import { Modal } from "../../../components/ui/Modal";
import { Select } from "../../../components/ui/Select";
import { variantReference } from "./variant-reference";
import { canUsePrice, listingPrice } from "./listing-price";
import type {
  Listing,
  ProductPool,
  Source,
  WireDecisionDraft,
} from "./listing-review.types";

const label = (item: Listing) =>
  [item.title, item.color, item.size, item.sku].filter(Boolean).join(" · ");
const option = (item: Listing) =>
  [item.color, item.size].filter(Boolean).join(" / ") || item.sku;
const validSku = (sku: string) => /^[A-Z0-9][A-Z0-9._-]{0,63}$/.test(sku);
const fields = ["color", "size"] as const;
type Field = typeof fields[number];

// Derive missing values from the current row at submission time, so moving a
// listing cannot carry the previous size along with it. Keep native values.
function inherited(anchor: Listing, item: Listing, field: Field) {
  if (anchor === item || item[field]?.trim()) return "";
  const value = anchor[field]?.trim() ?? "";
  if (field === "size" && /^[\d.,]+$/.test(value)) return "";
  return value;
}

export function familySources(pool: ProductPool, anchor: Listing) {
  return pool.listings
    .filter(
      (row) =>
        row.sourceId === anchor.sourceId && row.productId === anchor.productId,
    )
    .sort((a, b) => label(a).localeCompare(label(b), "vi", { numeric: true }));
}

export function NewProductReview({
  pool,
  ids,
  targets = [],
  sources,
  disabled,
  close,
  save,
}: {
  pool: ProductPool;
  ids: string[];
  targets?: string[];
  sources: Source[];
  disabled: boolean;
  close: () => void;
  save: (input: WireDecisionDraft) => Promise<void>;
}) {
  const byId = new Map(pool.listings.map((row) => [row.snapshotId, row]));
  const available = (id: string) => byId.get(id) ?? [];
  const lines = ids.map(id => [id, ...(pool.suggestions.find(group =>
    group.includes(id)) ?? []).filter(member => member !== id)].flatMap(available))
    .filter(line => line.length);
  const groupedIds = new Set(lines.flat().map(item => item.snapshotId));
  const { anchors, targets: suggestedItems } = variantReference(
    lines, targets.filter(id => !groupedIds.has(id)).flatMap(available),
  );
  const stale = [...ids, ...targets].some(id => !byId.has(id));
  const [family] = useState(() => crypto.randomUUID());
  const [name, setName] = useState(anchors[0]?.title ?? "");
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [rows, setRows] = useState(() =>
    anchors.map((anchor) => {
      const members =
        pool.suggestions.find((group) => group.includes(anchor.snapshotId)) ??
        [];
      return {
        anchor,
        include: true,
        priceSource: anchor.snapshotId,
        sku: anchor.sku ?? "",
        matches: members.filter(
          (id) => id !== anchor.snapshotId && byId.has(id),
        ),
      };
    }),
  );
  const [error, setError] = useState("");
  const [search, setSearch] = useState("");
  const included = rows.filter((row) => row.include);
  const selected = included.flatMap((row) => [
    row.anchor.snapshotId,
    ...row.matches,
  ]);
  const unique =
    new Set(included.map((row) => row.sku)).size === included.length;
  const source = sources.find((s) => s.id === anchors[0]?.sourceId);
  const [proof, setProof] = useState<Record<string, string>>({});
  const missing = (item: Listing) => fields.filter(key => !item[key]?.trim());
  type Row = typeof rows[number];
  const verifications = ({anchor, matches}: Pick<Row, "anchor" | "matches">) =>
    [anchor, ...matches.flatMap(available)].flatMap(item => missing(item).map(key => ({
      snapshot_id: item.snapshotId, name: key,
      raw: inherited(anchor, item, key) || proof[item.snapshotId + key]?.trim() || "",
      system: "", size_state: key === "size" ? "verified" as const : "" as const,
    })));
  const query = search.trim().toLocaleLowerCase("vi");
  const channelItems = (channel: Source) => suggestedItems.filter(i => i.sourceId === channel.id);
  const singleSource = anchors.every(item => item.sourceId === source?.id);
  const channels = sources.filter(channel =>
    (!singleSource || channel.id !== source?.id) &&
    pool.listings.some(item => item.sourceId === channel.id) &&
    (!targets.length || query || channelItems(channel).length ||
      rows.some(row => row.matches.some(id => byId.get(id)?.sourceId === channel.id))),
  );
  const matrix = singleSource && channels.length > 0 && channels.length <= 3;
  const columns = channels.length === 1 ? "md:grid-cols-2" :
    channels.length === 2 ? "md:grid-cols-3" : "md:grid-cols-4";
  const unassigned = suggestedItems.filter(item => !selected.includes(item.snapshotId));
  const valid =
    !stale && selected.every(id => byId.has(id)) &&
    included.length > 0 &&
    selected.length <= 64 &&
    included.flatMap(verifications).every(v => v.raw.length > 0) &&
    name.trim() &&
    [...name.trim()].length <= 200 &&
    unique &&
    new Set(selected).size === selected.length &&
    included.every(
      (r) => validSku(r.sku) && r.matches.length < 8,
    );
  const frozen = disabled || busy;
  function update(index: number, patch: Partial<(typeof rows)[number]>) {
    setRows((current) =>
      current.map((row, i) => {
        if (i !== index) return row;
        const next = { ...row, ...patch };
        if (!next.matches.includes(next.priceSource)) next.priceSource = next.anchor.snapshotId;
        return next;
      }),
    );
    setConfirmed(false);
    setError("");
  }
  async function submit() {
    if (frozen || !valid || !confirmed) return;
    setBusy(true);
    try {
      await save({
        action: "create",
        supersedes_ids: [],
        choices: included.map(({ anchor, sku, matches, priceSource }) => ({
          kind: "create",
          members: [anchor.snapshotId, ...matches],
          metadata_source_id: anchor.snapshotId,
          ...(priceSource !== anchor.snapshotId ? { price_source_id: priceSource } : {}),
          target: null,
          candidate_id: null,
          batch_id: null,
          unit_listing_confirmed: true,
          verifications: verifications({anchor, matches}),
          metadata_override: { name: name.trim(), sku },
          new_family_key: family,
        })),
      });
      close();
    } catch {
      setError(
        "Không lưu được nhóm. Kiểm tra lại mã sản phẩm, màu và cỡ trên các kênh.",
      );
    } finally {
      setBusy(false);
    }
  }
  function heading(channel: Source) {
    const items = channelItems(channel);
    return (
      <div className="min-w-0 break-words">
        <p className="text-caption font-semibold text-graphite">{channel.name}</p>
        {!!items.length && <p className="font-semibold">{[...new Set(items.map(i => i.title))].join(" · ")}</p>}
      </div>
    );
  }

  function cell(row: Row, index: number, channel: Source) {
    const { anchor, matches } = row;
    const chosen = matches.find(id => byId.get(id)?.sourceId === channel.id);
    const proposed = channelItems(channel);
    const manual = query ? pool.listings.filter(item =>
      item.sourceId === channel.id && label(item).toLocaleLowerCase("vi").includes(query),
    ).slice(0, 20) : [];
    const suggested = pool.suggestions.find(group => group.includes(anchor.snapshotId)) ?? [];
    const ranked = targets.length ? [] : [
      ...(pool.options?.[anchor.snapshotId] ?? []),
      ...pool.candidates.filter(c => c.sourceId === anchor.snapshotId)
        .sort((a, b) => (b.scores[0]?.value ?? 0) - (a.scores[0]?.value ?? 0))
        .map(c => c.targetId),
    ];
    const choices = [...new Set([
      ...(chosen ? [chosen] : []), ...suggested, ...proposed.map(item => item.snapshotId),
      ...manual.map(item => item.snapshotId), ...ranked,
    ])].flatMap(available).filter(item => item.sourceId === channel.id);
    const choose = (id: string) => {
      if (chosen) {
        // Drop any manual evidence too, even if this listing moves back later.
        setProof(previous => {
          const next = {...previous};
          for (const key of fields) delete next[chosen + key];
          return next;
        });
      }
      update(index, {
        matches: [...matches.filter(member => member !== chosen), ...(id ? [id] : [])],
      });
    };
    const only = choices.length === 1 && proposed.length === 1 && !query ? choices[0] : undefined;
    const assigned = only && included.find(r => r.matches.includes(only.snapshotId));
    const description = channel.name + " · " + option(anchor);
    const current = chosen && byId.get(chosen);
    return (
      <div key={channel.id} className="min-w-0 space-y-1 break-words [&_span]:min-w-0">
        <div className={matrix ? "md:hidden" : ""}>{heading(channel)}</div>
        {only ? (
          <Button variant={chosen ? "primary" : "secondary"} className="min-h-11 w-full whitespace-normal"
            aria-pressed={!!chosen} aria-label={(chosen ? "Bỏ ghép " : "Ghép ") + only.sku + " · " + description}
            disabled={frozen || (!!assigned && !chosen)}
            onClick={() => choose(chosen ? "" : only.snapshotId)}>
            {chosen ? "Bỏ ghép " + only.sku :
              assigned ? only.sku + " · " + option(assigned.anchor) : "Ghép " + only.sku}
          </Button>
        ) : choices.length ? (
          <Select aria-label={"Bản đăng trên " + description} className="min-w-0"
            value={chosen ?? ""} disabled={frozen} onChange={event => choose(event.target.value)}>
            <option value="">Chưa ghép</option>
            {choices.map(item => (
              <option key={item.snapshotId} value={item.snapshotId}
                disabled={chosen !== item.snapshotId &&
                  (anchors.includes(item) || selected.includes(item.snapshotId))}>
                {label(item)}
              </option>
            ))}
          </Select>
        ) : <p className="text-caption text-graphite">{query ? "Không có kết quả" : "Chưa có gợi ý"}</p>}
        {only && (only.color || only.size) &&
          <p className="text-caption text-graphite">{option(only)}</p>}
        {(current || only) && <p className="text-caption text-graphite">Giá trên kênh · {listingPrice(current || only!)}</p>}
        {current && (
          <p className="text-caption font-semibold text-graphite">
            {only ? "Đã ghép" : label(current)}
            {missing(current).some(key => inherited(anchor, current, key)) &&
              " · Dùng " + missing(current).map(key => inherited(anchor, current, key)).filter(Boolean).join(" / ")}
          </p>
        )}
      </div>
    );
  }

  return (
    <Modal
      open
      onClose={busy ? () => {} : close}
      className="min-w-0 max-w-5xl p-4 sm:p-6"
      title="Kiểm tra và ghép"
      description="Chọn đúng dòng màu và cỡ cho từng bản đăng. Nếu chưa chắc, bạn có thể để trống."
      footer={
        <>
          <Button variant="secondary" disabled={busy} onClick={close}>Đóng</Button>
          <Button disabled={frozen || !valid || !confirmed} loading={busy} onClick={() => void submit()}>
            Lưu nhóm sản phẩm
          </Button>
        </>
      }
    >
      <div className="space-y-4 text-body-sm">
        {stale && <p role="alert">Có bản đăng không còn khả dụng. Đóng và kiểm tra lại danh sách.</p>}
        {pool.unavailable?.some(id => ids.includes(id)) && <p role="status">Chưa lấy được gợi ý AI. Bạn có thể tìm theo tên hoặc mã trên kênh khác.</p>}
        <div className="flex flex-wrap items-end justify-between gap-3">
          <div className="min-w-0 flex-1 basis-64">
            <Input label="Tên sản phẩm trong OctoFlow" value={name} maxLength={200} disabled={frozen}
              onChange={e => { setName(e.target.value); setConfirmed(false); }} />
          </div>
          <p className="pb-1 text-caption text-graphite" aria-live="polite">
            1 sản phẩm · {included.length} biến thể · {selected.length} bản đăng
          </p>
        </div>
        <div className="divide-y divide-line rounded-card border border-line">
          {matrix && (
            <div className={"hidden gap-3 rounded-t-card bg-surface-container-low px-4 py-3 md:grid " + columns}>
              <div>
                <p className="text-caption font-semibold text-graphite">Kênh mẫu</p>
                <p className="break-words font-semibold">{source?.name}</p>
              </div>
              {channels.map(channel => <div key={channel.id}>{heading(channel)}</div>)}
            </div>
          )}
          {rows.map((row, index) => {
            const { anchor, include, matches, sku } = row;
            const alternatives = matches.flatMap(available).filter(item =>
              canUsePrice(item) && item.currency === anchor.currency && listingPrice(item) !== listingPrice(anchor));
            const inputs = [anchor, ...matches.flatMap(available)].flatMap(item =>
              missing(item).filter(key => !inherited(anchor, item, key)).map(key => ({item, key})),
            );
            return (
              <fieldset key={anchor.snapshotId} disabled={frozen}
                className={"grid min-w-0 items-start gap-3 p-4 " + (matrix ? columns : "sm:grid-cols-2")}>
                <div className="min-w-0 space-y-1 break-words">
                  <p className={"text-caption text-graphite " + (matrix ? "md:hidden" : "")}>
                    {sources.find(s => s.id === anchor.sourceId)?.name}
                    {anchor.sourceId === source?.id && " · Kênh mẫu"}
                  </p>
                  <label className="flex cursor-pointer items-center gap-2 font-bold">
                    <input type="checkbox" checked={include}
                      onChange={e => update(index, { include: e.target.checked,
                        matches: e.target.checked ? matches.filter(id => !selected.includes(id)) : matches })} />
                    {option(anchor)}
                  </label>
                  <details open={!validSku(anchor.sku ?? "") || undefined}>
                    <summary className="cursor-pointer text-caption text-graphite">
                      {sku ? sku + " · Sửa mã" : "Thêm mã"}
                    </summary>
                    <Input label={"Mã cho " + option(anchor)} value={sku} maxLength={64} disabled={!include || frozen}
                      onChange={e => update(index, { sku: e.target.value })} />
                  </details>
                  {!validSku(sku) && <p className="text-caption text-graphite">Dùng chữ in hoa, số, dấu chấm, gạch ngang hoặc gạch dưới.</p>}
                  {include && (alternatives.length > 0 ? (
                    <div className="[&_span]:min-w-0">
                      <p className="mb-1 text-caption font-semibold">Giá trong OctoFlow</p>
                      <Select aria-label={"Giá trong OctoFlow · " + option(anchor)}
                        value={row.priceSource} onChange={e => update(index, { priceSource: e.target.value })}>
                        {[anchor, ...alternatives].map(item => (
                          <option key={item.snapshotId} value={item.snapshotId}>
                            {listingPrice(item)} · {sources.find(s => s.id === item.sourceId)?.name}
                          </option>
                        ))}
                      </Select>
                    </div>
                  ) : <p className="text-caption font-semibold">Giá trong OctoFlow · {listingPrice(anchor)}</p>)}
                </div>
                {include && channels.filter(channel => channel.id !== anchor.sourceId)
                  .map(channel => cell(row, index, channel))}
                {include && inputs.length > 0 && (
                  <div className="col-span-full grid min-w-0 gap-2 sm:grid-cols-2">
                    {inputs.map(({item, key}) => (
                      <Input key={item.snapshotId + key} label={(key === "color" ? "Màu" : "Cỡ và hệ cỡ") + " · " + item.sku}
                        maxLength={64} value={proof[item.snapshotId + key] ?? ""}
                        onChange={e => { setProof({...proof, [item.snapshotId + key]: e.target.value}); setConfirmed(false); }} />
                    ))}
                  </div>
                )}
              </fieldset>
            );
          })}
        </div>
        <div className="flex flex-wrap items-start justify-between gap-3 text-caption">
          <p role="status" className="min-w-0 break-words text-graphite">
            {unassigned.length ? "Chưa ghép · " + unassigned.map(item => item.sku).join(", ") :
              suggestedItems.length ? "Đã ghép hết các bản đăng gợi ý." : "Có thể chỉ lưu các biến thể đã chọn."}
          </p>
          {pool.listings.some(item => item.sourceId !== source?.id) && (
            <details onToggle={event => { if (!event.currentTarget.open) setSearch(""); }}>
              <summary className="cursor-pointer font-semibold">Tìm bản đăng khác</summary>
              <Input label="Tìm theo tên hoặc mã" value={search}
                onChange={e => setSearch(e.target.value)} disabled={frozen} />
              {query && <p>Chọn kết quả trong bảng trên. Tối đa 20 kết quả mỗi kênh.</p>}
            </details>
          )}
        </div>
        {selected.length > 64 && <p role="alert">Chọn tối đa 64 bản đăng mỗi lượt.</p>}
        {!unique && <p role="alert">Mỗi biến thể cần có mã riêng.</p>}
        <label className="flex items-start gap-3 rounded-control bg-surface-container-low p-3">
          <input type="checkbox" className="mt-1" disabled={!valid || frozen} checked={confirmed}
            onChange={e => setConfirmed(e.target.checked)} />
          <span>
            Tôi đã kiểm tra màu và cỡ của từng bản đăng theo dòng đã chọn.
            Mỗi bản đăng bán {name.toLocaleLowerCase("vi").includes("giày") ? "một đôi giày" : "một đơn vị sản phẩm"}, không bán theo combo.
          </span>
        </label>
        <p className="text-caption text-graphite">
          Chỉ lưu các bản đăng đã chọn để xem trước. Chưa nhập sản phẩm hay đồng bộ tồn kho.
        </p>
        {error && <p role="alert">{error}</p>}
      </div>
    </Modal>
  );
}
