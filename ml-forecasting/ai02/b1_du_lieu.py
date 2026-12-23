"""Bước 1 (AI-02) - nối 28 ngày M5 chưa ai mở (d_1942..d_1969) vào bảng của AI-01 và tính dự báo cho các ngày đó.

Dùng ĐÚNG mô hình đã khoá của AI-01 (ai01/out/m5_models), không train lại. Đặc trưng của ngày t chỉ dùng các ngày trước t.
Bước này không in gì về số bán của 28 ngày đó (chỉ in kích thước và mã băm): kết quả chỉ được tính sau khi khoá protocol.

Chạy:  python b1_du_lieu.py
Ra  :  out/m5x_panel.npz (d_1100..d_1969), out/m5_pred_test2.npz, out/du_lieu.json
"""
import hashlib, io, json, sys, zipfile
from pathlib import Path
import numpy as np, pandas as pd

HERE = Path(__file__).resolve().parent
OUT = HERE / "out"
AI01 = HERE.parent / "ai01"
sys.path.insert(0, str(AI01))
import a2_train as A   # noqa: E402  (đặc trưng, mô hình, độ phân tán của AI-01)

M5_SRC = HERE.parent / "data" / "m5" / "m5.zip"
SHOPS = {"CA": ["CA_1", "CA_2", "CA_3", "CA_4"], "TX": ["TX_1", "TX_2", "TX_3"], "WI": ["WI_1", "WI_2", "WI_3"]}
NEW_FIRST, NEW_LAST = 1942, 1969


def sha(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for b in iter(lambda: f.read(1 << 20), b""):
            h.update(b)
    return h.hexdigest()


def stack(Y, dates):
    """Ghép CA, TX, WI thành một bảng như a2_train.py của AI-01 (dòng = mã của từng bang, theo thứ tự CA, TX, WI)."""
    ids = None
    Qs, fs, ss, sh = [], [], [], []
    for k, shop in enumerate(("CA", "TX", "WI")):
        Qs.append(Y[f"Y_{shop}"].sum(1).astype(np.float32)); fs.append(Y[f"first_{shop}"]); ss.append(Y[f"in_sim_{shop}"])
        sh.append(np.full(len(Y[f"first_{shop}"]), k, np.int8))
    return {"Q": np.concatenate(Qs), "first": np.concatenate(fs), "in_sim": np.concatenate(ss), "cluster": np.tile(np.arange(len(fs[0])), 3),
            "weekday": pd.DatetimeIndex(dates).weekday.to_numpy().astype(np.int8), "shop": np.concatenate(sh)}


def predict(D, days):
    """Dự báo cho các ngày `days` bằng mô hình M5 đã khoá của AI-01; cùng định dạng tệp m5_pred_*.npz của AI-01."""
    import lightgbm as lgb
    mdir = AI01 / "out" / "m5_models"
    rd = lambda n: json.loads((mdir / n).read_text(encoding="utf-8"))
    jp, jn, dj = rd("pois.json"), rd("nb2.json"), rd("phan_tan.json")
    g2, gnb = A.GLM(jp["mean"], jp["scale"], jp["coef"], jp["intercept"]), A.GLM(jn["mean"], jn["scale"], jn["coef"], jn["intercept"])
    b2 = lgb.Booster(model_file=str(mdir / "lgbm.txt"))
    cols = A.APP_COLS + [c for c in A.GBM_COLS if c not in A.APP_COLS]
    ia, ig = [cols.index(c) for c in A.APP_COLS], [cols.index(c) for c in A.GBM_COLS]
    sim = np.nonzero(D["in_sim"])[0]
    X, y, ii, tt, s7 = A.table(D, sim, days, cols)
    mu = {"tb7": A.tb7(s7), "pois": g2.predict(X[:, ia]), "nb2": gnb.predict(X[:, ia]), "lgbm": b2.predict(X[:, ig])}
    form = dj["form"]
    var = {"tb7": ("tb7", None), "tb7_nb": ("tb7", dj["disp"]["tb7"][form["tb7"]]), "pois": ("pois", None), "pois_nb": ("pois", dj["disp"]["pois"][form["pois"]]),
           "nb2": ("nb2", [float(np.log(dj["nb2_alpha"])), 0.0]), "lgbm": ("lgbm", None), "lgbm_nb": ("lgbm", dj["disp"]["lgbm"][form["lgbm"]])}
    pos = {s: k for k, s in enumerate(sim)}
    pi = np.array([pos[i] for i in ii]); pj = tt - days[0]
    save = {"sim_rows": sim, "days": days}
    for v, (m, par) in var.items():
        M = np.full((len(sim), len(days)), np.nan, np.float32); Al = np.zeros((len(sim), len(days)), np.float32)
        M[pi, pj] = mu[m]; Al[pi, pj] = A.alpha_of(par, mu[m])
        save[f"mu_{v}"], save[f"al_{v}"] = M, Al
    return save, y


def main():
    OUT.mkdir(exist_ok=True)
    old = np.load(AI01 / "out" / "m5_panel.npz", allow_pickle=False)
    ids = old["ids"]
    T0 = old["Y_CA"].shape[2]
    z = zipfile.ZipFile(M5_SRC)
    new = pd.read_csv(z.open("sales_test_evaluation.csv"))
    dcols = [f"d_{d}" for d in range(NEW_FIRST, NEW_LAST + 1)]
    assert list(new.columns[-len(dcols):]) == dcols, "cột ngày không như mong đợi"
    assert {"item_id", "store_id"} <= set(new.columns), "tệp không có cột item_id/store_id"
    out = {}
    for shop, stores in SHOPS.items():
        g = new[new.store_id.isin(stores)].sort_values(["item_id", "store_id"])
        assert (g.item_id.to_numpy().reshape(-1, len(stores))[:, 0] == ids).all(), "thứ tự mã khác bảng AI-01"
        assert (g.store_id.to_numpy().reshape(-1, len(stores))[0] == np.array(stores)).all()
        Ynew = g[dcols].to_numpy(np.int32).reshape(len(ids), len(stores), len(dcols))
        out[f"Y_{shop}"] = np.concatenate([old[f"Y_{shop}"], Ynew], 2)
        out[f"in_sim_{shop}"] = old[f"in_sim_{shop}"]          # cùng danh sách mã của AI-01 (chọn trước validation)
        out[f"first_{shop}"] = old[f"first_{shop}"]
    dates = pd.to_datetime(list(old["dates"]) + list(pd.date_range("2016-05-23", periods=len(dcols), freq="D").strftime("%Y-%m-%d")))
    assert str(dates[T0].date()) == "2016-05-23" and (np.diff(dates.values).astype("timedelta64[D]").astype(int) == 1).all()
    test2_0 = T0
    np.savez_compressed(OUT / "m5x_panel.npz", ids=ids, weekday=dates.weekday.to_numpy().astype(np.int8),
                        dates=dates.strftime("%Y-%m-%d").to_numpy().astype(str), val0=int(old["val0"]), test0=int(old["test0"]),
                        sel0=int(old["sel0"]), test2_0=test2_0, **out)
    # dự báo cho d_1942..d_1969 bằng mô hình AI-01 đã khoá
    D = stack(out, dates)
    days = np.arange(test2_0, test2_0 + len(dcols))
    save, y = predict(D, days)
    np.savez_compressed(OUT / "m5_pred_test2.npz", **save)
    info = {"nguon": "m5.zip/sales_test_evaluation.csv (d_1942..d_1969), lần đầu đọc tệp này", "sha256_zip": sha(M5_SRC),
            "m5x_panel_sha256": sha(OUT / "m5x_panel.npz"), "m5_pred_test2_sha256": sha(OUT / "m5_pred_test2.npz"),
            "ngay_test2": [str(dates[test2_0].date()), str(dates[-1].date())], "so_ma_mo_phong": {s: int(out[f"in_sim_{s}"].sum()) for s in SHOPS},
            "mo_hinh": "ai01/out/m5_models (đã khoá, không train lại)", "dong_du_bao": int(len(y)),
            "ghi_chu": "Không in hay tính chỉ số nào trên số bán d_1942..d_1969 ở bước này."}
    (OUT / "du_lieu.json").write_text(json.dumps(info, indent=1, ensure_ascii=False), encoding="utf-8")
    print(json.dumps({k: v for k, v in info.items()}, indent=1, ensure_ascii=False))
    print({k: v.shape for k, v in save.items() if k.startswith("mu_")})


if __name__ == "__main__":
    main()
