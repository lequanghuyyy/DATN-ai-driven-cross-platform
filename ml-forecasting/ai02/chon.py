"""Áp dụng máy móc quy tắc chọn ở PROTOCOL.md mục 5 trên kết quả validation (không đọc gì của test).

  python chon.py them   -> chọn đề xuất, ghi out/them_val.json: các cấu hình phải chạy thêm trên validation
                           (đề xuất với tb7_nb / tb7 ở mọi hệ số, đề xuất với tỉ lệ kênh tốt nhất)
  python chon.py        -> chọn mọi cấu hình so sánh, ghi out/chon.json và điền mục 6 của PROTOCOL.md
"""
import json, sys
from pathlib import Path
import numpy as np

HERE = Path(__file__).resolve().parent
OUT = HERE / "out"
DS = ("hm", "m5ca", "m5tx", "m5wi")
PROD = "Q|giu|khong|lgbm_nb@20.0"
AI02 = "Q|sang0.25|khong|lgbm_nb@20.0"
G_GRID = (5.0, 10.0, 20.0, 40.0, 80.0)


def load():
    R = {}
    for ds in DS:
        z = np.load(OUT / f"{ds}_sim_val.npz")
        names = [str(x) for x in z["names"]]
        tot = z["tot"]
        b = tot[names.index("chung")]
        c3 = ((3.0 * tot[:, :, 2] + (b[None, :, 1] - tot[:, :, 1])) / b[None, :, 0] * 1000).mean(1)
        wr = tot[:, :, 8].sum(1) / b[:, 0].sum()
        R[ds] = {"names": names, "c3": dict(zip(names, c3)), "wr": dict(zip(names, wr))}
    return R


def score(R, nm):
    """Trung bình hai họ của tỉ số chi phí / chi phí sản phẩm hiện tại (M5 = trung bình ba bang)."""
    r = lambda ds: R[ds]["c3"][nm] / R[ds]["c3"][PROD]
    return 0.5 * (r("hm") + np.mean([r(d) for d in DS[1:]]))


def best(R, ok):
    order = [n for n in R["hm"]["names"] if all(n in R[d]["c3"] for d in DS) and ok(n)]
    assert order, "không có cấu hình nào thoả điều kiện"
    sc = [score(R, n) for n in order]
    m = min(sc)
    i = next(k for k, v in enumerate(sc) if v - m < 1e-9)   # hoà thì lấy cấu hình đứng trước trong lưới
    return order[i]


def part(n):
    frame, mo, it, rest = n.split("|")
    model, g = rest.split("@") if "@" in rest else (rest, None)
    return frame, mo, it, model, g


def main(stage):
    R = load()
    isQ = lambda n: n.startswith("Q|") and "#" not in n
    de = best(R, lambda n: isQ(n) and part(n)[3] == "lgbm_nb")
    _, mo, it, _, g = part(de)
    share = {ds: json.loads((OUT / "ti_le_chon.json").read_text(encoding="utf-8"))[ds]["tot_nhat"] for ds in DS}
    if stage == "them":
        extra = [f"Q|{mo}|{it}|{m}@{x}" for m in ("tb7_nb", "tb7") for x in G_GRID]
        them = {ds: extra + ([f"{de}#{share[ds]}"] if share[ds] != "rw7" else []) for ds in DS}
        (OUT / "them_val.json").write_text(json.dumps({"de_xuat": de, "them": them}, indent=1, ensure_ascii=False), encoding="utf-8")
        print("đề xuất:", de, f"(điểm {score(R, de):.4f})")
        for ds in DS:
            print(ds, ",".join(them[ds]))
        return
    pick = {
        "de_xuat": de,
        "san_pham_hien_tai": PROD,
        "ai02_hien_tai": AI02,
        "nhu_ai01": best(R, lambda n: isQ(n) and part(n)[1] == "chialai" and part(n)[2] == "khong" and part(n)[3] == "lgbm_nb"),
        "tot_nhat_khong_chuyen_trong_ngay": best(R, lambda n: isQ(n) and part(n)[2] == "khong" and part(n)[3] == "lgbm_nb"),
        "tot_nhat_khong_chia_lai": best(R, lambda n: isQ(n) and (part(n)[1] == "giu" or part(n)[1].startswith("sang")) and part(n)[2] != "khong" and part(n)[3] == "lgbm_nb"),
        "tiet_kiem_luot_ghi": best(R, lambda n: isQ(n) and part(n)[3] == "lgbm_nb" and all(R[d]["wr"][n] <= R[d]["wr"]["chung"] for d in DS)),
        "chia_toi_uu": best(R, lambda n: isQ(n) and part(n)[1] == "toiuu" and part(n)[2] == it and part(n)[3] == "lgbm_nb"),
        "chia_ti_le": best(R, lambda n: isQ(n) and part(n)[1] == "chialai" and part(n)[2] == it and part(n)[3] == "lgbm_nb"),
        "de_xuat_tb7_nb": best(R, lambda n: isQ(n) and part(n)[:3] == ("Q", mo, it) and part(n)[3] == "tb7_nb"),
        "de_xuat_tb7": best(R, lambda n: isQ(n) and part(n)[:3] == ("Q", mo, it) and part(n)[3] == "tb7"),
    }
    R_names = [n for n in R["hm"]["names"] if n.startswith("R|")]
    test_names = {}
    for ds in DS:
        L = ["chung"] + R_names + list(dict.fromkeys(pick.values()))
        if share[ds] != "rw7":
            L.append(f"{de}#{share[ds]}")
        test_names[ds] = L
    val = {k: {"cau_hinh": v, "diem": round(float(score(R, v)), 4), **{ds: round(float(R[ds]["c3"][v]), 4) for ds in DS},
               "luot_ghi_moi_don": {ds: round(float(R[ds]["wr"][v]), 3) for ds in DS}} for k, v in pick.items()}
    val["chung"] = {ds: round(float(R[ds]["c3"]["chung"]), 4) for ds in DS}
    for ds in DS:
        nm = f"{de}#{share[ds]}"
        if nm in R[ds]["c3"]:
            val.setdefault("de_xuat_ti_le_tot_nhat", {})[ds] = {"cau_hinh": nm, "chi_phi": round(float(R[ds]["c3"][nm]), 4)}
    out = {"chon": pick, "ti_le_tot_nhat": share, "validation": val, "test_names": test_names}
    (OUT / "chon.json").write_text(json.dumps(out, indent=1, ensure_ascii=False), encoding="utf-8")
    # điền mục 6
    lines = ["(điền bởi `chon.py` từ validation; bản đầy đủ ở `out/chon.json`)", "",
             "| Vai trò | Cấu hình | Điểm (tỉ số so với sản phẩm hiện tại) | H&M | CA | TX | WI |", "|---|---|---|---|---|---|---|"]
    for k, v in pick.items():
        lines.append(f"| {k} | `{v}` | {score(R, v):.3f} | " + " | ".join(f"{R[ds]['c3'][v]:.3f}" for ds in DS) + " |")
    lines.append(f"| luôn tồn chung | `chung` | | " + " | ".join(f"{R[ds]['c3']['chung']:.3f}" for ds in DS) + " |")
    lines += ["", "Tỉ lệ kênh tốt nhất trên validation: " + ", ".join(f"{ds} `{share[ds]}`" for ds in DS) + ".",
              f"Số cấu hình chạy trên test: " + ", ".join(f"{ds} {len(test_names[ds])}" for ds in DS) + ".", ""]
    p = HERE / "PROTOCOL.md"
    s = p.read_text(encoding="utf-8")
    a = s.index("## 6. Lựa chọn đã khoá"); b = s.index("## 7.")
    s = s[:a] + "## 6. Lựa chọn đã khoá\n\n" + "\n".join(lines) + "\n" + s[b:]
    p.write_text(s, encoding="utf-8", newline="")
    print("\n".join(lines))


if __name__ == "__main__":
    main(sys.argv[1] if len(sys.argv) > 1 else "chot")
