"""Mô hình đã triển khai (artifact) của dịch vụ dự báo shop: tải từ thư mục, tính dự báo cho bảng đặc trưng.

Huấn luyện (shop_train.py) và phục vụ (serve_shop.py) cùng gọi lớp này nên không thể lệch cách tính.
Thư mục artifact: manifest.json, glm.json (nếu dùng), lgb.txt (nếu dùng).
"""
from __future__ import annotations

import hashlib
import io
import json
import pathlib

import numpy as np
import pandas as pd

from .features import Cum
from .core import H, LGB_COLS, PRIOR_COLS, UpliftGLM, baseline_cols, interval
from .panel import Panel

ROOT = pathlib.Path(__file__).resolve().parents[1]
CHRONOS_WEEKS = 52
CHRONOS_LEVELS = [0.1, 0.2, 0.3, 0.4, 0.5, 0.6, 0.7, 0.8, 0.9]
CHRONOS_LOCAL = ROOT / "models_ext/chronos-bolt-small"
V2_W, V2_SES_ONLY_BELOW = 0.5, 11  # quy tắc Chronos + SES của v2.0.0 (đã chọn từ v2, không chọn lại)


def load_chronos(path=None):
    import torch
    from chronos import BaseChronosPipeline
    src = path or (str(CHRONOS_LOCAL) if CHRONOS_LOCAL.exists() else "amazon/chronos-bolt-small")
    return BaseChronosPipeline.from_pretrained(src, device_map="cuda" if torch.cuda.is_available() else "cpu", torch_dtype=torch.float32)


def chronos_mean(pipe, p: Panel, tab: pd.DataFrame) -> np.ndarray:
    """Dự báo kỳ vọng của Chronos-Bolt cho từng hàng của tab (cột t, sku_idx): trung bình 9 phân vị của tuần kế tiếp."""
    import torch
    cum = Cum(p.Q, p.O)
    out = np.zeros(len(tab))
    for t, g in tab.groupby("t"):
        skus = g.sku_idx.to_numpy()
        ctx = np.full((len(skus), CHRONOS_WEEKS), np.nan, dtype=np.float32)
        for k in range(CHRONOS_WEEKS):
            hi = int(t) - 7 * k
            if hi < 0:
                continue
            week = (cum.q[hi + 1] - cum.q[max(hi - 6, 0)])[skus]
            ctx[:, CHRONOS_WEEKS - 1 - k] = np.where(p.first[skus] <= hi, week, np.nan)
        for s in range(0, len(g), 512):
            qs, _ = pipe.predict_quantiles([torch.tensor(r) for r in ctx[s:s + 512]], prediction_length=1, quantile_levels=CHRONOS_LEVELS)
            out[g.index[s:s + 512]] = np.maximum(qs[:, 0, :].numpy().mean(axis=1), 0)
    return out


def load_lstm(path, expected_sha256: str):
    """Tải LSTM nhỏ đã tiền huấn luyện. Chỉ đọc trọng số sau khi sha256 của đúng các byte đó khớp manifest (đọc một lần, không đọc lại từ đĩa)."""
    import torch
    from .ex02 import LSTM_CFG, make_lstm
    raw = pathlib.Path(path).read_bytes()
    if hashlib.sha256(raw).hexdigest() != expected_sha256:
        raise ValueError(f"sha256 của {path} không khớp manifest; từ chối tải trọng số")
    m = make_lstm(LSTM_CFG["hidden"])
    m.load_state_dict(torch.load(io.BytesIO(raw), map_location="cpu", weights_only=True))
    return m.eval()


def lstm_member(model, p: Panel, tab: pd.DataFrame, ses: np.ndarray) -> np.ndarray:
    """Dự báo của LSTM cho từng hàng của tab; hàng không đủ điều kiện của LSTM (SKU mới / không bán 91 ngày) dùng SES. Chỉ nhìn lịch sử tới ngày gốc."""
    from .ex02 import lstm_predict, lstm_windows
    t_arr, s_arr = tab.t.to_numpy(), tab.sku_idx.to_numpy()
    X, S, _, idx = lstm_windows(p.Q, p.first, sorted(set(int(t) for t in t_arr)), with_target=False)
    pred = lstm_predict(model, X, S)
    key = {(int(a), int(b)): k for k, (a, b) in enumerate(idx)}
    return np.array([pred[key[(int(t), int(s))]] if (int(t), int(s)) in key else ses[i] for i, (t, s) in enumerate(zip(t_arr, s_arr))])


class Deployed:
    def __init__(self, manifest: dict, glm: UpliftGLM | None = None, booster=None, chronos=None, prior=None, lstm=None):
        self.m, self.glm, self.booster, self.chronos, self.prior, self.lstm = manifest, glm, booster, chronos, prior, lstm

    @classmethod
    def load(cls, folder, chronos=None):
        folder = pathlib.Path(folder)
        m = json.loads((folder / "manifest.json").read_text(encoding="utf-8"))
        glm = UpliftGLM.from_json(json.loads((folder / "glm.json").read_text(encoding="utf-8"))) if (folder / "glm.json").exists() else None
        booster = None
        if (folder / "lgb.txt").exists():
            import lightgbm as lgb
            booster = lgb.Booster(model_file=str(folder / "lgb.txt"))
        prior = None
        if (folder / "prior.txt").exists():
            import lightgbm as lgb
            prior = lgb.Booster(model_file=str(folder / "prior.txt"))
        lstm = None
        if (folder / "lstm.pt").exists():
            if not m.get("lstm_sha256"):
                raise ValueError("có lstm.pt nhưng manifest không ghi lstm_sha256; từ chối tải")
            lstm = load_lstm(folder / "lstm.pt", m["lstm_sha256"])
        need_chronos = "v2" in m["members"] or m["final"] == "v2"
        return cls(m, glm, booster, chronos if need_chronos else None, prior, lstm)

    def members(self, p: Panel, tab: pd.DataFrame, names=None) -> dict:
        m = self.m
        tab = baseline_cols(p, tab.copy(), m["ses_alpha"], tuple(m["tsb"]))
        out = {"ses": tab.f_ses.to_numpy(), "tsb": tab.f_tsb.to_numpy(), "ma91": tab.f_ma91.to_numpy()}
        if self.glm is not None:
            out["glm"] = self.glm.predict(tab, tab.f_ses.to_numpy())
        if self.booster is not None:
            out["lgb"] = np.maximum(self.booster.predict(tab[LGB_COLS]), 0)
        if self.prior is not None:
            out["prior"] = np.maximum(self.prior.predict(tab[PRIOR_COLS]), 0)
        if self.lstm is not None:
            out["lstm"] = lstm_member(self.lstm, p, tab.reset_index(drop=True), out["ses"])
        if self.chronos is not None:
            ch = chronos_mean(self.chronos, p, tab.reset_index(drop=True))
            out["v2"] = np.where(tab.s91.to_numpy() < V2_SES_ONLY_BELOW, tab.f_ses.to_numpy(), V2_W * ch + (1 - V2_W) * tab.f_ses.to_numpy())
        return out

    def point(self, mem: dict) -> np.ndarray:
        final = self.m["final"]
        raw = np.mean([mem[k] for k in self.m["members"]], axis=0) if final == "ens" else mem[final]
        return np.maximum(raw * self.m["c"], 0.0)

    def predict(self, p: Panel, tab: pd.DataFrame) -> pd.DataFrame:
        mem = self.members(p, tab)
        f = self.point(mem)
        lo, hi, q95 = interval(f, self.m["resid_quantiles"])
        return pd.DataFrame({"sku_idx": tab.sku_idx.to_numpy(), "t": tab.t.to_numpy(), "expected": f, "lower": np.minimum(lo, f), "upper": np.maximum(hi, f), "q95": np.maximum(q95, f)})
