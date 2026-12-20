"""So các họ chính sách trên VALIDATION: tham số tốt nhất (một giá trị chung cho 24 điều kiện) theo từng hệ số chi phí.  python xem_ho.py <ds> [ds...]"""
import json, sys
import numpy as np
import a3_mo_phong as A

for ds in sys.argv[1:]:
    z = np.load(A.OUT / f"{ds}_sim_val.npz"); tot = z["tot"]; names = [str(x) for x in z["names"]]
    base = tot[names.index("chung"), :, 0]
    cost = lambda nm, co: float(((co * tot[names.index(nm), :, 0, 2] + base[:, 1] - tot[names.index(nm), :, 0, 1]) / base[:, 0] * 1000).mean())
    lost = lambda nm: float(((base[:, 1] - tot[names.index(nm), :, 0, 1]) / base[:, 0] * 1000).mean())
    over = lambda nm: float((tot[names.index(nm), :, 0, 2] / base[:, 0] * 1000).mean())
    fam = {}
    for nm in names:
        if "@" in nm:
            fam.setdefault(nm.split("@")[0], []).append(nm)
    print(f"=== {ds}: {len(names)} chính sách")
    for co in A.CO:
        print(f" c_o={co:g}: chung {cost('chung', co):.3f} | rieng+chuyen {cost('rieng+chuyen', co):.3f} | rieng {cost('rieng', co):.3f}")
        for kind in ("nguong", "xs", "cp", "cp2", "cp3", "nguong_kc", "xs_kc", "cp_kc", "cp3_kc"):
            fs = [f for f in fam if f.split(":")[0] == kind]
            out = []
            for f in fs:
                best = min(fam[f], key=lambda m: cost(m, co))
                pars = [m.split("@")[1] for m in fam[f]]
                edge = "*" if best.split("@")[1] in (pars[0], pars[-1]) else ""
                out.append(f"{f.split(':')[1] if ':' in f else '-'} {best.split('@')[1]}{edge} {cost(best, co):.3f}")
            print(f"   {kind:10s} " + " | ".join(out))
    for kind in ("cp", "cp2", "cp3"):
        f = f"{kind}:lgbm_nb"; best = min(fam[f], key=lambda m: cost(m, 3.0))
        print(f"   {best}: bán vượt {over(best):.3f}, giao mất {lost(best):.3f}; cùng họ với hệ số 3: {cost(f + '@3.0', 3.0):.3f}")
