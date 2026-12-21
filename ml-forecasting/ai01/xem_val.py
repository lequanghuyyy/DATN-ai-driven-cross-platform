"""Xem kết quả lưới trên VALIDATION (không đụng test).  python xem_val.py <hm|m5ca|m5tx|m5wi>"""
import json, sys
import numpy as np
import a3_mo_phong as A

ds = sys.argv[1]
z = np.load(A.OUT / f"{ds}_sim_val.npz"); tot = z["tot"]; names = [str(x) for x in z["names"]]; conds = [tuple(str(x).split("|")) for x in z["conds"]]
base = tot[names.index("chung"), :, 0]
ix = lambda h=None, a=None, s=None: [k for k, c in enumerate(conds) if (h is None or c[2] == h) and (a is None or c[1] == a) and (s is None or c[0] == s)]
def cost(nm, co, ci): i = names.index(nm); return float(((co * tot[i, ci, 0, 2] + base[ci, 1] - tot[i, ci, 0, 1]) / base[ci, 0] * 1000).mean())
def over(nm, ci): i = names.index(nm); return float((tot[i, ci, 0, 2] / base[ci, 0] * 1000).mean())
def lost(nm, ci): i = names.index(nm); return float(((base[ci, 1] - tot[i, ci, 0, 1]) / base[ci, 0] * 1000).mean())
H = list(A.HEALTH)
print(f"== {ds}: chi phí hệ số 3 theo tình trạng đồng bộ (bán vượt | giao mất)")
for nm in ["chung", "chung+pu", "rieng", "rieng+chuyen", "nguong@3", "nguong@8", "nguong@20", "nguong@50"] + [f"xs:lgbm_nb@{p}" for p in A.P_GRID] + [f"cp:lgbm_nb@{g}" for g in A.G_GRID] + [f"cp:tb7_nb@{g}" for g in (3.0, 10.0)] + [f"cp:tb7@{g}" for g in (3.0, 10.0)]:
    print(f"  {nm:22s} TB {cost(nm, 3, ix()):6.3f} | " + " | ".join(f"{h} {cost(nm, 3, ix(h)):6.3f} ({over(nm, ix(h)):5.3f}|{lost(nm, ix(h)):5.3f})" for h in H))
print("== theo kiểu đến của đơn và mức tồn (chi phí hệ số 3)")
for nm in ["chung", "rieng+chuyen", "xs:lgbm_nb@0.35", "cp:lgbm_nb@3.0", "cp:lgbm_nb@10.0"]:
    print(f"  {nm:22s} " + " | ".join(f"{a}/{h} {cost(nm, 3, ix(h, a)):6.3f}" for a in A.ARR for h in H) + " || " + " | ".join(f"{s} {cost(nm, 3, ix(None, None, s)):6.3f}" for s in A.STOCK))
print("== hệ số tốt nhất của từng họ theo c_o (TB 24 điều kiện)")
ch = json.loads((A.OUT / f"{ds}_chon.json").read_text(encoding="utf-8"))
for co in ("1.0", "3.0", "10.0"):
    print(f"  c_o={co}: chung {cost('chung', float(co), ix()):.3f} | rieng+chuyen {cost('rieng+chuyen', float(co), ix()):.3f} | rieng {cost('rieng', float(co), ix()):.3f} | " +
          " | ".join(f"{f}: {ch[co][f]['chung'].split('@')[1]} -> {cost(ch[co][f]['chung'], float(co), ix()):.3f}" for f in ("nguong", "xs:tb7", "xs:tb7_nb", "xs:lgbm_nb", "cp:tb7", "cp:tb7_nb", "cp:pois_nb", "cp:nb2", "cp:lgbm_nb", "nguong_kc", "xs_kc:lgbm_nb", "cp_kc:tb7_nb", "cp_kc:lgbm_nb")))
print("== luật chi phí: hệ số tốt nhất riêng từng tình trạng đồng bộ (c_o = 3, lgbm_nb)")
for h in H:
    for a in A.ARR:
        best = min(A.G_GRID, key=lambda g: cost(f"cp:lgbm_nb@{g}", 3, ix(h, a)))
        bp = min(A.P_GRID, key=lambda p: cost(f"xs:lgbm_nb@{p}", 3, ix(h, a)))
        print(f"  {h:7s} {a:4s}: cp tốt nhất g={best:<5} {cost(f'cp:lgbm_nb@{best}', 3, ix(h, a)):.3f} (g=10: {cost('cp:lgbm_nb@10.0', 3, ix(h, a)):.3f}) | xs tốt nhất p={bp:<5} {cost(f'xs:lgbm_nb@{bp}', 3, ix(h, a)):.3f} | chung {cost('chung', 3, ix(h, a)):.3f} | rieng+chuyen {cost('rieng+chuyen', 3, ix(h, a)):.3f}")
i = names.index
n_days = None
print("== ngày riêng, lượt ghi/đơn, lần chuyển (TB 24 điều kiện)")
for nm in ["chung", "rieng+chuyen", "xs:lgbm_nb@0.1", "xs:lgbm_nb@0.35", "cp:lgbm_nb@3.0", "cp:lgbm_nb@10.0"]:
    t = tot[i(nm), :, 0]
    print(f"  {nm:22s} ghi/đơn {(t[:, 8] / base[:, 0]).mean():.2f} | chuyển/1000 đơn {(t[:, 9] / base[:, 0] * 1000).mean():6.1f} | đổi chế độ/1000 đơn {((t[:, 6] + t[:, 7]) / base[:, 0] * 1000).mean():6.1f} | bị chặn/1000 {(t[:, 3] / base[:, 0] * 1000).mean():.2f}")
