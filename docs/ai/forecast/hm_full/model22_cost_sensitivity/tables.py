"""Generate detailed Vietnamese lookup tables from exact JSON/CSV outputs."""
from analyze import HERE,OLD,read,F,METHODS,FORMER,LOSSES,K,RATIOS,FOLDS,START,csv,WINDOWS
from datetime import timedelta

labels=dict(zip(METHODS,("Mean7","Poisson22","NB2-22","LGB22","Chung","Riêng")))
legacy=dict(zip(FORMER,("Mean7","Poisson12","NB2-12","LGB12","Chung","Riêng")))
names={"net":"Hụt giao","blocked":"Chặn"}
def fmt(x):
    return f"{int(x):,}".replace(",",".")
def dec(x,n=3):
    return f"{float(x):.{n}f}".replace(".",",")
def output_table(header,rows):
    return "\n".join("| "+" | ".join(map(str,row))+" |" for row in
                    [header,[":--"]+["--:"]*(len(header)-1),*rows])


def describe(group,d):
    order=sorted(group.items(),key=lambda x:(F(x[1][0]),F(x[1][1]) if x[1][1] else float("inf")))
    return " · ".join(f"{d[m]} [{a} đến {b or '∞'}{']' if b else ')'}" for m,(a,b) in order)


def run():
    old=read(OLD/"intervals.json")
    new=read(HERE/"intervals.json")
    tests=read(HERE/"tests.json")["rows"]
    periods=read(HERE/"periods.json")
    out=["# Bảng chi tiết cho hai hệ số", "LGB22 là LightGBM 22 cột hiệu chỉnh NB2. Chi phí biểu diễn theo điểm quy đổi. Điểm thấp hơn được ưu tiên. Các số thập phân hiển thị làm tròn. Dùng [CSV](scores.csv) để đọc đủ chữ số.",
         "## Ngưỡng toàn kỳ so với nghiên cứu trước",
         "Khoảng đóng tại mốc hữu hạn. Hai khoảng cùng chứa một mốc nghĩa là hòa. Các phương pháp không xuất hiện không có đoạn đứng đầu. Các kết quả cũ chỉ dùng đối chiếu mô tả."]
    for group in ("four","six"):
        out.append("### "+("Bốn phương pháp" if group=="four" else "Thêm hai đối chứng"))
        out.append(output_table(["k","Cách","12 cột cũ","22 cột mới"],
          [[k,names[loss],describe(old[str(k)]["all"][loss][group]["optimal_closed"],legacy),
            describe(new[str(k)]["all"][loss][group]["optimal_closed"],labels)] for k in K for loss in LOSSES]))
    out.append("## Điểm toàn kỳ theo lưới r")
    out.append("Mỗi ô ghi tổng điểm / điểm trên 1.000 yêu cầu. In đậm mức thấp nhất trong bốn mô hình. Hai cột cuối là hai đối chứng.")
    for k in K:
        for loss,field in LOSSES.items():
            out.append(f"### k = {k} · {names[loss]}")
            p=periods[str(k)]["all"]
            body=[]
            for r in RATIOS:
                vals=[p[m]["oversold"]*r+p[m][field] for m in METHODS]
                cells=[fmt(v)+" / "+dec(1000*v/p["shared"]["requested"],4) for v in vals]
                body.append([r]+["**"+s+"**" if i<4 and vals[i]==min(vals[:4]) else s for i,s in enumerate(cells)])
            out.append(output_table(["r",*labels.values()],body))
    out.append("## Khoảng tối ưu theo cửa sổ")
    out.append("Tám đợt đầu và bốn đợt cuối chỉ tính mã đủ lịch sử. Các bảng tổng có giao nhau. Các điểm âm do hụt giao có dấu được giữ nguyên. Tồn đầu mỗi đợt là tồn mang từ đợt trước.")
    titles=dict(all="Toàn kỳ",eligible="Đủ lịch sử",last224="224 ngày cuối",early="8 đợt đầu",cold="Thiếu lịch sử")
    for i,w in enumerate(FOLDS):
        t=START+timedelta(days=62+i*56)
        titles[w]=f"{t:%d/%m/%Y} – {t+timedelta(days=55):%d/%m/%Y}"
    for k in K:
        for loss in LOSSES:
            out.append(f"### Phân kỳ k = {k} · {names[loss]}")
            out.append(output_table(["Cửa sổ","Yêu cầu","Bốn mô hình","Thêm hai đối chứng"],
              [[titles[w],fmt(periods[str(k)][w]["shared"]["requested"]),
                *[describe(new[str(k)][w][loss][g]["optimal_closed"],labels) for g in ("four","six")]] for w in WINDOWS]))
    out.append("## Kiểm định toàn kỳ")
    out.append("Δ lấy bên phải trừ bên trái. Khoảng tin cậy riêng 95% và p thô dùng khối 14 ngày. In đậm p Holm đạt ngưỡng 5%. Bốn dòng cuối mỗi nhóm so sánh cùng mô hình từ k = 20 sang 3.")
    for loss in LOSSES:
        for r in (3,20):
            body=[]
            out.append(f"### {names[loss]} · r = {r}")
            for z in tests:
                if z["block"]!=14 or z["loss"]!=loss or z["r"]!=r:
                    continue
                pair=" → ".join(labels[z[p+"_model"]]+" ("+str(z[p+"_k"])+")" for p in ("from","to"))
                ps=[dec(v["p_holm"],5) if not v["reject"] else "**"+dec(v["p_holm"],5)+"**"
                    for v in tests if v["id"]==z["id"]]
                body.append([pair,fmt(z["delta"]),dec(z["per_1000"],5),
                    f'[{dec(z["low95"],2)} đến {dec(z["high95"],2)}]',dec(z["p_raw"],5),*ps])
            out.append(output_table(["Phương án (k)","Δ","Δ / 1.000","KTC tổng","p thô","Holm 14","Holm 7","Holm 28"],body))
    (HERE/"TABLES.md").write_text("\n\n".join(out)+"\n",encoding="utf8")


if __name__=="__main__":
    run()
