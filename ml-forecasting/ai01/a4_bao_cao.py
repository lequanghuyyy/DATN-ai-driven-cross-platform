"""Bước 4 - tổng hợp kết quả test: bảng số + khoảng tin cậy 95% (lấy lại mẫu theo cụm sản phẩm, ghép cặp, 2.000 lần).

  python a4_bao_cao.py            -> out/KET_QUA_TEST.md và out/ket_qua_test.json
Chỉ đọc các tệp do a2 (test) và a3 (test) đã ghi; không chạy lại mô hình hay mô phỏng.
"""
import json, sys
from pathlib import Path
import numpy as np

HERE = Path(__file__).resolve().parent
OUT = HERE / "out"
DS = [("hm", "H&M (2 kênh)"), ("m5ca", "M5 California (4 cửa hàng)"), ("m5tx", "M5 Texas (3 cửa hàng)"), ("m5wi", "M5 Wisconsin (3 cửa hàng)")]
VARS = ["tb7", "tb7_nb", "pois", "pois_nb", "nb2", "lgbm_nb"]
VN = {"tb7": "TB7 + Poisson", "tb7_nb": "TB7 + nhị thức âm", "pois": "Hồi quy Poisson", "pois_nb": "Hồi quy Poisson + nhị thức âm",
      "nb2": "Hồi quy nhị thức âm NB2", "lgbm": "LightGBM + Poisson", "lgbm_nb": "LightGBM + nhị thức âm"}
HEALTH = ["tre30s", "tre5p", "tre60p", "suco"]
HVN = {"tre30s": "trễ 30 giây", "tre5p": "trễ 5 phút", "tre60p": "trễ 60 phút", "suco": "trễ 30 giây + sự cố"}
DRAWS, SEED = 2000, 20261219
MET = {"dem": 0, "giao": 1, "vuot": 2, "chan": 3, "ngay_rieng": 5, "doi": 6, "ghi": 8, "chuyen": 9}
CPV = {"cp": "bản 1", "cp2": "bản 2", "cp3": "bản 3"}
STG = sys.argv[1] if len(sys.argv) > 1 else "test"      # "thu" = chạy thử trên validation để kiểm tra script, không phải kết quả
FC, ND = ("val", 28) if STG == "thu" else ("test", 56)


def label(nm):
    base = {"chung": "Luôn tồn chung", "chung+pu": "Tồn chung, có sự cố thì tạm chia", "rieng": "Luôn tồn riêng, không tự chuyển", "rieng+chuyen": "Luôn tồn riêng, tự chuyển"}
    if nm in base:
        return base[nm]
    f, par = nm.split("@")
    kc = "_kc" in f
    f = f.replace("_kc", "")
    if f == "nguong":
        s = f"Ngưỡng tồn cố định ≤ {par}"
    else:
        kind, v = f.split(":")
        if kind.startswith("xs"):
            s = f"Xác suất chạm tồn > {float(par) * 100:g}% · {VN[v]}".replace(".", ",") + (" · có phản ứng sự cố" if "+pu" in kind else "")
        else:
            s = f"Luật chi phí {CPV[kind]}, hệ số {float(par):g} · {VN[v]}".replace(".", ",")
    return s + (" · không tự chuyển" if kc else "")


class Sim:
    def __init__(self, ds):
        z = np.load(OUT / f"{ds}_sim_{STG}.npz", allow_pickle=False)
        self.names = [str(x) for x in z["names"]]
        self.conds = [tuple(str(x).split("|")) for x in z["conds"]]
        self.sku = z["sku"]                                     # (P, K, n, M) float32
        ids, inv = np.unique(z["cluster"], return_inverse=True)
        self.nclu = len(ids)
        n = self.sku.shape[2]
        order = np.argsort(inv, kind="stable"); cut = np.searchsorted(inv[order], np.arange(len(ids)))
        self.cs = np.add.reduceat(self.sku[:, :, order, :].astype(np.float64), cut, axis=2)   # tổng theo cụm
        rng = np.random.default_rng(SEED)
        pick = rng.integers(0, len(ids), (DRAWS, len(ids)))
        self.wt = np.stack([np.bincount(p, minlength=len(ids)) for p in pick]).astype(np.float64)   # (DRAWS, cụm)
        self.n = n
        self.strata = z["strata"]
        self.chosen = json.loads((OUT / f"{ds}_chon.json").read_text(encoding="utf-8"))

    def idx(self, nm):
        return self.names.index(nm)

    def cidx(self, health=None):
        return [k for k, c in enumerate(self.conds) if health is None or c[2] == health]

    def series(self, nm, metric, ci):
        """Tổng thật và tổng trong từng lần lấy lại mẫu của một chỉ số, dạng (điều kiện,) và (DRAWS, điều kiện)."""
        a = self.cs[self.idx(nm)][ci][:, :, MET[metric]]       # (điều kiện, cụm)
        return a.sum(1), self.wt @ a.T

    def per1000(self, nm, metric, ci, ref=None):
        """Chỉ số trên 1000 chiếc khách muốn mua (TB các điều kiện). Có ref thì trả chênh (nm - ref)."""
        x, xb = self.series(nm, metric, ci)
        d, db = self.series("chung", "dem", ci)
        if ref is not None:
            y, yb = self.series(ref, metric, ci)
            x, xb = x - y, xb - yb
        return float((x / d * 1000).mean()), np.percentile((xb / db * 1000).mean(1), [2.5, 97.5])

    def _cost(self, names_by_cond, co, ci):
        """names_by_cond: một tên, hoặc danh sách tên theo từng điều kiện trong ci."""
        if isinstance(names_by_cond, str):
            names_by_cond = [names_by_cond] * len(ci)
        x, xb = [], []
        for nm, k in zip(names_by_cond, ci):
            o, ob = self.series(nm, "vuot", [k]); g, gb = self.series(nm, "giao", [k])
            b, bb = self.series("chung", "giao", [k]); d, db = self.series("chung", "dem", [k])
            x.append(((co * o + b - g) / d * 1000)[0]); xb.append(((co * ob + bb - gb) / db * 1000)[:, 0])
        return float(np.mean(x)), np.mean(xb, 0)

    def cost(self, nm, co, ci, ref=None):
        """Chi phí trên 1000 chiếc khách muốn mua (TB các điều kiện). Có ref thì trả chênh (nm - ref) kèm khoảng tin cậy ghép cặp."""
        x, xb = self._cost(nm, co, ci)
        if ref is None:
            return x, np.percentile(xb, [2.5, 97.5])
        y, yb = self._cost(ref, co, ci)
        return x - y, np.percentile(xb - yb, [2.5, 97.5])

    def per_day(self, nm, metric, ci, nd):
        return self.cs[self.idx(nm)][ci][:, :, MET[metric]].sum(1).mean() / self.n / nd


def f(x, ci=None, d=2, sign=False):
    s = f"{x:+.{d}f}" if sign else f"{x:.{d}f}"
    if ci is not None:
        s += f" [{ci[0]:+.{d}f}; {ci[1]:+.{d}f}]" if sign else f" [{ci[0]:.{d}f}; {ci[1]:.{d}f}]"
    return s.replace(".", ",")


def par(nm):
    """Tham số của một cấu hình, viết cho người đọc: xác suất thành %, còn lại bỏ số 0 thừa."""
    fam, p = nm.split("@")
    return (f"{float(p) * 100:g}%" if fam.startswith("xs") else f"{float(p):g}").replace(".", ",")


def verdict(ci):
    return "rõ thấp hơn" if ci[1] < 0 else ("rõ cao hơn" if ci[0] > 0 else "chưa phân biệt được")


def main():
    L, R = [], {}
    add = L.append
    prop = json.loads((OUT / "de_xuat.json").read_text(encoding="utf-8"))
    PF, PV = prop["ho"], prop["mo_hinh"]
    KC = "cp3_kc" if PF == "cp3" else "cp_kc"
    add("# Kết quả trên tập test (chạy một lần sau khi khoá protocol)\n" if STG == "test" else "# CHẠY THỬ trên validation, chỉ để kiểm tra script, KHÔNG phải kết quả\n")
    add("Số bán vượt, số giao, số bị chặn đều tính trên 1.000 chiếc khách muốn mua. Khoảng trong ngoặc vuông là khoảng tin cậy 95%, lấy lại mẫu theo cụm sản phẩm.\n")
    # ---------------- dự báo
    add("## 1. Độ chính xác dự báo 24 giờ\n")
    for ds, nm in (("hm", "H&M"), ("m5", "M5 (cả ba bang)")):
        p = OUT / f"{ds}_du_bao_{FC}.json"
        if not p.exists():
            continue
        d = json.loads(p.read_text(encoding="utf-8")); R[f"du_bao_{ds}"] = d
        n0 = d["diem"]["tb7"]["tat_ca"]
        add(f"### {nm}: {n0['n']:,} dòng SKU-ngày, bán trung bình {f(n0['tb_ban'])} chiếc/ngày\n".replace(",", ".", 1))
        add("| Mô hình | Điểm log (thấp hơn là tốt) | Chênh so với TB7 + Poisson | Sai số tuyệt đối TB | WAPE | Lệch | Tỉ lệ rơi trong P10–P90 | Đuôi 10%: dự báo / thực tế | Đuôi 1%: dự báo / thực tế |")
        add("|---|---:|---:|---:|---:|---:|---:|---:|---:|")
        for v in ["tb7", "tb7_nb", "pois", "pois_nb", "nb2", "lgbm", "lgbm_nb"]:
            s = d["diem"][v]["tat_ca"]; c = d["chenh_nll_so_tb7"].get(v)
            add(f"| {VN[v]} | {f(s['nll'], d=4)} | {'—' if c is None else f(c[0], c[1:], 4, True)} | {f(s['mae'], d=3)} | {f(s['wape'] * 100, d=1)}% | {f(s['lech'], d=3, sign=True)} | {f(s['phu_p10_p90'] * 100, d=1)}% | "
                f"{f(s['duoi_10_du_bao'] * 100, d=1)}% / {f(s['duoi_10_thuc_te'] * 100, d=1)}% | {f(s['duoi_1_du_bao'] * 100, d=2)}% / {f(s['duoi_1_thuc_te'] * 100, d=2)}% |")
        add("")
        add("Chênh điểm log giữa các cặp đáng chú ý (âm = mô hình đứng trước tốt hơn):\n")
        for k in ("tb7_nb-tb7", "pois_nb-tb7_nb", "nb2-tb7_nb", "lgbm_nb-tb7_nb", "lgbm_nb-pois_nb", "nb2-pois_nb"):
            b, a = k.split("-"); c = d["chenh_nll_tung_cap"][k]
            add(f"- {VN[b]} so với {VN[a]}: {f(c[0], c[1:], 4, True)}")
        if "mo_hinh_hm_tren_m5" in d:
            h = d["mo_hinh_hm_tren_m5"]
            add(f"\nMô hình học trên H&M đem sang M5, không train lại: hồi quy Poisson điểm log {f(h['pois']['nll'], d=4)}, chênh so với TB7 + Poisson {f(h['chenh_nll_pois_hm_so_tb7'][0], h['chenh_nll_pois_hm_so_tb7'][1:], 4, True)}; "
                f"NB2 điểm log {f(h['nb2']['nll'], d=4)}, chênh so với NB2 train trên M5 {f(h['chenh_nll_nb2_hm_so_nb2_m5'][0], h['chenh_nll_nb2_hm_so_nb2_m5'][1:], 4, True)}.")
        add("")
    # ---------------- mô phỏng
    add("## 2. Chọn chế độ tồn: mô phỏng trên số bán thật\n")
    add(f"Đề xuất = luật chi phí {CPV[PF]} với mô hình {VN[PV]}; hệ số chỉnh trên validation của từng bộ dữ liệu, một giá trị cho cả 24 điều kiện.\n")
    for ds, dsn in DS:
        if not (OUT / f"{ds}_sim_{STG}.npz").exists():
            continue
        S = Sim(ds); nd = ND; allc = S.cidx(); ch = S.chosen["3.0"]
        main_pol = ch[f"{PF}:{PV}"]["chung"]
        base_pol = ch[f"{PF}:tb7_nb"]["chung"]
        add(f"### {dsn}: {S.n} mã, {S.nclu} cụm\n")
        rows = ["chung", "chung+pu", "rieng", "rieng+chuyen", ch["nguong"]["chung"], "xs:tb7@0.1", f"xs:{PV}@0.1", ch["xs:tb7_nb"]["chung"], ch[f"xs:{PV}"]["chung"],
                f"{PF}:{PV}@3.0", base_pol, main_pol]
        rows = list(dict.fromkeys(rows))
        add("**Trung bình 24 điều kiện.** Chi phí = hệ số × bán vượt + số giao ít hơn so với tồn chung.\n")
        add("| Chính sách | Bán vượt | Giao so với tồn chung | Bị chặn khi kho còn | Chi phí (hệ số 1) | Chi phí (hệ số 3) | Chi phí (hệ số 10) | Chênh chi phí hệ số 3 so với đề xuất | Ngày ở tồn riêng | Lượt ghi kênh / đơn | Lần chuyển / 100 mã-ngày |")
        add("|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|")
        tab = {}
        for nm in rows:
            o, oc = S.per1000(nm, "vuot", allc); g, gc = S.per1000(nm, "giao", allc, "chung"); bl, _ = S.per1000(nm, "chan", allc)
            c = {co: S.cost(nm, co, allc) for co in (1.0, 3.0, 10.0)}
            dref = S.cost(nm, 3.0, allc, main_pol) if nm != main_pol else (0.0, [0.0, 0.0])
            wr = S.cs[S.idx(nm)][allc][:, :, MET["ghi"]].sum() / S.cs[S.idx("chung")][allc][:, :, MET["dem"]].sum()
            tab[nm] = {"ban_vuot": o, "ban_vuot_ci": list(oc), "giao_so_chung": g, "giao_so_chung_ci": list(gc), "bi_chan": bl, "chi_phi": {str(k): [v[0], *v[1]] for k, v in c.items()},
                       "chenh_cp3_so_de_xuat": [dref[0], *dref[1]], "ngay_rieng": S.per_day(nm, "ngay_rieng", allc, nd), "ghi_moi_don": wr, "chuyen_100": S.per_day(nm, "chuyen", allc, nd) * 100}
            b = "**" if nm == main_pol else ""
            add(f"| {b}{label(nm)}{b} | {f(o, oc, 3)} | {f(g, gc, 3, True) if nm != 'chung' else '0'} | {f(bl, d=2)} | {f(c[1.0][0], d=3)} | {f(c[3.0][0], c[3.0][1], 3)} | {f(c[10.0][0], d=3)} | "
                f"{'—' if nm == main_pol else f(dref[0], dref[1], 3, True)} | {f(tab[nm]['ngay_rieng'] * 100, d=1)}% | {f(wr, d=2)} | {f(tab[nm]['chuyen_100'], d=1)} |")
        add("")
        R[f"mo_phong_{ds}"] = {"de_xuat": main_pol, "tb_24_dieu_kien": tab}
        # theo tình trạng đồng bộ
        add("**Theo tình trạng đồng bộ** (chi phí hệ số 3; trong ngoặc tròn là bán vượt):\n")
        add("| Chính sách | " + " | ".join(HVN[h] for h in HEALTH) + " |")
        add("|---|" + "---:|" * len(HEALTH))
        byh = {}
        hrows = ["chung", "chung+pu", "rieng+chuyen", ch["nguong"]["chung"], "TUNG_DK:nguong", f"xs:{PV}@0.1", f"xs+pu:{PV}@0.1", ch[f"xs:{PV}"]["chung"], f"TUNG_DK:xs:{PV}", main_pol, f"TUNG_DK:{PF}:{PV}"]
        tlab = {"TUNG_DK:nguong": "Ngưỡng tồn cố định, ngưỡng chọn riêng từng điều kiện", f"TUNG_DK:xs:{PV}": f"Xác suất chạm tồn, ngưỡng chọn riêng từng điều kiện · {VN[PV]}",
                f"TUNG_DK:{PF}:{PV}": f"Luật chi phí {CPV[PF]}, hệ số chọn riêng từng điều kiện · {VN[PV]}"}
        for nm in hrows:
            cells, byh[nm] = [], {}
            for h in HEALTH:
                ci = S.cidx(h)
                if nm.startswith("TUNG_DK"):   # tham số chọn riêng cho từng điều kiện trên validation
                    fam = nm.split(":", 1)[1]
                    lst = [ch[fam]["tung_dk"][k] for k in ci]
                    c = S.cost(lst, 3.0, ci)[0]; o = float(np.mean([S.per1000(m_, "vuot", [k])[0] for m_, k in zip(lst, ci)]))
                else:
                    c, o = S.cost(nm, 3.0, ci)[0], S.per1000(nm, "vuot", ci)[0]
                byh[nm][h] = [c, o]; cells.append(f"{f(c, d=3)} ({f(o, d=3)})")
            lab = tlab.get(nm) or label(nm)
            add(f"| {'**' + lab + '**' if nm == main_pol else lab} | " + " | ".join(cells) + " |")
        add("")
        R[f"mo_phong_{ds}"]["theo_dong_bo"] = byh
        # đề xuất so với các mốc, theo từng tình trạng đồng bộ
        add("**Đề xuất so với hai mốc cố định, theo từng tình trạng đồng bộ** (chênh chi phí hệ số 3, âm = đề xuất tốt hơn):\n")
        add("| So với | " + " | ".join(HVN[h] for h in HEALTH) + " |")
        add("|---|" + "---:|" * len(HEALTH))
        vsh = {}
        for ref in ("chung", "rieng+chuyen"):
            vsh[ref] = {}
            cells = []
            for h in HEALTH:
                d_ = S.cost(main_pol, 3.0, S.cidx(h), ref); vsh[ref][h] = [d_[0], *d_[1]]; cells.append(f(d_[0], d_[1], 3, True))
            add(f"| {label(ref)} | " + " | ".join(cells) + " |")
        add("")
        R[f"mo_phong_{ds}"]["de_xuat_so_moc_theo_dong_bo"] = vsh
        # đóng góp của mô hình
        add("**Đóng góp của mô hình dự báo** (cùng một luật, chỉ đổi mô hình; tham số của từng mô hình chỉnh riêng trên validation; chi phí hệ số 3, TB 24 điều kiện; chênh so với TB7 + nhị thức âm):\n")
        add(f"| Mô hình | Luật xác suất 10%/1% | chênh | Luật xác suất, ngưỡng đã chỉnh | chênh | Luật chi phí {CPV[PF]}, hệ số đã chỉnh | chênh |")
        add("|---|---:|---:|---:|---:|---:|---:|")
        ml = {}
        for v in VARS:
            trio = [(f"xs:{v}@0.1", "xs:tb7_nb@0.1"), (ch[f"xs:{v}"]["chung"], ch["xs:tb7_nb"]["chung"]), (ch[f"{PF}:{v}"]["chung"], base_pol)]
            cells, ml[v] = [], {}
            for key, (a, b) in zip(("xs10", "xs_chinh", "cp_chinh"), trio):
                x = S.cost(a, 3.0, allc); dd = S.cost(a, 3.0, allc, b) if v != "tb7_nb" else None
                ml[v][key] = {"ten": a, "chi_phi": x[0], "chenh": None if dd is None else [dd[0], *dd[1]]}
                cells += [f"{f(x[0], d=3)} ({par(a)})", "—" if dd is None else f(dd[0], dd[1], 3, True)]
            add(f"| {VN[v]} | " + " | ".join(cells) + " |")
        add("")
        R[f"mo_phong_{ds}"]["dong_gop_mo_hinh"] = ml
        # các phép so chính
        add("**Các phép so chính** (chênh chi phí, âm = đề xuất tốt hơn; mọi tham số chỉnh trên validation theo đúng hệ số đó):\n")
        add("| So với | Hệ số 1 | Hệ số 3 | Hệ số 10 |")
        add("|---|---:|---:|---:|")
        cmp_ = {}
        def refs(co):
            c = S.chosen[str(co)]
            return [("Luôn tồn chung", "chung"), ("Luôn tồn riêng, tự chuyển", "rieng+chuyen"), ("Ngưỡng tồn cố định đã chỉnh", c["nguong"]["chung"]),
                    (f"Xác suất chạm tồn, ngưỡng đã chỉnh, {VN[PV]}", c[f"xs:{PV}"]["chung"]), (f"Cùng luật chi phí với {VN['tb7_nb']}", c[f"{PF}:tb7_nb"]["chung"]),
                    (f"Cùng luật chi phí với {VN['tb7']}", c[f"{PF}:tb7"]["chung"]), (f"Cùng luật chi phí với {VN['pois']}", c[f"{PF}:pois"]["chung"]),
                    (f"Cùng luật chi phí với {VN['lgbm_nb']}", c[f"{PF}:lgbm_nb"]["chung"])]
        for j in range(8):
            if refs(3.0)[j][1] == main_pol:
                continue
            cells = []
            for co in (1.0, 3.0, 10.0):
                mp = S.chosen[str(co)][f"{PF}:{PV}"]["chung"]; nm_, ref = refs(co)[j]
                d_ = S.cost(mp, co, allc, ref)
                cmp_.setdefault(nm_, {})[str(co)] = {"de_xuat": mp, "so_voi": ref, "chenh": [d_[0], *d_[1]]}
                cells.append(f"{f(d_[0], d_[1], 3, True)}")
            add(f"| {refs(3.0)[j][0]} | " + " | ".join(cells) + " |")
        add("")
        add("Tham số dùng ở từng hệ số: " + "; ".join(f"hệ số {co:g}: đề xuất {par(S.chosen[str(co)][f'{PF}:{PV}']['chung'])}, ngưỡng tồn {par(S.chosen[str(co)]['nguong']['chung'])}, "
                                                f"xác suất {par(S.chosen[str(co)][f'xs:{PV}']['chung'])}, cùng luật với TB7 + nhị thức âm {par(S.chosen[str(co)][f'{PF}:tb7_nb']['chung'])}" for co in (1.0, 3.0, 10.0)) + ".\n")
        d_ = S.cost(main_pol, 3.0, allc, f"xs:{PV}@0.1"); cmp_["xac suat 10%/1% dinh truoc"] = [d_[0], *d_[1]]
        add(f"Đề xuất trừ luật xác suất 10%/1% định trước ({VN[PV]}), hệ số 3: {f(d_[0], d_[1], 3, True)}.")
        d_ = S.cost(main_pol, 3.0, allc, f"{PF}:{PV}@3.0"); cmp_["he so khong chinh"] = [d_[0], *d_[1]]
        add(f"Đề xuất (hệ số đã chỉnh) trừ cùng luật với hệ số đặt đúng bằng 3, không chỉnh: {f(d_[0], d_[1], 3, True)}.")
        lst = ch[f"{PF}:{PV}"]["tung_dk"]; d_ = S.cost(main_pol, 3.0, allc, lst); cmp_["he so rieng tung dieu kien"] = [d_[0], *d_[1]]
        add(f"Đề xuất (một hệ số chung) trừ cùng luật với hệ số chọn riêng từng điều kiện: {f(d_[0], d_[1], 3, True)}.")
        for g_ in prop.get("he_so_cheo", []):
            o_ = f"{PF}:{PV}@{g_}"
            if o_ != main_pol:
                d_ = S.cost(main_pol, 3.0, allc, o_); cmp_[f"he so cheo {g_:g}"] = [d_[0], *d_[1]]
                add(f"Đề xuất (hệ số {par(main_pol)}) trừ cùng luật với hệ số {par(o_)} (giá trị chỉnh được trên bộ dữ liệu khác): {f(d_[0], d_[1], 3, True)}.")
        for k_ in ("cp", "cp2", "cp3"):
            if k_ != PF:
                d_ = S.cost(main_pol, 3.0, allc, ch[f"{k_}:{PV}"]["chung"]); cmp_[f"so voi luat chi phi {k_}"] = [d_[0], *d_[1]]
                add(f"Đề xuất trừ luật chi phí {CPV[k_]} (hệ số đã chỉnh, cùng mô hình): {f(d_[0], d_[1], 3, True)}.")
        add("")
        R[f"mo_phong_{ds}"]["so_sanh"] = cmp_
        # không tự chuyển
        add("**Khi KHÔNG có tự chuyển phần giữa các kênh** (gần với sản phẩm hiện tại, chỉ chia lại mỗi kỳ; chi phí hệ số 3):\n")
        add("| Chính sách | TB 24 điều kiện | " + " | ".join(HVN[h] for h in HEALTH) + " |")
        add("|---|---:|" + "---:|" * len(HEALTH))
        kc = {}
        kmain = ch[f"{KC}:{PV}"]["chung"]
        for nm in list(dict.fromkeys(["chung", "rieng", ch["nguong_kc"]["chung"], f"xs_kc:{PV}@0.1", ch[f"xs_kc:{PV}"]["chung"], ch[f"{KC}:tb7_nb"]["chung"], kmain])):
            a = S.cost(nm, 3.0, allc); kc[nm] = {"tb": [a[0], *a[1]], **{h: S.cost(nm, 3.0, S.cidx(h))[0] for h in HEALTH}}
            add(f"| {label(nm)} | {f(a[0], a[1], 3)} | " + " | ".join(f(kc[nm][h], d=3) for h in HEALTH) + " |")
        d_ = S.cost(kmain, 3.0, allc, "rieng"); d2 = S.cost(kmain, 3.0, allc, "chung"); d3 = S.cost(kmain, 3.0, allc, ch["nguong_kc"]["chung"]); d4 = S.cost(kmain, 3.0, allc, ch[f"{KC}:tb7_nb"]["chung"])
        add(f"\nLuật chi phí ({VN[PV]}, không tự chuyển) trừ luôn tồn riêng: {f(d_[0], d_[1], 3, True)}; trừ luôn tồn chung: {f(d2[0], d2[1], 3, True)}; trừ ngưỡng tồn cố định đã chỉnh: {f(d3[0], d3[1], 3, True)}; "
            f"trừ cùng luật với {VN['tb7_nb']}: {f(d4[0], d4[1], 3, True)}.\n")
        kc["so_sanh"] = {"tru_luon_rieng": [d_[0], *d_[1]], "tru_luon_chung": [d2[0], *d2[1]], "tru_nguong": [d3[0], *d3[1]], "tru_tb7_nb": [d4[0], *d4[1]]}
        R[f"mo_phong_{ds}"]["khong_tu_chuyen"] = kc
        # theo tốc độ bán
        add("**Theo tốc độ bán của mã** (trung bình 24 điều kiện):\n")
        add("| Nhóm (chiếc/ngày) | Số mã | Bán vượt: luôn tồn chung | Bán vượt: đề xuất | Số giao so với chung: luôn tồn riêng, tự chuyển | Số giao so với chung: đề xuất | Chi phí hệ số 3: chung / riêng tự chuyển / đề xuất |")
        add("|---|---:|---:|---:|---:|---:|---:|")
        st = {}
        for s, nm_ in enumerate(("0,2 – 1", "1 – 5", "5 – 20", "từ 20")):
            m = S.strata == s
            if not m.any():
                continue
            g = lambda p, j: S.sku[S.idx(p)][:, m, j].astype(np.float64).sum(1)       # (điều kiện,)
            dm = g("chung", 0)
            if (dm == 0).any():
                continue
            pk = lambda x: float((x / dm * 1000).mean())
            cst = lambda p: pk(3.0 * g(p, 2) + g("chung", 1) - g(p, 1))
            st[nm_] = {"so_ma": int(m.sum()), "vuot_chung": pk(g("chung", 2)), "vuot_de_xuat": pk(g(main_pol, 2)), "giao_rieng": pk(g("rieng+chuyen", 1) - g("chung", 1)),
                       "giao_de_xuat": pk(g(main_pol, 1) - g("chung", 1)), "cp3": [cst("chung"), cst("rieng+chuyen"), cst(main_pol)]}
            x = st[nm_]
            add(f"| {nm_} | {x['so_ma']} | {f(x['vuot_chung'], d=3)} | {f(x['vuot_de_xuat'], d=3)} | {f(x['giao_rieng'], d=3, sign=True)} | {f(x['giao_de_xuat'], d=3, sign=True)} | {f(x['cp3'][0], d=3)} / {f(x['cp3'][1], d=3)} / {f(x['cp3'][2], d=3)} |")
        add("")
        R[f"mo_phong_{ds}"]["theo_toc_do"] = st
        # theo mức tồn và kiểu đơn
        add("**Theo mức tồn và kiểu đơn** (chi phí hệ số 3):\n")
        add("| Chính sách | tồn khan | tồn vừa | tồn nhiều | đơn rải đều | đơn dồn dập |")
        add("|---|---:|---:|---:|---:|---:|")
        oth = {}
        for nm in ("chung", "rieng+chuyen", ch[f"xs:{PV}"]["chung"], main_pol):
            cells = []
            for pos, key in ((0, "khan"), (0, "vua"), (0, "nhieu"), (1, "deu"), (1, "don")):
                ci = [k for k, c in enumerate(S.conds) if c[pos] == key]
                cells.append(S.cost(nm, 3.0, ci)[0])
            oth[nm] = cells
            add(f"| {'**' + label(nm) + '**' if nm == main_pol else label(nm)} | " + " | ".join(f(x, d=3) for x in cells) + " |")
        add("")
        R[f"mo_phong_{ds}"]["theo_ton_va_don"] = oth
    (OUT / f"KET_QUA_{STG.upper()}.md").write_text("\n".join(L), encoding="utf-8", newline="\n")
    (OUT / f"ket_qua_{STG}.json").write_text(json.dumps(R, indent=1, ensure_ascii=False, default=float), encoding="utf-8")
    print("\n".join(L))


if __name__ == "__main__":
    main()
