"""Kiểm phần dữ liệu của AI-02 trước khi khoá (không tính chỉ số nào trên số bán d_1942..d_1969).

  1. Bảng nối dài trùng bảng AI-01 trên mọi ngày cũ (d_1100..d_1941), cùng thứ tự mã, cùng danh sách mã mô phỏng.
  2. Hàm dự báo của b1 tính lại dự báo 56 ngày test AI-01 (d_1886..d_1941) ra đúng tệp ai01/out/m5_pred_test.npz.
  3. Tệp dự báo d_1942..d_1969 đã lưu trùng với hàm dự báo chạy lại.
  4. Bộ nạp M5 của AI-02 (b3_mo_phong.load_m5x), chạy trên ngày validation, trùng từng số với bộ nạp AI-01.
Chạy: python kiem_du_lieu.py
"""
import sys
from pathlib import Path
import numpy as np

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "ai01"))
import a3_mo_phong as A3   # noqa: E402
import b1_du_lieu as B1     # noqa: E402
import b3_mo_phong as B3    # noqa: E402

VARS = ["tb7", "tb7_nb", "pois", "pois_nb", "nb2", "lgbm", "lgbm_nb"]


def same_pred(a, b):
    ok = (a["sim_rows"] == b["sim_rows"]).all() and (a["days"] == b["days"]).all()
    worst = 0.0
    for v in VARS:
        for k in ("mu", "al"):
            x, y = np.asarray(a[f"{k}_{v}"], np.float64), np.asarray(b[f"{k}_{v}"], np.float64)
            ok &= bool((np.isnan(x) == np.isnan(y)).all())
            m = ~np.isnan(x)
            worst = max(worst, float(np.abs(x[m] - y[m]).max(initial=0.0)))
    return ok and worst < 1e-5, worst


def main():
    old = np.load(HERE.parent / "ai01" / "out" / "m5_panel.npz", allow_pickle=False)
    z = np.load(HERE / "out" / "m5x_panel.npz", allow_pickle=False)
    T0 = old["Y_CA"].shape[2]
    ok1 = (old["ids"] == z["ids"]).all() and (old["dates"] == z["dates"][:T0]).all() and int(z["test2_0"]) == T0
    for s in ("CA", "TX", "WI"):
        ok1 &= (old[f"Y_{s}"] == z[f"Y_{s}"][:, :, :T0]).all() and (old[f"in_sim_{s}"] == z[f"in_sim_{s}"]).all() and (old[f"first_{s}"] == z[f"first_{s}"]).all()
    print(f"1. bảng nối dài trùng bảng AI-01 trên {T0} ngày cũ: {'ĐẠT' if ok1 else 'SAI'}  (thêm {z['Y_CA'].shape[2] - T0} ngày, {z['dates'][T0]}..{z['dates'][-1]})")

    D = B1.stack(z, z["dates"])
    test0 = int(z["test0"])
    ref = np.load(HERE.parent / "ai01" / "out" / "m5_pred_test.npz")
    got, _ = B1.predict(D, np.arange(test0, test0 + 56))
    ok2, w2 = same_pred(got, ref)
    print(f"2. dự báo 56 ngày test AI-01 tính lại = tệp AI-01: {'ĐẠT' if ok2 else 'SAI'} (lệch lớn nhất {w2:.2e})")

    saved = np.load(HERE / "out" / "m5_pred_test2.npz")
    got2, _ = B1.predict(D, np.arange(T0, z["Y_CA"].shape[2]))
    ok3, w3 = same_pred(got2, saved)
    print(f"3. tệp dự báo d_1942..d_1969 = tính lại: {'ĐẠT' if ok3 else 'SAI'} (lệch lớn nhất {w3:.2e})")

    pv = np.load(HERE.parent / "ai01" / "out" / "m5_pred_val.npz")
    val0 = int(z["val0"])
    ok4 = True
    for s in ("CA", "TX", "WI"):
        mine, _, _ = B3.load_m5x(z, s, val0, val0 + 28, pv)
        theirs = A3.load(f"m5{s.lower()}", "val")
        good = all(np.array_equal(mine[k], theirs[k]) for k in ("Y", "hist", "strata", "cluster")) and np.allclose(mine["W"], theirs["W"], rtol=0, atol=1e-12)
        good &= all(np.array_equal(mine["MU"][v], theirs["MU"][v], equal_nan=True) and np.array_equal(mine["AL"][v], theirs["AL"][v]) for v in A3.VARS)
        ok4 &= good
        print(f"4. bộ nạp AI-02 trên validation {s} = bộ nạp AI-01: {'ĐẠT' if good else 'SAI'}")
    print("TẤT CẢ ĐẠT" if (ok1 and ok2 and ok3 and ok4) else "CÓ LỖI")


if __name__ == "__main__":
    main()
