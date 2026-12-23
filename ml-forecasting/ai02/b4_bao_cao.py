"""Bước 4 (AI-02) - tổng hợp kết quả: bảng số + khoảng tin cậy 95% (lấy lại mẫu theo cụm sản phẩm, ghép cặp, 2.000 lần).

  python b4_bao_cao.py test   -> out/KET_QUA_TEST.md, out/ket_qua_test.json (chỉ sau khi khoá và chạy test)
  python b4_bao_cao.py thu    -> chạy thử trên validation để kiểm script, KHÔNG phải kết quả
Chỉ đọc các tệp b3 / b2 đã ghi.
"""
import json, sys
from pathlib import Path
import numpy as np

HERE = Path(__file__).resolve().parent
OUT = HERE / "out"
DS = [("hm", "H&M (2 kênh)"), ("m5ca", "M5 California (4 cửa hàng)"), ("m5tx", "M5 Texas (3 cửa hàng)"), ("m5wi", "M5 Wisconsin (3 cửa hàng)")]
HEALTH = ["tre30s", "tre5p", "tre60p", "suco"]
HVN = {"tre30s": "trễ 30 giây", "tre5p": "trễ 5 phút", "tre60p": "trễ 60 phút", "suco": "trễ 30 giây + sự cố"}
DRAWS, SEED = 2000, 20261220
MO = {"giu": "giữ phần qua đêm (như sản phẩm)", "sang0.05": "giữ + chuyển buổi sáng, ngưỡng 0,05", "sang0.25": "giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có)",
      "sang0.5": "giữ + chuyển buổi sáng, ngưỡng 0,5", "chialai": "chia lại theo tỉ lệ mỗi sáng", "toiuu": "chia lại tối ưu theo dự báo mỗi sáng"}
IT = {"khong": "không chuyển trong ngày", "het": "chuyển khi một kênh hết", "som1": "chuyển khi một kênh còn ≤ 1", "som2": "chuyển khi một kênh còn ≤ 2"}
MV = {"lgbm_nb": "LightGBM + nhị thức âm", "tb7_nb": "TB7 + nhị thức âm", "tb7": "TB7 + Poisson"}
STG = sys.argv[1] if len(sys.argv) > 1 else "test"
FILE = "val" if STG == "thu" else "test"
STRATA = ["0,2–1", "1–5", "5–20", "20+"]


def label(nm):
    if nm == "chung":
        return "Luôn tồn chung"
    share = None
    if "#" in nm:
        nm, share = nm.split("#")
    fr, mo, it, rest = nm.split("|")
    model, g = rest.split("@") if "@" in rest else (rest, None)
    s = ("Luôn chia riêng" if fr == "R" else f"Luật AI-01 hệ số {float(g):g}") + f" · {MO[mo]} · {IT[it]} · {MV[model]}"
    return s + (f" · tỉ lệ kênh `{share}`" if share else "")


def f(x, ci=None, d=3, sign=False):
    s = f"{x:+.{d}f}" if sign else f"{x:.{d}f}"
    if ci is not None:
        s += f" [{ci[0]:+.{d}f}; {ci[1]:+.{d}f}]" if sign else f" [{ci[0]:.{d}f}; {ci[1]:.{d}f}]"
    return s.replace(".", ",")


def verdict(ci):
    return "rõ thấp hơn" if ci[1] < 0 else ("rõ cao hơn" if ci[0] > 0 else "chưa phân biệt được")


class Sim:
    def __init__(self, ds):
        z = np.load(OUT / f"{ds}_sim_{FILE}.npz", allow_pickle=False)
        self.names = [str(x) for x in z["names"]]
        self.tot = z["tot"]                                     # (P, 24, M)
        sku = z["sku"]                                          # (P, n, 4, M)
        ids, inv = np.unique(z["cluster"], return_inverse=True)
        order = np.argsort(inv, kind="stable"); cut = np.searchsorted(inv[order], np.arange(len(ids)))
        self.cs = np.add.reduceat(sku[:, order].astype(np.float64), cut, axis=1)        # (P, cụm, 4, M)
        self.n, self.nclu = sku.shape[1], len(ids)
        self.strata = z["strata"]
        self.sku_all = sku.sum(2).astype(np.float64)            # (P, n, M) tổng 24 điều kiện
        pick = np.random.default_rng(SEED).integers(0, len(ids), (DRAWS, len(ids)))
        self.wt = np.stack([np.bincount(p, minlength=len(ids)) for p in pick]).astype(np.float64)
        self.nd = 56 if (ds == "hm" and FILE == "test") else 28

    def i(self, nm):
        return self.names.index(nm)

    def s(self, nm, m, hs):
        a = self.cs[self.i(nm)][:, hs, m].sum(1)               # (cụm,)
        return a.sum(), self.wt @ a

    def cost(self, nm, co, hs=(0, 1, 2, 3), ref=None):
        hs = list(hs)
        def one(x):
            o, ob = self.s(x, 2, hs); g, gb = self.s(x, 1, hs); b, bb = self.s("chung", 1, hs); d, db = self.s("chung", 0, hs)
            return (co * o + b - g) / d * 1000, (co * ob + bb - gb) / db * 1000
        x, xb = one(nm)
        if ref is None:
            return float(x), np.percentile(xb, [2.5, 97.5])
        y, yb = one(ref)
        return float(x - y), np.percentile(xb - yb, [2.5, 97.5])

    def rate(self, nm, m, per="don"):
        t = self.tot[self.i(nm)][:, m].sum()
        if per == "don":
            return t / self.tot[self.i("chung")][:, 0].sum()
        return t / (self.n * self.nd * self.tot.shape[1]) * 100      # trên 100 mã-ngày

    def strata_cost(self, nm, co=3.0):
        a = self.sku_all[self.i(nm)]; b = self.sku_all[self.i("chung")]
        out = []
        for k in range(len(STRATA)):
            m = self.strata == k
            out.append(float((co * a[m, 2].sum() + b[m, 1].sum() - a[m, 1].sum()) / b[m, 0].sum() * 1000) if m.any() else float("nan"))
        return out


def main():
    chon = json.loads((OUT / "chon.json").read_text(encoding="utf-8"))
    P = chon["chon"]
    L, R = [], {"chon": P}
    add = L.append
    add("# Kết quả AI-02 trên tập test (chạy một lần sau khi khoá protocol)\n" if STG == "test" else "# CHẠY THỬ trên validation, chỉ để kiểm tra script, KHÔNG phải kết quả test\n")
    add("Chi phí tính trên 1.000 chiếc khách muốn mua = hệ số × bán vượt + số giao ít hơn so với luôn tồn chung. Thấp hơn là tốt hơn. "
        "Khoảng trong ngoặc vuông là khoảng tin cậy 95% (lấy lại mẫu theo cụm sản phẩm, ghép cặp). M5 d_1942–d_1969 là test chưa ai mở; H&M test đã mở cho AI-01.\n")
    add("## Cấu hình đã khoá trước test\n")
    for k, v in P.items():
        add(f"- **{k}**: {label(v)} (`{v}`)")
    add("")
    K = [("K1 so với sản phẩm hiện tại", "san_pham_hien_tai"), ("K2 so với AI-02 hiện có (duyệt ngay)", "ai02_hien_tai"),
         ("K3 so với tốt nhất không chuyển trong ngày", "tot_nhat_khong_chuyen_trong_ngay"), ("so với như AI-01 giả định", "nhu_ai01"),
         ("so với tốt nhất không chia lại mỗi sáng", "tot_nhat_khong_chia_lai"), ("so với tiết kiệm lượt ghi", "tiet_kiem_luot_ghi"),
         ("K5 so với cùng cách, mô hình TB7 + nhị thức âm", "de_xuat_tb7_nb"), ("K5 phụ: so với cùng cách, TB7 + Poisson", "de_xuat_tb7")]
    summ = {}
    for ds, dsn in DS:
        if not (OUT / f"{ds}_sim_{FILE}.npz").exists():
            continue
        S = Sim(ds)
        de = P["de_xuat"]
        R[ds] = {}
        add(f"## {dsn}: {S.n} mã, {S.nclu} cụm, {S.nd} ngày\n")
        add("### Chi phí trung bình 24 điều kiện\n")
        add("| Cấu hình | Hệ số 1 | Hệ số 3 | Hệ số 10 | Bán vượt / 1000 | Bị chặn khi kho còn / 1000 | Ngày chia riêng | Lượt ghi / đơn | Chuyển trong ngày / 100 mã-ngày | Chuyển buổi sáng / 100 mã-ngày |")
        add("|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|")
        rows = ["chung"] + list(dict.fromkeys(P.values()))
        sh = [n for n in S.names if n.startswith(de + "#")]
        rows += sh
        tab = {}
        for nm in rows:
            c = {co: S.cost(nm, co) for co in (1.0, 3.0, 10.0)}
            dem = S.tot[S.i("chung")][:, 0].sum()
            ov = S.tot[S.i(nm)][:, 2].sum() / dem * 1000; bl = S.tot[S.i(nm)][:, 3].sum() / dem * 1000
            sd = S.tot[S.i(nm)][:, 5].sum() / (S.n * S.nd * S.tot.shape[1])
            tab[nm] = {"chi_phi": {str(k): [v[0], *v[1]] for k, v in c.items()}, "ban_vuot": ov, "bi_chan": bl, "ngay_rieng": sd,
                       "ghi_moi_don": S.rate(nm, 8), "chuyen_trong_ngay_100": S.rate(nm, 9, "ngay"), "chuyen_sang_100": S.rate(nm, 10, "ngay")}
            b = "**" if nm == de else ""
            add(f"| {b}{label(nm)}{b} | {f(c[1.0][0])} | {f(c[3.0][0], c[3.0][1])} | {f(c[10.0][0])} | {f(ov)} | {f(bl)} | {f(sd * 100, d=1)}% | {f(S.rate(nm, 8), d=2)} | "
                f"{f(S.rate(nm, 9, 'ngay'), d=1)} | {f(S.rate(nm, 10, 'ngay'), d=1)} |")
        add("")
        R[ds]["bang"] = tab
        add("### Các phép so định trước (đề xuất trừ cấu hình so sánh, âm = đề xuất tốt hơn)\n")
        add("| So với | Hệ số 1 | Hệ số 3 | Kết luận ở hệ số 3 | Hệ số 10 |")
        add("|---|---:|---:|---|---:|")
        cmp_ = {}
        for lab, key in K:
            ref = P[key]
            if ref == de:
                add(f"| {lab} | trùng đề xuất | | | |"); cmp_[key] = None
                continue
            d = {co: S.cost(de, co, ref=ref) for co in (1.0, 3.0, 10.0)}
            cmp_[key] = {str(k): [v[0], *v[1]] for k, v in d.items()}
            add(f"| {lab} | {f(d[1.0][0], d[1.0][1], sign=True)} | {f(d[3.0][0], d[3.0][1], sign=True)} | {verdict(d[3.0][1])} | {f(d[10.0][0], d[10.0][1], sign=True)} |")
        d = S.cost(P["chia_toi_uu"], 3.0, ref=P["chia_ti_le"]); cmp_["K4_toi_uu_tru_ti_le"] = [d[0], *d[1]]
        add(f"| K4 chia tối ưu trừ chia theo tỉ lệ (cùng cách trong ngày) | | {f(d[0], d[1], sign=True)} | {verdict(d[1])} | |")
        for nm in sh:
            d = S.cost(nm, 3.0, ref=de); cmp_["K7_ti_le_tot_nhat_tru_rw7"] = [d[0], *d[1]]
            add(f"| K7 đề xuất với tỉ lệ kênh `{nm.split('#')[1]}` trừ đề xuất với `rw7` | | {f(d[0], d[1], sign=True)} | {verdict(d[1])} | |")
        add("")
        R[ds]["so_sanh"] = cmp_
        summ[ds] = cmp_
        add("### Theo tình trạng đồng bộ (chi phí hệ số 3)\n")
        add("| Cấu hình | " + " | ".join(HVN[h] for h in HEALTH) + " |")
        add("|---|" + "---:|" * len(HEALTH))
        byh = {}
        for nm in ["chung", P["san_pham_hien_tai"], P["ai02_hien_tai"], P["tot_nhat_khong_chuyen_trong_ngay"], de]:
            if nm in byh:
                continue
            byh[nm] = [S.cost(nm, 3.0, [k])[0] for k in range(4)]
            add(f"| {label(nm)} | " + " | ".join(f(x) for x in byh[nm]) + " |")
        cells = []
        for k in range(4):
            d = S.cost(de, 3.0, [k], ref=P["san_pham_hien_tai"]); cells.append(f(d[0], d[1], sign=True))
        add("| **Đề xuất trừ sản phẩm hiện tại** | " + " | ".join(cells) + " |")
        add("")
        R[ds]["theo_dong_bo"] = byh
        add("### Theo mức bán của mã (chiếc/ngày, chi phí hệ số 3, chỉ số điểm)\n")
        add("| Cấu hình | " + " | ".join(STRATA) + " |")
        add("|---|" + "---:|" * len(STRATA))
        add("| Số mã | " + " | ".join(str(int((S.strata == k).sum())) for k in range(len(STRATA))) + " |")
        for nm in ["chung", P["san_pham_hien_tai"], de]:
            add(f"| {label(nm)} | " + " | ".join(f(x) for x in S.strata_cost(nm)) + " |")
        add("")
        add("### Luôn chia riêng: tách riêng tác dụng của cách giữ phần (chi phí hệ số 3; ở đây không có bán vượt nên chi phí = số giao ít hơn tồn chung)\n")
        add("| Đầu kỳ \\ trong ngày | " + " | ".join(IT[x] for x in IT) + " |")
        add("|---|" + "---:|" * len(IT))
        rt = {}
        for mo in MO:
            cells = []
            for it in IT:
                nm = f"R|{mo}|{it}|lgbm_nb"
                if nm in S.names:
                    x = S.cost(nm, 3.0)[0]; rt[nm] = x; cells.append(f(x))
                else:
                    cells.append("—")
            add(f"| {MO[mo]} | " + " | ".join(cells) + " |")
        add("")
        g0 = "R|giu|khong|lgbm_nb"
        if g0 in S.names:
            add("Chênh so với giữ phần qua đêm, không chuyển (cách sản phẩm đang làm khi luôn chia riêng):\n")
            for nm in ("R|chialai|khong|lgbm_nb", "R|toiuu|khong|lgbm_nb", "R|giu|het|lgbm_nb", "R|chialai|het|lgbm_nb", "R|toiuu|het|lgbm_nb", "R|toiuu|som1|lgbm_nb"):
                if nm in S.names:
                    d = S.cost(nm, 3.0, ref=g0)
                    add(f"- {label(nm)}: {f(d[0], d[1], sign=True)}")
            for mo, it in (("toiuu", "khong"), ("toiuu", "het"), ("sang0.25", "khong")):
                a, b = f"R|{mo}|{it}|lgbm_nb", f"R|{mo}|{it}|tb7_nb"
                if a in S.names and b in S.names:
                    d = S.cost(a, 3.0, ref=b)
                    add(f"- LightGBM trừ TB7 (cùng {MO[mo]}, {IT[it]}): {f(d[0], d[1], sign=True)}")
            add("")
        R[ds]["luon_rieng"] = rt
    # tỉ lệ kênh
    tl = OUT / ("ti_le_test.json" if STG == "test" else "ti_le_chon.json")
    if tl.exists():
        T = json.loads(tl.read_text(encoding="utf-8"))
        add("## Ước lượng tỉ lệ bán của từng kênh (điểm log trên mỗi chiếc, thấp hơn là tốt)\n")
        add("| Bộ | Chia đều | Cộng thẳng 28 ngày | Cách đang dùng `rw7` | Cách chọn trên validation | Chênh (chọn − rw7) |")
        add("|---|---:|---:|---:|---:|---:|")
        for ds, dsn in DS:
            if ds not in T:
                continue
            v = T[ds]; b = v.get("da_chon", v.get("tot_nhat")); c = v.get(f"chenh_{b}_tru_rw7")
            add(f"| {dsn} | {f(v['diem']['deu'], d=4)} | {f(v['diem']['rw999'], d=4)} | {f(v['diem']['rw7'], d=4)} | `{b}` {f(v['diem'][b], d=4)} | "
                f"{'—' if c is None else f(c[0], c[1:], 4, True)} |")
        add("")
        R["ti_le"] = T
    (OUT / ("KET_QUA_TEST.md" if STG == "test" else "THU_BAO_CAO_VAL.md")).write_text("\n".join(L), encoding="utf-8")
    (OUT / ("ket_qua_test.json" if STG == "test" else "thu_bao_cao_val.json")).write_text(json.dumps(R, indent=1, ensure_ascii=False, default=float), encoding="utf-8")
    print("\n".join(L))


if __name__ == "__main__":
    main()
