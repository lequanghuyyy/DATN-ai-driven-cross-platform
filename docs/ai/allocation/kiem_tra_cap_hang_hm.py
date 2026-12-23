"""Kiểm tra ảnh hưởng của cách cấp hàng trong mô phỏng H&M 183 mã.
Chạy độc lập với Python 3.12, NumPy 1.26.2, SciPy 1.16.2. Không cần mô hình đã huấn luyện.
Đối chiếu simulate_hm.py và allocate.py tại 93cbfdca. Chỉ đọc dữ liệu H&M.
"""
import csv
import hashlib
from datetime import date, timedelta
from pathlib import Path

import numpy as np
from scipy.special import gammainc

ROOT = Path(__file__).resolve().parents[3]
DATA = ROOT / "octoflow_hm_products/octoflow_hm_products/du_lieu_ban_hang"
SHARES = [[.25] * 4, [.5, .1, .3, .1], [.1, .5, .1, .3]]
DAYS = 56
WARM = 28
WEIGHTS = 2.0 ** (-np.arange(27, -1, -1) / 7)


def panel():
    sales = DATA / "sales_daily.csv"
    digest = hashlib.sha256(sales.read_bytes()).hexdigest()
    if digest != "bb87bef017dda9cd0b61e038bf5c557b224a984fccecc5651c59fa9f110818cc":
        raise ValueError("Tệp H&M khác mẫu 183 mã đã dùng để kiểm tra.")
    print("H&M SHA-256", digest)
    hist = {}
    with sales.open(encoding="utf-8-sig") as f:
        for row in csv.DictReader(f):
            hist.setdefault(row["sku"], {})[date.fromisoformat(row["date"])] = int(row["qty"])
    end = max(max(h) for h in hist.values())
    keys = sorted(hist)
    # Đã có mặt ở đầu 28 ngày khởi động, trước validation 28 ngày và test 28 + 56 ngày.
    eligible = [j for j, key in enumerate(keys) if min(hist[key]) <= end - timedelta(days=139)]
    assert len(eligible) == 183 and end == date(2020, 9, 22)
    demands, starts, amounts, groups, scenarios = [], [], [], [], []
    with (DATA / "variants.csv").open(encoding="utf-8-sig") as f:
        products = {r["sku"]: r["product_id"] for r in csv.DictReader(f)}
    for j in eligible:
        h = hist[keys[j]]
        counts = [h.get(end - timedelta(days=i), 0) for i in range(83, -1, -1)]
        refill = max(1, int(sum(counts[:WARM]) / 14 + .5))
        for seed in range(200, 204):
            for sc in range(3):
                for q in (4, 8, 16):
                    rng = np.random.default_rng([seed, j, sc, q])
                    # Đều, lệch cố định, hoặc đổi tỷ trọng sau nửa kỳ đánh giá.
                    weights = SHARES[0] if sc == 0 else SHARES[1]
                    later = SHARES[2] if sc == 2 else weights
                    demands.append([
                        rng.multinomial(x, weights if t < WARM + DAYS // 2 else later)
                        for t, x in enumerate(counts)
                    ])
                    starts.append([q // 4] * 4)
                    amounts.append(refill)
                    groups.append(products[keys[j]])
                    scenarios.append(sc)
    return tuple(map(np.array, (demands, starts, amounts, groups, scenarios)))


def add_stock(q, refill, cycle, mode, history=None):
    if mode in ("fixed", "rotate"):
        offset = cycle * refill if mode == "rotate" else 0
        position = (np.arange(4) - np.asarray(offset).reshape(-1, 1)) % 4
        q += (refill[:, None] + 3 - position) // 4
    elif mode == "mean7":
        # Tối đa hóa số bán kỳ vọng 24 giờ, chỉ cấp hàng mới. Khi hòa, ưu tiên kênh ít quyền.
        lam = rates(history, shares(history))
        for i in range(refill.max()):
            rows = np.flatnonzero(refill > i)
            p = gammainc(q[rows] + 1, lam[rows])
            tied = p >= (p.max(axis=1, keepdims=True) - 1e-10)
            q[rows, np.where(tied, q[rows], np.inf).argmin(axis=1)] += 1
    elif mode == "lowest":
        for i in range(refill.max()):
            rows = np.flatnonzero(refill > i)
            q[rows, q[rows].argmin(axis=1)] += 1
    else:
        raise ValueError(mode)


def shares(seen):
    # Tỷ trọng dựa trên lịch sử đã bán của riêng nhánh đang xét.
    raw = .5 + (seen * WEIGHTS[None, :, None]).sum(axis=1)
    return raw / raw.sum(axis=1, keepdims=True)


def rates(seen, w):
    mu = (seen[:, -7:].sum(axis=(1, 2)) + .5) / 7
    return mu[:, None] * w


def move(q, seen, method):
    w = shares(seen)
    active = seen.sum(axis=(1, 2)) > 0
    if method == "D":
        # Phần dư lớn nhất, hòa theo thứ tự kênh. D chỉ chuyển 2 chiếc.
        total = q.sum(axis=1, keepdims=True)
        base = (total >= 4).astype(int)
        ideal = (total - 4 * base) * w
        target = base + ideal.astype(int)
        order = np.argsort(np.argsort(-(ideal % 1), kind="stable"))
        target += order < total - target.sum(axis=1, keepdims=True)
        source = (q >= target + 2) & (q >= 3)
        dest = target >= q + 2
        ok = active & source.any(axis=1) & dest.any(axis=1)
        q[ok, source.argmax(axis=1)[ok]] -= 2
        q[ok, dest.argmax(axis=1)[ok]] += 2
        return ok
    if method != "F":
        raise ValueError(method)
    # F dùng Mean7, lợi ích là tổng xác suất bán thêm trừ xác suất mất bán.
    lam = rates(seen, w)
    best = np.zeros(len(q))
    a, b, n = np.zeros((3, len(q)), dtype=int)
    # Với nhu cầu Poisson, gammainc(k, lambda) = P(D >= k), k >= 1.
    loss = gain = 0.0
    for units in (1, 2):
        loss = loss + gammainc(np.maximum(q - units + 1, 1), lam)
        gain = gain + gammainc(q + units, lam)
        for i in range(4):
            for j in range(4):
                if i == j:
                    continue
                improvement = gain[:, j] - loss[:, i]
                take = active & (q[:, i] > units) & (improvement > best + 1e-10)
                best[take] = improvement[take]
                a[take], b[take], n[take] = i, j, units
    ok = best > .1 + 1e-10
    q[ok, a[ok]] -= n[ok]
    q[ok, b[ok]] += n[ok]
    return ok


def simulate(demand, initial, refill, mode, method):
    q = initial.copy()
    seen = demand.copy()
    reviews = np.zeros(len(q), dtype=int)
    for day in range(DAYS):
        if day >= 2 and day % 2 == 0:
            add_stock(q, refill, day // 2 - 1, mode, seen[:, day : day + WARM])
        if method != "A":
            reviews += move(q, seen[:, day : day + WARM], method)
        seen[:, day + WARM] = np.minimum(q, demand[:, day + WARM])
        q -= seen[:, day + WARM]
    sold = seen[:, WARM:].sum(axis=(1, 2))
    assert (q >= 0).all() and (sold + q.sum(axis=1) == initial.sum(axis=1) + 27 * refill).all()
    return sold, reviews


def main():
    demand, initial, refill, group, scenarios = panel()
    units = demand[:, WARM:].sum(axis=(1, 2))
    # 4 seed × 3 kịch bản × 3 mức tồn đầu kỳ cho mỗi mã.
    print("SKU with refill = 1:", (refill[::36] == 1).sum())
    added = np.zeros_like(initial[::36])
    add_stock(added, refill[::36], 0, "fixed")
    print("Refill across channels per cycle:", added.sum(axis=0))
    # Cùng nhóm sản phẩm và cùng các lần lấy mẫu cho mọi nhánh.
    ids, idx = np.unique(group, return_inverse=True)
    ix = np.random.default_rng(20261213).integers(len(ids), size=(2000, len(ids)))

    def bootstrap(x):
        return np.bincount(idx, weights=x)[ix].sum(axis=1)

    denominators = bootstrap(units)
    # Mốc so sánh lý tưởng khi cùng bán một kho, cập nhật tức thì.
    pooled = initial.sum(axis=1)
    served = np.zeros_like(pooled)
    for day in range(DAYS):
        if day >= 2 and day % 2 == 0:
            pooled += refill
        result = np.minimum(pooled, demand[:, day + WARM].sum(axis=1))
        pooled -= result
        served += result
    print("Shared stock with no delay: %.4f" % (100 * served.sum() / units.sum()))
    baseline = None
    # A giữ nguyên sau nhập, D dùng luật theo tỷ trọng, F tối ưu bằng Mean7.
    for mode in ("fixed", "rotate", "lowest", "mean7"):
        for method in ("A", "D", "F"):
            sold, reviews = simulate(demand, initial, refill, mode, method)
            assert (sold <= served).all()
            if method == "A":
                reference = sold
                if mode == "lowest":
                    baseline = sold
                if mode == "mean7":
                    delta = 100 * bootstrap(sold - baseline) / denominators
                    print("Mean7 vs lowest (A) CI", np.quantile(delta, [.025, .975]))
            extra = 100 * (sold - reference).sum() / units.sum()
            ci = np.quantile(100 * bootstrap(sold - reference) / denominators, [.025, .975])
            by_sc = [
                round(100 * sold[scenarios == i].sum() / units[scenarios == i].sum(), 3)
                for i in range(3)
            ]
            print(
                mode, method, f"fill {100 * sold.sum() / units.sum():.4f}",
                f"reviews {100 * reviews.mean() / DAYS:.4f} gain vs A {extra:.4f}",
                f"CI [{ci[0]:.4f}, {ci[1]:.4f}] even/skew/shift", by_sc,
            )


if __name__ == "__main__":
    main()
