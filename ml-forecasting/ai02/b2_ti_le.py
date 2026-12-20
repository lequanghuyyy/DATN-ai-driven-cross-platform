"""Bước 2 (AI-02) - ước lượng tỉ lệ bán của từng kênh cho ngày mai.

Câu hỏi: chia phần cho kênh cần biết mỗi kênh chiếm bao nhiêu phần số bán. Cách nào đoán tỉ lệ đó tốt nhất?
Chấm: với mỗi SKU-ngày có bán (tổng >= 1), điểm log âm trên mỗi chiếc = -sum_c y_c log s_c / sum_c y_c (luật nhân bội,
bỏ hằng số tổ hợp). Chỉ dùng 28 ngày trước ngày đích.

Cách ước lượng:
  deu              chia đều
  rw{h}            cộng có trọng số 2^(-tuổi/h) trên 28 ngày + 0,5 mỗi kênh (rw7 = cách AI-01 và sản phẩm đang dùng; rw999 ~ cộng thẳng)
  co{h}_{k}        như rw{h} nhưng kéo về tỉ lệ chung của cả bộ dữ liệu: (tổng có trọng số + k * g_c) / (tổng + k), g lấy trong
                   56 ngày chọn mã (trước validation)

  python b2_ti_le.py val            -> chấm mọi cách trên validation, chọn cách tốt nhất (lưu out/ti_le_chon.json)
  python b2_ti_le.py test           -> chỉ sau khi khoá protocol: chấm trên test (H&M test, M5 d_1942..d_1969)
"""
import json, sys
from pathlib import Path
import numpy as np

HERE = Path(__file__).resolve().parent
OUT = HERE / "out"
AI01 = HERE.parent / "ai01" / "out"
HS = (3, 7, 14, 999)
KS = (1, 3, 10, 30)
SEED = 20261220


def panels(stage):
    """(tên bộ, Y (n, C, T), các ngày đích, cụm) cho từng bộ."""
    h = np.load(AI01 / "hm_panel.npz", allow_pickle=False)
    sim = np.nonzero(h["in_sim"])[0]
    val0, test0, sel0, T = int(h["val0"]), int(h["test0"]), int(h["sel0"]), h["Y"].shape[2]
    days = np.arange(val0, test0) if stage == "val" else np.arange(test0, T)
    yield "hm", h["Y"][sim].astype(np.float64), days, h["cluster"][sim], (sel0, val0)
    m = np.load(OUT / "m5x_panel.npz", allow_pickle=False)
    val0, sel0, t2 = int(m["val0"]), int(m["sel0"]), int(m["test2_0"])
    for shop in ("CA", "TX", "WI"):
        sim = np.nonzero(m[f"in_sim_{shop}"])[0]
        Y = m[f"Y_{shop}"][sim].astype(np.float64)
        days = np.arange(val0, val0 + 28) if stage == "val" else np.arange(t2, Y.shape[2])
        yield f"m5{shop.lower()}", Y, days, m["ids"][sim], (sel0, val0)


def estimators(Y, d, g):
    """Mọi cách ước lượng cho ngày đích d: dict tên -> (n, C) tỉ lệ."""
    H = Y[:, :, d - 28:d]                       # cũ -> mới
    age = np.arange(27, -1, -1)
    out = {"deu": np.full(Y.shape[:2], 1.0 / Y.shape[1])}
    for h in HS:
        wt = 2.0 ** (-age / h)
        s = (H * wt).sum(2)
        r = s + 0.5
        out[f"rw{h}"] = r / r.sum(1, keepdims=True)
        tot = s.sum(1, keepdims=True)
        for k in KS:
            out[f"co{h}_{k}"] = (s + k * g[None, :]) / (tot + k)
    return out


def boot(num, den, cluster, draws=2000):
    ids, inv = np.unique(cluster, return_inverse=True)
    sn, sd = np.bincount(inv, weights=num, minlength=len(ids)), np.bincount(inv, weights=den, minlength=len(ids))
    pick = np.random.default_rng(SEED).integers(0, len(ids), (draws, len(ids)))
    est = sn[pick].sum(1) / sd[pick].sum(1)
    return [float(num.sum() / den.sum()), float(np.percentile(est, 2.5)), float(np.percentile(est, 97.5))]


def main(stage):
    if stage == "test":
        assert (OUT / "KHOA_PROTOCOL.json").exists(), "chưa khoá protocol"
    res = {}
    for ds, Y, days, cl, (sel0, val0) in panels(stage):
        g = Y[:, :, sel0:val0].sum((0, 2)); g = g / g.sum()
        num, den = {}, np.zeros(len(Y))
        for d in days:
            y = Y[:, :, d]
            tot = y.sum(1)
            E = estimators(Y, d, g)
            for k, s in E.items():
                num[k] = num.get(k, np.zeros(len(Y))) - (y * np.log(np.maximum(s, 1e-12))).sum(1)
            den += tot
        keep = den > 0
        score = {k: float(v[keep].sum() / den[keep].sum()) for k, v in num.items()}
        res[ds] = {"diem": score, "chiec": float(den.sum()), "ti_le_chung": g.round(4).tolist()}
        if stage == "val":
            best = min(score, key=score.get)
            res[ds]["tot_nhat"] = best
        else:
            chon = json.loads((OUT / "ti_le_chon.json").read_text(encoding="utf-8"))
            best = chon[ds]["tot_nhat"]
            res[ds]["da_chon"] = best
            for k in ("deu", "rw999", best):
                res[ds][f"chenh_{k}_tru_rw7"] = boot(num[k][keep] - num["rw7"][keep], den[keep], cl[keep])
        print(f"[{ds} {stage}] {den.sum():,.0f} chiếc | rw7 {score['rw7']:.4f} | đều {score['deu']:.4f} | rw999 {score['rw999']:.4f} | "
              f"tốt nhất {min(score, key=score.get)} {min(score.values()):.4f}")
    (OUT / f"ti_le_{'chon' if stage == 'val' else 'test'}.json").write_text(json.dumps(res, indent=1, ensure_ascii=False), encoding="utf-8")


if __name__ == "__main__":
    main(sys.argv[1])
