"""Render the tabular appendix using saved results only."""
from pathlib import Path
import json

P=Path(__file__).resolve().parent
res=json.loads((P/"results.json").read_text())
models=["mean7","poisson22","nb22","lgb22"]
labels=["Mean7","Poisson22","NB2-22","LightGBM22"]


def fmt(x):
    return f"{x:,.4f}".rstrip("0").rstrip(".").translate(str.maketrans(",.-",".,−"))


def pval(x):
    return f"{x:.5f}".replace(".",",")


def table(headers,rows):
    out.append("| "+" | ".join(headers)+" |")
    out.append("|"+"--:|"*len(headers))
    out.extend("| "+" | ".join(row)+" |" for row in rows)
    out.append("")


out=["# Phụ lục điểm và kiểm định", "", "[Diễn giải](README.md) · [Số liệu](results.json)", "",
     "Mỗi ô mô hình ghi k / điểm. Δ = điểm LightGBM22 − điểm Mean7. Âm có lợi cho LightGBM22. "
     "KTC và p thô dùng khối 14 ngày. Ba cột cuối kiểm tra Holm ở ba độ dài khối. "
     "Mỗi họ có 36 giả thuyết của cả hai cách trong cùng cửa sổ.", "",
     "## Các điểm chuyển k trên tập chọn ở cách B", "",
     "Ở mỗi biên, hai k hai bên cùng đạt cực tiểu. Cột cuối ghi lựa chọn đúng tại biên. "
     "Từ r = 0 đến trước biên đầu tiên, cả bốn chọn 1. Sau biên cuối cùng của mỗi mô hình, mô hình đó chọn 50.", ""]
rows=[]
for m,label in zip(models,labels):
    for s in res["segments"]:
        if s["window"]!="last224" or s["scheme"]!="B" or not s["point"]:
            continue
        pair=s["optimal_"+m].split("|")
        if len(pair)>1:
            rows.append([label,s["left"]," → ".join(pair),str(s[m])])
table(["Mô hình","Biên r","Trước → sau","Ngay tại biên"],rows)
for w,title in (("last224","224 ngày kiểm tra"),("all","734 ngày thăm dò")):
    for scheme,desc in (("A","giữ k đã khóa"),("B","chọn k theo r")):
        out.extend([f"## {title}, cách {scheme} {desc}",""])
        scores=[]
        tests=[]
        for g in res["grid"]:
            if (g["window"],g["scheme"])!=(w,scheme):
                continue
            r=g["r"]
            scores.append([fmt(r)]+[f"{g['k_'+m]} / {fmt(g['score_'+m])}" for m in models]+[fmt(g["delta"])])
            subset={t["block"]:t for t in res["tests"] if (t["window"],t["scheme"],t["r"])==(w,scheme,r)}
            t=subset[14]
            tests.append([fmt(r),fmt(t["delta"]),fmt(t["lo"])+" đến "+fmt(t["hi"]),pval(t["p"])]+
                         [pval(subset[b]["holm"]) for b in (14,7,28)])
        table(["r",*labels,"Δ"],scores)
        table(["r","Δ","KTC 95%","p thô","Holm 14","Holm 7","Holm 28"],tests)
(P/"TABLES.md").write_text("\n".join(out),encoding="utf8")
