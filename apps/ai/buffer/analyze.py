"""Phân tích EX03 theo PROTOCOL_buffer.md: tiêu chí 1-3 từng chế độ, độ nhạy tỉ lệ phạt và khối lượng. Ghi docs/ai/buffer/RESULTS_tables.md."""
from __future__ import annotations

import json
import pathlib

import numpy as np

RES = pathlib.Path(__file__).resolve().parents[3] / "docs/ai/buffer"
DELTAS = ["1", "5", "15", "60"]
RATIOS = [1, 3, 10, 30]
MIN_OVER_PER_1000 = 5.0


def load(path):
    d = json.load(open(path, encoding="utf-8"))
    return d["lock"], d["results"]


def per_seed(res, delta, name, ratio):
    out = []
    for s in res:
        r = res[s][delta][name]
        out.append(1000 * (ratio * r["over_orders"] + r["lost_orders"]) / max(r["orders"], 1))
    return np.array(out)


def pooled(res, delta, name):
    o = sum(res[s][delta][name]["over_orders"] for s in res)
    l = sum(res[s][delta][name]["lost_orders"] for s in res)
    n = sum(res[s][delta][name]["orders"] for s in res)
    return 1000 * o / n, 1000 * l / n, o, l, n


def boot_ci(diff, rng, n=5000):
    m = [rng.choice(diff, len(diff)).mean() for _ in range(n)]
    return float(np.percentile(m, 5)), float(np.percentile(m, 95))


def regime_block(rg, vol=None, lines=None):
    suffix = f"_vol{vol}" if vol else ""
    lock, res = load(RES / f"buffer_test_{rg}{suffix}.json")
    rng = np.random.default_rng(7)
    out = [f"### Chế độ `{rg}`" + (f", khối lượng ×{vol}" if vol else "")]
    out.append("| Δ (phút) | Chính sách đã khoá | Bán quá tồn /1000 đơn | Bán hụt /1000 đơn | Chi phí (phạt 3) |\n|---|---|---|---|---|")
    crit = {"c1": [], "c2": [], "c3": [], "applicable": []}
    for d in DELTAS:
        names = list(res[next(iter(res))][d])
        fam = lock[d]
        for n in names:
            o, l, _, _, _ = pooled(res, d, n)
            out.append(f"| {d} | `{n}` | {o:.2f} | {l:.1f} | {3 * o + l:.1f} |")
        p0 = pooled(res, d, "P0")
        applicable = p0[0] >= MIN_OVER_PER_1000
        crit["applicable"].append(applicable)
        base_names = [n for n in ("P0", fam["PF"], fam["PP"]) if n in names]
        costs = {n: per_seed(res, d, n, 3).mean() for n in base_names}
        best = min(costs, key=costs.get)
        pdn = fam["PD"]
        diff = per_seed(res, d, pdn, 3) - per_seed(res, d, best, 3)
        lo, hi = boot_ci(diff, rng)
        crit["c1"].append((d, pdn, best, float(diff.mean()), lo, hi, bool(hi < 0)))
        if int(d) >= 5:
            red = 1 - pooled(res, d, pdn)[2] / max(p0[2], 1)
            crit["c2"].append((d, red, bool(red >= 0.5)))
            for sc in ("0.7", "1.3"):
                nm = f"{pdn}_s{sc}"
                if nm in res[next(iter(res))][d]:
                    crit["c3"].append((d, sc, bool(per_seed(res, d, nm, 3).mean() < per_seed(res, d, "P0", 3).mean())))
    out.append("")
    out.append("**Tiêu chí (đặt trước):**")
    if sum(crit["applicable"]) < 3:
        out.append(f"* Không áp dụng: P0 chỉ có ≥ {MIN_OVER_PER_1000:g} đơn bán quá tồn/1000 đơn ở {sum(crit['applicable'])}/4 giá trị Δ (bán quá tồn quá hiếm).")
    out.append("* (1) PD thấp hơn họ tốt nhất trong {P0, PF, PP}, CI 90% của hiệu không chứa 0: " + "; ".join(f"Δ{d}: {'ĐẠT' if ok else 'trượt'} (hiệu {m:+.1f} [{lo:+.1f}; {hi:+.1f}] so với `{b}`)" for d, _, b, m, lo, hi, ok in crit["c1"]) + f" → {sum(c[-1] for c in crit['c1'])}/4 (cần ≥ 3)")
    out.append("* (2) giảm ≥ 50% đơn bán quá tồn so với P0 (Δ ≥ 5): " + "; ".join(f"Δ{d}: {r:+.0%} {'ĐẠT' if ok else 'trượt'}" for d, r, ok in crit["c2"]))
    out.append("* (3) bền với dự báo lệch (chi phí < P0): " + "; ".join(f"Δ{d} s={s}: {'ĐẠT' if ok else 'trượt'}" for d, s, ok in crit["c3"]))
    out.append("")
    out.append("**Độ nhạy tỉ lệ phạt (chi phí trung bình, càng thấp càng tốt), Δ = 15 và 60:**\n\n| Δ | chính sách | " + " | ".join(f"phạt {r}" for r in RATIOS) + " |\n|---|---|" + "---|" * len(RATIOS))
    for d in ("15", "60"):
        fam = lock[d]
        for n in ("P0", fam["PF"], fam["PP"], fam["PD"], fam["PDT"]):
            out.append(f"| {d} | `{n}` | " + " | ".join(f"{per_seed(res, d, n, r).mean():.1f}" for r in RATIOS) + " |")
    out.append("")
    return "\n".join(out), crit


def main():
    parts = ["# EX03 – Dynamic Safety Buffer (MÔ PHỎNG; xem PROTOCOL_buffer.md)\n",
             "Mọi số liệu dưới đây đến từ mô phỏng (`simulated: true`), không phải đơn hàng thật. Chi phí = phạt × (đơn bán quá tồn /1000 đơn kênh) + (đơn bán hụt /1000 đơn kênh).\n"]
    for rg in ("base", "stress"):
        if (RES / f"buffer_test_{rg}.json").exists():
            blk, _ = regime_block(rg)
            parts.append(blk)
    for v in ("0.5", "2.0"):
        for rg in ("base", "stress"):
            if (RES / f"buffer_test_{rg}_vol{v}.json").exists():
                lock, res = load(RES / f"buffer_test_{rg}_vol{v}.json")
                rows = ["| Δ | P0 quá tồn/1000 | P0 hụt/1000 | PD quá tồn/1000 | PD hụt/1000 |", "|---|---|---|---|---|"]
                for d in DELTAS:
                    a, b = pooled(res, d, "P0"), pooled(res, d, lock[d]["PD"])
                    rows.append(f"| {d} | {a[0]:.2f} | {a[1]:.1f} | {b[0]:.2f} | {b[1]:.1f} |")
                parts.append(f"### Độ nhạy khối lượng ×{v}, chế độ `{rg}` (chỉ báo cáo)\n\n" + "\n".join(rows) + "\n")
    (RES / "RESULTS_tables.md").write_text("\n".join(parts), encoding="utf-8")
    print("\n".join(parts))


if __name__ == "__main__":
    main()
