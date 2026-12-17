import { useEffect, useState, useRef } from "react";
import {
  commandOnboardingSession,
  createOnboardingSession,
  getOnboardingSession,
  getProductSetup,
} from "../../../api/onboarding";
import { wizardApi, type Schema } from "../../../api/onboarding-wizard";
import {
  handoffWindow,
  matchesSelection,
  samePlan,
  validPlan,
} from "../../ai/onboarding-wizard/wizard.guards";
import { Button } from "../../../components/ui/Button";
import type { ProductApiDetail } from "../product.detail.api";

type Setup = Schema["OnboardingProductSetup"];
const advice: Record<string, string> = {
  NOT_SELLING: "Mở bán trên kênh",
  TRACK_STOCK: "Bật theo dõi tồn",
  LOCATION: "Xác minh kho bán",
  BACKORDERS: "Tắt bán vượt tồn",
  IDENTITY: "Kiểm tra lại liên kết",
  CORE_VARIANT_INACTIVE: "Mở bán trong OctoFlow",
  ORDER_RECONCILIATION_REQUIRED: "Đối chiếu đơn chưa xử lý",
  PENDING_NATIVE_RECEIPTS: "Chờ xử lý đơn mới",
  INVENTORY_SCOPE_UNVERIFIED: "Xác minh lại kho và cách quản lý tồn",
  INVENTORY_POLICY_UNVERIFIED: "Kiểm tra cách quản lý tồn",
  SOURCE_COVERAGE_STALE_OR_INCOMPLETE: "Đọc lại đơn và tồn",
  STOCK_READBACK_MISSING_OR_STALE: "Đọc lại tồn trên kênh",
  SOURCE_IDENTITY_OR_STATUS_CONFLICT: "Kiểm tra mã và trạng thái bán",
  TARGET_NOT_ENTERED: "Nhập số lượng phân bổ",
};
export function quantity(raw?: string) {
  return raw && /^\d+$/.test(raw) && Number(raw) <= 2_000_000_000
    ? Number(raw)
    : null;
}
export function ProductSetupPanel({
  product,
  lifecycle,
}: {
  product: ProductApiDetail;
  lifecycle: () => void;
}) {
  const [data, setData] = useState<Setup>(),
    [tick, refresh] = useState(0),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  const [numbers, setNumbers] = useState<Record<string, string>>({}),
    [start, setStart] = useState(""),
    [close, setClose] = useState(false);
  const [plan, setPlan] = useState<Schema["CutoverPreview"]>(),
    [execution, setExecution] = useState<Schema["HandoffExecution"]>(),
    [consent, setConsent] = useState(false);
  const keys = useRef(new Map<string, string>()),
    lock = useRef(false);
  const key = (body: unknown) => {
    const s = JSON.stringify(body);
    if (!keys.current.has(s)) keys.current.set(s, crypto.randomUUID());
    return keys.current.get(s)!;
  };
  const first = data?.links[0];
  const scanning =
    first?.scan_mode === "CATALOG_AND_ORDERS" &&
    ["CREATED", "SCANNING"].includes(first.status);
  const running = execution && ["QUEUED", "RUNNING"].includes(execution.status);
  useEffect(() => {
    if (!product.id || !product.variants.length) return;
    const c = new AbortController();
    getProductSetup(product.id, c.signal)
      .then((v) => {
        if (!c.signal.aborted && v.product_id === product.id) setData(v);
      })
      .catch(() => {
        if (!c.signal.aborted && data) {
          setData(undefined);
          setError("Không đọc được liên kết. Hãy tải lại trang.");
        }
      });
    return () => c.abort();
  }, [product.id, product.productVersion, tick]);
  useEffect(() => {
    if (!scanning && !running) return;
    const c = new AbortController();
    const timer = setTimeout(() => {
      if (running && execution)
        wizardApi
          .execution(
            execution.session_id,
            execution.id,
            execution.shop_id,
            c.signal,
          )
          .then((result) => {
            if (c.signal.aborted) return;
            setExecution(result);
            refresh((i) => i + 1);
          })
          .catch(() => {
            if (!c.signal.aborted)
              setError(
                "Chưa đọc được kết quả. Hãy kiểm tra lịch sử chuyển giao.",
              );
          });
      else refresh((i) => i + 1);
    }, 3000);
    return () => {
      clearTimeout(timer);
      c.abort();
    };
  }, [tick, scanning, execution, running]);
  if (!data || !first) return error ? <p role="alert">{error}</p> : null;
  const { links, shop_id: shop } = data;
  const channels = [...new Set(links.map((l) => l.channel_id))];
  const variants = product.variants.filter((v) =>
    links.some((l) => l.variant_id === v.id),
  );
  const same = links.every(
    (l) => l.session_id === first.session_id && l.revision === first.revision,
  );
  const ready =
    same &&
    first.scan_mode === "CATALOG_AND_ORDERS" &&
    first.status === "REVIEW_READY";
  const disabled = links.some((l) => l.issues.includes("CONTROL_DISABLED"));
  const session = first.session_id;
  function reset() {
    setConsent(false);
    setPlan(undefined);
    setError("");
  }
  function field(id: string, label: string) {
    return (
      <label className="flex items-center justify-between gap-3 text-caption">
        {label}
        <input
          aria-label={label}
          inputMode="numeric"
          placeholder="Chưa đếm"
          className="w-28 rounded-control border border-line bg-white px-2 py-2 text-right tabular-nums"
          disabled={busy || !!execution}
          value={numbers[id] ?? ""}
          onChange={(e) => {
            reset();
            setNumbers({ ...numbers, [id]: e.target.value });
          }}
        />
      </label>
    );
  }
  async function run(fn: (signal: AbortSignal) => Promise<void>) {
    if (lock.current) return;
    lock.current = true;
    setBusy(true);
    setError("");
    try {
      await fn(new AbortController().signal);
    } catch {
      setError(
        "Chưa thể hoàn tất. Kiểm tra phiên quét và kết nối rồi thử lại.",
      );
    } finally {
      lock.current = false;
      setBusy(false);
    }
  }
  const canReplace =
    same &&
    (!session ||
      (first.scan_mode === "CATALOG_ONLY" &&
        first.session_id === data.media_session &&
        first.status === "REVIEW_READY") ||
      (first.scan_mode === "CATALOG_AND_ORDERS" &&
        ["REVIEW_READY", "BLOCKED"].includes(first.status)));
  async function scan(signal: AbortSignal) {
    reset();
    const from = new Date(start + "T00:00:00+07:00");
    if (
      !Number.isFinite(from.getTime()) ||
      from.getTime() >= Date.now() ||
      Date.now() - from.getTime() > 365 * 86400000
    ) {
      setError("Chọn ngày bắt đầu trong 365 ngày gần đây.");
      return;
    }
    if (session) {
      const old = await getOnboardingSession(shop, session, signal);
      if (
        old.revision !== first!.revision ||
        old.scopes.length !== channels.length ||
        !old.scopes.every((s) => channels.includes(s.channel_id))
      )
        throw Error();
      const cmd = { shop_id: shop, expected_revision: old.revision };
      await commandOnboardingSession(
        session,
        "cancel",
        cmd,
        key([session, cmd]),
        signal,
      );
    }
    const body = {
      shop_id: shop,
      channel_ids: channels,
      orders_from: from.toISOString(),
      orders_to: new Date().toISOString(),
    };
    try {
      await createOnboardingSession(body, key(body), signal);
    } finally {
      setClose(false);
      refresh((i) => i + 1);
    }
  }
  const valid = variants.every((v) => {
    const n = quantity(numbers[v.id]);
    const targets = links
      .filter((l) => l.variant_id === v.id)
      .map((l) => quantity(numbers[l.listing_id]));
    return (
      n !== null &&
      targets.every((t) => t !== null) &&
      targets.reduce<number>((s, t) => s + (t ?? 0), 0) <= n
    );
  });
  async function preview(signal: AbortSignal) {
    reset();
    const body: Schema["CutoverInput"] = {
      shop_id: shop,
      expected_revision: first!.revision,
      counts: variants.map((v) => ({
        variant_id: v.id,
        physical_count: quantity(numbers[v.id])!,
        count_basis: "core_physical_including_unshipped",
        unavailable_non_order: 0,
        unavailable_confirmed: false,
      })),
      targets: links.map((l) => ({
        listing_id: l.listing_id,
        quantity: quantity(numbers[l.listing_id])!,
        tiki_zero_consent: false,
      })),
    };
    const p = await wizardApi.preview(
      session,
      body,
      key([session, body]),
      signal,
    );
    if (
      !matchesSelection(p, body) ||
      p.session_id !== session ||
      p.shop_id !== shop
    )
      throw Error();
    setPlan(p);
  }
  const noChange = plan?.rows.every(
    (r) =>
      r.reviewable &&
      r.targets.every(
        (t) =>
          t.observed_quantity != null &&
          t.observed_quantity === t.proposed_quantity,
      ),
  );
  const eligible =
    ready &&
    valid &&
    product.status === "active" &&
    links.every((l) => l.current && !l.issues.length) &&
    plan &&
    validPlan(plan, shop, session, first.revision) &&
    noChange;
  async function activate(signal: AbortSignal) {
    if (!eligible || !plan || !consent) return;
    const p = await wizardApi.readPreview(session, plan.id, shop, signal);
    if (!samePlan(plan, p) || !validPlan(p, shop, session, first!.revision)) {
      reset();
      throw Error();
    }
    const body: Schema["HandoffConfirmInput"] = {
      shop_id: shop,
      expected_revision: first!.revision,
      preview_id: p.id,
      digest: p.digest,
      variant_ids: p.rows.map((r) => r.variant_id),
      ...handoffWindow(new Date().toISOString(), p.expires_at),
      control_all_budget_listings: true,
      confirm_core_effects: true,
      confirm_open_orders: true,
      tiki_zero_listing_ids: [],
    };
    setExecution(
      await wizardApi.confirm(session, body, key(["confirm", p.id]), signal),
    );
  }
  const photo = new URLSearchParams({
    media: "1",
    reviewShop: shop,
    reviewSession: data.media_session,
    batch: data.media_preview,
  });
  return (
    <section
      className="grid gap-4 rounded-card border border-line bg-white p-5 text-body-sm"
      aria-label="Thiết lập sau nhập"
    >
      <header className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="font-display text-xl font-bold">
            Hoàn thiện sản phẩm
          </h2>
          <p className="text-graphite">
            {variants.length} biến thể · {channels.length} kênh · {links.length}{" "}
            bản đăng đã ghép
          </p>
        </div>
        <a
          href={"?" + photo}
          className="font-semibold underline underline-offset-4"
        >
          {data.has_image ? "Xem thư viện ảnh" : "Thêm ảnh từ kênh"}
        </a>
      </header>
      <details open={!links.every((l) => l.listed)}>
        <summary className="cursor-pointer font-semibold">
          Kiểm kê và đồng bộ
        </summary>
        <p className="my-3 text-graphite">
          Đếm hàng tại kho, kể cả hàng giữ cho đơn chưa giao. Nhập số muốn bán
          trên từng kênh. Để trống nếu chưa đếm.
        </p>
        <div className="grid gap-3 lg:grid-cols-2">
          {variants.map((v) => {
            const row = plan?.rows.find((r) => r.variant_id === v.id);
            const ls = links.filter((l) => l.variant_id === v.id);
            const total = ls.reduce(
              (n, l) => n + (quantity(numbers[l.listing_id]) ?? 0),
              0,
            );
            const count = quantity(numbers[v.id]);
            return (
              <article
                key={v.id}
                className="grid content-start gap-3 rounded-control bg-surface-container-low p-4"
              >
                <strong>
                  {v.color === "BLACK" ? "Đen" : v.color} · {v.size} · {v.sku}
                </strong>
                {field(v.id, "Thực đếm · " + v.size)}
                {ls.map((l) => (
                  <div key={l.listing_id} className="border-t border-line pt-2">
                    {field(l.listing_id, l.channel + " · " + l.external_sku)}
                    <span className="text-caption text-graphite">
                      {l.issues
                        .filter((i) => i !== "CONTROL_DISABLED")
                        .map((i) => advice[i])
                        .join(" · ") ||
                        (l.listed ? "Đang liên kết" : "Đã ghép")}
                    </span>
                  </div>
                ))}
                {count !== null && (
                  <p className={total > count ? "text-error" : ""}>
                    Phân bổ {total} / {count}
                    {total > count ? " · Vượt số đếm" : ""}
                  </p>
                )}
                {count !== null &&
                  total <= count &&
                  ls.every((l) => quantity(numbers[l.listing_id]) !== null) &&
                  !row && (
                    <p className="text-caption text-graphite">
                      Còn {count - total} chưa phân bổ · Chưa trừ đơn đang giữ
                    </p>
                  )}
                {row && (
                  <p>
                    {row.reviewable
                      ? "Có thể bán " +
                        row.projected_ats +
                        " · Còn lại " +
                        row.unallocated
                      : [
                          ...new Set(
                            row.issues.map(
                              (i) => advice[i] || "Kiểm tra tồn và đơn đang mở",
                            ),
                          ),
                        ].join(" · ")}
                  </p>
                )}
              </article>
            );
          })}
        </div>
        <div className="mt-4 grid gap-3">
          {product.status !== "active" && (
            <button
              className="justify-self-start font-semibold underline"
              onClick={lifecycle}
            >
              Kiểm tra trạng thái mở bán trong OctoFlow
            </button>
          )}
          {!running && !execution && (
            <details open={!ready}>
              <summary className="cursor-pointer font-semibold">
                Đối chiếu đơn và tồn trên kênh
              </summary>
              {scanning ? (
                <p role="status">Đang đọc danh mục và đơn hàng…</p>
              ) : !canReplace ? (
                <p>Hãy kiểm tra các phiên đang mở trong lịch sử quét.</p>
              ) : (
                <div className="mt-3 grid justify-items-start gap-3">
                  {first.status === "BLOCKED" && (
                    <p>
                      Chưa đọc đủ dữ liệu. Kiểm tra quyền đọc đơn trên các kênh.
                    </p>
                  )}
                  <label>
                    Đọc đơn từ ngày{" "}
                    <input
                      className="rounded-control border border-line p-2"
                      type="date"
                      value={start}
                      onChange={(e) => setStart(e.target.value)}
                    />{" "}
                    đến hiện tại
                  </label>
                  {session && (
                    <label>
                      <input
                        type="checkbox"
                        checked={close}
                        onChange={(e) => setClose(e.target.checked)}
                      />{" "}
                      Kết thúc phiên quét hiện tại của các tài khoản này. Giữ
                      sản phẩm đã nhập, dừng đối chiếu trong phiên cũ.
                    </label>
                  )}
                  <Button
                    variant="secondary"
                    disabled={
                      busy ||
                      !start ||
                      (!!session && !close) ||
                      new Date(start).getTime() >= Date.now()
                    }
                    onClick={() => void run(scan)}
                  >
                    Đọc lại {channels.length} tài khoản
                  </Button>
                  <p className="text-caption">
                    Đọc toàn bộ tài khoản để kiểm tra đơn đang mở. Chưa nhập đơn
                    hoặc đổi tồn.
                  </p>
                </div>
              )}
            </details>
          )}
          {disabled && (
            <p className="rounded-control bg-surface-container-low p-3">
              Đồng bộ đang tắt. Bạn có thể kiểm tra số lượng mà không thay đổi
              tồn trên kênh.
            </p>
          )}
          {!execution && (
            <div className="flex flex-wrap items-center gap-3">
              <Button
                variant="secondary"
                disabled={!ready || !valid || busy}
                onClick={() => void run(preview)}
              >
                {ready
                  ? "Xem trước phân bổ"
                  : "Cần đối chiếu đơn trước khi xác nhận"}
              </Button>
              {plan && !noChange && (
                <p>
                  Chỉ kích hoạt khi phân bổ khớp với tồn đã xác minh trên kênh.
                </p>
              )}
              {eligible && (
                <label>
                  <input
                    type="checkbox"
                    checked={consent}
                    onChange={(e) => setConsent(e.target.checked)}
                  />{" "}
                  Tôi xác nhận tồn, đơn mở và tạm dừng nhận đơn để chuyển giao.
                  Sau kích hoạt, OctoFlow quản lý tồn và đơn trên các kênh này.
                </label>
              )}
              <Button
                disabled={!eligible || !consent || busy}
                onClick={() => void run(activate)}
              >
                Kích hoạt đồng bộ
              </Button>
            </div>
          )}
          {execution && (
            <p role="status">
              {running
                ? "Đang xác minh chuyển giao…"
                : execution.status === "VERIFIED"
                  ? "Đã kích hoạt đồng bộ."
                  : "Chuyển giao chưa hoàn tất. Kiểm tra lịch sử trước khi tiếp tục."}
            </p>
          )}
          {error && <p role="alert">{error}</p>}
          <a
            href={
              "/ai?section=listing-review&reviewShop=" +
              shop +
              "&reviewSession=" +
              session
            }
            className="justify-self-start underline"
          >
            Xem phiên quét và lịch sử
          </a>
        </div>
      </details>
    </section>
  );
}
