"""Sinh các ca đối chiếu cho bản Go của "chia tối ưu theo dự báo" (apps/api/internal/modules/ai/stock_split.go).

Mỗi ca: số tồn, dự báo tổng (mu, alpha), tỉ lệ kênh, và phần của từng kênh do may_ai02.alloc_opt tính.
Chạy: python xuat_golden_chia.py <đường dẫn tệp json ra>
"""
import json, sys
from pathlib import Path
import numpy as np

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import may_ai02 as M  # noqa: E402


def case(rng):
    C = int(rng.integers(2, 5))
    kind = rng.random()
    if kind < 0.15:
        w = np.full(C, 1.0 / C)                               # tỉ lệ bằng nhau: thử luật hoà
    elif kind < 0.30:
        w = rng.dirichlet(np.ones(C)); w[int(rng.integers(0, C))] = 0.0; w = w / w.sum()   # một kênh chưa bán
    else:
        w = rng.dirichlet(np.full(C, float(rng.choice([0.3, 1.0, 3.0]))))
    r = rng.random()
    if r < 0.45:
        S = int(rng.integers(0, 13))
    elif r < 0.85:
        S = int(rng.integers(13, 81))
    elif r < 0.95:
        S = int(rng.choice([150, 400, 1000]))
    else:
        S = int(rng.choice([4095, 4096, 5000]))               # quanh kích thước bảng của máy mô phỏng
    m = rng.random()
    if m < 0.05:
        mu = 0.0
    elif m < 0.5:
        mu = float(S * rng.uniform(0.2, 1.5) + rng.uniform(0.0, 2.0))
    else:
        mu = float(rng.gamma(1.2, 6.0))
    al = float(rng.choice([0.0, 0.0, 5e-10, 0.05, 0.3, 1.5, 4.0]))
    return S, mu, al, w


def main(out):
    rng = np.random.default_rng(20261220)
    cases = []
    for _ in range(600):
        S, mu, al, w = case(rng)
        q = np.zeros(len(w), np.int64); fr = np.zeros(len(w)); tab = np.zeros((len(w), 4097))
        M.alloc_opt(S, mu, al, w, len(w), q, fr, tab)
        assert q.sum() == S
        cases.append({"stock": S, "mu": mu, "alpha": al, "weights": [float(x) for x in w], "quota": [int(x) for x in q]})
    doc = {"source": "ml-forecasting/ai02/may_ai02.py alloc_opt (chia tối ưu theo dự báo), seed 20261220", "cases": cases}
    Path(out).write_text(json.dumps(doc, indent=1), encoding="utf-8", newline="\n")
    print(len(cases), "ca ->", out)


if __name__ == "__main__":
    main(sys.argv[1])
