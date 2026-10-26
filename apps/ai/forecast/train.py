"""Huấn luyện + chọn mô hình dự báo 7 ngày cho shop (PROTOCOL_v5.md). Đọc doanh số xuất từ app, ghi artifact + báo cáo.

  python shop_train.py --sales sales_daily.csv --variants variants.csv --out ../shop_model [--demand gross|net] [--chronos]

Quy trình (chỉ dùng lịch sử có nhãn, chia theo thời gian):
  1. validation = n ngày gốc cuối trước test, test = n ngày gốc cuối (cách 7 ngày); train = các ngày gốc hằng ngày trước đó.
  2. Ứng viên: SES, TSB, GLM nhân tính trên mức SES (lịch VN, giá, xu hướng), LightGBM nhỏ (nếu đủ dòng), Chronos+SES (nếu bật), Ensemble.
  3. Hiệu chỉnh c, điểm = trung bình WAPE/WAPE_SES và RMSE/RMSE_SES trên VALIDATION; chọn thấp nhất.
  4. CỔNG: nếu điểm validation của mô hình chọn > GATE (không hơn SES đủ rõ) thì dùng SES. Không dùng test để chọn.
  5. Test chỉ để báo cáo (bootstrap theo ngày gốc, khoảng 80%, tồn kho ở mức phục vụ 95%).
  6. Refit trên toàn bộ dữ liệu có nhãn, ghi artifact. Lịch sử quá ngắn thì chỉ ghi SES mặc định, nói rõ trong manifest.
"""
from __future__ import annotations

import argparse
import datetime as dt
import hashlib
import json
import pathlib
import sys

import numpy as np
import pandas as pd

from .core import (GLM_COLS, H, LGB_COLS, UpliftGLM, baseline_cols, bootstrap_wape, calib, inventory, interval, make_table, metrics,
                       resid_quantiles, score, shop_split)
from .model import Deployed, load_chronos, load_lstm
from .panel import load_panel

GATE = 0.98            # mô hình chọn phải có điểm validation <= 0.98 (tốt hơn SES ít nhất ~2%) mới thay SES
LGB_MIN_ROWS = 1500    # ít hơn thì không huấn luyện LightGBM (quá ít dòng độc lập)
DEFAULT_RQ = {"0.1": -1.0, "0.9": 1.8, "0.95": 2.4}  # phần dư chuẩn hoá mặc định khi chưa đo được (chỉ dùng cho nhánh dự phòng)
LGB_PARAMS = dict(objective="tweedie", tweedie_variance_power=1.5, learning_rate=0.03, num_leaves=8, min_data_in_leaf=30, feature_fraction=0.8,
                  bagging_fraction=0.8, bagging_freq=1, lambda_l2=10.0, max_bin=63, verbose=-1, seed=7, num_threads=2)
SES_GRID = (0.02, 0.05, 0.1, 0.2, 0.3)
TSB_GRID = [(a, b) for a in (0.05, 0.1, 0.2) for b in (0.02, 0.05, 0.1)]
GLM_ALPHAS = (1.0, 10.0, 100.0, 1000.0)
NICE = {"ses": "SES", "tsb": "TSB", "glm": "GLM lịch+giá trên SES", "lgb": "LightGBM nhỏ", "v2": "Chronos + SES", "ens": "Ensemble", "ma91": "MA91", "prior": "Tiền huấn luyện (M5)", "lstm": "LSTM nhỏ tiền huấn luyện"}


def fit_lgb(tr, va, rounds_scale=1.0):
    import lightgbm as lgb
    d = lgb.Dataset(tr[LGB_COLS], tr.y)
    b = lgb.train(LGB_PARAMS, d, num_boost_round=800, valid_sets=[lgb.Dataset(va[LGB_COLS], va.y, reference=d)], callbacks=[lgb.early_stopping(60, verbose=False)])
    return b, max(int(b.best_iteration * rounds_scale), 20)


def refit_lgb(rows, n):
    import lightgbm as lgb
    return lgb.train(LGB_PARAMS, lgb.Dataset(rows[LGB_COLS], rows.y), num_boost_round=n)


def write_fallback(out, p, cat_levels, reason, sim):
    m = {"model_id": "octoflow-shop-forecast", "version": "shop-fallback-" + p.data_hash[:8], "final": "ses", "members": [], "c": 1.0,
         "ses_alpha": 0.1, "tsb": [0.1, 0.05], "resid_quantiles": DEFAULT_RQ, "cat_levels": cat_levels, "horizon_days": H,
         "fallback_only": True, "min_history_days_per_sku": 56, "reason": reason, "demand": p.demand, "data_hash": p.data_hash, "simulated_data": sim,
         "history_days": int(len(p.dates)), "skus": int(len(p.skus))}
    out.mkdir(parents=True, exist_ok=True)
    (out / "manifest.json").write_text(json.dumps(m, indent=2, ensure_ascii=False), encoding="utf-8")
    return m


def write_default(out):
    """Artifact mặc định không cần dữ liệu: chỉ SES với khoảng dự báo rộng. Dịch vụ dùng nó cho tới khi shop có >= 148 ngày lịch sử."""
    m = {"model_id": "octoflow-shop-forecast", "version": "shop-default-ses/1", "final": "ses", "members": [], "c": 1.0,
         "ses_alpha": 0.1, "tsb": [0.1, 0.05], "resid_quantiles": DEFAULT_RQ, "cat_levels": [], "horizon_days": H,
         "fallback_only": True, "min_history_days_per_sku": 56, "reason": "mặc định: chưa có lịch sử bán đủ dài để chọn mô hình (cần >= 148 ngày)", "demand": "gross",
         "data_hash": "none", "simulated_data": False, "history_days": 0, "skus": 0}
    out = pathlib.Path(out)
    out.mkdir(parents=True, exist_ok=True)
    (out / "manifest.json").write_text(json.dumps(m, indent=2, ensure_ascii=False), encoding="utf-8")
    return m


def run(sales, variants, out, demand="gross", use_chronos=False, chronos_path=None, quiet=False, prior_path=None, lstm_path=None):
    out = pathlib.Path(out)
    p = load_panel(sales, variants, demand)
    sim_file = pathlib.Path(sales).parent / "sim_manifest.json"
    sim = bool(sim_file.exists() and json.loads(sim_file.read_text(encoding="utf-8")).get("simulated"))
    cat_levels = sorted(p.attrs.category.fillna("").astype(str).unique()) if p.attrs is not None else []
    sp = shop_split(len(p.dates))
    if sp is None:
        m = write_fallback(out, p, cat_levels, f"lịch sử {len(p.dates)} ngày quá ngắn để chọn mô hình (cần >= 148 ngày)", sim)
        print("FALLBACK:", m["reason"])
        return m
    tab = make_table(p, sp["all"], cat_levels)
    sel = lambda key: tab[tab.t.isin(sp[key])].reset_index(drop=True)
    tr, va, te, rf = sel("train"), sel("val"), sel("test"), sel("refit")
    log = (lambda *a: None) if quiet else print
    log(f"SKU {len(p.skus)} | ngày {len(p.dates)} | train {len(tr)} val {len(va)} test {len(te)} dòng | n_eval {sp['n_eval']} | mô phỏng={sim}")

    # --- baseline: tham số chọn trên validation
    ses_a = min(SES_GRID, key=lambda a: metrics(va.y, baseline_cols(p, va.copy(), a, (0.1, 0.05)).f_ses)["wape"])
    tsb_ab = min(TSB_GRID, key=lambda ab: metrics(va.y, baseline_cols(p, va.copy(), ses_a, ab).f_tsb)["wape"])
    for d in (tr, va, te, rf, tab):
        baseline_cols(p, d, ses_a, tsb_ab)

    tmp = {"ses_alpha": ses_a, "tsb": list(tsb_ab), "members": [], "final": "ses", "c": 1.0, "resid_quantiles": DEFAULT_RQ}
    chronos = load_chronos(chronos_path) if use_chronos else None
    prior = None
    if prior_path:
        import lightgbm as lgb
        prior = lgb.Booster(model_file=str(prior_path))

    lstm, lstm_sha = None, None
    if lstm_path:
        lstm_path = pathlib.Path(lstm_path)
        lstm_sha = hashlib.sha256(lstm_path.read_bytes()).hexdigest()
        side = lstm_path.with_suffix(".json")
        if side.exists() and json.loads(side.read_text(encoding="utf-8")).get("sha256") not in (None, lstm_sha):
            raise ValueError(f"sha256 của {lstm_path} không khớp {side.name}")
        lstm = load_lstm(lstm_path, lstm_sha)

    # --- GLM: chọn mức phạt trên validation
    glm_tr = {a: UpliftGLM(a).fit(tr, tr.f_ses.to_numpy()) for a in GLM_ALPHAS}
    glm_a = min(GLM_ALPHAS, key=lambda a: metrics(va.y, glm_tr[a].predict(va, va.f_ses.to_numpy()))["wape"])
    glm_rf = UpliftGLM(glm_a).fit(rf, rf.f_ses.to_numpy())
    # --- LightGBM nhỏ (chỉ khi đủ dòng)
    bst_tr = bst_rf = None
    lgb_iters = 0
    if len(tr) >= LGB_MIN_ROWS:
        bst_tr, lgb_iters = fit_lgb(tr, va, 1.0)
        bst_rf = refit_lgb(rf, int(lgb_iters * 1.15))
    mem_va = Deployed(tmp, glm_tr[glm_a], bst_tr, chronos, prior, lstm).members(p, va)
    mem_te = Deployed(tmp, glm_rf, bst_rf, chronos, prior, lstm).members(p, te)

    ref_v = metrics(va.y, mem_va["ses"])
    val_scores = {}
    for k, f in mem_va.items():
        c = calib(va.y, f)
        mm = metrics(va.y, f * c)
        val_scores[k] = {"c": c, "val": mm, "score": score(mm, ref_v)}
    pool = [k for k in val_scores if k != "ses"]
    members = sorted(pool, key=lambda k: val_scores[k]["score"])[:3]
    if len(members) >= 2:
        fe = np.mean([mem_va[k] for k in members], axis=0)
        c = calib(va.y, fe)
        mm = metrics(va.y, fe * c)
        val_scores["ens"] = {"c": c, "val": mm, "score": score(mm, ref_v)}
    best = min(val_scores, key=lambda k: val_scores[k]["score"])
    final = best if val_scores[best]["score"] <= GATE else "ses"
    gate = {"threshold": GATE, "best_candidate": best, "best_score": val_scores[best]["score"], "passed": final != "ses" or best == "ses"}
    log("validation:", {k: round(v["score"], 3) for k, v in val_scores.items()}, "→ chọn", final, "(cổng", "qua" if gate["passed"] else "KHÔNG qua", ")")

    def point(mem, name):
        raw = np.mean([mem[k] for k in members], axis=0) if name == "ens" else mem[name]
        return raw * val_scores[name]["c"] if name in val_scores else raw
    f_va = point(mem_va, final)
    f_te = point(mem_te, final)
    rq_val = resid_quantiles(va.y, f_va)

    # --- báo cáo trên test (chỉ để báo cáo)
    te_eval = te.assign(**{f"f_{k}": point(mem_te, k) for k in val_scores}, f_final=f_te)
    rng = np.random.default_rng(1)
    boot = {"vs_ses": bootstrap_wape(te_eval, "f_final", "f_ses", rng)}
    if "v2" in val_scores:
        boot["vs_v2"] = bootstrap_wape(te_eval, "f_final", "f_v2", rng)
    lo, hi, q95 = interval(f_te, rq_val)
    lo, hi = np.minimum(lo, f_te), np.maximum(hi, f_te)
    q95 = np.maximum(q95, f_te)
    test = {k: metrics(te.y, te_eval[f"f_{k}"]) for k in val_scores}
    test["final"] = metrics(te.y, f_te)
    _, _, q95_va = interval(f_va, rq_val)
    inv = {"ses": inventory(va.y, point(mem_va, "ses"), te.y, te_eval.f_ses),
           "final": inventory(va.y, f_va, te.y, f_te), "final_q95_policy": inventory(va.y, np.maximum(q95_va, f_va), te.y, q95)}
    base_stock = inv["ses"]["stock_units"]
    for v in inv.values():
        v["stock_vs_ses"] = v["stock_units"] / max(base_stock, 1e-9) - 1.0
    by_vol = {}
    for name, g in te_eval.assign(lo=lo, hi=hi).groupby(pd.cut(te_eval.s91, [-1, 10, 50, 200, 1e9], labels=["<=10", "11-50", "51-200", ">200"]), observed=True):
        by_vol[str(name)] = {"rows": int(len(g)), "ses": round(metrics(g.y, g.f_ses)["wape"], 3), "final": round(metrics(g.y, g.f_final)["wape"], 3),
                             "coverage": round(float(((g.y >= g.lo) & (g.y <= g.hi)).mean()), 3)}
    report = {"split": {k: (v if k == "n_eval" else [int(x) for x in (v[:1] + v[-1:])]) for k, v in sp.items()}, "rows": {"train": len(tr), "val": len(va), "test": len(te)},
              "val_scores": val_scores, "members": members, "final": final, "gate": gate, "test": test, "bootstrap": boot,
              "interval": {"coverage": float(((te.y >= lo) & (te.y <= hi)).mean()), "width": float((hi - lo).mean()), "resid_quantiles_val": rq_val},
              "inventory": inv, "by_volume": by_vol, "ses_alpha": ses_a, "tsb": list(tsb_ab), "glm_alpha": glm_a,
              "glm_coef": dict(zip(GLM_COLS, map(float, glm_rf.coef))), "lgb_rounds": lgb_iters, "simulated_data": sim}

    # --- triển khai: refit trên toàn bộ dữ liệu có nhãn; c và phần dư lấy từ các cửa sổ ngoài mẫu (val + test)
    yvt = np.concatenate([va.y.to_numpy(), te.y.to_numpy()])
    raw_vt = np.concatenate([point(mem_va, final) / (val_scores[final]["c"] if final in val_scores else 1.0),
                             point(mem_te, final) / (val_scores[final]["c"] if final in val_scores else 1.0)])
    c_dep = calib(yvt, raw_vt)
    rq_dep = resid_quantiles(yvt, raw_vt * c_dep)
    glm_all = UpliftGLM(glm_a).fit(tab, tab.f_ses.to_numpy()) if final in ("glm", "ens") or "glm" in members else None
    bst_all = refit_lgb(tab, int(lgb_iters * 1.2)) if bst_tr is not None and (final == "lgb" or "lgb" in members) else None
    uses = set(members) if final == "ens" else {final}
    manifest = {"model_id": "octoflow-shop-forecast", "horizon_days": H, "final": final, "members": members if final == "ens" else [final] if final != "ses" else [],
                "c": c_dep, "resid_quantiles": rq_dep, "interval_level": 0.8, "ses_alpha": ses_a, "tsb": list(tsb_ab), "cat_levels": cat_levels,
                "glm_alpha": glm_a, "gate": gate, "demand": demand, "data_hash": p.data_hash, "simulated_data": sim,
                "history_days": int(len(p.dates)), "history_range": [str(p.dates[0].date()), str(p.dates[-1].date())], "skus": int(len(p.skus)),
                "min_history_days_per_sku": 56, "calendar": "vn-cal/1", "fallback_only": False,
                "uses_chronos": "v2" in uses, "uses_prior": "prior" in uses, "uses_lstm": "lstm" in uses, "created_at": dt.datetime.now(dt.timezone.utc).isoformat(timespec="seconds")}
    manifest["version"] = "shop-" + hashlib.sha1(json.dumps({k: manifest[k] for k in ("final", "members", "c", "data_hash", "ses_alpha")}, sort_keys=True).encode()).hexdigest()[:8]
    out.mkdir(parents=True, exist_ok=True)
    for f in ("glm.json", "lgb.txt", "prior.txt", "lstm.pt"):
        (out / f).unlink(missing_ok=True)
    if glm_all is not None and ("glm" in uses):
        (out / "glm.json").write_text(json.dumps(glm_all.to_json()), encoding="utf-8")
    if bst_all is not None and ("lgb" in uses):
        bst_all.save_model(str(out / "lgb.txt"))
    if prior_path and "prior" in uses:
        import shutil
        shutil.copy(prior_path, out / "prior.txt")
    if lstm_path and "lstm" in uses:
        import shutil
        shutil.copy(lstm_path, out / "lstm.pt")
        manifest["lstm_sha256"] = lstm_sha
    (out / "manifest.json").write_text(json.dumps(manifest, indent=2, ensure_ascii=False), encoding="utf-8")
    (out / "report.json").write_text(json.dumps(report, indent=2, ensure_ascii=False), encoding="utf-8")
    (out / "report.md").write_text(render(report, manifest), encoding="utf-8")
    log("test:", {k: round(v["wape"], 3) for k, v in test.items()}, "| coverage", round(report["interval"]["coverage"], 3), "| manifest", manifest["version"])
    return manifest


def render(r, m) -> str:
    f3 = lambda x: f"{x:.3f}"
    t = r["test"]
    names = [k for k in t if k != "final"]
    head = "| " + " | ".join(NICE.get(k, k) for k in names) + " | **Mô hình cuối** |\n|" + "---|" * (len(names) + 1)
    wape = "| " + " | ".join(f3(t[k]["wape"]) for k in names) + f" | **{f3(t['final']['wape'])}** |"
    vs = " | ".join(f"{NICE.get(k, k)} {r['val_scores'][k]['score']:.3f}" for k in r["val_scores"])
    b = r["bootstrap"]["vs_ses"]
    inv = r["inventory"]
    sim = "\n> ⚠ **Dữ liệu này là MÔ PHỎNG** (do `shop_gen.py` tạo). Kết quả chỉ chứng minh đường ống chạy đúng, không chứng minh độ chính xác ngoài đời.\n" if m["simulated_data"] else ""
    coef = ", ".join(f"{k}={v:+.2f}" for k, v in r["glm_coef"].items())
    return f"""# Báo cáo mô hình dự báo shop – {m['version']}
{sim}
Dữ liệu: {m['skus']} SKU, {m['history_days']} ngày ({m['history_range'][0]} → {m['history_range'][1]}), nhu cầu = {m['demand']}. Validation/test: {r['split']['n_eval']} ngày gốc mỗi phần (cách 7 ngày).

## Mô hình được chọn: **{NICE.get(m['final'], m['final'])}**
Điểm validation (thấp hơn tốt hơn, 1.0 = bằng SES): {vs}. Cổng chọn: điểm ≤ {r['gate']['threshold']} mới thay SES; ứng viên tốt nhất `{r['gate']['best_candidate']}` đạt {r['gate']['best_score']:.3f} → **{'thay SES' if m['final'] != 'ses' else 'giữ SES'}**.

## WAPE trên test (chỉ để báo cáo)
{head}
{wape}

Hơn SES: Δ WAPE = {b['mean'] * 100:+.2f} điểm, khoảng 90% [{b['p05'] * 100:+.2f}; {b['p95'] * 100:+.2f}], thắng {b['origins_beat']}/{b['origins']} ngày gốc.
Chỉ {b['origins']} ngày gốc nên khoảng tin cậy rộng; đừng đọc quá mức.

## Khoảng 80% và tồn kho (mức phục vụ 95%)
Bao phủ test {r['interval']['coverage'] * 100:.1f}% (mục tiêu 80%).
| Cách | Tỉ lệ đáp ứng | Tồn so với SES | Tồn dư / nhu cầu |
|---|---|---|---|
| SES | {inv['ses']['fill_rate'] * 100:.1f}% | +0.0% | {inv['ses']['excess_per_demand'] * 100:.0f}% |
| Mô hình cuối (k·dự báo) | {inv['final']['fill_rate'] * 100:.1f}% | {inv['final']['stock_vs_ses'] * 100:+.1f}% | {inv['final']['excess_per_demand'] * 100:.0f}% |
| Mô hình cuối (phân vị 95%) | {inv['final_q95_policy']['fill_rate'] * 100:.1f}% | {inv['final_q95_policy']['stock_vs_ses'] * 100:+.1f}% | {inv['final_q95_policy']['excess_per_demand'] * 100:.0f}% |

## Hệ số GLM (đã chuẩn hoá; dương = tăng nhu cầu so với mức SES)
{coef}

## Giới hạn
- Dự báo tổng 7 ngày kế tiếp cho từng SKU, không dự báo trong ngày; buffer đồng bộ (phút–giờ) cần quy đổi và phải kiểm bằng simulator.
- SKU có dưới 56 ngày lịch sử hoặc không bán trong 91 ngày không được dự báo bằng mô hình học (dịch vụ trả SES dự phòng hoặc bỏ qua).
- Nhu cầu bị che khi hết hàng không được tách; đơn huỷ bị loại khỏi nhu cầu.
"""


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--sales")
    ap.add_argument("--variants")
    ap.add_argument("--out", required=True)
    ap.add_argument("--default", action="store_true", help="chỉ ghi artifact mặc định (SES), không cần dữ liệu")
    ap.add_argument("--demand", default="gross", choices=["gross", "net"])
    ap.add_argument("--chronos", action="store_true")
    ap.add_argument("--chronos-path")
    ap.add_argument("--lstm", help="trọng số LSTM nhỏ tiền huấn luyện (lstm_*.pt, kèm lstm_*.json có sha256); thành ứng viên, vẫn qua cổng")
    ap.add_argument("--prior", help="mô hình tiền huấn luyện (prior.txt do train_prior.py ghi); thành ứng viên, vẫn qua cổng")
    a = ap.parse_args()
    if a.default:
        write_default(a.out)
        return
    if not a.sales:
        ap.error("--sales là bắt buộc trừ khi dùng --default")
    run(a.sales, a.variants, a.out, a.demand, a.chronos, a.chronos_path, prior_path=a.prior, lstm_path=a.lstm)


if __name__ == "__main__":
    sys.exit(main())
